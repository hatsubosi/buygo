package s3store_test

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/storage/s3store"
	"github.com/hatsubosi/buygo/api/internal/testutil/s3test"
)

func TestMain(m *testing.M) { s3test.Main(m) }

func TestStore_PutAndExists(t *testing.T) {
	b := s3test.New(t)
	ctx := context.Background()
	key := "product/" + uuid.NewString() + "/" + uuid.NewString() + ".webp"

	ok, err := b.Store.Exists(ctx, key)
	require.NoError(t, err)
	assert.False(t, ok, "before")

	body := []byte("webp bytes")
	require.NoError(t, b.Store.Put(ctx, key, body))
	ok, err = b.Store.Exists(ctx, key)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, body, b.Get(t, key))

	head, err := b.Store.Client().HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(b.Store.Bucket()), Key: aws.String(key)})
	require.NoError(t, err)
	assert.Equal(t, "image/webp", aws.ToString(head.ContentType))
	assert.Equal(t, "public, max-age=31536000, immutable", aws.ToString(head.CacheControl))
}

// Not answering is an error, not "no such object".
func TestStore_Unreachable(t *testing.T) {
	cfg := s3test.Config("images")
	cfg.Endpoint = "http://127.0.0.1:1"
	store := s3store.New(cfg)
	_, err := store.Exists(context.Background(), "cover/k.webp")
	assert.Error(t, err)
	assert.Error(t, store.Put(context.Background(), "cover/k.webp", []byte("x")))
}
