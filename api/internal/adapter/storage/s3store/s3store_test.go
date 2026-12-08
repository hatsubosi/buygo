package s3store_test

import (
	"bytes"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/testutil/s3test"
)

func TestMain(m *testing.M) { s3test.Main(m) }

// put uploads like the browser must: with the signed Content-Type and
// If-None-Match: *.
func put(t *testing.T, url, contentType string, body []byte) int {
	t.Helper()
	return putWith(t, url, contentType, body, true)
}

func putWith(t *testing.T, url, contentType string, body []byte, ifNoneMatch bool) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", contentType)
	if ifNoneMatch {
		req.Header.Set("If-None-Match", "*")
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	return resp.StatusCode
}

// An upload through a presigned URL is stored as sent and reads back the
// same; Stat sees its size and type; Delete removes it.
func TestStore_UploadThroughPresignedURLAndReadBack(t *testing.T) {
	b := s3test.New(t)
	ctx := context.Background()
	body := bytes.Repeat([]byte("png!"), 1000)
	key := "product/" + uuid.NewString() + "/" + uuid.NewString() + ".png"

	url, err := b.Store.PresignPut(ctx, key, "image/png", int64(len(body)), image.UploadURLLifetime)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, put(t, url, "image/png", body))

	assert.Equal(t, body, b.Get(t, key))
	obj, err := b.Store.Stat(ctx, key)
	require.NoError(t, err)
	assert.Equal(t, image.Object{Size: int64(len(body)), ContentType: "image/png"}, obj)

	require.NoError(t, b.Store.Delete(ctx, key))
	_, err = b.Store.Stat(ctx, key)
	assert.ErrorIs(t, err, image.ErrNotFound)
	assert.NoError(t, b.Store.Delete(ctx, key), "deleting a missing object is not an error")
}

// The signed Content-Type and Content-Length bind the upload: another type
// or another size is refused and nothing is stored. (R2's documentation
// only promises this for Content-Type; the HEAD check when a key is
// attached is the real guard either way.)
func TestStore_PresignedURLBindsTypeAndSize(t *testing.T) {
	b := s3test.New(t)
	ctx := context.Background()
	key := "cover/" + uuid.NewString() + "/" + uuid.NewString() + ".jpg"
	url, err := b.Store.PresignPut(ctx, key, "image/jpeg", 5, image.UploadURLLifetime)
	require.NoError(t, err)

	assert.Equal(t, http.StatusForbidden, put(t, url, "text/html", []byte("12345")), "another type")
	assert.Equal(t, http.StatusForbidden, put(t, url, "image/jpeg", []byte("1234567890")), "another size")
	assert.Equal(t, http.StatusForbidden, putWith(t, url, "image/jpeg", []byte("12345"), false), "without If-None-Match")
	assert.False(t, b.Exists(t, key))
}

// The same URL cannot replace what it uploaded: after a key is attached,
// its image stays the one that was checked.
func TestStore_PresignedURLDoesNotOverwrite(t *testing.T) {
	b := s3test.New(t)
	key := "product/" + uuid.NewString() + "/" + uuid.NewString() + ".png"
	url, err := b.Store.PresignPut(context.Background(), key, "image/png", 5, image.UploadURLLifetime)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, put(t, url, "image/png", []byte("first")))
	assert.Equal(t, http.StatusPreconditionFailed, put(t, url, "image/png", []byte("other")))
	assert.Equal(t, []byte("first"), b.Get(t, key))
}

// An expired URL no longer uploads.
func TestStore_PresignedURLExpires(t *testing.T) {
	b := s3test.New(t)
	key := "spec/" + uuid.NewString() + "/" + uuid.NewString() + ".webp"
	url, err := b.Store.PresignPut(context.Background(), key, "image/webp", 3, time.Second)
	require.NoError(t, err)
	time.Sleep(2100 * time.Millisecond)
	assert.Equal(t, http.StatusForbidden, put(t, url, "image/webp", []byte("abc")))
	assert.False(t, b.Exists(t, key))
}

func TestStore_StatMissing(t *testing.T) {
	b := s3test.New(t)
	_, err := b.Store.Stat(context.Background(), "cover/none.png")
	assert.ErrorIs(t, err, image.ErrNotFound)
}
