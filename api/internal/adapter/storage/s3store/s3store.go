// Package s3store keeps uploaded images in S3-compatible object storage:
// Cloudflare R2 in production, SeaweedFS in compose and in tests.
package s3store

import (
	"bytes"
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
	client *s3.Client
	bucket string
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
	if _, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:       aws.String(s.bucket),
		Key:          aws.String(key),
		ContentType:  aws.String(image.ContentType),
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
