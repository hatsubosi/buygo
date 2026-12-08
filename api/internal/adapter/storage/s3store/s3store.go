// Package s3store keeps uploaded images in S3-compatible object storage:
// Cloudflare R2 in production, SeaweedFS in compose and in tests.
package s3store

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
	client  *s3.Client
	presign *s3.PresignClient
	bucket  string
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
		// do not all accept, and that a browser upload could not send.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
	return &Store{client: client, presign: s3.NewPresignClient(client), bucket: cfg.Bucket}
}

// Client is the underlying S3 client, for tests and setup.
func (s *Store) Client() *s3.Client { return s.client }

// Bucket is the bucket's name.
func (s *Store) Bucket() string { return s.bucket }

// PresignPut signs a PUT of key with its Content-Type, Content-Length and
// If-None-Match: *, so the upload must send the same values and cannot
// replace an object already there: once a key is attached, nobody can
// swap its image for another through a URL that is still valid.
func (s *Store) PresignPut(ctx context.Context, key, contentType string, size int64, expires time.Duration) (string, error) {
	req, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(size),
		IfNoneMatch:   aws.String("*"),
	}, s3.WithPresignExpires(expires))
	if err != nil {
		return "", fmt.Errorf("presign put %s: %w", key, err)
	}
	return req.URL, nil
}

// Stat reads an object's size and type with HEAD.
func (s *Store) Stat(ctx context.Context, key string) (image.Object, error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		if isNotFound(err) {
			return image.Object{}, image.ErrNotFound
		}
		return image.Object{}, fmt.Errorf("head %s: %w", key, err)
	}
	return image.Object{Size: aws.ToInt64(out.ContentLength), ContentType: aws.ToString(out.ContentType)}, nil
}

// Delete removes an object; S3 does not complain about a missing one.
func (s *Store) Delete(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)}); err != nil {
		return fmt.Errorf("delete %s: %w", key, err)
	}
	return nil
}

// isNotFound reports a missing object. HEAD has no body, so stores answer
// a bare 404 that the SDK may report as NotFound, NoSuchKey or only by
// status code.
func isNotFound(err error) bool {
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
