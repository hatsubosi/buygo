// Package s3store keeps uploaded images in S3-compatible object storage:
// Cloudflare R2 in production, SeaweedFS in compose and in tests.
package s3store

import (
	"bytes"
	"context"
	"crypto/md5" // #nosec G501 -- Content-MD5 is what S3 checks a body against.
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
)

// Config is where the storage is and how to sign for it (A-13:
// BUYGO_S3_*).
type Config struct {
	Endpoint        string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
}

// opTimeout bounds every call to storage, so a store that accepts the
// connection and then stops answering cannot hold a request forever.
const opTimeout = 10 * time.Second

// Store is an image.Store over one bucket.
type Store struct {
	client *s3.Client
	bucket string
	// pageSize is how many keys one listing request asks for; 0 is the
	// service's own maximum (1000).
	pageSize int32
}

var _ image.Store = (*Store)(nil)

// New gives a store for cfg. An empty region means "auto", R2's value.
func New(cfg Config) *Store {
	region := cfg.Region
	if region == "" {
		region = "auto"
	}
	client := s3.New(s3.Options{
		Region:       region,
		BaseEndpoint: aws.String(cfg.Endpoint),
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		// Path-style addressing works with R2 and with local stores, which
		// have no per-bucket host names.
		UsePathStyle: true,
		// The SDK otherwise adds CRC32 checksums that stores other than AWS
		// do not all accept.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
	return &Store{client: client, bucket: cfg.Bucket}
}

// Client is the underlying S3 client, for tests and setup.
func (s *Store) Client() *s3.Client { return s.client }

// Bucket is the bucket's name.
func (s *Store) Bucket() string { return s.bucket }

// Put stores an image. Its key is never used again for another picture, so
// browsers may keep it for good.
func (s *Store) Put(ctx context.Context, key string, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	// The store refuses a body that does not match, so a copy damaged on the
	// way is never taken for the picture.
	sum := md5.Sum(data) // #nosec G401 -- a transfer check, not a security hash.
	if _, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		ContentMD5:   aws.String(base64.StdEncoding.EncodeToString(sum[:])),
		Bucket:       aws.String(s.bucket),
		Key:          aws.String(key),
		ContentType:  aws.String(image.ContentTypeOf(key)),
		CacheControl: aws.String("public, max-age=31536000, immutable"),
		Body:         bytes.NewReader(data),
	}); err != nil {
		return fmt.Errorf("put %s: %w", key, err)
	}
	return nil
}

// Exists asks for an object with HEAD.
func (s *Store) Exists(ctx context.Context, key string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	if _, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)}); err != nil {
		if isNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("head %s: %w", key, err)
	}
	return true, nil
}

// maxGetBytes is the largest object Get reads. A stored picture is a
// converted upload, far below this.
const maxGetBytes = 16 << 20

// Head says how large the object at key is and when it was written; ok is
// false when there is none. Like List, its errors name no setting.
func (s *Store) Head(ctx context.Context, key string) (object image.Stored, ok bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if isNotFound(err) {
		return image.Stored{}, false, nil
	}
	if err != nil {
		return image.Stored{}, false, errors.New("head: " + describe(err))
	}
	at := aws.ToTime(out.LastModified)
	if at.IsZero() {
		return image.Stored{}, false, errors.New("head: the store told no time for the object")
	}
	return image.Stored{Key: key, Size: aws.ToInt64(out.ContentLength), LastModified: at}, true, nil
}

// Get reads the whole object at key, at most maxGetBytes. No object is
// image.ErrNoObject. Its errors name no setting.
func (s *Store) Get(ctx context.Context, key string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if isNotFound(err) {
		return nil, image.ErrNoObject
	}
	if err != nil {
		return nil, errors.New("get: " + describe(err))
	}
	defer out.Body.Close()
	data, err := io.ReadAll(io.LimitReader(out.Body, maxGetBytes+1))
	if err != nil {
		return nil, errors.New("get: " + describe(err))
	}
	if len(data) > maxGetBytes {
		return nil, errors.New("get: the object is larger than 16 MiB")
	}
	return data, nil
}

// isNotFound reports a missing object. HEAD has no body, so stores answer
// a bare 404 that the SDK may report as NotFound, NoSuchKey or only by
// status code.
func isNotFound(err error) bool {
	if err == nil {
		return false
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NotFound", "NoSuchKey":
			return true
		}
	}
	var respErr interface{ HTTPStatusCode() int }
	return errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusNotFound
}

// List returns every object in the bucket, reading page after page until the
// store says there is no more. Each request has its own time limit. The order
// is the store's. A listing that says there is more without saying where to
// go on is an error, not a complete one. Errors say what went wrong but never
// the bucket, the endpoint or a key: they are settings, and the pruning
// command prints its errors.
func (s *Store) List(ctx context.Context) ([]image.Stored, error) {
	var objects []image.Stored
	var token *string
	for {
		page, err := s.listPage(ctx, token)
		if err != nil {
			return nil, errors.New("list the bucket: " + describe(err))
		}
		for _, o := range page.Contents {
			at := aws.ToTime(o.LastModified)
			if at.IsZero() {
				// Without it the object would look as old as can be.
				return nil, errors.New("list the bucket: the store told no time for an object")
			}
			objects = append(objects, image.Stored{Key: aws.ToString(o.Key), Size: aws.ToInt64(o.Size), LastModified: at})
		}
		if !aws.ToBool(page.IsTruncated) {
			return objects, nil
		}
		if aws.ToString(page.NextContinuationToken) == "" {
			return nil, errors.New("list the bucket: the listing is truncated but gives no token to go on with")
		}
		token = page.NextContinuationToken
	}
}

func (s *Store) listPage(ctx context.Context, token *string) (*s3.ListObjectsV2Output, error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	in := &s3.ListObjectsV2Input{Bucket: aws.String(s.bucket), ContinuationToken: token}
	if s.pageSize > 0 {
		in.MaxKeys = aws.Int32(s.pageSize)
	}
	return s.client.ListObjectsV2(ctx, in)
}

// Delete removes the object at key; a key with no object is not an error.
func (s *Store) Delete(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)}); err != nil {
		return errors.New("delete: " + describe(err))
	}
	return nil
}

// describe says what went wrong with a call to the storage in words that
// hold no setting: no bucket, endpoint, address or key from the request.
func describe(err error) string {
	var apiErr smithy.APIError
	var dns *net.DNSError
	var op *net.OpError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &apiErr):
		return "the store answered " + apiErr.ErrorCode()
	case errors.As(err, &dns):
		return "the store's name could not be looked up"
	case errors.As(err, &op):
		// The error's own words can hold the address: only the system's
		// fixed text for its number is told.
		var errno syscall.Errno
		if errors.As(op.Err, &errno) {
			return "network " + op.Op + " failed: " + errno.Error()
		}
		return "network " + op.Op + " failed"
	}
	var respErr interface{ HTTPStatusCode() int }
	if errors.As(err, &respErr) {
		return fmt.Sprintf("the store answered HTTP %d", respErr.HTTPStatusCode())
	}
	return "the store could not be reached"
}
