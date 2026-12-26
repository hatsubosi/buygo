package s3store_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/storage/s3store"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/testutil/s3test"
)

func TestMain(m *testing.M) {
	if os.Getenv(proxyChild) != "" {
		os.Exit(m.Run()) // the child process needs no storage
	}
	s3test.Main(m)
}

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

func TestStore_ListPagesAndReportsSizeAndTime(t *testing.T) {
	b := s3test.New(t)
	ctx := context.Background()
	var want []string
	for i := 0; i < 7; i++ {
		key := fmt.Sprintf("cover/%s/%s.webp", uuid.NewString(), uuid.NewString())
		require.NoError(t, b.Store.Put(ctx, key, bytes.Repeat([]byte("x"), 10+i)))
		want = append(want, key)
	}
	require.NoError(t, b.Store.Put(ctx, "backup/x.txt", []byte("y")))
	want = append(want, "backup/x.txt")
	uploaded := time.Now()

	paged := s3store.WithListPageSize(b.Store, 3) // 8 objects: three pages
	got, err := paged.List(ctx)
	require.NoError(t, err)
	require.Len(t, got, len(want), "every page is read")
	var keys []string
	sizes := map[string]int64{}
	for _, o := range got {
		keys = append(keys, o.Key)
		sizes[o.Key] = o.Size
		assert.WithinDuration(t, uploaded, o.LastModified, 2*time.Minute, "the store's own time for the object")
	}
	assert.ElementsMatch(t, want, keys)
	assert.Equal(t, int64(1), sizes["backup/x.txt"])

	all, err := b.Store.List(ctx)
	require.NoError(t, err)
	assert.Len(t, all, len(want))

	empty, err := s3test.New(t).Store.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, empty)
}

func TestStore_Delete(t *testing.T) {
	b := s3test.New(t)
	ctx := context.Background()
	key := "cover/" + uuid.NewString() + "/" + uuid.NewString() + ".webp"
	keep := "cover/" + uuid.NewString() + "/" + uuid.NewString() + ".webp"
	require.NoError(t, b.Store.Put(ctx, key, []byte("a")))
	require.NoError(t, b.Store.Put(ctx, keep, []byte("b")))

	require.NoError(t, b.Store.Delete(ctx, key))
	ok, err := b.Store.Exists(ctx, key)
	require.NoError(t, err)
	assert.False(t, ok)
	ok, err = b.Store.Exists(ctx, keep)
	require.NoError(t, err)
	assert.True(t, ok, "only that key")
	assert.NoError(t, b.Store.Delete(ctx, key), "deleting what is gone is not an error")
}

func TestStore_ListAndDeleteUnreachable(t *testing.T) {
	cfg := s3test.Config("images")
	cfg.Endpoint = "http://127.0.0.1:1"
	store := s3store.New(cfg)
	_, err := store.List(context.Background())
	assert.Error(t, err)
	assert.Error(t, store.Delete(context.Background(), "cover/k.webp"))
}

// A listing that says "more" without saying where is not a complete one.
func TestStore_ListTruncatedWithoutTokenIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><Name>b</Name><IsTruncated>true</IsTruncated>`+
			`<Contents><Key>cover/a</Key><LastModified>2026-01-02T03:04:05Z</LastModified><Size>1</Size></Contents></ListBucketResult>`)
	}))
	defer srv.Close()
	cfg := s3test.Config("b")
	cfg.Endpoint = srv.URL
	_, err := s3store.New(cfg).List(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "truncated")
}

// A listing whose second page fails is an error, not the pages read so far.
func TestStore_ListFailingOnALaterPageIsAnError(t *testing.T) {
	var later atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		if r.URL.Query().Get("continuation-token") != "" {
			later.Add(1)
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>AccessDenied</Code><Message>no</Message></Error>`)
			return
		}
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><Name>b</Name><IsTruncated>true</IsTruncated>`+
			`<NextContinuationToken>next</NextContinuationToken>`+
			`<Contents><Key>cover/a</Key><LastModified>2026-01-02T03:04:05Z</LastModified><Size>1</Size></Contents></ListBucketResult>`)
	}))
	defer srv.Close()
	cfg := s3test.Config("b")
	cfg.Endpoint = srv.URL
	objects, err := s3store.New(cfg).List(context.Background())
	require.Error(t, err)
	assert.Empty(t, objects)
	assert.Positive(t, later.Load(), "the second page was asked for")
}

// No error of List, Head, Get or Delete tells where the storage is or what the bucket is
// called: those are settings, and the command prints its errors.
func TestStore_ErrorsNameNoSettingValue(t *testing.T) {
	for name, endpoint := range map[string]string{
		"refused":  "http://127.0.0.1:1",
		"no host":  "http://secret-host-name.invalid:9",
		"http 403": "",
	} {
		t.Run(name, func(t *testing.T) {
			cfg := s3test.Config("secret-bucket-name")
			cfg.AccessKeyID, cfg.SecretAccessKey = "secret-key-id", "secret-key-value"
			secrets := []string{"secret-bucket-name", "secret-key-id", "secret-key-value", "secret-host-name", "127.0.0.1"}
			if endpoint == "" {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusForbidden)
					_, _ = io.WriteString(w, `<Error><Code>AccessDenied</Code><Message>secret-bucket-name</Message></Error>`)
				}))
				defer srv.Close()
				endpoint = srv.URL
				secrets = append(secrets, strings.TrimPrefix(srv.URL, "http://"))
			} else {
				secrets = append(secrets, strings.TrimPrefix(endpoint, "http://"))
			}
			cfg.Endpoint = endpoint
			store := s3store.New(cfg)
			_, listErr := store.List(context.Background())
			delErr := store.Delete(context.Background(), "cover/k.webp")
			_, _, headErr := store.Head(context.Background(), "cover/k.webp")
			_, getErr := store.Get(context.Background(), "cover/k.webp")
			require.Error(t, listErr)
			require.Error(t, delErr)
			require.Error(t, headErr)
			require.Error(t, getErr)
			for _, text := range []string{listErr.Error(), delErr.Error(), headErr.Error(), getErr.Error()} {
				for _, secret := range secrets {
					assert.NotContains(t, text, secret)
				}
			}
		})
	}
}

// The age of a picture in trash/ is the time it was last written there.
func TestStore_PutOverExistingKeyRenewsLastModified(t *testing.T) {
	b := s3test.New(t)
	ctx := context.Background()
	key := "trash/cover/" + uuid.NewString() + "/" + uuid.NewString() + ".webp"
	require.NoError(t, b.Store.Put(ctx, key, []byte("same")))
	first, ok, err := b.Store.Head(ctx, key)
	require.NoError(t, err)
	require.True(t, ok)
	// The store tells the time in whole seconds: there is no way to see it
	// change without the second changing.
	time.Sleep(1100 * time.Millisecond)
	require.NoError(t, b.Store.Put(ctx, key, []byte("same")))
	second, ok, err := b.Store.Head(ctx, key)
	require.NoError(t, err)
	require.True(t, ok)
	assert.True(t, second.LastModified.After(first.LastModified), "%v then %v", first.LastModified, second.LastModified)
}

func TestStore_GetPutRoundTripKeepsBytesTypeAndCacheControl(t *testing.T) {
	b := s3test.New(t)
	ctx := context.Background()
	key := "cover/" + uuid.NewString() + "/" + uuid.NewString() + ".webp"
	data := []byte("\x00\xffbytes of a picture")
	require.NoError(t, b.Store.Put(ctx, key, data))
	got, err := b.Store.Get(ctx, key)
	require.NoError(t, err)
	assert.Equal(t, data, got)

	copyKey := "trash/" + key
	require.NoError(t, b.Store.Put(ctx, copyKey, got))
	again, err := b.Store.Get(ctx, copyKey)
	require.NoError(t, err)
	assert.Equal(t, data, again)
	head := func(k string) *s3.HeadObjectOutput {
		out, err := b.Store.Client().HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(b.Store.Bucket()), Key: aws.String(k)})
		require.NoError(t, err)
		return out
	}
	orig, copied := head(key), head(copyKey)
	assert.Equal(t, "image/webp", aws.ToString(copied.ContentType))
	assert.Equal(t, aws.ToString(orig.ContentType), aws.ToString(copied.ContentType))
	assert.Equal(t, "public, max-age=31536000, immutable", aws.ToString(copied.CacheControl))
	assert.Equal(t, aws.ToString(orig.CacheControl), aws.ToString(copied.CacheControl))
}

func TestStore_PutSendsContentMD5(t *testing.T) {
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.Header.Get("Content-Md5")
	}))
	defer srv.Close()
	cfg := s3test.Config("b")
	cfg.Endpoint = srv.URL
	require.NoError(t, s3store.New(cfg).Put(context.Background(), "cover/k.webp", []byte("image")))
	assert.Equal(t, "eIBaIhqYjnnvP0LXxb/UGA==", sent)
}

func TestStore_GetMissingIsNotFound(t *testing.T) {
	b := s3test.New(t)
	ctx := context.Background()
	_, err := b.Store.Get(ctx, "cover/nothing.webp")
	assert.ErrorIs(t, err, image.ErrNoObject)
	_, ok, err := b.Store.Head(ctx, "cover/nothing.webp")
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestStore_HeadReturnsSize(t *testing.T) {
	b := s3test.New(t)
	ctx := context.Background()
	require.NoError(t, b.Store.Put(ctx, "cover/k.webp", []byte("12345")))
	got, ok, err := b.Store.Head(ctx, "cover/k.webp")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, int64(5), got.Size)
	assert.Equal(t, "cover/k.webp", got.Key)
	assert.WithinDuration(t, time.Now(), got.LastModified, 2*time.Minute)
}

func TestStore_GetIsCapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, 16<<20+1))
	}))
	defer srv.Close()
	cfg := s3test.Config("b")
	cfg.Endpoint = srv.URL
	_, err := s3store.New(cfg).Get(context.Background(), "cover/k.webp")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "16 MiB")
}

// An object the store tells no time for would look as old as can be, and so
// ready to delete: it is an error instead.
func TestStore_NoLastModifiedIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "1")
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><Name>b</Name><IsTruncated>false</IsTruncated>`+
			`<Contents><Key>cover/a</Key><Size>1</Size></Contents></ListBucketResult>`)
	}))
	defer srv.Close()
	cfg := s3test.Config("b")
	cfg.Endpoint = srv.URL
	store := s3store.New(cfg)
	_, _, err := store.Head(context.Background(), "cover/a")
	require.Error(t, err)
	objects, err := store.List(context.Background())
	require.Error(t, err)
	assert.Empty(t, objects)
}

func TestStore_ErrorsNameNoInvalidPort(t *testing.T) {
	cfg := s3test.Config("b")
	cfg.Endpoint = "http://127.0.0.1:99999"
	_, err := s3store.New(cfg).List(context.Background())
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "99999")
}

// proxyChild marks the process TestStore_ErrorsNameNoProxyAddress starts:
// Go reads the proxy variables once per process.
const proxyChild = "S3STORE_PROXY_CHILD"

// The child starts under a context that ends after childTimeout. exec kills
// the child when that context ends, and the test then fails on ctx.Err().
const childTimeout = 2 * time.Minute

func TestStore_ErrorsNameNoProxyAddress(t *testing.T) {
	if os.Getenv(proxyChild) != "" {
		cfg := s3test.Config("b")
		cfg.Endpoint = "http://secret-host-name.invalid:9"
		_, err := s3store.New(cfg).List(context.Background())
		require.Error(t, err)
		fmt.Println("child error:", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), childTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStore_ErrorsNameNoProxyAddress$", "-test.v") // #nosec G204 -- this test binary.
	cmd.Env = append(os.Environ(), proxyChild+"=1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=")
	out, err := cmd.CombinedOutput()
	require.NoError(t, ctx.Err(), "the child was still running after %s", childTimeout)
	require.NoError(t, err, string(out))
	require.Contains(t, string(out), "child error:")
	assert.NotContains(t, string(out), "127.0.0.1")
	assert.NotContains(t, string(out), "secret-host-name")
}

// The type an object is served as follows its key's extension, in trash/ too.
func TestStore_PutSetsContentTypeByKey(t *testing.T) {
	b := s3test.New(t)
	ctx := context.Background()
	name := "cover/" + uuid.NewString() + "/" + uuid.NewString()
	for key, want := range map[string]string{
		name + ".jpg": "image/jpeg", "trash/" + name + ".jpg": "image/jpeg",
		name + ".webp": "image/webp", "trash/" + name + ".webp": "image/webp", "prune-clock": "image/webp",
	} {
		require.NoError(t, b.Store.Put(ctx, key, []byte("x")))
		head, err := b.Store.Client().HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(b.Store.Bucket()), Key: aws.String(key)})
		require.NoError(t, err)
		assert.Equal(t, want, aws.ToString(head.ContentType), key)
	}
}
