// Package image holds the rules of uploaded images (A-16b): the limits of a
// file, what converts and stores it, the object key's format, and the one
// place an image's public address is put together.
package image

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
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

// ContentType is what every uploaded image is stored as.
const ContentType = "image/webp"

// copyContentType is what the copy of a cover is served as.
const copyContentType = "image/jpeg"

// ContentTypeOf is the type the object at key is served as, told by its
// extension, in trash/ too: a .jpg is a copy of a cover, and everything else
// is served as ContentType.
func ContentTypeOf(key string) string {
	if strings.HasSuffix(key, ".jpg") {
		return copyContentType
	}
	return ContentType
}

// NewKey is the object key of a new upload: {purpose}/{user ID}/{id}.webp.
// The client's file name is never used.
func NewKey(purpose Purpose, userID, id string) string {
	return string(purpose) + "/" + userID + "/" + id + ".webp"
}

var keyPattern = regexp.MustCompile(`^(cover|product|spec)/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.webp$`)

// ValidKey reports whether key has exactly the shape NewKey gives. Anything
// else in a bucket is not an upload of this application.
func ValidKey(key string) bool { return keyPattern.MatchString(key) }

// CopyKey is the key of the JPEG copy of the cover at webpKey, "" when
// webpKey is not a cover's key.
func CopyKey(webpKey string) string {
	m := keyPattern.FindStringSubmatch(webpKey)
	if m == nil || m[1] != string(PurposeCover) {
		return ""
	}
	return strings.TrimSuffix(webpKey, ".webp") + ".jpg"
}

// Copy is the JPEG copy of a cover, with its size in pixels.
type Copy struct {
	Data          []byte
	Width, Height int
}

var copyKeyPattern = regexp.MustCompile(`^cover/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.jpg$`)

// ValidCopyKey reports whether key is that of the JPEG copy of a cover: the
// cover's key with .jpg for .webp. ValidKey and Owned refuse it, so a copy
// cannot be attached anywhere.
func ValidCopyKey(key string) bool { return copyKeyPattern.MatchString(key) }

// OriginalKey is the key of the cover that copyKey is the copy of, "" when
// copyKey is not a copy's key.
func OriginalKey(copyKey string) string {
	if !ValidCopyKey(copyKey) {
		return ""
	}
	return strings.TrimSuffix(copyKey, ".jpg") + ".webp"
}

// FileID is the random uuid a key's file is named by: its last segment
// without ".webp" or ".jpg".
func FileID(key string) string {
	name := key[strings.LastIndexByte(key, '/')+1:]
	if base, ok := strings.CutSuffix(name, ".jpg"); ok {
		return base
	}
	return strings.TrimSuffix(name, ".webp")
}

// uuidLen is the length of a uuid written with its hyphens.
const uuidLen = 36

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// References is what the database says about pictures (UP-05): the keys its
// picture columns hold, and every uuid written anywhere in its texts. The
// second covers an address under any host, percent-encoded or pasted into a
// description, and a column added later.
type References struct{ keys, ids map[string]struct{} }

// NewReferences gives an empty set.
func NewReferences() *References {
	return &References{keys: map[string]struct{}{}, ids: map[string]struct{}{}}
}

// AddKey records the value of a picture key column.
func (r *References) AddKey(key string) {
	if key != "" {
		r.keys[key] = struct{}{}
	}
}

// AddText records every uuid-shaped run in text, whatever its case, also
// ones that overlap or are glued to other characters.
func (r *References) AddText(text string) {
	text = strings.ToLower(text)
	for i := 0; i+uuidLen <= len(text); i++ {
		// The hyphen test spares the pattern almost every position.
		if text[i+8] == '-' && uuidPattern.MatchString(text[i:i+uuidLen]) {
			r.ids[text[i:i+uuidLen]] = struct{}{}
		}
	}
}

// Has reports whether key is referenced: a picture column holds it, or its
// file's uuid is written somewhere.
func (r *References) Has(key string) bool {
	if _, ok := r.keys[key]; ok {
		return true
	}
	_, ok := r.ids[FileID(key)]
	return ok
}

// Empty reports whether nothing at all is referenced.
func (r *References) Empty() bool { return len(r.keys) == 0 && len(r.ids) == 0 }

// Stored is what the storage says about one object.
type Stored struct {
	Key          string
	Size         int64
	LastModified time.Time
}

// ErrNoObject is the storage's answer that it has no object at a key.
var ErrNoObject = errors.New("image: no such object")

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
	// ConvertCover is Convert for a cover: it also makes the JPEG copy, the
	// long edge at most 1200, transparency on white. copied is nil when only
	// the copy could not be made; that is not an error.
	ConvertCover(ctx context.Context, file []byte) (webp []byte, copied *Copy, err error)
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
