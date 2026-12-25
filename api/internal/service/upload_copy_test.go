package service_test

import (
	"bytes"
	"context"
	"errors"
	stdimage "image"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/adapter/webpconv"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/service"
)

var wide = func() []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, stdimage.NewGray(stdimage.Rect(0, 0, 2000, 1000))); err != nil {
		panic(err)
	}
	return b.Bytes()
}()

// copyLog records, in order, what an upload writes and counts, and can fail
// the copy.
type copyLog struct {
	image.Store
	service.UploadQuota
	copies            service.PictureCopies
	did               []string
	deadlines         []time.Time
	failCopy, failRow error
	failWebP          error
	// webpStored and copyAsked are when the picture was stored and when the
	// storing of the copy was asked for.
	webpStored, copyAsked time.Time
}

func (l *copyLog) Put(ctx context.Context, key string, data []byte) error {
	kind := key[strings.LastIndexByte(key, '.')+1:]
	l.did = append(l.did, "put "+kind)
	if kind == "webp" && l.failWebP != nil {
		return l.failWebP
	}
	if kind == "jpg" {
		l.copyAsked = time.Now()
		d, _ := ctx.Deadline()
		l.deadlines = append(l.deadlines, d)
		if l.failCopy != nil {
			return l.failCopy
		}
	}
	err := l.Store.Put(ctx, key, data)
	if kind == "webp" {
		l.webpStored = time.Now()
	}
	return err
}

func (l *copyLog) SaveCopy(ctx context.Context, fileID string, width, height int, at time.Time) error {
	l.did = append(l.did, "row")
	d, _ := ctx.Deadline()
	l.deadlines = append(l.deadlines, d)
	if l.failRow != nil {
		return l.failRow
	}
	return l.copies.SaveCopy(ctx, fileID, width, height, at)
}

func (l *copyLog) Take(ctx context.Context, userID string, now time.Time) (bool, error) {
	l.did = append(l.did, "take")
	return l.UploadQuota.Take(ctx, userID, now)
}

func (l *copyLog) GiveBack(ctx context.Context, userID string, now time.Time) error {
	l.did = append(l.did, "give back")
	return l.UploadQuota.GiveBack(ctx, userID, now)
}

func (e *uploadEnv) logged() (*copyLog, *service.UploadService) {
	l := &copyLog{Store: e.bucket.Store, UploadQuota: newUploadQuota(), copies: postgres.NewImagePreviewRepository(e.db)}
	return l, service.NewUploadService(l, testImageBase, webpconv.New(), postgres.NewGroupBuyRepository(e.db), l, l, e.clk.Now)
}

type previewRow struct {
	Width, Height int
	CreatedAt     time.Time
}

func (e *uploadEnv) previews(t *testing.T, key string) []previewRow {
	t.Helper()
	var rows []previewRow
	require.NoError(t, e.db.Raw(`SELECT width, height, created_at FROM image_previews WHERE file_id = ?`, image.FileID(key)).Scan(&rows).Error)
	return rows
}

func (e *uploadEnv) stored(t *testing.T, key string) bool {
	t.Helper()
	ok, err := e.bucket.Store.Exists(context.Background(), key)
	require.NoError(t, err)
	return ok
}

func TestRule_PV07_CoverGetsACopy(t *testing.T) {
	e := newUploadEnv(t)
	l, up := e.logged()

	got, err := up.UploadImage(e.orgCtx, image.PurposeCover, wide)
	require.NoError(t, err)
	assert.Equal(t, []string{"take", "put webp", "put jpg", "row"}, l.did, "one upload, counted once")

	key := image.CopyKey(got.Key)
	require.True(t, image.ValidCopyKey(key), key)
	data := e.bucket.Get(t, key)
	assert.Equal(t, "\xFF\xD8\xFF", string(data[:3]))
	head, err := e.bucket.Store.Client().HeadObject(context.Background(),
		&s3.HeadObjectInput{Bucket: aws.String(e.bucket.Store.Bucket()), Key: aws.String(key)})
	require.NoError(t, err)
	assert.Equal(t, "image/jpeg", aws.ToString(head.ContentType))
	rows := e.previews(t, got.Key)
	require.Len(t, rows, 1)
	assert.Equal(t, []int{1200, 600}, []int{rows[0].Width, rows[0].Height})
	assert.True(t, rows[0].CreatedAt.Equal(e.clk.Now()))
}

func TestRule_PV07_ProductHasNone(t *testing.T) {
	e := newUploadEnv(t)
	for _, purpose := range []image.Purpose{image.PurposeProduct, image.PurposeSpec} {
		l, up := e.logged()
		got, err := up.UploadImage(e.orgCtx, purpose, wide)
		require.NoError(t, err)
		assert.Equal(t, []string{"take", "put webp"}, l.did, string(purpose))
		assert.Empty(t, image.CopyKey(got.Key))
		assert.Empty(t, e.previews(t, got.Key))
	}
}

func TestRule_PV07_FailedCopyKeepsTheUpload(t *testing.T) {
	e := newUploadEnv(t)
	upload := func(t *testing.T, set func(*copyLog)) (*copyLog, *service.UploadedImage, error) {
		t.Helper()
		l, up := e.logged()
		set(l)
		got, err := up.UploadImage(e.orgCtx, image.PurposeCover, wide)
		return l, got, err
	}

	t.Run("the copy cannot be made", func(t *testing.T) {
		l := &copyLog{Store: e.bucket.Store, UploadQuota: newUploadQuota(), copies: postgres.NewImagePreviewRepository(e.db)}
		up := service.NewUploadService(l, testImageBase, noCopy{webpconv.New()}, postgres.NewGroupBuyRepository(e.db), l, l, e.clk.Now)

		got, err := up.UploadImage(e.orgCtx, image.PurposeCover, wide)
		require.NoError(t, err)
		assert.Equal(t, []string{"take", "put webp"}, l.did)
		assert.True(t, e.stored(t, got.Key))
		assert.Empty(t, e.previews(t, got.Key))
	})

	t.Run("the copy cannot be stored", func(t *testing.T) {
		l, got, err := upload(t, func(l *copyLog) { l.failCopy = errors.New("boom") })
		require.NoError(t, err)
		assert.Equal(t, []string{"take", "put webp", "put jpg"}, l.did, "no row, and the count stays used")
		assert.True(t, e.stored(t, got.Key))
		assert.Empty(t, e.previews(t, got.Key))
	})

	t.Run("the row cannot be written", func(t *testing.T) {
		l, got, err := upload(t, func(l *copyLog) { l.failRow = errors.New("boom") })
		require.NoError(t, err)
		assert.Equal(t, []string{"take", "put webp", "put jpg", "row"}, l.did)
		assert.True(t, e.stored(t, got.Key))
		assert.True(t, e.stored(t, image.CopyKey(got.Key)))
	})

	t.Run("the copy and its row share a deadline of 5 seconds", func(t *testing.T) {
		l, _, err := upload(t, func(*copyLog) {})
		require.NoError(t, err)
		require.Len(t, l.deadlines, 2)
		assert.Equal(t, l.deadlines[0], l.deadlines[1])
		// The deadline was set between the two times, so it is 5 seconds
		// after some moment between them.
		assert.False(t, l.deadlines[0].Before(l.webpStored.Add(5*time.Second)), "shorter than 5 seconds")
		assert.False(t, l.deadlines[0].After(l.copyAsked.Add(5*time.Second)), "longer than 5 seconds")
	})

	t.Run("the picture cannot be stored: the upload fails as before", func(t *testing.T) {
		l, _, err := upload(t, func(l *copyLog) { l.failWebP = errors.New("boom") })
		require.ErrorIs(t, err, service.ErrUnavailable)
		assert.False(t, slices.Contains(l.did, "put jpg"))
		assert.True(t, slices.Contains(l.did, "give back"))
	})
}

// noCopy converts a cover and makes no copy of it, as a Converter does whose
// JPEG encoding failed.
type noCopy struct{ image.Converter }

func (c noCopy) ConvertCover(ctx context.Context, file []byte) ([]byte, *image.Copy, error) {
	webp, _, err := c.Converter.ConvertCover(ctx, file)
	return webp, nil, err
}

func TestRule_PV07_CopyKeyCannotBeAttached(t *testing.T) {
	e := newUploadEnv(t)
	_, up := e.logged()
	got, err := up.UploadImage(e.orgCtx, image.PurposeCover, wide)
	require.NoError(t, err)
	copyKey := image.CopyKey(got.Key)
	require.True(t, e.stored(t, copyKey))

	in := snackSettings("0.23", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil})
	in.CoverImageKey = copyKey
	_, err = e.gbs.CreateGroupBuy(e.orgCtx, in)
	assert.ErrorIs(t, err, service.ErrInvalidArgument)

	in.CoverImageKey = got.Key
	_, err = e.gbs.CreateGroupBuy(e.orgCtx, in)
	assert.NoError(t, err, "the cover itself can")
}
