package service_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/storage/s3store"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/s3test"
)

const day = 24 * time.Hour

var pruneNow = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

type fakeObject struct {
	data     []byte
	modified time.Time
}

// fakeStore is object storage in memory, on a clock of its own.
type fakeStore struct {
	objects map[string]fakeObject
	now     time.Time // what the store stamps a written object with
	writes  []string  // every Put and Delete, as "put <key>" and "delete <key>"
	// listed overrides the time the listing tells for a key.
	listed map[string]time.Time
	// hidden keys exist but are not in the listing.
	hidden map[string]bool
	// truncatePut makes a Put to the key store one byte less.
	truncatePut map[string]bool
	// shortGet makes a Get of the key return one byte less.
	shortGet map[string]bool
	putErr   map[string]error
	listErr  error
}

func newFakeStore() *fakeStore {
	return &fakeStore{objects: map[string]fakeObject{}, now: pruneNow, listed: map[string]time.Time{}, hidden: map[string]bool{},
		truncatePut: map[string]bool{}, shortGet: map[string]bool{}, putErr: map[string]error{}}
}

// add stores an object of the given age and gives back its key.
func (s *fakeStore) add(key string, age time.Duration) string {
	s.objects[key] = fakeObject{data: []byte("picture " + key), modified: pruneNow.Add(-age)}
	return key
}

func (s *fakeStore) has(key string) bool { _, ok := s.objects[key]; return ok }

func (s *fakeStore) List(context.Context) ([]image.Stored, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	var out []image.Stored
	for k, o := range s.objects {
		if s.hidden[k] {
			continue
		}
		at := o.modified
		if t, ok := s.listed[k]; ok {
			at = t
		}
		out = append(out, image.Stored{Key: k, Size: int64(len(o.data)), LastModified: at})
	}
	return out, nil
}

func (s *fakeStore) Head(_ context.Context, key string) (image.Stored, bool, error) {
	o, ok := s.objects[key]
	return image.Stored{Key: key, Size: int64(len(o.data)), LastModified: o.modified}, ok, nil
}

func (s *fakeStore) Get(_ context.Context, key string) ([]byte, error) {
	o, ok := s.objects[key]
	if !ok {
		return nil, image.ErrNoObject
	}
	if s.shortGet[key] {
		return o.data[:len(o.data)-1], nil
	}
	return slices.Clone(o.data), nil
}

func (s *fakeStore) Put(_ context.Context, key string, data []byte) error {
	s.writes = append(s.writes, "put "+key)
	if err := s.putErr[key]; err != nil {
		return err
	}
	if s.truncatePut[key] {
		data = data[:len(data)-1]
	}
	s.objects[key] = fakeObject{data: slices.Clone(data), modified: s.now}
	return nil
}

func (s *fakeStore) Delete(_ context.Context, key string) error {
	s.writes = append(s.writes, "delete "+key)
	delete(s.objects, key)
	return nil
}

// fakeRefs is what the database says.
type fakeRefs struct {
	keys []string // referenced, in the snapshot and when asked
	// late keys are referenced when asked about one, not in the snapshot.
	late map[string]bool
	// onAsk runs after a single-key question has been answered.
	onAsk       func(key string)
	locked      bool
	snapshotErr error
	askErr      error
	released    int
}

func (r *fakeRefs) Lock(context.Context) (func(), bool, error) {
	if r.locked {
		return nil, false, nil
	}
	return func() { r.released++ }, true, nil
}

func (r *fakeRefs) Snapshot(context.Context) (*image.References, error) {
	refs := image.NewReferences()
	for _, k := range r.keys {
		refs.AddKey(k)
	}
	return refs, r.snapshotErr
}

func (r *fakeRefs) IsReferenced(_ context.Context, key string) (bool, error) {
	if r.askErr != nil {
		return false, r.askErr
	}
	taken := r.late[key] || slices.Contains(r.keys, key)
	if r.onAsk != nil {
		r.onAsk(key)
	}
	return taken, nil
}

func newKey() string {
	return image.NewKey(image.PurposeCover, uuid.NewString(), uuid.NewString())
}

// pruneFixture is a store with four referenced, old pictures, so that one
// orphan is not more than a fifth.
func pruneFixture() (*fakeStore, *fakeRefs, *service.ImagePruner) {
	store, refs := newFakeStore(), &fakeRefs{late: map[string]bool{}}
	for range 4 {
		refs.keys = append(refs.keys, store.add(newKey(), 100*day))
	}
	return store, refs, service.NewImagePruner(store, refs, func() time.Time { return pruneNow })
}

func apply() service.PruneOptions { return service.PruneOptions{Apply: true} }

// backedUp is --apply with a backup that succeeded an hour ago.
func backedUp() service.PruneOptions {
	return service.PruneOptions{Apply: true, LastBackup: pruneNow.Add(-time.Hour)}
}

const clockKey = "prune-clock"

// changes are the store writes other than the clock marker.
func changes(s *fakeStore) []string {
	return slices.DeleteFunc(slices.Clone(s.writes), func(w string) bool { return w == "put "+clockKey })
}

func TestRule_UP05_ReportOnlyChangesNothing(t *testing.T) {
	store, refs, p := pruneFixture()
	orphan := store.add(newKey(), 100*day)
	gone := store.add("trash/"+newKey(), 100*day)
	back := newKey()
	store.add("trash/"+back, day)
	refs.keys = append(refs.keys, back)

	rep, err := p.Prune(context.Background(), service.PruneOptions{LastBackup: pruneNow})
	require.NoError(t, err)
	assert.Empty(t, store.writes, "not even the clock marker")
	assert.Equal(t, []string{orphan}, rep.Moved.Keys)
	assert.Equal(t, []string{back}, rep.Restored.Keys)
	assert.Equal(t, []string{strings.TrimPrefix(gone, "trash/")}, rep.Expired.Keys)
	text := rep.Text()
	assert.Contains(t, text, "report only")
	assert.Contains(t, text, "clock check were skipped")
	assert.Equal(t, 1, refs.released)
}

func TestRule_UP05_ApplyMovesAnUnreferencedPictureToTrash(t *testing.T) {
	store, _, p := pruneFixture()
	orphan := store.add(newKey(), 100*day)
	data := store.objects[orphan].data

	rep, err := p.Prune(context.Background(), apply())
	require.NoError(t, err)
	assert.Equal(t, []string{"put trash/" + orphan, "delete " + orphan}, changes(store))
	assert.Equal(t, data, store.objects["trash/"+orphan].data)
	assert.Equal(t, 1, rep.Moved.Count)
	assert.Equal(t, 5, rep.Live)
	assert.Zero(t, rep.Unrecognised, "the clock marker is not counted")
}

func TestRule_UP05_RecentUploadIsNotMoved(t *testing.T) {
	store, _, p := pruneFixture()
	young := store.add(newKey(), 47*time.Hour)
	old := store.add(newKey(), 48*time.Hour)

	rep, err := p.Prune(context.Background(), apply())
	require.NoError(t, err)
	assert.True(t, store.has(young))
	assert.False(t, store.has(old))
	assert.Equal(t, []string{young}, rep.SkippedRecent.Keys)

	t.Run("the age is on the store's clock", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.add(newKey(), 48*time.Hour-5*time.Minute)
		store.now = pruneNow.Add(8 * time.Minute)
		_, err := p.Prune(context.Background(), apply())
		require.NoError(t, err)
		assert.False(t, store.has(k), "48 hours and 3 minutes old by the store")
	})
}

func TestRule_UP05_ExpireNeedsLastBackupFifteenDaysAfterTrash(t *testing.T) {
	trashedFor := 40 * day
	moved := pruneNow.Add(-trashedFor)
	for name, c := range map[string]struct {
		backup time.Time
		age    time.Duration
		gone   bool
	}{
		"no backup time":                  {time.Time{}, trashedFor, false},
		"backup 15 days after the move":   {moved.Add(15 * day), trashedFor, false},
		"backup just over 15 days after":  {moved.Add(15*day + time.Second), trashedFor, true},
		"backup now":                      {pruneNow, trashedFor, true},
		"not yet 30 days in the trash":    {pruneNow, 30*day - time.Second, false},
		"30 days in the trash":            {pruneNow, 30 * day, true},
		"backup before the picture moved": {moved.Add(-time.Hour), trashedFor, false},
	} {
		t.Run(name, func(t *testing.T) {
			store, _, p := pruneFixture()
			k := store.add("trash/"+newKey(), c.age)
			rep, err := p.Prune(context.Background(), service.PruneOptions{Apply: true, LastBackup: c.backup})
			require.NoError(t, err)
			assert.Equal(t, !c.gone, store.has(k))
			if c.backup.IsZero() {
				assert.Contains(t, rep.Text(), "expire did not run: no --last-backup")
			} else {
				assert.Contains(t, rep.Text(), "expire ran")
			}
		})
	}

	t.Run("a backup time in the future", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.add("trash/"+newKey(), trashedFor)
		_, err := p.Prune(context.Background(), service.PruneOptions{Apply: true, LastBackup: pruneNow.Add(time.Second)})
		require.ErrorIs(t, err, service.ErrPruneRefused)
		assert.True(t, store.has(k))
		assert.Empty(t, store.writes)
	})
}

func TestRule_UP05_ExpireUsesFreshHeadNotListing(t *testing.T) {
	store, _, p := pruneFixture()
	k := store.add("trash/"+newKey(), day)
	store.listed[k] = pruneNow.Add(-100 * day)

	rep, err := p.Prune(context.Background(), backedUp())
	require.NoError(t, err)
	assert.True(t, store.has(k))
	assert.Zero(t, rep.Expired.Count)
}

// A LIVE copy, too new to move, means an earlier run or an operator left
// both: the trash copy stays.
func TestRule_UP05_ExpireSkipsAPictureThatIsAlsoLive(t *testing.T) {
	store, _, p := pruneFixture()
	k := store.add(newKey(), time.Hour)
	store.add("trash/"+k, 100*day)

	_, err := p.Prune(context.Background(), backedUp())
	require.NoError(t, err)
	assert.True(t, store.has("trash/"+k))
	assert.True(t, store.has(k))
}

func TestRule_UP05_ReferencedJustBeforeMoveIsKept(t *testing.T) {
	store, refs, p := pruneFixture()
	k := store.add(newKey(), 100*day)
	refs.late[k] = true

	rep, err := p.Prune(context.Background(), apply())
	require.NoError(t, err)
	assert.Empty(t, changes(store))
	assert.Zero(t, rep.Moved.Count)
}

func TestRule_UP05_ReferencedJustBeforeExpireIsKept(t *testing.T) {
	store, refs, p := pruneFixture()
	k := newKey()
	store.add("trash/"+k, 100*day)
	refs.late[k] = true

	rep, err := p.Prune(context.Background(), backedUp())
	require.NoError(t, err)
	assert.True(t, store.has("trash/"+k))
	assert.Zero(t, rep.Expired.Count)
}

func TestRule_UP05_ReferencedTrashIsRestoredAndLiveOverwriteNeverHappens(t *testing.T) {
	store, refs, p := pruneFixture()
	missing, present, unlisted := newKey(), newKey(), newKey()
	store.add("trash/"+missing, 100*day)
	store.add("trash/"+present, 100*day)
	store.add("trash/"+unlisted, 100*day)
	store.add(present, time.Hour)
	store.add(unlisted, time.Hour)
	store.hidden[unlisted] = true // the listing lags: only HEAD knows it
	store.objects[present] = fakeObject{data: []byte("the live one"), modified: pruneNow}
	store.objects[unlisted] = fakeObject{data: []byte("the live one"), modified: pruneNow}
	refs.keys = append(refs.keys, missing, present, unlisted)
	want := store.objects["trash/"+missing].data

	rep, err := p.Prune(context.Background(), backedUp())
	require.NoError(t, err)
	assert.Equal(t, []string{"put " + missing, "delete trash/" + missing}, changes(store))
	assert.Equal(t, want, store.objects[missing].data)
	assert.Equal(t, []byte("the live one"), store.objects[present].data)
	assert.Equal(t, []byte("the live one"), store.objects[unlisted].data)
	assert.True(t, store.has("trash/"+present))
	assert.Equal(t, []string{missing}, rep.Restored.Keys)
}

func TestRule_UP05_SizeMismatchAfterPutKeepsSource(t *testing.T) {
	t.Run("moving", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.add(newKey(), 100*day)
		store.truncatePut["trash/"+k] = true
		rep, err := p.Prune(context.Background(), apply())
		require.ErrorIs(t, err, service.ErrPruneIncomplete)
		assert.True(t, store.has(k))
		assert.Equal(t, 1, rep.Failed.Count)
		assert.Zero(t, rep.Moved.Count)
	})
	t.Run("restoring", func(t *testing.T) {
		store, refs, p := pruneFixture()
		k := newKey()
		store.add("trash/"+k, 100*day)
		refs.keys = append(refs.keys, k)
		store.truncatePut[k] = true
		rep, err := p.Prune(context.Background(), backedUp())
		require.ErrorIs(t, err, service.ErrPruneIncomplete)
		assert.True(t, store.has("trash/"+k))
		assert.Equal(t, 1, rep.Failed.Count)
		assert.Zero(t, rep.Restored.Count)
	})
}

func TestRule_UP05_ShortGetKeepsSource(t *testing.T) {
	t.Run("moving", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.add(newKey(), 100*day)
		store.shortGet[k] = true
		rep, err := p.Prune(context.Background(), apply())
		require.ErrorIs(t, err, service.ErrPruneIncomplete)
		assert.Empty(t, changes(store))
		assert.Equal(t, []string{k}, rep.Failed.Keys)
	})
	t.Run("restoring", func(t *testing.T) {
		store, refs, p := pruneFixture()
		k := newKey()
		store.add("trash/"+k, day)
		refs.keys = append(refs.keys, k)
		store.shortGet["trash/"+k] = true
		_, err := p.Prune(context.Background(), apply())
		require.ErrorIs(t, err, service.ErrPruneIncomplete)
		assert.Empty(t, changes(store))
	})
}

func TestRule_UP06_StopSkipsMoveAndExpireButRestores(t *testing.T) {
	store, refs, p := pruneFixture()
	a, b := store.add(newKey(), 100*day), store.add(newKey(), 100*day)
	old := store.add("trash/"+newKey(), 100*day)
	back := newKey()
	store.add("trash/"+back, day)
	refs.keys = append(refs.keys, back)

	rep, err := p.Prune(context.Background(), backedUp())
	require.ErrorIs(t, err, service.ErrPruneSafetyStop)
	assert.Equal(t, []string{"put " + back, "delete trash/" + back}, changes(store))
	assert.True(t, store.has(a) && store.has(b) && store.has(old))
	assert.Contains(t, rep.Text(), "expire did not run: the 20% stop")

	t.Run("a report says the stop would trip and succeeds", func(t *testing.T) {
		rep, err := p.Prune(context.Background(), service.PruneOptions{})
		require.NoError(t, err)
		assert.Contains(t, rep.Text(), "20%")
	})

	t.Run("exactly a fifth is not more than a fifth", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.add(newKey(), 100*day)
		_, err := p.Prune(context.Background(), apply())
		require.NoError(t, err)
		assert.False(t, store.has(k))
	})

	t.Run("unrecognised objects do not make the share look small", func(t *testing.T) {
		store, _, p := pruneFixture()
		a, b := store.add(newKey(), 100*day), store.add(newKey(), 100*day)
		for i := range 20 {
			store.add(fmt.Sprintf("other/%d", i), 100*day)
		}
		_, err := p.Prune(context.Background(), apply())
		require.ErrorIs(t, err, service.ErrPruneSafetyStop)
		assert.True(t, store.has(a) && store.has(b))
	})
}

func TestRule_UP06_MaxMoveMovesOldestN(t *testing.T) {
	store, _, p := pruneFixture()
	newest := store.add(newKey(), 3*day)
	oldest := store.add(newKey(), 90*day)
	middle := store.add(newKey(), 30*day)
	young := store.add(newKey(), time.Hour)

	rep, err := p.Prune(context.Background(), service.PruneOptions{Apply: true, MaxMove: 2})
	require.NoError(t, err)
	assert.False(t, store.has(oldest))
	assert.False(t, store.has(middle))
	assert.True(t, store.has(newest) && store.has(young))
	assert.Equal(t, 2, rep.Moved.Count)
}

func TestRule_UP05_ClockSkewRefuses(t *testing.T) {
	for _, skew := range []time.Duration{10*time.Minute + time.Second, -10*time.Minute - time.Second} {
		store, refs, p := pruneFixture()
		k := store.add(newKey(), 100*day)
		back := newKey()
		store.add("trash/"+back, day)
		refs.keys = append(refs.keys, back)
		store.now = pruneNow.Add(skew)
		_, err := p.Prune(context.Background(), backedUp())
		require.ErrorIs(t, err, service.ErrPruneRefused, skew)
		assert.Empty(t, changes(store), "%v", skew)
		assert.True(t, store.has(k))
	}
	store, _, p := pruneFixture()
	store.now = pruneNow.Add(10 * time.Minute)
	_, err := p.Prune(context.Background(), apply())
	assert.NoError(t, err, "ten minutes is still close enough")
}

func TestRule_UP07_UnrecognisedAndNonTrashPrefixedNeverTouched(t *testing.T) {
	store, refs, p := pruneFixture()
	k := newKey()
	odd := []string{
		"backup/x.txt", "cover/a.webp", "trash/backup/x.txt", "trash/trash/" + k, "Trash/" + k, "old/" + k,
		"trash" + k, k + ".bak", "trash/" + k + "/x",
	}
	for _, o := range odd {
		store.add(o, 100*day)
	}
	refs.keys = append(refs.keys, k) // referencing it restores none of these

	rep, err := p.Prune(context.Background(), backedUp())
	require.NoError(t, err)
	assert.Empty(t, changes(store))
	assert.Equal(t, len(odd), rep.Unrecognised.Count)
}

func TestRule_UP05_RaceAttachDuringMoveIsRestoredNextRun(t *testing.T) {
	store, refs, p := pruneFixture()
	k := store.add(newKey(), 100*day)
	data := store.objects[k].data
	// The row is written just after the last question was answered.
	refs.onAsk = func(key string) {
		if key == k {
			refs.keys = append(refs.keys, k)
		}
	}
	_, err := p.Prune(context.Background(), backedUp())
	require.NoError(t, err)
	require.False(t, store.has(k), "moved all the same")
	require.True(t, store.has("trash/"+k))

	refs.onAsk = nil
	rep, err := p.Prune(context.Background(), backedUp())
	require.NoError(t, err)
	assert.Equal(t, data, store.objects[k].data)
	assert.False(t, store.has("trash/"+k))
	assert.Equal(t, []string{k}, rep.Restored.Keys)
}

func TestRule_UP05_Refusals(t *testing.T) {
	for name, c := range map[string]func(*fakeStore, *fakeRefs){
		"nothing referenced":  func(_ *fakeStore, r *fakeRefs) { r.keys = nil },
		"the database fails":  func(_ *fakeStore, r *fakeRefs) { r.snapshotErr = errors.New("boom") },
		"the listing fails":   func(s *fakeStore, _ *fakeRefs) { s.listErr = errors.New("boom") },
		"another run is busy": func(_ *fakeStore, r *fakeRefs) { r.locked = true },
		"the clock marker cannot be written": func(s *fakeStore, _ *fakeRefs) {
			s.putErr[clockKey] = errors.New("boom")
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, refs, p := pruneFixture()
			k := store.add(newKey(), 100*day)
			c(store, refs)
			_, err := p.Prune(context.Background(), backedUp())
			require.ErrorIs(t, err, service.ErrPruneRefused)
			assert.Empty(t, changes(store))
			assert.True(t, store.has(k))
		})
	}
	_, err := service.NewImagePruner(nil, &fakeRefs{}, time.Now).Prune(context.Background(), apply())
	assert.ErrorIs(t, err, service.ErrPruneRefused, "uploads are off")
}

// A question the database cannot answer stops the run before anything
// further is moved or deleted.
func TestRule_UP05_FailedQuestionStopsTheRun(t *testing.T) {
	store, refs, p := pruneFixture()
	k := store.add(newKey(), 100*day)
	old := store.add("trash/"+newKey(), 100*day)
	refs.askErr = errors.New("boom")

	rep, err := p.Prune(context.Background(), backedUp())
	require.ErrorIs(t, err, service.ErrPruneIncomplete)
	assert.Empty(t, changes(store))
	assert.True(t, store.has(k) && store.has(old))
	assert.Contains(t, rep.Text(), "expire did not run")
}

func TestPruneReport_NamesAtMostTwentyKeysOfAKind(t *testing.T) {
	store, _, p := pruneFixture()
	for i := range 25 {
		store.add(fmt.Sprintf("other/%02d", i), day)
	}
	rep, err := p.Prune(context.Background(), apply())
	require.NoError(t, err)
	text := rep.Text()
	assert.Contains(t, text, "unrecognised: 25")
	assert.Contains(t, text, "other/19")
	assert.NotContains(t, text, "other/20")
	assert.Contains(t, text, "and 5 more")
}

// sqlError looks like a driver's error: it holds the connection's settings.
type sqlError struct{}

func (sqlError) Error() string    { return "failed to connect to user=secret-user database=secret-db" }
func (sqlError) SQLState() string { return "28P01" }

func TestRule_UP05_ErrorsNameNoSettingValue(t *testing.T) {
	forbidding := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<Error><Code>AccessDenied</Code><Message>secret-bucket-name</Message></Error>`)
	}))
	defer forbidding.Close()
	for name, endpoint := range map[string]string{"unreachable": "http://secret-host-name.invalid:9", "403": forbidding.URL} {
		t.Run(name, func(t *testing.T) {
			cfg := s3test.Config("secret-bucket-name")
			cfg.Endpoint, cfg.AccessKeyID, cfg.SecretAccessKey = endpoint, "secret-key-id", "secret-key-value"
			refs := &fakeRefs{keys: []string{newKey()}}
			p := service.NewImagePruner(s3store.New(cfg), refs, time.Now)
			for _, o := range []service.PruneOptions{{}, apply()} {
				_, err := p.Prune(context.Background(), o)
				require.ErrorIs(t, err, service.ErrPruneRefused)
				for _, secret := range []string{"secret-bucket-name", "secret-key", "secret-host-name", strings.TrimPrefix(forbidding.URL, "http://")} {
					assert.NotContains(t, err.Error(), secret)
				}
			}
		})
	}

	t.Run("a failed copy, whose error may name the address", func(t *testing.T) {
		store, _, p := pruneFixture()
		k := store.add(newKey(), 100*day)
		store.putErr["trash/"+k] = errors.New("put: https://secret-host-name/secret-bucket-name")
		rep, err := p.Prune(context.Background(), apply())
		require.Error(t, err)
		assert.NotContains(t, err.Error()+rep.Text(), "secret")
		assert.True(t, store.has(k))
	})

	t.Run("the database", func(t *testing.T) {
		for _, set := range []func(*fakeRefs){
			func(r *fakeRefs) { r.snapshotErr = sqlError{} },
			func(r *fakeRefs) { r.askErr = sqlError{} },
		} {
			store, refs, p := pruneFixture()
			store.add(newKey(), 100*day)
			set(refs)
			rep, err := p.Prune(context.Background(), apply())
			require.Error(t, err)
			text := err.Error()
			if rep != nil {
				text += rep.Text()
			}
			assert.NotContains(t, text, "secret")
			assert.Contains(t, text, "28P01", "the code says what went wrong")
		}
	})
}
