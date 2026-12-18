// Package image holds the rules of uploaded images (A-16b): the limits of a
// file, what converts and stores it, the object key's format, and the one
// place an image's public address is put together.
package image

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

// Limits of one uploaded file. The browser shrinks pictures first, so only
// callers of the API come near them.
const (
	MaxUploadBytes = 10 << 20
	MaxPixels      = 40_000_000
)

// Purpose is what an image is for; it is the key's first segment, so a key
// uploaded for one place cannot be attached to another.
type Purpose string

const (
	PurposeCover   Purpose = "cover"
	PurposeProduct Purpose = "product"
	PurposeSpec    Purpose = "spec"
)

// ContentType is what every stored image is.
const ContentType = "image/webp"

// NewKey is the object key of a new upload: {purpose}/{user ID}/{id}.webp.
// The client's file name is never used.
func NewKey(purpose Purpose, userID, id string) string {
	return string(purpose) + "/" + userID + "/" + id + ".webp"
}

var keyPattern = regexp.MustCompile(`^(cover|product|spec)/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.webp$`)

// Owned reports whether key has the upload key format, was uploaded for
// purpose, and by userID.
func Owned(key string, purpose Purpose, userID string) bool {
	m := keyPattern.FindStringSubmatch(key)
	return m != nil && m[1] == string(purpose) && m[2] == userID
}

// What a Converter refuses a file for.
var (
	// ErrUnreadable is a file that is not a JPEG, PNG or WebP picture, or is
	// damaged.
	ErrUnreadable = errors.New("image: not a readable JPEG, PNG or WebP")
	// ErrTooLarge is a picture with more pixels than MaxPixels, or that would
	// need too much memory to read.
	ErrTooLarge = errors.New("image: too large")
	// ErrUnpacked marks a failure that came after the picture's pixels were
	// unpacked: a damaged file, or a request given up half-way. The work is
	// done by then, so the upload counts toward the daily limit.
	ErrUnpacked = errors.New("image: failed after unpacking")
)

// Converter turns an uploaded file into what is stored: one upright WebP, the
// long edge at most 1600, without metadata such as where it was taken.
type Converter interface {
	// Convert answers ErrUnreadable, ErrTooLarge, or ctx's error when it is
	// cancelled while waiting for its turn.
	Convert(ctx context.Context, file []byte) ([]byte, error)
}

// Store is the S3-compatible object storage images go to. Only the API
// writes to it, after converting the picture.
type Store interface {
	// Put stores data as a new object at key.
	Put(ctx context.Context, key string, data []byte) error
	// Exists reports whether there is an object at key.
	Exists(ctx context.Context, key string) (bool, error)
}

// PublicBase is the public address images are served from, such as
// https://img.example.com, without a trailing slash.
type PublicBase string

// URL is the address an image is shown from: the uploaded image when there
// is a key, else the external image, else none. Every response that carries
// an image address builds it here.
func (b PublicBase) URL(key, external string) string {
	if key != "" {
		if b == "" {
			return ""
		}
		return strings.TrimRight(string(b), "/") + "/" + key
	}
	return external
}
