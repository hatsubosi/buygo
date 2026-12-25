package service_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	stdimage "image"
	"image/png"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/memory"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/adapter/webpconv"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/s3test"
)

const testImageBase = image.PublicBase("https://img.test")

var uploadT0 = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func newUploadQuota() service.UploadQuota {
	return memory.NewWindowCounter(service.MaxUploadsPerDay, service.UploadWindow)
}

type uploadEnv struct {
	db     *gorm.DB
	clk    *clock.Fake
	bucket *s3test.Bucket
	up     *service.UploadService
	gbs    *service.GroupBuyService
	org    *user.User
	orgCtx context.Context
}

func newUploadEnv(t *testing.T) *uploadEnv {
	t.Helper()
	db := pgtest.New(t)
	bucket := s3test.New(t)
	clk := clock.New(uploadT0)
	repo := postgres.NewGroupBuyRepository(db)
	org := fixtures.User(t, db, "organizer", user.RoleOrganizer)
	return &uploadEnv{
		db:     db,
		clk:    clk,
		bucket: bucket,
		up:     service.NewUploadService(bucket.Store, testImageBase, webpconv.New(), repo, newUploadQuota(), postgres.NewImagePreviewRepository(db), clk.Now),
		gbs:    service.NewGroupBuyService(repo, clk.Now, service.WithImageStore(bucket.Store)),
		org:    org,
		orgCtx: fixtures.AuthContext(org),
	}
}

// tiny is a small PNG picture.
var tiny = func() []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, stdimage.NewGray(stdimage.Rect(0, 0, 8, 6))); err != nil {
		panic(err)
	}
	return b.Bytes()
}()

// TestRule_UP01_UploadRestricted: only organizers, sysadmins and whoever runs
// something upload; only readable images up to 10 MiB; what is stored is WebP;
// an attached key must be the caller's own upload.
func TestRule_UP01_UploadRestricted(t *testing.T) {
	e := newUploadEnv(t)

	t.Run("who may upload", func(t *testing.T) {
		admin := fixtures.AuthContext(fixtures.User(t, e.db, "admin", user.RoleSysAdmin))
		plain := fixtures.AuthContext(fixtures.User(t, e.db, "plain", user.RoleUser))
		managerUser := fixtures.User(t, e.db, "manager", user.RoleUser)
		gb, err := e.gbs.CreateGroupBuy(e.orgCtx, snackSettings("0.23", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}))
		require.NoError(t, err)
		fixtures.GroupBuyManager(t, e.db, gb.GroupBuy.ID, managerUser.ID)

		for name, tt := range map[string]struct {
			ctx  context.Context
			want error
		}{
			"nobody":                  {context.Background(), service.ErrUnauthorized},
			"a user who runs nothing": {plain, service.ErrPermissionDenied},
			"an organizer":            {e.orgCtx, nil},
			"a sysadmin":              {admin, nil},
			"a manager":               {fixtures.AuthContext(managerUser), nil},
		} {
			assert.ErrorIs(t, e.up.MayUpload(tt.ctx), tt.want, name)
			_, err := e.up.UploadImage(tt.ctx, image.PurposeCover, tiny)
			assert.ErrorIs(t, err, tt.want, name)
		}
	})

	t.Run("only readable images up to 10 MiB", func(t *testing.T) {
		huge := bytes.Clone(tiny) // a PNG that says it is 60000 x 60000
		binary.BigEndian.PutUint32(huge[16:], 60000)
		binary.BigEndian.PutUint32(huge[20:], 60000)
		binary.BigEndian.PutUint32(huge[29:], crc32.ChecksumIEEE(huge[12:29]))
		for name, tt := range map[string]struct {
			purpose image.Purpose
			file    []byte
			says    string
		}{
			"no purpose":         {"", tiny, "purpose"},
			"an unknown purpose": {"avatar", tiny, "purpose"},
			"empty":              {image.PurposeCover, nil, "沒有收到圖片"},
			"a GIF":              {image.PurposeCover, []byte("GIF89a"), "讀不了"},
			"a web page":         {image.PurposeCover, []byte("<script>alert(1)</script>"), "讀不了"},
			"too many pixels":    {image.PurposeCover, huge, "長寬太大"},
			"over 10 MiB":        {image.PurposeCover, append(bytes.Clone(tiny), make([]byte, image.MaxUploadBytes)...), "10 MiB"},
		} {
			_, err := e.up.UploadImage(e.orgCtx, tt.purpose, tt.file)
			assert.ErrorIs(t, err, service.ErrInvalidArgument, name)
			assert.ErrorContains(t, err, tt.says, name)
		}

		full := append(bytes.Clone(tiny), make([]byte, image.MaxUploadBytes-len(tiny))...)
		got, err := e.up.UploadImage(e.orgCtx, image.PurposeSpec, full)
		require.NoError(t, err, "10 MiB is the limit")
		assert.True(t, image.Owned(got.Key, image.PurposeSpec, e.org.ID), got.Key)
		assert.Equal(t, "https://img.test/"+got.Key, got.PublicURL)
		stored := e.bucket.Get(t, got.Key)
		assert.Equal(t, "WEBP", string(stored[8:12]), "stored as WebP, whatever came in")
		assert.Less(t, len(stored), 1000)
		again, err := e.up.UploadImage(e.orgCtx, image.PurposeSpec, tiny)
		require.NoError(t, err)
		assert.NotEqual(t, got.Key, again.Key, "every upload gets a new key")
	})

	t.Run("attaching", func(t *testing.T) {
		stranger := fixtures.User(t, e.db, "stranger", user.RoleOrganizer)

		theirs := image.NewKey(image.PurposeCover, stranger.ID, uuid.NewString())
		e.bucket.Put(t, theirs)
		_, err := e.gbs.CreateGroupBuy(e.orgCtx, withCover(theirs))
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "someone else's upload")

		_, err = e.gbs.CreateGroupBuy(e.orgCtx, withCover(image.NewKey(image.PurposeCover, e.org.ID, uuid.NewString())))
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "nothing was uploaded")
		assert.ErrorContains(t, err, "圖片不存在")

		up, err := e.up.UploadImage(e.orgCtx, image.PurposeCover, tiny)
		require.NoError(t, err)
		good := up.Key
		created, err := e.gbs.CreateGroupBuy(e.orgCtx, withCover(good))
		require.NoError(t, err)
		assert.Equal(t, good, created.GroupBuy.CoverImageKey)

		// An unchanged key is not checked again, even when the object is gone.
		e.bucket.Delete(t, good)
		_, _, err = e.gbs.UpdateGroupBuy(e.orgCtx, created.GroupBuy.ID, withCover(good))
		assert.NoError(t, err)

		// Products and specs are checked the same way.
		_, err = e.gbs.AddProduct(e.orgCtx, created.GroupBuy.ID, service.ProductInput{Name: "A", PriceOriginal: "100",
			ImageKey: image.NewKey(image.PurposeProduct, e.org.ID, uuid.NewString())})
		assert.ErrorIs(t, err, service.ErrInvalidArgument)

		specKey := image.NewKey(image.PurposeSpec, e.org.ID, uuid.NewString())
		_, err = e.gbs.AddProduct(e.orgCtx, created.GroupBuy.ID, service.ProductInput{
			Name: "B", PriceOriginal: "100", Specs: []service.SpecInput{{Name: "", ImageKey: specKey}},
		})
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "a spec image that was never uploaded")

		e.bucket.Put(t, specKey)
		p, err := e.gbs.AddProduct(e.orgCtx, created.GroupBuy.ID, service.ProductInput{
			Name: "B", PriceOriginal: "100", Specs: []service.SpecInput{{Name: "", ImageKey: specKey}},
		})
		require.NoError(t, err)
		assert.Equal(t, specKey, p.Specs[0].ImageKey)

		res, err := e.gbs.BatchAddProducts(e.orgCtx, created.GroupBuy.ID, []service.ProductInput{
			{Name: "C", PriceOriginal: "1"},
			{Name: "D", PriceOriginal: "1", ImageKey: image.NewKey(image.PurposeProduct, e.org.ID, uuid.NewString())},
		}, false)
		require.NoError(t, err)
		require.Len(t, res.Errors, 1, "a batch item with a missing image is an item error")
		assert.Equal(t, 1, res.Errors[0].ProductIndex)
		assert.Equal(t, "image_key", res.Errors[0].Field)
		assert.False(t, res.Written)
	})
}

func withCover(key string) service.GroupBuySettingsInput {
	in := snackSettings("0.23", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil})
	in.CoverImageKey = key
	return in
}

// TestRule_UP01_DailyLimit: the 100th image in 24 hours is taken, the
// 101st is refused with ResourceExhausted, and 24 hours later there is room
// again. Each person has a count of their own.
func TestRule_UP01_DailyLimit(t *testing.T) {
	e := newUploadEnv(t)
	other := fixtures.AuthContext(fixtures.User(t, e.db, "other-org", user.RoleOrganizer))
	ask := func(ctx context.Context) error {
		_, err := e.up.UploadImage(ctx, image.PurposeProduct, tiny)
		return err
	}

	// Refused requests do not use up the count.
	for i := 0; i < 3; i++ {
		_, err := e.up.UploadImage(e.orgCtx, image.PurposeProduct, []byte("GIF89a"))
		require.ErrorIs(t, err, service.ErrInvalidArgument)
	}
	for i := 1; i <= service.MaxUploadsPerDay; i++ {
		require.NoError(t, ask(e.orgCtx), "upload %d", i)
	}
	err := ask(e.orgCtx)
	require.ErrorIs(t, err, service.ErrResourceExhausted)
	assert.Contains(t, err.Error(), "今天的上傳次數已達上限")
	assert.NoError(t, ask(other), "another person has a count of their own")

	e.clk.Advance(24*time.Hour - time.Second)
	assert.ErrorIs(t, ask(e.orgCtx), service.ErrResourceExhausted, "still inside the 24 hours")
	e.clk.Advance(time.Second)
	assert.NoError(t, ask(e.orgCtx), "24 hours later the first ones no longer count")
}

// TestRule_UP01_DamagedPicturesCount: a file that has a picture's header but
// breaks while its pixels are read has cost the work, so it counts toward the
// 100 like a stored one. Otherwise one person could keep the server unpacking
// damaged files without end.
func TestRule_UP01_DamagedPicturesCount(t *testing.T) {
	e := newUploadEnv(t)
	var whole bytes.Buffer
	require.NoError(t, png.Encode(&whole, stdimage.NewGray(stdimage.Rect(0, 0, 64, 64))))
	damaged := whole.Bytes()[:whole.Len()-30]

	for i := 1; i <= service.MaxUploadsPerDay; i++ {
		_, err := e.up.UploadImage(e.orgCtx, image.PurposeProduct, damaged)
		require.ErrorIs(t, err, service.ErrInvalidArgument, "upload %d", i)
		require.Contains(t, err.Error(), "讀不了這個檔案")
	}
	_, err := e.up.UploadImage(e.orgCtx, image.PurposeProduct, tiny)
	assert.ErrorIs(t, err, service.ErrResourceExhausted, "the damaged ones used the day up")
}

// TestRule_UP01_DailyLimitHoldsUnderConcurrency: with 5 left, 20 requests
// at once store exactly 5 images.
func TestRule_UP01_DailyLimitHoldsUnderConcurrency(t *testing.T) {
	e := newUploadEnv(t)
	for i := 0; i < service.MaxUploadsPerDay-5; i++ {
		_, err := e.up.UploadImage(e.orgCtx, image.PurposeCover, tiny)
		require.NoError(t, err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, exhausted := 0, 0
	start := make(chan struct{})
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := e.up.UploadImage(e.orgCtx, image.PurposeCover, tiny)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case assert.ErrorIs(t, err, service.ErrResourceExhausted):
				exhausted++
			}
		}()
	}
	close(start)
	wg.Wait()
	assert.Equal(t, 5, ok)
	assert.Equal(t, 15, exhausted)
}

// TestUploadImage_DisabledWithoutStorage: with no storage configured
// (development without the S3 settings) uploads are refused with
// FailedPrecondition, and so is attaching a new key.
func TestUploadImage_DisabledWithoutStorage(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	org := fixtures.AuthContext(fixtures.User(t, db, "organizer", user.RoleOrganizer))
	orgUser := fixtures.ID("organizer")

	up := service.NewUploadService(nil, "", webpconv.New(), repo, newUploadQuota(), nil, time.Now)
	_, err := up.UploadImage(org, image.PurposeCover, tiny)
	assert.ErrorIs(t, err, service.ErrFailedPrecondition)

	gbs := service.NewGroupBuyService(repo, time.Now)
	_, err = gbs.CreateGroupBuy(org, withCover(image.NewKey(image.PurposeCover, orgUser, uuid.NewString())))
	assert.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.Contains(t, err.Error(), "圖片上傳未啟用")
}

// countingStore wraps a store, counts its calls and can fail them.
type countingStore struct {
	image.Store
	mu                sync.Mutex
	stats, puts       int
	failStat, failPut error
}

func (c *countingStore) Exists(ctx context.Context, key string) (bool, error) {
	c.mu.Lock()
	c.stats++
	fail := c.failStat
	c.mu.Unlock()
	if fail != nil {
		return false, fail
	}
	return c.Store.Exists(ctx, key)
}

func (c *countingStore) Put(ctx context.Context, key string, data []byte) error {
	c.mu.Lock()
	c.puts++
	fail := c.failPut
	c.mu.Unlock()
	if fail != nil {
		return fail
	}
	return c.Store.Put(ctx, key, data)
}

// Storage is only asked for callers who run something, at most 300 keys
// per request; when it does not answer, the request fails with
// Unavailable and no storage details.
func TestAttachImages_StorageRequestsAreBounded(t *testing.T) {
	db := pgtest.New(t)
	bucket := s3test.New(t)
	store := &countingStore{Store: bucket.Store}
	repo := postgres.NewGroupBuyRepository(db)
	gbs := service.NewGroupBuyService(repo, time.Now, service.WithImageStore(store))
	org := fixtures.User(t, db, "organizer", user.RoleOrganizer)
	orgCtx := fixtures.AuthContext(org)
	gb, err := gbs.CreateGroupBuy(orgCtx, snackSettings("0.23", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}))
	require.NoError(t, err)

	nobody := fixtures.User(t, db, "nobody", user.RoleUser)
	specs := func(owner string, n int) []service.SpecInput {
		out := make([]service.SpecInput, n)
		for i := range out {
			out[i] = service.SpecInput{Name: fmt.Sprintf("s%d", i), ImageKey: image.NewKey(image.PurposeSpec, owner, uuid.NewString())}
		}
		return out
	}
	_, err = gbs.BatchAddProducts(fixtures.AuthContext(nobody), gb.GroupBuy.ID, []service.ProductInput{
		{Name: "x", PriceOriginal: "1", Specs: specs(nobody.ID, 50)},
	}, true)
	assert.Error(t, err, "someone who runs nothing may not add products")
	assert.Zero(t, store.stats, "and makes the server ask storage nothing")

	_, err = gbs.AddProduct(orgCtx, gb.GroupBuy.ID, service.ProductInput{Name: "x", PriceOriginal: "1", Specs: specs(org.ID, 301)})
	assert.ErrorIs(t, err, service.ErrInvalidArgument, "more than 300 new images in one request")
	assert.Zero(t, store.stats)

	_, err = gbs.AddProduct(orgCtx, gb.GroupBuy.ID, service.ProductInput{Name: "x", PriceOriginal: "1", Specs: specs(org.ID, 20)})
	assert.ErrorIs(t, err, service.ErrInvalidArgument, "none of them was uploaded")
	assert.Equal(t, 20, store.stats, "each new key is asked about once")

	store.failStat = errors.New("operation error S3: HeadObject, https://secret-endpoint/bucket: StatusCode 503")
	_, err = gbs.AddProduct(orgCtx, gb.GroupBuy.ID, service.ProductInput{Name: "x", PriceOriginal: "1", Specs: specs(org.ID, 1)})
	require.ErrorIs(t, err, service.ErrUnavailable)
	assert.NotContains(t, err.Error(), "secret-endpoint", "storage details stay in the log")
}

// An image that could not be stored does not use up the daily count.
func TestUploadImage_FailedStoreGivesTheCountBack(t *testing.T) {
	e := newUploadEnv(t)
	store := &countingStore{Store: e.bucket.Store, failPut: errors.New("https://secret-endpoint: 503")}
	up := service.NewUploadService(store, testImageBase, webpconv.New(), postgres.NewGroupBuyRepository(e.db), newUploadQuota(), postgres.NewImagePreviewRepository(e.db), e.clk.Now)
	for i := 0; i < 3; i++ {
		_, err := up.UploadImage(e.orgCtx, image.PurposeCover, tiny)
		require.ErrorIs(t, err, service.ErrUnavailable)
		assert.NotContains(t, err.Error(), "secret-endpoint", "storage details stay in the log")
	}
	store.failPut = nil
	for i := 1; i <= service.MaxUploadsPerDay; i++ {
		_, err := up.UploadImage(e.orgCtx, image.PurposeCover, tiny)
		require.NoError(t, err, "upload %d", i)
	}
	_, err := up.UploadImage(e.orgCtx, image.PurposeCover, tiny)
	assert.ErrorIs(t, err, service.ErrResourceExhausted)
}

// brokenQuota is a count kept outside the process that does not answer.
type brokenQuota struct{}

func (brokenQuota) Take(context.Context, string, time.Time) (bool, error) {
	return false, errors.New("dial tcp 10.1.2.3: connection refused")
}
func (brokenQuota) GiveBack(context.Context, string, time.Time) error { return nil }
func (brokenQuota) Full(context.Context, string, time.Time) (bool, error) {
	return false, errors.New("dial tcp 10.1.2.3: connection refused")
}

// Without the count nobody knows whether the limit is reached: nothing is stored.
func TestUploadImage_RefusedWhenTheCountIsUnknown(t *testing.T) {
	e := newUploadEnv(t)
	store := &countingStore{Store: e.bucket.Store}
	up := service.NewUploadService(store, testImageBase, webpconv.New(), postgres.NewGroupBuyRepository(e.db), brokenQuota{}, postgres.NewImagePreviewRepository(e.db), e.clk.Now)
	_, err := up.UploadImage(e.orgCtx, image.PurposeCover, tiny)
	require.ErrorIs(t, err, service.ErrUnavailable)
	assert.NotContains(t, err.Error(), "10.1.2.3", "the cause stays in the log")
	assert.Zero(t, store.puts)
}

// Two API instances: with a count each a person gets the limit twice, with
// one they share, once.
func TestRule_UP01_DailyLimitAcrossInstances(t *testing.T) {
	e := newUploadEnv(t)
	granted := func(a, b service.UploadQuota) int {
		n := 0
		for _, q := range []service.UploadQuota{a, b} {
			up := service.NewUploadService(e.bucket.Store, testImageBase, webpconv.New(), postgres.NewGroupBuyRepository(e.db), q, postgres.NewImagePreviewRepository(e.db), e.clk.Now)
			for range service.MaxUploadsPerDay + 1 {
				if _, err := up.UploadImage(e.orgCtx, image.PurposeCover, tiny); err == nil {
					n++
				}
			}
		}
		return n
	}
	shared := newUploadQuota()
	assert.Equal(t, service.MaxUploadsPerDay, granted(shared, shared))
	assert.Equal(t, 2*service.MaxUploadsPerDay, granted(newUploadQuota(), newUploadQuota()))
}

// TestRule_UP02_DailyCountAskedBeforeTheBody: HasRoom answers from the count
// without taking a unit; the atomic Take when the picture is accepted still
// stops the uploads that passed the question together.
func TestRule_UP02_DailyCountAskedBeforeTheBody(t *testing.T) {
	e := newUploadEnv(t)
	for i := 0; i < service.MaxUploadsPerDay-1; i++ {
		_, err := e.up.UploadImage(e.orgCtx, image.PurposeCover, tiny)
		require.NoError(t, err)
	}

	t.Run("asking takes no unit", func(t *testing.T) {
		for range 50 {
			require.NoError(t, e.up.HasRoom(e.orgCtx))
		}
		_, err := e.up.UploadImage(e.orgCtx, image.PurposeCover, tiny)
		require.NoError(t, err, "the last unit was still there after 50 questions")
		for range 50 {
			err = e.up.HasRoom(e.orgCtx)
			require.ErrorIs(t, err, service.ErrResourceExhausted)
			assert.Contains(t, err.Error(), "今天的上傳次數已達上限")
		}
		e.clk.Advance(24 * time.Hour)
		assert.NoError(t, e.up.HasRoom(e.orgCtx), "24 hours later there is room again")
	})

	t.Run("uploads that all passed the question are still held to the limit", func(t *testing.T) {
		e := newUploadEnv(t)
		for i := 0; i < service.MaxUploadsPerDay-1; i++ {
			_, err := e.up.UploadImage(e.orgCtx, image.PurposeCover, tiny)
			require.NoError(t, err)
		}
		var passed, stored atomic.Int64
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 2 {
			wg.Go(func() {
				<-start
				if e.up.HasRoom(e.orgCtx) != nil {
					return
				}
				passed.Add(1)
				if _, err := e.up.UploadImage(e.orgCtx, image.PurposeCover, tiny); err == nil {
					stored.Add(1)
				}
			})
		}
		close(start)
		wg.Wait()
		assert.EqualValues(t, 1, stored.Load(), "one unit left, one upload stored")
	})

	t.Run("an unknown count does not refuse; the take decides", func(t *testing.T) {
		store := &countingStore{Store: e.bucket.Store}
		up := service.NewUploadService(store, testImageBase, webpconv.New(), postgres.NewGroupBuyRepository(e.db), brokenQuota{}, postgres.NewImagePreviewRepository(e.db), e.clk.Now)
		assert.NoError(t, up.HasRoom(e.orgCtx))
		_, err := up.UploadImage(e.orgCtx, image.PurposeCover, tiny)
		assert.ErrorIs(t, err, service.ErrUnavailable)
	})

	t.Run("nobody signed in has no count", func(t *testing.T) {
		assert.ErrorIs(t, e.up.HasRoom(context.Background()), service.ErrUnauthorized)
	})
}
