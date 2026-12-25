package postgres

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

func pictureKey(file string) string {
	return image.NewKey(image.PurposeCover, testid.ID("pic-owner"), testid.ID(file))
}

type pictureSeed struct {
	t        *testing.T
	db       *gorm.DB
	user, gb string
	product  string
}

func (s pictureSeed) exec(sql string, args ...any) {
	s.t.Helper()
	require.NoError(s.t, s.db.Exec(sql, args...).Error)
}

func newPictureSeed(t *testing.T) pictureSeed {
	s := pictureSeed{t: t, db: pgtest.New(t), user: testid.ID("pic-user"), gb: testid.ID("pic-gb"), product: testid.ID("pic-p")}
	s.exec(`INSERT INTO users (id, display_name, role, created_at) VALUES (?, 'u', 'user', now())`, s.user)
	s.exec(`INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate) VALUES (?, ?, 't', 'JPY', 1)`, s.gb, s.user)
	s.exec(`INSERT INTO products (id, group_buy_id, name, price_original, price_final) VALUES (?, ?, 'p', 1, 1)`, s.product, s.gb)
	return s
}

// check asks both the snapshot and the single-key question, which must agree.
func check(t *testing.T, repo *PictureRefRepository, key string, want bool, msg string) {
	t.Helper()
	ctx := context.Background()
	set, err := repo.Snapshot(ctx)
	require.NoError(t, err)
	assert.Equal(t, want, set.Has(key), "snapshot: "+msg)
	got, err := repo.IsReferenced(ctx, key)
	require.NoError(t, err)
	assert.Equal(t, want, got, "single key: "+msg)
}

func TestPictureRefs_KeyColumns(t *testing.T) {
	s := newPictureSeed(t)
	repo := NewPictureRefRepository(s.db)
	set, err := repo.Snapshot(context.Background())
	require.NoError(t, err)
	assert.True(t, set.Empty(), "no picture key, no uuid in any text")

	// Keys that hold no uuid: only the equality with a key column finds them.
	keys := []string{"cover/a/1.webp", "product/a/2.webp", "spec/a/3.webp", "cover/a/4.webp"}
	s.exec(`UPDATE group_buys SET cover_image_key = ? WHERE id = ?`, keys[0], s.gb)
	s.exec(`UPDATE products SET image_key = ? WHERE id = ?`, keys[1], s.product)
	s.exec(`INSERT INTO product_specs (id, product_id, name, is_default, price_final, image_key) VALUES (?, ?, '', true, 1, ?)`, testid.ID("pic-s"), s.product, keys[2])
	s.exec(`INSERT INTO events (id, creator_id, title, status, start_time, end_time, cover_image_key) VALUES (?, ?, 'e', 'open', now(), now(), ?)`, testid.ID("pic-e"), s.user, keys[3])
	for _, k := range keys {
		check(t, repo, k, true, k)
	}
	check(t, repo, "cover/zzz/9.webp", false, "no row names it")
}

func TestPictureRefs_FileUUIDInAnyTextColumnIsReferenced(t *testing.T) {
	s := newPictureSeed(t)
	repo := NewPictureRefRepository(s.db)
	upper := func(k string) string { return strings.ToUpper(k) }
	cases := []struct {
		name, key string
		write     func(key string)
	}{
		{"another host", pictureKey("k1"), func(k string) {
			s.exec(`UPDATE products SET external_image_url = ? WHERE id = ?`, "https://other.example/"+k+"?v=1", s.product)
		}},
		{"percent-encoded", pictureKey("k2"), func(k string) {
			s.exec(`INSERT INTO product_specs (id, product_id, name, is_default, price_final, external_image_url) VALUES (?, ?, 'y', false, 1, ?)`,
				testid.ID("pic-enc"), s.product, "http://img.localhost/"+url.PathEscape(k))
		}},
		{"a description, upper case", pictureKey("k3"), func(k string) {
			s.exec(`UPDATE group_buys SET description = ? WHERE id = ?`, "see "+upper(k), s.gb)
		}},
		{"jsonb", pictureKey("k4"), func(k string) {
			s.exec(`UPDATE group_buys SET organizer_contacts = jsonb_build_array(jsonb_build_object('handle', ?::text)) WHERE id = ?`, k, s.gb)
		}},
		{"a text array", pictureKey("k5"), func(k string) {
			s.exec(`INSERT INTO spec_templates (id, name, spec_names) VALUES (?, 'n', ARRAY['a', ?]::text[])`,
				testid.ID("pic-t"), k)
		}},
		{"only the file uuid", pictureKey("k6"), func(k string) {
			s.exec(`UPDATE products SET description = ? WHERE id = ?`, image.FileID(k), s.product)
		}},
	}
	for _, c := range cases {
		check(t, repo, c.key, false, c.name+": before")
	}
	for _, c := range cases {
		c.write(c.key)
	}
	for _, c := range cases {
		check(t, repo, c.key, true, c.name)
	}
	check(t, repo, pictureKey("never"), false, "written nowhere")

	// A column added later is read without anyone listing it.
	s.exec(`ALTER TABLE products ADD COLUMN banner varchar(200)`)
	t.Cleanup(func() { s.exec(`ALTER TABLE products DROP COLUMN banner`) })
	s.exec(`UPDATE products SET banner = ?`, pictureKey("k7"))
	check(t, repo, pictureKey("k7"), true, "a new column")
}

func TestPictureRefs_Lock(t *testing.T) {
	repo := NewPictureRefRepository(pgtest.New(t))
	ctx := context.Background()
	release, ok, err := repo.Lock(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	_, second, err := repo.Lock(ctx)
	require.NoError(t, err)
	assert.False(t, second, "one holder at a time")
	release()
	release, ok, err = repo.Lock(ctx)
	require.NoError(t, err)
	assert.True(t, ok, "free again")
	release()
}

// The key columns listed in the code and those docs/schema.sql declares are
// the same.
func TestPictureRefs_ColumnListMatchesSchemaDoc(t *testing.T) {
	f, err := os.Open("../../../../../docs/schema.sql")
	require.NoError(t, err)
	defer f.Close()

	create := regexp.MustCompile(`^CREATE TABLE (\w+) \(`)
	col := regexp.MustCompile(`^\s+(\w*image_key\w*)\s`)
	var found []string
	table := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if m := create.FindStringSubmatch(line); m != nil {
			table = m[1]
			continue
		}
		if strings.HasPrefix(line, ");") {
			table = ""
		}
		if m := col.FindStringSubmatch(line); m != nil && table != "" {
			found = append(found, table+"."+m[1])
		}
	}
	require.NoError(t, sc.Err())
	var listed []string
	for _, c := range imageKeyColumns {
		listed = append(listed, c.table+"."+c.column)
	}
	slices.Sort(found)
	slices.Sort(listed)
	assert.NotEmpty(t, found)
	assert.Equal(t, found, listed, "docs/schema.sql and the list name the same picture key columns")
}

// onSQL is a GORM logger that calls f after each statement of its handle.
type onSQL struct {
	logger.Interface
	f func(sql string)
}

func (l onSQL) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sql, _ := fc()
	l.f(sql)
}

// A picture moved from one column to another while the snapshot reads them is
// still seen: every read is of one moment.
func TestPictureRefs_SnapshotIsOfOneMoment(t *testing.T) {
	s := newPictureSeed(t)
	const key = "product/a/moving.webp"
	s.exec(`UPDATE products SET image_key = ? WHERE id = ?`, key, s.product)

	moved := false
	hooked := s.db.Session(&gorm.Session{Logger: onSQL{logger.Discard, func(sql string) {
		// group_buys has been read, products has not.
		if !moved && strings.HasPrefix(sql, "SELECT cover_image_key FROM group_buys") {
			moved = true
			s.exec(`UPDATE group_buys SET cover_image_key = ? WHERE id = ?`, key, s.gb)
			s.exec(`UPDATE products SET image_key = NULL WHERE id = ?`, s.product)
		}
	}}})
	set, err := NewPictureRefRepository(hooked).Snapshot(context.Background())
	require.NoError(t, err)
	require.True(t, moved, "the row moved between two reads")
	assert.True(t, set.Has(key))
}

// The rechecks use the connection that holds the lock: once it is gone, so
// may the lock be, and they fail.
func TestPictureRefs_RecheckFailsWhenTheLockConnectionIsGone(t *testing.T) {
	db := pgtest.New(t)
	repo := NewPictureRefRepository(db)
	ctx := context.Background()
	release, ok, err := repo.Lock(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	_, err = repo.IsReferenced(ctx, "cover/a/1.webp")
	require.NoError(t, err)

	var ended []bool
	require.NoError(t, db.Raw(`SELECT pg_terminate_backend(pid, 5000) FROM pg_locks WHERE locktype = 'advisory' AND granted`).Scan(&ended).Error)
	require.Equal(t, []bool{true}, ended)
	for range 2 {
		_, err = repo.IsReferenced(ctx, "cover/a/1.webp")
		assert.Error(t, err)
	}
	release()

	release, ok, err = repo.Lock(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	release()
}

// relay passes bytes to the database until stalled; after that it keeps the
// connections open and says nothing.
func relay(t *testing.T, to string) (port string, stall func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var stalled atomic.Bool
	var mu sync.Mutex
	var open []net.Conn
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range open {
			_ = c.Close()
		}
	})
	pipe := func(dst, src net.Conn) {
		buf := make([]byte, 32<<10)
		for {
			n, err := src.Read(buf)
			if n > 0 && !stalled.Load() {
				_, _ = dst.Write(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", to)
			if err != nil {
				_ = in.Close()
				continue
			}
			mu.Lock()
			open = append(open, in, out)
			mu.Unlock()
			go pipe(out, in)
			go pipe(in, out)
		}
	}()
	_, port, err = net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)
	return port, func() { stalled.Store(true) }
}

// A connection that has stopped answering cannot keep the command from
// exiting.
func TestPictureRefs_ReleaseDoesNotHang(t *testing.T) {
	direct, ok := pgtest.New(t).Dialector.(*gormpostgres.Dialector)
	require.True(t, ok)
	at, err := pgx.ParseConfig(direct.DSN)
	require.NoError(t, err)
	port, stall := relay(t, net.JoinHostPort(at.Host, strconv.Itoa(int(at.Port))))
	through, err := gorm.Open(gormpostgres.Open(fmt.Sprintf("host=127.0.0.1 port=%s user=%s password=%s dbname=%s sslmode=disable",
		port, at.User, at.Password, at.Database)), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)

	release, locked, err := NewPictureRefRepository(through).Lock(context.Background())
	require.NoError(t, err)
	require.True(t, locked)
	stall()
	done := make(chan struct{})
	go func() {
		release()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("release still waits for a database that does not answer")
	}
}

// The row that records a cover's JPEG copy names the file by uuid; it must not
// keep the picture from being cleared.
func TestRule_PV09_RowIsNoReference(t *testing.T) {
	s := newPictureSeed(t)
	rows := NewImagePreviewRepository(s.db)
	key := pictureKey("previewed")
	at := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	require.NoError(t, rows.SaveCopy(context.Background(), image.FileID(key), 1200, 600, at))
	check(t, NewPictureRefRepository(s.db), key, false, "only its preview row names it")

	require.NoError(t, rows.SaveCopy(context.Background(), image.FileID(key), 800, 400, at.Add(time.Hour)), "writing it again replaces it")
	var got []struct {
		Width, Height int
		CreatedAt     time.Time
	}
	require.NoError(t, s.db.Raw(`SELECT width, height, created_at FROM image_previews`).Scan(&got).Error)
	require.Len(t, got, 1)
	assert.Equal(t, []int{800, 400}, []int{got[0].Width, got[0].Height})
	assert.True(t, got[0].CreatedAt.Equal(at.Add(time.Hour)))
}

// make-previews writes its rows on the connection that holds the lock: once
// it is gone, so may the lock be, and the writes fail.
func TestPictureRefs_CopyRowsAreWrittenOnTheLockConnection(t *testing.T) {
	db := pgtest.New(t)
	repo := NewPictureRefRepository(db)
	ctx := context.Background()
	release, ok, err := repo.Lock(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	id := uuid.NewString()
	require.NoError(t, repo.SaveCopy(ctx, id, 10, 20, time.Now()))
	require.NoError(t, repo.SaveCopy(ctx, id, 30, 40, time.Now()), "written over")
	ids, err := repo.PreviewFileIDs(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{id}, ids)

	var ended []bool
	require.NoError(t, db.Raw(`SELECT pg_terminate_backend(pid, 5000) FROM pg_locks WHERE locktype = 'advisory' AND granted`).Scan(&ended).Error)
	require.Equal(t, []bool{true}, ended)
	assert.Error(t, repo.SaveCopy(ctx, uuid.NewString(), 1, 1, time.Now()))
	assert.Error(t, repo.DeleteCopy(ctx, id))
	release()

	require.NoError(t, repo.DeleteCopy(ctx, id))
	ids, err = repo.PreviewFileIDs(ctx)
	require.NoError(t, err)
	assert.Empty(t, ids)
}
