package image_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
)

const (
	user1 = "11111111-1111-4111-8111-111111111111"
	user2 = "22222222-2222-4222-8222-222222222222"
	obj   = "33333333-3333-4333-8333-333333333333"
)

func TestNewKeyAndOwned(t *testing.T) {
	key := image.NewKey(image.PurposeProduct, user1, obj)
	assert.Equal(t, "product/"+user1+"/"+obj+".webp", key)
	assert.True(t, image.Owned(key, image.PurposeProduct, user1))
	assert.False(t, image.Owned(key, image.PurposeProduct, user2), "someone else's upload")
	assert.False(t, image.Owned(key, image.PurposeSpec, user1), "uploaded for another place")

	for _, bad := range []string{
		"", "product/" + user1 + "/" + obj + ".jpg", "product/" + user1 + "/" + obj,
		"product/" + user1 + "/../" + obj + ".webp", "/product/" + user1 + "/" + obj + ".webp",
		"product/" + user1 + "/" + obj + ".webp?x=1", "product/not-a-uuid/" + obj + ".webp",
		"product/" + user1 + "/" + obj + ".webp\n",
	} {
		assert.False(t, image.Owned(bad, image.PurposeProduct, user1), bad)
	}
}

func TestPublicBaseURL(t *testing.T) {
	b := image.PublicBase("https://img.example.com")
	assert.Equal(t, "https://img.example.com/cover/a/b.jpg", b.URL("cover/a/b.jpg", "https://x/y.png"), "an upload wins over an external image")
	assert.Equal(t, "https://x/y.png", b.URL("", "https://x/y.png"))
	assert.Equal(t, "", b.URL("", ""))
	assert.Equal(t, "https://img.example.com/k.png", image.PublicBase("https://img.example.com/").URL("k.png", ""))
	assert.Equal(t, "", image.PublicBase("").URL("k.png", "https://x/y.png"), "uploads disabled: no address rather than a wrong one")
}

func TestValidKey(t *testing.T) {
	for _, p := range []image.Purpose{image.PurposeCover, image.PurposeProduct, image.PurposeSpec} {
		assert.True(t, image.ValidKey(image.NewKey(p, user1, obj)), string(p))
	}
	for _, bad := range []string{
		"", "backup/x.txt", "cover/not-a-uuid/x.webp", "avatar/" + user1 + "/" + obj + ".webp",
		"cover/" + user1 + "/" + obj + ".jpg", "cover/" + user1 + "/" + obj + ".webp\n",
		"cover/AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA/" + obj + ".webp", "cover/" + user1 + "/" + obj + "/x.webp",
		"trash/cover/" + user1 + "/" + obj + ".webp",
	} {
		assert.False(t, image.ValidKey(bad), bad)
	}
}

// A picture is referenced by its whole key in a key column, or by its file
// uuid anywhere in a text (UP-05).
func TestReferences(t *testing.T) {
	const file = "0f8fad5b-d9cb-469f-a165-70867728950e"
	key := image.NewKey(image.PurposeCover, user1, file)
	assert.Equal(t, file, image.FileID(key))

	assert.True(t, image.NewReferences().Empty())
	assert.False(t, image.NewReferences().Has(key))

	for name, text := range map[string]string{
		"an address":                    "https://img.example.com/" + key + "?v=1",
		"percent-encoded":               "https://x.example/i?u=cover%2F" + user1 + "%2F" + file + ".webp",
		"upper case":                    "SEE " + strings.ToUpper(file),
		"inside a longer run":           "ab" + file + "cd",
		"inside an overlapping uuid":    "11111111-2222-3333-4444-5555" + file,
		"json":                          `[{"handle":"` + file + `"}]`,
		"after many other uuids":        user1 + " " + obj + " " + file,
		"a uuid that overlaps the next": "aaaaaaaa-bbbb-cccc-dddd-eeee" + file,
	} {
		r := image.NewReferences()
		r.AddText(text)
		assert.True(t, r.Has(key), name)
		assert.False(t, r.Empty(), name)
	}

	r := image.NewReferences()
	r.AddText("no uuid here, " + file[:35])
	assert.True(t, r.Empty())
	r.AddKey("")
	assert.True(t, r.Empty(), "an empty key column is no reference")
	r.AddKey(key)
	assert.True(t, r.Has(key))
	assert.False(t, r.Has(image.NewKey(image.PurposeCover, user1, obj)))
}

// The JPEG copy of a cover has a key of its own shape, which is no upload's
// key: it cannot be attached anywhere.
func TestCopyKeys(t *testing.T) {
	webp := "cover/" + user1 + "/" + obj + ".webp"
	jpg := "cover/" + user1 + "/" + obj + ".jpg"
	assert.True(t, image.ValidCopyKey(jpg))
	assert.False(t, image.ValidKey(jpg))
	assert.False(t, image.Owned(jpg, image.PurposeCover, user1))
	assert.Equal(t, webp, image.OriginalKey(jpg))
	assert.Equal(t, obj, image.FileID(jpg))
	for _, bad := range []string{
		"", webp, "product/" + user1 + "/" + obj + ".jpg", "spec/" + user1 + "/" + obj + ".jpg", "trash/" + jpg,
		jpg + "\n", "cover/" + user1 + "/" + obj + ".jpeg", "cover/not-a-uuid/" + obj + ".jpg",
	} {
		assert.False(t, image.ValidCopyKey(bad), bad)
		assert.Empty(t, image.OriginalKey(bad), bad)
	}

	refs := image.NewReferences()
	refs.AddText("see https://img.example.com/" + jpg)
	assert.True(t, refs.Has(webp) && refs.Has(jpg))
}

func TestContentTypeOf(t *testing.T) {
	jpg := "cover/" + user1 + "/" + obj + ".jpg"
	assert.Equal(t, "image/jpeg", image.ContentTypeOf(jpg))
	assert.Equal(t, "image/jpeg", image.ContentTypeOf("trash/"+jpg))
	for _, key := range []string{"cover/" + user1 + "/" + obj + ".webp", "trash/cover/" + user1 + "/" + obj + ".webp", "prune-clock"} {
		assert.Equal(t, "image/webp", image.ContentTypeOf(key), key)
	}
}
