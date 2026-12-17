package service_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/memory"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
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
		up:     service.NewUploadService(bucket.Store, testImageBase, repo, newUploadQuota(), clk.Now),
		gbs:    service.NewGroupBuyService(repo, clk.Now, service.WithImageStore(bucket.Store)),
		org:    org,
		orgCtx: fixtures.AuthContext(org),
	}
}

// TestRule_UP01_UploadUrlRestricted: upload URLs only for organizers,
// sysadmins and whoever runs something; only images up to 2 MiB; at most
// 100 per person in any 24 hours; an attached key must be the caller's own
// upload of an allowed image, and a bad object is refused and deleted.
func TestRule_UP01_UploadUrlRestricted(t *testing.T) {
	e := newUploadEnv(t)

	t.Run("who may ask", func(t *testing.T) {
		admin := fixtures.AuthContext(fixtures.User(t, e.db, "admin", user.RoleSysAdmin))
		plain := fixtures.AuthContext(fixtures.User(t, e.db, "plain", user.RoleUser))
		managerUser := fixtures.User(t, e.db, "manager", user.RoleUser)
		gb, err := e.gbs.CreateGroupBuy(e.orgCtx, snackSettings("0.23", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}))
		require.NoError(t, err)
		fixtures.GroupBuyManager(t, e.db, gb.GroupBuy.ID, managerUser.ID)

		ask := func(ctx context.Context) error {
			_, err := e.up.CreateImageUpload(ctx, image.PurposeCover, "image/png", 1000)
			return err
		}
		assert.ErrorIs(t, ask(context.Background()), service.ErrUnauthorized)
		assert.ErrorIs(t, ask(plain), service.ErrPermissionDenied, "a user who runs nothing")
		assert.NoError(t, ask(e.orgCtx), "an organizer")
		assert.NoError(t, ask(admin), "a sysadmin")
		assert.NoError(t, ask(fixtures.AuthContext(managerUser)), "a manager")
	})

	t.Run("only images up to 2 MiB", func(t *testing.T) {
		bad := map[string]func() error{
			"no purpose": func() error {
				_, err := e.up.CreateImageUpload(e.orgCtx, "", "image/png", 1000)
				return err
			},
			"an unknown purpose": func() error {
				_, err := e.up.CreateImageUpload(e.orgCtx, "avatar", "image/png", 1000)
				return err
			},
			"a GIF": func() error {
				_, err := e.up.CreateImageUpload(e.orgCtx, image.PurposeCover, "image/gif", 1000)
				return err
			},
			"over 2 MiB": func() error {
				_, err := e.up.CreateImageUpload(e.orgCtx, image.PurposeCover, "image/png", image.MaxBytes+1)
				return err
			},
			"empty": func() error {
				_, err := e.up.CreateImageUpload(e.orgCtx, image.PurposeCover, "image/png", 0)
				return err
			},
		}
		for name, call := range bad {
			assert.ErrorIs(t, call(), service.ErrInvalidArgument, name)
		}

		got, err := e.up.CreateImageUpload(e.orgCtx, image.PurposeSpec, "image/webp", image.MaxBytes)
		require.NoError(t, err, "2 MiB is the limit")
		assert.True(t, image.Owned(got.Key, image.PurposeSpec, e.org.ID), got.Key)
		assert.True(t, strings.HasSuffix(got.Key, ".webp"), got.Key)
		assert.Equal(t, "https://img.test/"+got.Key, got.PublicURL)
		assert.NotEmpty(t, got.UploadURL)
		again, err := e.up.CreateImageUpload(e.orgCtx, image.PurposeSpec, "image/webp", 10)
		require.NoError(t, err)
		assert.NotEqual(t, got.Key, again.Key, "every upload gets a new key")
	})

	t.Run("attaching", func(t *testing.T) {
		stranger := fixtures.User(t, e.db, "stranger", user.RoleOrganizer)
		png := bytes.Repeat([]byte{1}, 100)

		theirs := image.NewKey(image.PurposeCover, stranger.ID, uuid.NewString(), "png")
		e.bucket.Put(t, theirs, "image/png", png)
		_, err := e.gbs.CreateGroupBuy(e.orgCtx, withCover(theirs))
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "someone else's upload")
		assert.True(t, e.bucket.Exists(t, theirs), "someone else's object is left alone")

		missing := image.NewKey(image.PurposeCover, e.org.ID, uuid.NewString(), "png")
		_, err = e.gbs.CreateGroupBuy(e.orgCtx, withCover(missing))
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "nothing was uploaded")

		big := image.NewKey(image.PurposeCover, e.org.ID, uuid.NewString(), "png")
		e.bucket.Put(t, big, "image/png", make([]byte, image.MaxBytes+1))
		_, err = e.gbs.CreateGroupBuy(e.orgCtx, withCover(big))
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "over 2 MiB")
		assert.False(t, e.bucket.Exists(t, big), "the oversized object is deleted")

		html := image.NewKey(image.PurposeCover, e.org.ID, uuid.NewString(), "png")
		e.bucket.Put(t, html, "text/html", png)
		_, err = e.gbs.CreateGroupBuy(e.orgCtx, withCover(html))
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "not an image type")
		assert.False(t, e.bucket.Exists(t, html), "the wrong type is deleted")

		good := image.NewKey(image.PurposeCover, e.org.ID, uuid.NewString(), "png")
		e.bucket.Put(t, good, "image/png", png)
		created, err := e.gbs.CreateGroupBuy(e.orgCtx, withCover(good))
		require.NoError(t, err)
		assert.Equal(t, good, created.GroupBuy.CoverImageKey)

		// An unchanged key is not checked again, even when the object is gone.
		require.NoError(t, e.bucket.Store.Delete(context.Background(), good))
		_, _, err = e.gbs.UpdateGroupBuy(e.orgCtx, created.GroupBuy.ID, withCover(good))
		assert.NoError(t, err)

		// Products and specs are checked the same way.
		bigProduct := image.NewKey(image.PurposeProduct, e.org.ID, uuid.NewString(), "jpg")
		e.bucket.Put(t, bigProduct, "image/jpeg", make([]byte, image.MaxBytes+1))
		_, err = e.gbs.AddProduct(e.orgCtx, created.GroupBuy.ID, service.ProductInput{Name: "A", PriceOriginal: "100", ImageKey: bigProduct})
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.False(t, e.bucket.Exists(t, bigProduct))

		specKey := image.NewKey(image.PurposeSpec, e.org.ID, uuid.NewString(), "png")
		_, err = e.gbs.AddProduct(e.orgCtx, created.GroupBuy.ID, service.ProductInput{
			Name: "B", PriceOriginal: "100", Specs: []service.SpecInput{{Name: "", ImageKey: specKey}},
		})
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "a spec image that was never uploaded")

		e.bucket.Put(t, specKey, "image/png", png)
		p, err := e.gbs.AddProduct(e.orgCtx, created.GroupBuy.ID, service.ProductInput{
			Name: "B", PriceOriginal: "100", Specs: []service.SpecInput{{Name: "", ImageKey: specKey}},
		})
		require.NoError(t, err)
		assert.Equal(t, specKey, p.Specs[0].ImageKey)

		res, err := e.gbs.BatchAddProducts(e.orgCtx, created.GroupBuy.ID, []service.ProductInput{
			{Name: "C", PriceOriginal: "1"},
			{Name: "D", PriceOriginal: "1", ImageKey: image.NewKey(image.PurposeProduct, e.org.ID, uuid.NewString(), "png")},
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

// TestRule_UP01_DailyLimit: the 100th upload URL in 24 hours is given, the
// 101st is refused with ResourceExhausted, and 24 hours later there is room
// again. Each person has a count of their own.
func TestRule_UP01_DailyLimit(t *testing.T) {
	e := newUploadEnv(t)
	other := fixtures.AuthContext(fixtures.User(t, e.db, "other-org", user.RoleOrganizer))
	ask := func(ctx context.Context) error {
		_, err := e.up.CreateImageUpload(ctx, image.PurposeProduct, "image/jpeg", 1000)
		return err
	}

	// Refused requests do not use up the count.
	for i := 0; i < 3; i++ {
		_, err := e.up.CreateImageUpload(e.orgCtx, image.PurposeProduct, "image/gif", 1000)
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

// TestRule_UP01_DailyLimitHoldsUnderConcurrency: with 5 left, 20 requests
// at once give exactly 5 URLs.
func TestRule_UP01_DailyLimitHoldsUnderConcurrency(t *testing.T) {
	e := newUploadEnv(t)
	for i := 0; i < service.MaxUploadsPerDay-5; i++ {
		_, err := e.up.CreateImageUpload(e.orgCtx, image.PurposeCover, "image/png", 10)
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
			_, err := e.up.CreateImageUpload(e.orgCtx, image.PurposeCover, "image/png", 10)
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

// TestCreateImageUpload_DisabledWithoutStorage: with no storage configured
// (development without the S3 settings) uploads are refused with
// FailedPrecondition, and so is attaching a new key.
func TestCreateImageUpload_DisabledWithoutStorage(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	org := fixtures.AuthContext(fixtures.User(t, db, "organizer", user.RoleOrganizer))
	orgUser := fixtures.ID("organizer")

	up := service.NewUploadService(nil, "", repo, newUploadQuota(), time.Now)
	_, err := up.CreateImageUpload(org, image.PurposeCover, "image/png", 10)
	assert.ErrorIs(t, err, service.ErrFailedPrecondition)

	gbs := service.NewGroupBuyService(repo, time.Now)
	_, err = gbs.CreateGroupBuy(org, withCover(image.NewKey(image.PurposeCover, orgUser, uuid.NewString(), "png")))
	assert.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.Contains(t, err.Error(), "圖片上傳未啟用")
}

// countingStore wraps a store, counts its calls and can fail them.
type countingStore struct {
	image.Store
	mu                    sync.Mutex
	stats, presigns       int
	failStat, failPresign error
}

func (c *countingStore) Stat(ctx context.Context, key string) (image.Object, error) {
	c.mu.Lock()
	c.stats++
	fail := c.failStat
	c.mu.Unlock()
	if fail != nil {
		return image.Object{}, fail
	}
	return c.Store.Stat(ctx, key)
}

func (c *countingStore) PresignPut(ctx context.Context, key, contentType string, size int64, expires time.Duration) (string, error) {
	c.mu.Lock()
	c.presigns++
	fail := c.failPresign
	c.mu.Unlock()
	if fail != nil {
		return "", fail
	}
	return c.Store.PresignPut(ctx, key, contentType, size, expires)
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
			out[i] = service.SpecInput{Name: fmt.Sprintf("s%d", i), ImageKey: image.NewKey(image.PurposeSpec, owner, uuid.NewString(), "png")}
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

// A URL that could not be made does not use up the daily count.
func TestCreateImageUpload_FailedPresignGivesTheCountBack(t *testing.T) {
	e := newUploadEnv(t)
	store := &countingStore{Store: e.bucket.Store, failPresign: errors.New("signing broke")}
	up := service.NewUploadService(store, testImageBase, postgres.NewGroupBuyRepository(e.db), newUploadQuota(), e.clk.Now)
	for i := 0; i < 3; i++ {
		_, err := up.CreateImageUpload(e.orgCtx, image.PurposeCover, "image/png", 10)
		require.ErrorIs(t, err, service.ErrUnavailable)
	}
	store.failPresign = nil
	for i := 1; i <= service.MaxUploadsPerDay; i++ {
		_, err := up.CreateImageUpload(e.orgCtx, image.PurposeCover, "image/png", 10)
		require.NoError(t, err, "upload %d", i)
	}
	_, err := up.CreateImageUpload(e.orgCtx, image.PurposeCover, "image/png", 10)
	assert.ErrorIs(t, err, service.ErrResourceExhausted)
}

// brokenQuota is a count kept outside the process that does not answer.
type brokenQuota struct{}

func (brokenQuota) Take(context.Context, string, time.Time) (bool, error) {
	return false, errors.New("dial tcp 10.1.2.3: connection refused")
}
func (brokenQuota) GiveBack(context.Context, string, time.Time) error { return nil }

// Without the count nobody knows whether the limit is reached: no URL.
func TestCreateImageUpload_RefusedWhenTheCountIsUnknown(t *testing.T) {
	e := newUploadEnv(t)
	store := &countingStore{Store: e.bucket.Store}
	up := service.NewUploadService(store, testImageBase, postgres.NewGroupBuyRepository(e.db), brokenQuota{}, e.clk.Now)
	_, err := up.CreateImageUpload(e.orgCtx, image.PurposeCover, "image/png", 10)
	require.ErrorIs(t, err, service.ErrUnavailable)
	assert.NotContains(t, err.Error(), "10.1.2.3", "the cause stays in the log")
	assert.Zero(t, store.presigns)
}

// Two API instances: with a count each a person gets the limit twice, with
// one they share, once.
func TestRule_UP01_DailyLimitAcrossInstances(t *testing.T) {
	e := newUploadEnv(t)
	granted := func(a, b service.UploadQuota) int {
		n := 0
		for _, q := range []service.UploadQuota{a, b} {
			up := service.NewUploadService(e.bucket.Store, testImageBase, postgres.NewGroupBuyRepository(e.db), q, e.clk.Now)
			for range service.MaxUploadsPerDay + 1 {
				if _, err := up.CreateImageUpload(e.orgCtx, image.PurposeCover, "image/png", 10); err == nil {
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
