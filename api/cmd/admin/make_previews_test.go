package main

import (
	"bytes"
	"context"
	"errors"
	goimage "image"
	"image/color"
	"image/png"
	"runtime/debug"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kolesa-team/go-webp/v2/encoder"
	"github.com/kolesa-team/go-webp/v2/webp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/adapter/webpconv"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/s3test"
)

// newCopyRig has no picture yet: unlike newPruneRig's, the covers of these
// tests must be pictures that can be read.
func newCopyRig(t *testing.T) *pruneRig {
	t.Helper()
	database := pgtest.New(t)
	return &pruneRig{t: t, db: database, bkt: s3test.New(t), owner: fixtures.User(t, database, "rig", user.RoleOrganizer).ID}
}

func (r *pruneRig) newKey() string {
	return image.NewKey(image.PurposeCover, r.owner, uuid.NewString())
}

// store puts at a new cover key what an upload of a picture of that size
// stores, and gives the key.
func (r *pruneRig) store(width, height int) string {
	r.t.Helper()
	var file bytes.Buffer
	require.NoError(r.t, png.Encode(&file, picture(width, height)))
	data, err := webpconv.New().Convert(context.Background(), file.Bytes())
	require.NoError(r.t, err)
	key := r.newKey()
	require.NoError(r.t, r.bkt.Store.Put(context.Background(), key, data))
	return key
}

func picture(width, height int) goimage.Image {
	m := goimage.NewRGBA(goimage.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			m.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	return m
}

func (r *pruneRig) referFromEvent(key string) {
	r.t.Helper()
	require.NoError(r.t, r.db.Exec(`INSERT INTO events (id, creator_id, title, start_time, end_time, cover_image_key)
		VALUES (?, ?, 'e', now(), now(), ?)`, uuid.NewString(), r.owner, key).Error)
}

func (r *pruneRig) row(key string) {
	r.t.Helper()
	require.NoError(r.t, postgres.NewImagePreviewRepository(r.db).SaveCopy(context.Background(), image.FileID(key), 10, 10, time.Now()))
}

// rows are the sizes recorded, by file id.
func (r *pruneRig) rows() map[string][2]int {
	r.t.Helper()
	var found []struct {
		FileID        string
		Width, Height int
	}
	require.NoError(r.t, r.db.Raw(`SELECT file_id::text AS file_id, width, height FROM image_previews`).Scan(&found).Error)
	out := map[string][2]int{}
	for _, f := range found {
		out[f.FileID] = [2]int{f.Width, f.Height}
	}
	return out
}

func (r *pruneRig) objects() []image.Stored {
	r.t.Helper()
	objects, err := r.bkt.Store.List(context.Background())
	require.NoError(r.t, err)
	return objects
}

// previews is admin make-previews, as runAll calls it once it has a database.
func (r *pruneRig) previews(args ...string) (string, error) {
	var out bytes.Buffer
	err := makePreviews(context.Background(), r.db, pruneEnv(r.bkt), time.Now, append([]string{"make-previews"}, args...), &out)
	return out.String(), err
}

// previewsOver is the command's own run over another view of the store.
func (r *pruneRig) previewsOver(store service.PictureStore, apply bool) (string, error) {
	var out bytes.Buffer
	copies := service.NewCoverCopies(store, postgres.NewPictureRefRepository(r.db), webpconv.New(), time.Now)
	err := runMakePreviews(context.Background(), copies, apply, &out)
	return out.String(), err
}

func TestRule_PV10_ReportOnlyChangesNothing(t *testing.T) {
	r := newCopyRig(t)
	a, b := r.store(40, 20), r.store(20, 40)
	gone := r.newKey()
	r.refer(a)
	r.refer(a) // one cover, however many use it
	r.referFromEvent(b)
	r.refer(gone)
	r.refer("cover/not/a-key.webp")
	stale := r.newKey()
	r.row(stale)
	before := r.objects()

	out, err := r.previews()
	require.NoError(t, err)
	assert.Contains(t, out, "report only")
	assert.Contains(t, out, "covers: 3, have one: 0, to make: 2, missing: 1, failed: 0, rows removed: 0\n")
	assert.Contains(t, out, "rows --apply would remove: 1\n")
	assert.Contains(t, out, `missing "`+gone+`"`)
	assert.Contains(t, out, `to make "`+a+`"`)
	assert.Equal(t, before, r.objects())
	assert.Equal(t, map[string][2]int{image.FileID(stale): {10, 10}}, r.rows())
}

func TestRule_PV10_SecondRunHasNothingToDo(t *testing.T) {
	r := newCopyRig(t)
	wide, tall := r.store(1600, 800), r.store(30, 60)
	r.refer(wide)
	r.referFromEvent(tall)

	out, err := r.previews("--apply")
	require.NoError(t, err)
	assert.Contains(t, out, "covers: 2, have one: 0, made: 2, missing: 0, failed: 0, rows removed: 0\n")
	assert.Equal(t, map[string][2]int{image.FileID(wide): {1200, 600}, image.FileID(tall): {30, 60}}, r.rows())
	assert.Equal(t, []byte{0xff, 0xd8}, r.bkt.Get(t, image.CopyKey(wide))[:2], "a JPEG")
	before := r.objects()

	out, err = r.previews("--apply")
	require.NoError(t, err)
	assert.Contains(t, out, "covers: 2, have one: 2, made: 0, missing: 0, failed: 0, rows removed: 0\n")
	assert.Equal(t, before, r.objects())
}

// The copy was stored and the run ended before its row was written.
func TestRule_PV10_ResumesAfterACrash(t *testing.T) {
	r := newCopyRig(t)
	key := r.store(40, 20)
	r.refer(key)
	r.bkt.Put(t, image.CopyKey(key))

	out, err := r.previews("--apply")
	require.NoError(t, err)
	assert.Contains(t, out, "covers: 1, have one: 0, made: 1,")
	assert.Equal(t, map[string][2]int{image.FileID(key): {40, 20}}, r.rows())
}

func TestRule_PV10_RemakesAMissingObject(t *testing.T) {
	r := newCopyRig(t)
	key := r.store(40, 20)
	r.refer(key)
	r.row(key)

	out, err := r.previews("--apply")
	require.NoError(t, err)
	assert.Contains(t, out, "covers: 1, have one: 0, made: 1,")
	assert.True(t, r.exists(image.CopyKey(key)))
	assert.Equal(t, map[string][2]int{image.FileID(key): {40, 20}}, r.rows())
}

func TestRule_PV10_RemovesARowWithNothingLeft(t *testing.T) {
	r := newCopyRig(t)
	r.refer(r.store(40, 20))
	nothing, picture, copied, trashed := r.newKey(), r.newKey(), r.newKey(), r.newKey()
	r.bkt.Put(t, picture)
	r.bkt.Put(t, image.CopyKey(copied))
	r.bkt.Put(t, "trash/"+trashed)
	for _, key := range []string{nothing, picture, copied, trashed} {
		r.row(key)
	}
	referred := r.newKey()
	r.refer(referred)
	r.row(referred)

	out, err := r.previews("--apply")
	require.NoError(t, err)
	assert.Contains(t, out, "covers: 2, have one: 0, made: 1, missing: 1, failed: 0, rows removed: 2\n")
	rows := r.rows()
	assert.NotContains(t, rows, image.FileID(nothing))
	assert.NotContains(t, rows, image.FileID(referred))
	for _, key := range []string{picture, copied, trashed} {
		assert.Contains(t, rows, image.FileID(key))
	}
}

// heldStore keeps a run inside its listing, and so holding the lock, until
// release.
type heldStore struct {
	service.PictureStore
	in, release chan struct{}
}

func (s heldStore) List(ctx context.Context) ([]image.Stored, error) {
	close(s.in)
	<-s.release
	return s.PictureStore.List(ctx)
}

func TestRule_PV10_RefusedWhilePruning(t *testing.T) {
	r := newCopyRig(t)
	key := r.store(40, 20)
	r.refer(key)
	const busy = "another prune-images is running, or make-previews"

	// while holds the lock with one command while f runs.
	while := func(run func(store service.PictureStore) error, f func()) {
		held := heldStore{r.bkt.Store, make(chan struct{}), make(chan struct{})}
		done := make(chan error, 1)
		go func() { done <- run(held) }()
		select {
		case <-held.in:
		case err := <-done:
			t.Fatalf("the holder ended early: %v", err)
		}
		f()
		close(held.release)
		require.NoError(t, <-done)
	}

	while(func(store service.PictureStore) error {
		_, err := service.NewImagePruner(store, postgres.NewPictureRefRepository(r.db), time.Now).
			Prune(context.Background(), service.PruneOptions{})
		return err
	}, func() {
		_, err := r.previews("--apply")
		require.ErrorIs(t, err, service.ErrPreviewsRefused)
		assert.Contains(t, err.Error(), busy)
		assert.False(t, r.exists(image.CopyKey(key)), "nothing was written")
		assert.Empty(t, r.rows())
	})

	while(func(store service.PictureStore) error {
		_, err := r.previewsOver(store, false)
		return err
	}, func() {
		_, err := r.command("--apply")
		require.ErrorIs(t, err, service.ErrPruneRefused)
		assert.Contains(t, err.Error(), busy)
		assert.False(t, r.exists("prune-clock"), "nothing was written")
	})

	_, err := r.previews("--apply")
	require.NoError(t, err, "a run gives the lock back")
}

func TestMakePreviews_OneFailureDoesNotStopTheRest(t *testing.T) {
	r := newCopyRig(t)
	good := r.store(40, 20)
	damaged := r.newKey()
	r.bkt.Put(t, damaged)
	// Longer than the converter stores: put there by something else.
	long := r.newKey()
	var file bytes.Buffer
	options, err := encoder.NewLossyEncoderOptions(encoder.PresetDefault, 80)
	require.NoError(t, err)
	require.NoError(t, webp.Encode(&file, picture(1601, 2), options))
	require.NoError(t, r.bkt.Store.Put(context.Background(), long, file.Bytes()))
	for _, key := range []string{good, damaged, long} {
		r.refer(key)
	}

	out, err := r.previews("--apply")
	require.ErrorIs(t, err, service.ErrPreviewsIncomplete)
	assert.Contains(t, out, "covers: 3, have one: 0, made: 1, missing: 0, failed: 2, rows removed: 0\n")
	assert.Contains(t, out, `failed "`+damaged+`"`)
	assert.Contains(t, out, `failed "`+long+`"`)
	assert.False(t, r.exists(image.CopyKey(long)))
	assert.Equal(t, map[string][2]int{image.FileID(good): {40, 20}}, r.rows())
}

// shortStore keeps one byte less than it was given, and says nothing of it.
type shortStore struct{ service.PictureStore }

func (s shortStore) Put(ctx context.Context, key string, data []byte) error {
	return s.PictureStore.Put(ctx, key, data[:len(data)-1])
}

func TestMakePreviews_NoRowForACopyThatIsNotWhole(t *testing.T) {
	r := newCopyRig(t)
	r.refer(r.store(40, 20))

	out, err := r.previewsOver(shortStore{r.bkt.Store}, true)
	require.ErrorIs(t, err, service.ErrPreviewsIncomplete)
	assert.Contains(t, out, "made: 0, missing: 0, failed: 1,")
	assert.Empty(t, r.rows())
}

// uploadingStore is a store into which an upload finishes, row and all, right
// after the bucket was listed.
type uploadingStore struct {
	service.PictureStore
	upload func()
}

func (s uploadingStore) List(ctx context.Context) ([]image.Stored, error) {
	objects, err := s.PictureStore.List(ctx)
	s.upload()
	return objects, err
}

// The rows are read before the bucket is listed, so the row of a copy that the
// listing is too old to show is not taken for one with nothing left.
func TestMakePreviews_ARowWrittenDuringTheListingStays(t *testing.T) {
	r := newCopyRig(t)
	r.refer(r.store(40, 20))
	var uploaded string
	_, err := r.previewsOver(uploadingStore{r.bkt.Store, func() {
		uploaded = r.newKey()
		r.bkt.Put(t, uploaded)
		r.bkt.Put(t, image.CopyKey(uploaded))
		r.row(uploaded)
	}}, true)
	require.NoError(t, err)
	assert.Contains(t, r.rows(), image.FileID(uploaded))
}

// A cover attached while the listing runs is not among the covers the run
// read, so it is not reported as missing from that listing.
func TestMakePreviews_ACoverAttachedDuringTheListingIsNotCounted(t *testing.T) {
	r := newCopyRig(t)
	r.refer(r.store(40, 20))

	out, err := r.previewsOver(uploadingStore{r.bkt.Store, func() {
		r.refer(r.store(20, 40))
	}}, true)
	require.NoError(t, err)
	assert.Contains(t, out, "covers: 1, have one: 0, made: 1, missing: 0, failed: 0,")
}

// noJPEGStore cannot store a copy.
type noJPEGStore struct{ service.PictureStore }

func (s noJPEGStore) Put(ctx context.Context, key string, data []byte) error {
	if image.ValidCopyKey(key) {
		return errors.New("boom")
	}
	return s.PictureStore.Put(ctx, key, data)
}

func TestMakePreviews_NoRowForACopyThatCannotBeStored(t *testing.T) {
	r := newCopyRig(t)
	key := r.store(40, 20)
	r.refer(key)

	out, err := r.previewsOver(noJPEGStore{r.bkt.Store}, true)
	require.ErrorIs(t, err, service.ErrPreviewsIncomplete)
	assert.Contains(t, out, "made: 0, missing: 0, failed: 1,")
	assert.Contains(t, out, `failed "`+key+`"`)
	assert.Empty(t, r.rows())
}

// noListing is a store that cannot list the whole bucket.
type noListing struct{ service.PictureStore }

func (noListing) List(context.Context) ([]image.Stored, error) {
	return nil, errors.New("list the bucket: cut short")
}

func TestMakePreviews_ArgumentsAndRefusals(t *testing.T) {
	require.NoError(t, checkArgs([]string{"make-previews"}))
	require.NoError(t, checkArgs([]string{"make-previews", "--apply"}))
	for _, bad := range [][]string{{"--delete"}, {"--apply", "--apply"}, {"extra"}} {
		assert.Error(t, checkArgs(append([]string{"make-previews"}, bad...)), bad)
	}
	assert.Contains(t, usage, "make-previews")

	r := newCopyRig(t)
	key := r.store(40, 20)
	r.refer(key)
	r.row(r.newKey())

	out, err := r.previewsOver(noListing{r.bkt.Store}, true)
	require.ErrorIs(t, err, service.ErrPreviewsRefused)
	assert.Empty(t, out)
	assert.Len(t, r.rows(), 1)

	var buf bytes.Buffer
	err = makePreviews(context.Background(), r.db, func(k string) string {
		if k == "APP_ENV" {
			return "development"
		}
		return ""
	}, time.Now, []string{"make-previews", "--apply"}, &buf)
	require.ErrorIs(t, err, service.ErrPreviewsRefused)
}

func TestMakePreviews_ReportNamesAtMostTwentyKeys(t *testing.T) {
	r := newCopyRig(t)
	for range 23 {
		r.refer(r.newKey())
	}
	out, err := r.previews()
	require.NoError(t, err)
	assert.Contains(t, out, "missing: 23,")
	assert.Equal(t, 20, bytes.Count([]byte(out), []byte(`missing "cover/`)))
	assert.Contains(t, out, "and 3 more\n")
}

func TestMakePreviews_LimitsItsMemory(t *testing.T) {
	r := newCopyRig(t)
	before := debug.SetMemoryLimit(-1)
	var during int64
	env := pruneEnv(r.bkt)
	var buf bytes.Buffer
	require.NoError(t, makePreviews(context.Background(), r.db, func(k string) string {
		during = debug.SetMemoryLimit(-1)
		return env(k)
	}, time.Now, []string{"make-previews"}, &buf))
	assert.EqualValues(t, 128<<20, during)
	assert.Equal(t, before, debug.SetMemoryLimit(-1))
}
