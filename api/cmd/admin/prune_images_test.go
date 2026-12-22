package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/db"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/s3test"
)

// pruneEnv is a development environment whose image storage is the test bucket.
func pruneEnv(b *s3test.Bucket) func(string) string {
	cfg := s3test.Config(b.Store.Bucket())
	env := map[string]string{
		"APP_ENV":                     "development",
		"BUYGO_S3_ENDPOINT":           cfg.Endpoint,
		"BUYGO_S3_REGION":             cfg.Region,
		"BUYGO_S3_BUCKET":             cfg.Bucket,
		"BUYGO_S3_ACCESS_KEY_ID":      cfg.AccessKeyID,
		"BUYGO_S3_SECRET_ACCESS_KEY":  cfg.SecretAccessKey,
		"BUYGO_IMAGE_PUBLIC_BASE_URL": "http://img.localhost",
	}
	return func(k string) string { return env[k] }
}

type pruneRig struct {
	t     *testing.T
	db    *gorm.DB
	bkt   *s3test.Bucket
	owner string
}

// newPruneRig has four pictures that rows refer to, so that one orphan is
// not more than a fifth.
func newPruneRig(t *testing.T) *pruneRig {
	t.Helper()
	database := pgtest.New(t)
	r := &pruneRig{t: t, db: database, bkt: s3test.New(t), owner: fixtures.User(t, database, "rig", user.RoleOrganizer).ID}
	for range 4 {
		r.refer(r.upload())
	}
	return r
}

func (r *pruneRig) upload() string {
	r.t.Helper()
	key := image.NewKey(image.PurposeCover, r.owner, uuid.NewString())
	r.bkt.Put(r.t, key)
	return key
}

func (r *pruneRig) refer(key string) {
	r.t.Helper()
	require.NoError(r.t, r.db.Exec(`INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, cover_image_key)
		VALUES (?, ?, 't', 'JPY', 1, ?)`, uuid.NewString(), r.owner, key).Error)
}

func (r *pruneRig) exists(key string) bool {
	r.t.Helper()
	ok, err := r.bkt.Store.Exists(context.Background(), key)
	require.NoError(r.t, err)
	return ok
}

// command is the whole command, as runAll calls it once it has a database.
func (r *pruneRig) command(args ...string) (string, error) {
	var out bytes.Buffer
	err := pruneImages(context.Background(), r.db, pruneEnv(r.bkt), time.Now, append([]string{"prune-images"}, args...), &out)
	return out.String(), err
}

// agedStore is the real store, telling that every object but the clock marker
// is older than it is: a test cannot wait 48 hours or 30 days.
type agedStore struct {
	service.PictureStore
	by time.Duration
}

func (s agedStore) age(o image.Stored) image.Stored {
	if o.Key != "prune-clock" {
		o.LastModified = o.LastModified.Add(-s.by)
	}
	return o
}

func (s agedStore) List(ctx context.Context) ([]image.Stored, error) {
	objects, err := s.PictureStore.List(ctx)
	for i := range objects {
		objects[i] = s.age(objects[i])
	}
	return objects, err
}

func (s agedStore) Head(ctx context.Context, key string) (image.Stored, bool, error) {
	o, ok, err := s.PictureStore.Head(ctx, key)
	return s.age(o), ok, err
}

// aged runs the command's own run over the store seen by that much older.
func (r *pruneRig) aged(by time.Duration, opts service.PruneOptions) (string, error) {
	var out bytes.Buffer
	pruner := service.NewImagePruner(agedStore{r.bkt.Store, by}, postgres.NewPictureRefRepository(r.db), time.Now)
	err := runPrune(context.Background(), pruner, opts, &out)
	return out.String(), err
}

func TestRule_UP05_MoveThenRestoreRoundTrip(t *testing.T) {
	r := newPruneRig(t)
	orphan := r.upload()
	data := r.bkt.Get(t, orphan)

	out, err := r.command("--apply")
	require.NoError(t, err)
	assert.Contains(t, out, "skipped-recent: 1", "uploaded a moment ago")
	assert.True(t, r.exists(orphan))

	out, err = r.aged(72*time.Hour, service.PruneOptions{})
	require.NoError(t, err)
	assert.Contains(t, out, "to move: 1")
	assert.True(t, r.exists(orphan))

	out, err = r.aged(72*time.Hour, service.PruneOptions{Apply: true})
	require.NoError(t, err)
	assert.Contains(t, out, "moved: 1")
	require.False(t, r.exists(orphan))
	assert.Equal(t, data, r.bkt.Get(t, "trash/"+orphan))

	r.refer(orphan) // as after a database restore
	out, err = r.command("--apply", "--last-backup", time.Now().UTC().Format(time.RFC3339))
	require.NoError(t, err)
	assert.Contains(t, out, "restored: 1")
	assert.Equal(t, data, r.bkt.Get(t, orphan))
	assert.False(t, r.exists("trash/"+orphan))
}

// A run that stopped after writing the trash copy left both; the picture is
// then attached again. Nothing of it is lost, however old the copy looks.
func TestRule_UP05_CrashAfterTrashPutThenReattachThenRunKeepsPicture(t *testing.T) {
	r := newPruneRig(t)
	picture := r.upload()
	r.bkt.Put(t, "trash/"+picture)
	r.refer(picture)
	data := r.bkt.Get(t, picture)

	// First while the copy is young, then when it looks old enough to delete.
	for _, age := range []time.Duration{40 * time.Hour, 40 * 24 * time.Hour} {
		_, err := r.aged(age, service.PruneOptions{Apply: true, LastBackup: time.Now()})
		require.NoError(t, err)
		assert.Equal(t, data, r.bkt.Get(t, picture))
		assert.True(t, r.exists("trash/"+picture))
	}
}

// A run that found the lock taken changes nothing.
func TestRule_UP05_AdvisoryLockRefusesASecondRun(t *testing.T) {
	r := newPruneRig(t)
	release, ok, err := postgres.NewPictureRefRepository(r.db).Lock(context.Background())
	require.NoError(t, err)
	require.True(t, ok)
	_, err = r.command("--apply")
	require.ErrorIs(t, err, service.ErrPruneRefused)
	assert.Contains(t, err.Error(), "another prune-images is running")
	assert.False(t, r.exists("prune-clock"), "nothing was written")

	release()
	_, err = r.command("--apply")
	require.NoError(t, err)
	_, err = r.command("--apply")
	require.NoError(t, err, "a run gives the lock back")
}

func TestPruneImages_ReportAndRefusals(t *testing.T) {
	t.Run("report only writes nothing to the store", func(t *testing.T) {
		r := newPruneRig(t)
		out, err := r.command()
		require.NoError(t, err)
		assert.Contains(t, out, "report only")
		assert.False(t, r.exists("prune-clock"))
	})

	t.Run("image storage off", func(t *testing.T) {
		r := newPruneRig(t)
		var out bytes.Buffer
		err := pruneImages(context.Background(), r.db, func(k string) string {
			if k == "APP_ENV" {
				return "development"
			}
			return ""
		}, time.Now, []string{"prune-images", "--apply"}, &out)
		require.ErrorIs(t, err, service.ErrPruneRefused)
	})

	t.Run("a backup time in the future or not a time", func(t *testing.T) {
		r := newPruneRig(t)
		for _, at := range []string{time.Now().Add(time.Hour).Format(time.RFC3339), "yesterday", ""} {
			_, err := r.command("--apply", "--last-backup", at)
			require.ErrorIs(t, err, service.ErrPruneRefused, at)
		}
		assert.False(t, r.exists("prune-clock"))
	})
}

func TestPruneImages_Arguments(t *testing.T) {
	for _, good := range [][]string{
		{}, {"--apply"}, {"--max-move", "3", "--apply"}, {"--last-backup", "2026-01-02T03:04:05Z"},
		{"--apply", "--last-backup", "2026-01-02T03:04:05+08:00", "--max-move", "1"},
	} {
		assert.NoError(t, checkArgs(append([]string{"prune-images"}, good...)), good)
	}
	for _, bad := range [][]string{
		{"-apply"}, {"--delete"}, {"--apply", "--apply"}, {"extra"}, {"--last-backup"}, {"--max-move"},
		{"--max-move", "0"}, {"--max-move", "-1"}, {"--max-move", "all"},
		{"--max-move", "1", "--max-move", "2"}, {"--last-backup", "2026-01-02"},
	} {
		assert.Error(t, checkArgs(append([]string{"prune-images"}, bad...)), bad)
	}
	assert.Contains(t, usage, "prune-images")

	o, err := parsePruneArgs([]string{"--apply", "--last-backup", "2026-01-02T03:04:05Z", "--max-move", "7"})
	require.NoError(t, err)
	assert.Equal(t, service.PruneOptions{Apply: true, LastBackup: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), MaxMove: 7}, o)
}

// capture gives f a standard output and error of its own and returns what
// was written to each.
func capture(t *testing.T, f func()) (stdout, stderr string) {
	t.Helper()
	read := func(target **os.File) func() string {
		r, w, err := os.Pipe()
		require.NoError(t, err)
		old := *target
		*target = w
		done := make(chan string)
		go func() {
			b, _ := io.ReadAll(r)
			done <- string(b)
		}()
		return func() string {
			*target = old
			require.NoError(t, w.Close())
			return <-done
		}
	}
	outDone, errDone := read(&os.Stdout), read(&os.Stderr)
	f()
	return outDone(), errDone()
}

// Neither a failed connection nor a failed or slow statement makes the
// command's database handle print anything.
func TestPruneImages_DatabaseHandleNeverLogsToStdout(t *testing.T) {
	dialector, ok := pgtest.New(t).Dialector.(*gormpostgres.Dialector)
	require.True(t, ok)
	at, err := pgx.ParseConfig(dialector.DSN)
	require.NoError(t, err)
	stdout, _ := capture(t, func() {
		var database *gorm.DB
		database, err = openPruneDB(db.Config{Host: at.Host, Port: strconv.Itoa(int(at.Port)), User: at.User,
			Password: at.Password, DBName: at.Database, SSLMode: "disable"})
		if err != nil {
			return
		}
		assert.Error(t, database.Exec("SELECT no_such_column").Error)
		assert.NoError(t, database.Exec("SELECT pg_sleep(0.3)").Error)
		pool, perr := database.DB()
		require.NoError(t, perr)
		assert.NoError(t, pool.Close())
	})
	require.NoError(t, err)
	assert.Empty(t, stdout)

	stdout, stderr := capture(t, func() {
		_, err = openPruneDB(db.Config{Host: "127.0.0.1", Port: "1", User: "secret-user", Password: "secret-pass",
			DBName: "secret-db", SSLMode: "disable"})
	})
	require.Error(t, err)
	assert.Empty(t, stdout)
	assert.NotContains(t, stderr+err.Error(), "secret")
}

// No error path of the command prints a setting value.
func TestPruneImages_NoErrorPathPrintsASettingValue(t *testing.T) {
	r := newPruneRig(t)
	forbidding := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<Error><Code>AccessDenied</Code><Message>secret-bucket-name</Message></Error>`)
	}))
	defer forbidding.Close()
	secrets := []string{"secret-bucket-name", "secret-key-id", "secret-key-value", "secret-host-name", "127.0.0.1", "secret-base"}
	base := pruneEnv(r.bkt)
	for name, endpoint := range map[string]string{"unreachable": "http://secret-host-name.invalid:9", "refused": "http://127.0.0.1:1", "403": forbidding.URL} {
		t.Run(name, func(t *testing.T) {
			env := func(k string) string {
				switch k {
				case "BUYGO_S3_ENDPOINT":
					return endpoint
				case "BUYGO_S3_BUCKET":
					return "secret-bucket-name"
				case "BUYGO_S3_ACCESS_KEY_ID":
					return "secret-key-id"
				case "BUYGO_S3_SECRET_ACCESS_KEY":
					return "secret-key-value"
				case "BUYGO_IMAGE_PUBLIC_BASE_URL":
					return "http://secret-base.localhost"
				}
				return base(k)
			}
			for _, args := range [][]string{{"prune-images"}, {"prune-images", "--apply"}} {
				var out bytes.Buffer
				var err error
				stdout, stderr := capture(t, func() {
					err = pruneImages(context.Background(), r.db, env, time.Now, args, &out)
				})
				require.Error(t, err)
				assert.Empty(t, stdout)
				for _, secret := range secrets {
					assert.NotContains(t, out.String()+stderr+err.Error(), secret)
				}
				assert.False(t, strings.Contains(out.String()+err.Error(), strings.TrimPrefix(forbidding.URL, "http://")))
			}
		})
	}
}
