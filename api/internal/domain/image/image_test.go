package image_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
)

const (
	user1 = "11111111-1111-4111-8111-111111111111"
	user2 = "22222222-2222-4222-8222-222222222222"
	obj   = "33333333-3333-4333-8333-333333333333"
)

func TestExtension(t *testing.T) {
	for typ, want := range map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"} {
		got, ok := image.Extension(typ)
		assert.True(t, ok, typ)
		assert.Equal(t, want, got, typ)
	}
	for _, typ := range []string{"image/gif", "image/svg+xml", "text/html", "", "IMAGE/JPEG"} {
		_, ok := image.Extension(typ)
		assert.False(t, ok, typ)
	}
}

func TestAllowed(t *testing.T) {
	assert.True(t, image.Allowed("image/png", image.MaxBytes))
	assert.True(t, image.Allowed("image/jpeg", 1))
	assert.False(t, image.Allowed("image/jpeg", 0), "an empty object is no image")
	assert.True(t, image.Allowed("image/webp; charset=binary", 10), "parameters are ignored")
	assert.False(t, image.Allowed("image/png", image.MaxBytes+1), "2 MiB is the limit")
	assert.False(t, image.Allowed("image/gif", 10))
	assert.False(t, image.Allowed("application/octet-stream", 10))
	assert.False(t, image.Allowed("image/png", -1))
	assert.Equal(t, 2*1024*1024, image.MaxBytes)
}

func TestNewKeyAndOwned(t *testing.T) {
	key := image.NewKey(image.PurposeProduct, user1, obj, "png")
	assert.Equal(t, "product/"+user1+"/"+obj+".png", key)
	assert.True(t, image.Owned(key, image.PurposeProduct, user1))
	assert.False(t, image.Owned(key, image.PurposeProduct, user2), "someone else's upload")
	assert.False(t, image.Owned(key, image.PurposeSpec, user1), "uploaded for another place")

	for _, bad := range []string{
		"", "product/" + user1 + "/" + obj + ".gif", "product/" + user1 + "/" + obj,
		"product/" + user1 + "/../" + obj + ".png", "/product/" + user1 + "/" + obj + ".png",
		"product/" + user1 + "/" + obj + ".png?x=1", "product/not-a-uuid/" + obj + ".png",
		"product/" + user1 + "/" + obj + ".png\n",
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
