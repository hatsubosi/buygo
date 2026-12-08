// Package s3test gives tests real S3-compatible object storage: the same
// SeaweedFS image deploy/docker-compose.yml runs, started with
// testcontainers, so the tests never need compose.
//
// Like pgtest, each test package gets one container, started from TestMain;
// a package that also uses pgtest wraps it:
//
//	func TestMain(m *testing.M) { os.Exit(s3test.Wrap(func() int { return pgtest.Run(m) })) }
//
// and a package that needs only storage calls s3test.Main(m). Every New
// gives the test a bucket of its own. When the container cannot start (for
// example Docker is not running) the package fails with the reason instead
// of skipping.
package s3test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/hatsubosi/buygo/api/internal/adapter/storage/s3store"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// Image is the storage image; keep it equal to the one in
// deploy/docker-compose.yml.
const Image = "chrislusf/seaweedfs:4.57"

const (
	accessKey = "s3test"
	secretKey = "s3test-secret"
	s3Port    = "8333/tcp"
)

var endpoint string

// Main starts the package's storage container, runs the tests and removes
// the container.
func Main(m *testing.M) {
	os.Exit(Wrap(m.Run))
}

// Wrap starts the storage container, calls run (the tests, or another
// helper's Run), removes the container and returns run's exit code; 1
// without calling run when the container cannot start.
func Wrap(run func() int) int {
	ctx := context.Background()
	ctr, ep, err := start(ctx)
	if ctr != nil {
		defer func() {
			if termErr := ctr.Terminate(context.Background()); termErr != nil {
				fmt.Fprintf(os.Stderr, "s3test: removing the storage container failed: %v\n", termErr)
			}
		}()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "\ns3test: cannot start the test object storage: %v\n"+
			"s3test: these tests need Docker. Start Docker (or point DOCKER_HOST at a running daemon) and run the tests again.\n\n", err)
		return 1
	}
	endpoint = ep
	return run()
}

func start(ctx context.Context) (ctr *testcontainers.DockerContainer, ep string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("docker is unavailable: %v", r)
		}
	}()
	if err := pgtest.CheckDockerHost(ctx); err != nil {
		return nil, "", err
	}
	ctr, err = testcontainers.Run(ctx, Image,
		testcontainers.WithExposedPorts(s3Port),
		testcontainers.WithEnv(map[string]string{
			"AWS_ACCESS_KEY_ID":     accessKey,
			"AWS_SECRET_ACCESS_KEY": secretKey,
		}),
		testcontainers.WithWaitStrategy(wait.ForListeningPort(s3Port).WithStartupTimeout(2*time.Minute)),
	)
	if err != nil {
		return ctr, "", fmt.Errorf("start %s: %w", Image, err)
	}
	host, err := ctr.Host(ctx)
	if err != nil {
		return ctr, "", err
	}
	port, err := ctr.MappedPort(ctx, s3Port)
	if err != nil {
		return ctr, "", err
	}
	ep = "http://" + host + ":" + port.Port()

	// The port opens before the S3 API answers; wait until a request is
	// served, whatever its status.
	deadline := time.Now().Add(time.Minute)
	for {
		resp, err := http.Get(ep + "/")
		if err == nil {
			_ = resp.Body.Close()
			return ctr, ep, nil
		}
		if time.Now().After(deadline) {
			return ctr, "", fmt.Errorf("S3 API at %s did not answer: %w", ep, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Bucket is one test's bucket.
type Bucket struct {
	// Store is the production adapter over this bucket.
	Store *s3store.Store
	// Endpoint is the storage's address, for building another client.
	Endpoint string
}

// Config is the s3store configuration of bucket name on the test storage.
func Config(bucket string) s3store.Config {
	return s3store.Config{Endpoint: endpoint, Region: "us-east-1", Bucket: bucket, AccessKeyID: accessKey, SecretAccessKey: secretKey}
}

// New creates an empty bucket for the test.
func New(t testing.TB) *Bucket {
	t.Helper()
	if endpoint == "" {
		t.Fatal("s3test: no storage; call s3test.Main or s3test.Wrap from this package's TestMain")
	}
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	name := "test-" + hex.EncodeToString(b[:])
	store := s3store.New(Config(name))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// A fresh server may refuse the first bucket for a moment.
	var err error
	for i := 0; i < 50; i++ {
		if _, err = store.Client().CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(name)}); err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("s3test: create bucket %s: %v", name, err)
	}
	return &Bucket{Store: store, Endpoint: endpoint}
}

// Put stores an object directly, bypassing upload URLs: a stand-in for
// what a browser could upload.
func (b *Bucket) Put(t testing.TB, key, contentType string, body []byte) {
	t.Helper()
	_, err := b.Store.Client().PutObject(context.Background(), &s3.PutObjectInput{
		Bucket: aws.String(b.Store.Bucket()), Key: aws.String(key),
		ContentType: aws.String(contentType), Body: bytes.NewReader(body),
	})
	if err != nil {
		t.Fatalf("s3test: put %s: %v", key, err)
	}
}

// Exists reports whether an object is stored at key.
func (b *Bucket) Exists(t testing.TB, key string) bool {
	t.Helper()
	_, err := b.Store.Stat(context.Background(), key)
	if errors.Is(err, image.ErrNotFound) {
		return false
	}
	if err != nil {
		t.Fatalf("s3test: stat %s: %v", key, err)
	}
	return true
}

// Get reads an object's bytes.
func (b *Bucket) Get(t testing.TB, key string) []byte {
	t.Helper()
	out, err := b.Store.Client().GetObject(context.Background(), &s3.GetObjectInput{
		Bucket: aws.String(b.Store.Bucket()), Key: aws.String(key),
	})
	if err != nil {
		t.Fatalf("s3test: get %s: %v", key, err)
	}
	defer out.Body.Close()
	body, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatalf("s3test: read %s: %v", key, err)
	}
	return body
}
