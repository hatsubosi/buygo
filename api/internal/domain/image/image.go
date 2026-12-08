// Package image holds the rules of uploaded images (A-16b): what may be
// uploaded, the object key's format, the storage the service talks to, and
// the one place an image's public address is put together.
package image

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

// MaxBytes is the largest image accepted, after the browser resized it.
const MaxBytes = 2 << 20

// UploadURLLifetime is how long an upload URL works.
const UploadURLLifetime = 5 * time.Minute

// Purpose is what an image is for; it is the key's first segment, so a key
// uploaded for one place cannot be attached to another.
type Purpose string

const (
	PurposeCover   Purpose = "cover"
	PurposeProduct Purpose = "product"
	PurposeSpec    Purpose = "spec"
)

// extensions maps the allowed content types to the key's extension.
var extensions = map[string]string{
	"image/jpeg": "jpg",
	"image/png":  "png",
	"image/webp": "webp",
}

// Extension is the key extension of an allowed content type; ok is false
// for any other type.
func Extension(contentType string) (ext string, ok bool) {
	ext, ok = extensions[contentType]
	return ext, ok
}

// Allowed reports whether an object storage says holds an acceptable
// image: one of the three types, not empty, and at most MaxBytes. The type is compared
// without parameters such as "; charset=".
func Allowed(contentType string, size int64) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	_, ok := extensions[strings.ToLower(strings.TrimSpace(mediaType))]
	return ok && size > 0 && size <= MaxBytes
}

// NewKey is the object key of a new upload: {purpose}/{user ID}/{id}.{ext}.
// The client's file name is never used.
func NewKey(purpose Purpose, userID, id, ext string) string {
	return string(purpose) + "/" + userID + "/" + id + "." + ext
}

var keyPattern = regexp.MustCompile(`^(cover|product|spec)/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.(jpg|png|webp)$`)

// Owned reports whether key has the upload key format, was uploaded for
// purpose, and by userID.
func Owned(key string, purpose Purpose, userID string) bool {
	m := keyPattern.FindStringSubmatch(key)
	return m != nil && m[1] == string(purpose) && m[2] == userID
}

// Object is what storage says about a stored object.
type Object struct {
	Size        int64
	ContentType string
}

// ErrNotFound is Stat's answer when no object has the key.
var ErrNotFound = errors.New("image: object not found")

// Store is the S3-compatible object storage images go to.
type Store interface {
	// PresignPut is a URL that lets whoever holds it PUT one object at key
	// until it expires, with contentType and size signed in.
	PresignPut(ctx context.Context, key, contentType string, size int64, expires time.Duration) (string, error)
	// Stat reads an object's size and type (HEAD); ErrNotFound when there
	// is none.
	Stat(ctx context.Context, key string) (Object, error)
	// Delete removes an object; deleting a missing one is not an error.
	Delete(ctx context.Context, key string) error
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
