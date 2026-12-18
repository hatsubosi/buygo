package webpconv

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"sync"
	"testing"

	"github.com/kolesa-team/go-webp/v2/decoder"
	"github.com/kolesa-team/go-webp/v2/encoder"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	domain "github.com/hatsubosi/buygo/api/internal/domain/image"
)

// corners is a picture whose quarters are red, green, blue and white, in
// reading order, so a test can tell how it was turned.
func corners(w, h int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{A: 255}
			switch {
			case y < h/2 && x < w/2:
				c.R = 255
			case y < h/2:
				c.G = 255
			case x < w/2:
				c.B = 255
			default:
				c.R, c.G, c.B = 255, 255, 255
			}
			m.SetNRGBA(x, y, c)
		}
	}
	return m
}

func jpegOf(t *testing.T, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, jpeg.Encode(&b, m, &jpeg.Options{Quality: 95}))
	return b.Bytes()
}

func pngOf(t *testing.T, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, m))
	return b.Bytes()
}

func webpOf(t *testing.T, m image.Image, lossless bool) []byte {
	t.Helper()
	o, err := encoder.NewLossyEncoderOptions(encoder.PresetDefault, 80)
	if lossless {
		o, err = encoder.NewLosslessEncoderOptions(encoder.PresetDefault, 1)
	}
	require.NoError(t, err)
	e, err := encoder.NewEncoder(m, o)
	require.NoError(t, err)
	var b bytes.Buffer
	require.NoError(t, e.Encode(&b))
	return b.Bytes()
}

// withSegment puts an APPn segment right after a JPEG's start marker.
func withSegment(j []byte, marker byte, payload []byte) []byte {
	seg := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	return append(append(append([]byte{}, j[:2]...), append(seg, payload...)...), j[2:]...)
}

// tiff is an EXIF block with an orientation and a GPS marker text.
func tiff(orientation uint16) []byte {
	b := []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01")
	b = binary.BigEndian.AppendUint16(b, orientation)
	return append(b, "\x00\x00\x00\x00\x00\x00GPS-25.0330N"...)
}

func withExif(j []byte, orientation uint16) []byte {
	return withSegment(j, 0xE1, append([]byte("Exif\x00\x00"), tiff(orientation)...))
}

// withPNGChunk puts a chunk right after a PNG's header chunk.
func withPNGChunk(p []byte, kind string, payload []byte) []byte {
	c := binary.BigEndian.AppendUint32(nil, uint32(len(payload)))
	c = append(append(c, kind...), payload...)
	c = binary.BigEndian.AppendUint32(c, crc32.ChecksumIEEE(c[4:]))
	return append(append(append([]byte{}, p[:33]...), c...), p[33:]...)
}

func profile(text string) []byte {
	p := make([]byte, 200)
	copy(p[16:], "RGB XYZ ")
	copy(p[36:], "acsp")
	copy(p[130:], text)
	return p
}

func convert(t *testing.T, in []byte) []byte {
	t.Helper()
	out, err := New().Convert(context.Background(), in)
	require.NoError(t, err)
	return out
}

func decode(t *testing.T, b []byte) image.Image {
	t.Helper()
	d, err := decoder.NewDecoderBytes(b, &decoder.Options{})
	require.NoError(t, err)
	m, err := d.Decode()
	require.NoError(t, err)
	return m
}

// quarters names the colour in the middle of each quarter, in reading order.
func quarters(m image.Image) string {
	b, out := m.Bounds(), ""
	for _, p := range []image.Point{{1, 1}, {3, 1}, {1, 3}, {3, 3}} {
		r, g, bl, _ := m.At(b.Min.X+b.Dx()*p.X/4, b.Min.Y+b.Dy()*p.Y/4).RGBA()
		switch hi := func(v uint32) bool { return v > 0x9000 }; {
		case hi(r) && hi(g) && hi(bl):
			out += "W"
		case hi(r):
			out += "R"
		case hi(g):
			out += "G"
		case hi(bl):
			out += "B"
		default:
			out += "?"
		}
	}
	return out
}

func TestConvert_ShrinksToWebP(t *testing.T) {
	tests := []struct {
		name         string
		in           []byte
		wantW, wantH int
	}{
		{"a small JPEG keeps its size", jpegOf(t, corners(640, 480)), 640, 480},
		{"exactly 1600 is kept", jpegOf(t, corners(1600, 200)), 1600, 200},
		{"wide", jpegOf(t, corners(3200, 1000)), 1600, 500},
		{"tall", pngOf(t, corners(1000, 2000)), 800, 1600},
		{"one pixel over", pngOf(t, corners(1601, 1601)), 1600, 1600},
		{"never zero pixels", pngOf(t, corners(8000, 2)), 1600, 1},
		{"lossless WebP", webpOf(t, corners(2000, 1000), true), 1600, 800},
		{"lossy WebP", webpOf(t, corners(2000, 1000), false), 1600, 800},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := decode(t, convert(t, tt.in))
			assert.Equal(t, image.Pt(tt.wantW, tt.wantH), m.Bounds().Size())
			if tt.wantH > 1 {
				assert.Equal(t, "RGBW", quarters(m))
			}
		})
	}
}

func TestConvert_TurnsUprightAndDropsMetadata(t *testing.T) {
	want := map[uint16]string{0: "RGBW", 1: "RGBW", 2: "GRWB", 3: "WBGR", 4: "BWRG", 5: "RBGW", 6: "BRWG", 7: "WGBR", 8: "GWRB", 9: "RGBW"}
	for o, q := range want {
		out := convert(t, withExif(jpegOf(t, corners(200, 100)), o))
		m := decode(t, out)
		assert.Equal(t, q, quarters(m), "JPEG, orientation %d", o)
		size := image.Pt(200, 100)
		if o >= 5 && o <= 8 {
			size = image.Pt(100, 200)
		}
		assert.Equal(t, size, m.Bounds().Size(), "orientation %d", o)
		assert.NotContains(t, string(out), "GPS")
	}

	big := decode(t, convert(t, withExif(jpegOf(t, corners(2000, 1000)), 6)))
	assert.Equal(t, image.Pt(800, 1600), big.Bounds().Size(), "shrunk and turned")
	assert.Equal(t, "BRWG", quarters(big))

	out := convert(t, withPNGChunk(pngOf(t, corners(100, 50)), "eXIf", tiff(6)))
	assert.Equal(t, "BRWG", quarters(decode(t, out)), "PNG")
	assert.NotContains(t, string(out), "GPS")

	p := pngOf(t, corners(100, 50))
	end := len(p) - 12 // before the closing chunk
	late := append(append(bytes.Clone(p[:end]), withPNGChunk(p, "eXIf", tiff(6))[33:33+12+len(tiff(6))]...), p[end:]...)
	assert.Equal(t, "BRWG", quarters(decode(t, convert(t, late))), "PNG, after the pixels")

	w := container(100, 50, false, nil, append(chunksOf(t, webpOf(t, corners(100, 50), false)), chunk{"EXIF", tiff(6)}))
	out = convert(t, w)
	assert.Equal(t, "BRWG", quarters(decode(t, out)), "WebP")
	assert.NotContains(t, string(out), "GPS")
}

func chunksOf(t *testing.T, w []byte) []chunk {
	t.Helper()
	c, err := webpChunks(w)
	require.NoError(t, err)
	return c
}

func TestConvert_KeepsTransparency(t *testing.T) {
	m := corners(2000, 2000)
	for y := range 1000 {
		for x := range 1000 {
			m.SetNRGBA(x, y, color.NRGBA{})
		}
	}
	got := decode(t, convert(t, pngOf(t, m)))
	_, _, _, a := got.At(400, 400).RGBA()
	assert.Zero(t, a)
	_, _, _, a = got.At(1200, 1200).RGBA()
	assert.EqualValues(t, 0xFFFF, a)
}

// A picture in a wider colour space keeps its profile, or its colours would
// turn pale.
func TestConvert_KeepsTheColourProfile(t *testing.T) {
	p3 := profile("Display P3")
	icc := func(w []byte) []byte {
		for _, c := range chunksOf(t, w) {
			if c.id == "ICCP" {
				return c.data
			}
		}
		return nil
	}
	app2 := func(p []byte) []byte { return append([]byte("ICC_PROFILE\x00\x01\x01"), p...) }
	j := jpegOf(t, corners(100, 100))

	out := convert(t, withSegment(j, 0xE2, app2(p3)))
	assert.Equal(t, p3, icc(out))
	assert.Equal(t, "RGBW", quarters(decode(t, out)), "still a readable picture")

	split := withSegment(withSegment(j, 0xE2, append([]byte("ICC_PROFILE\x00\x02\x02"), p3[90:]...)), 0xE2, append([]byte("ICC_PROFILE\x00\x01\x02"), p3[:90]...))
	assert.Equal(t, p3, icc(convert(t, split)), "in two segments")

	see := corners(100, 100)
	see.SetNRGBA(0, 0, color.NRGBA{})
	withAlpha := convert(t, withPNGChunk(pngOf(t, see), "iCCP", append([]byte("P3\x00\x00"), deflate(t, p3)...)))
	assert.Equal(t, p3, icc(withAlpha), "PNG")
	_, _, _, a := decode(t, withAlpha).At(0, 0).RGBA()
	assert.Less(t, a, uint32(0x8000), "with its transparency")

	assert.Nil(t, icc(convert(t, withSegment(j, 0xE2, app2(profile("sRGB IEC61966-2.1"))))), "sRGB is what everyone assumes")
	assert.Nil(t, icc(convert(t, withSegment(j, 0xE2, app2([]byte("junk"))))))
	gray := profile("x")
	copy(gray[16:], "GRAY")
	assert.Nil(t, icc(convert(t, withSegment(j, 0xE2, app2(gray)))))
}

// Compressing twice loses quality: what already is what we would store stays.
func TestConvert_KeepsAFinishedWebPAsItIs(t *testing.T) {
	done := convert(t, jpegOf(t, corners(2000, 1000)))
	assert.Equal(t, done, convert(t, done))
	p3 := convert(t, withSegment(jpegOf(t, corners(100, 100)), 0xE2, append([]byte("ICC_PROFILE\x00\x01\x01"), profile("Display P3")...)))
	assert.Equal(t, p3, convert(t, p3), "with a profile")

	clear := corners(100, 50)
	clear.SetNRGBA(3, 3, color.NRGBA{R: 255, A: 90})
	seeThrough := convert(t, pngOf(t, clear))
	require.Contains(t, string(seeThrough), "ALPH")
	assert.Equal(t, seeThrough, convert(t, seeThrough), "with transparency")

	small := webpOf(t, corners(100, 50), false)
	assert.Equal(t, small, convert(t, small))
	assert.NotContains(t, string(convert(t, append(bytes.Clone(small), "secret"...))), "secret", "bytes after the picture are not kept")
	xmp := container(100, 50, false, nil, append(chunksOf(t, small), chunk{"XMP ", []byte("secret")}))
	assert.NotContains(t, string(convert(t, xmp)), "secret")
	ch := chunksOf(t, small)
	padded := container(100, 50, false, nil, append(chunksOf(t, small), chunk{"ZZZZ", []byte("x")}))
	padded[len(padded)-1] = '!'
	alone := riff([]chunk{{"VP8 ", append(bytes.Clone(ch[0].data), 0)}}) // odd, so padded
	require.Equal(t, alone, convert(t, alone))
	alone[len(alone)-1] = '!'
	for name, in := range map[string][]byte{
		"a filled padding alone": alone,
		"an unknown chunk":       container(100, 50, false, nil, append(chunksOf(t, small), chunk{"ZZZZ", []byte("secret")})),
		"a second picture":       container(100, 50, false, nil, append(chunksOf(t, small), chunk{"VP8 ", []byte("secret")})),
		"unused transparency":    container(100, 50, false, nil, append([]chunk{{"ALPH", []byte("\x00secret")}}, ch...)),
		"a longer head":          bytes.Replace(container(100, 50, false, nil, ch), []byte("VP8X\x0a\x00\x00\x00"), []byte("VP8X\x12\x00\x00\x00secret\x00\x00"), 1),
		"a filled padding":       padded,
	} {
		if name == "a longer head" {
			binary.LittleEndian.PutUint32(in[4:], uint32(len(in)-8))
		}
		out, err := New().Convert(context.Background(), in)
		if err == nil {
			assert.NotEqual(t, in, out, "%s: kept as it is", name)
			assert.NotContains(t, string(out), "secret", name)
		}
	}
}

func TestConvert_Refuses(t *testing.T) {
	good := jpegOf(t, corners(200, 200))
	header := func(w, h uint32) []byte { // a PNG that only claims its size
		p := pngOf(t, corners(10, 10))
		binary.BigEndian.PutUint32(p[16:], w)
		binary.BigEndian.PutUint32(p[20:], h)
		binary.BigEndian.PutUint32(p[29:], crc32.ChecksumIEEE(p[12:29]))
		return p
	}
	deep := header(6000, 6000)
	deep[24] = 16 // 16 bits a channel: 288 MB in memory
	binary.BigEndian.PutUint32(deep[29:], crc32.ChecksumIEEE(deep[12:29]))
	interlaced := header(6000, 6500) // 149 MB, and half as much again while read
	interlaced[28] = 1
	binary.BigEndian.PutUint32(interlaced[29:], crc32.ChecksumIEEE(interlaced[12:29]))
	// unpacked: the file passed for a picture until its pixels were read.
	tests := []struct {
		name     string
		in       []byte
		want     error
		unpacked bool
	}{
		{"nothing", nil, domain.ErrUnreadable, false},
		{"text", []byte("<html>not an image</html>"), domain.ErrUnreadable, false},
		{"GIF", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), domain.ErrUnreadable, false},
		{"a JPEG cut short", good[:len(good)/2], domain.ErrUnreadable, true},
		{"a JPEG header alone", good[:20], domain.ErrUnreadable, false},
		{"a PNG of the wrong size", header(20, 20), domain.ErrUnreadable, true},
		{"a broken WebP", []byte("RIFF\x10\x00\x00\x00WEBPVP8 \x04\x00\x00\x00abcd"), domain.ErrUnreadable, false},
		{"over 40 megapixels", header(8001, 5000), domain.ErrTooLarge, false},
		{"sizes that overflow", header(1<<20, 1<<20), domain.ErrTooLarge, false},
		{"too much memory once unpacked", deep, domain.ErrTooLarge, false},
		// Under 40 megapixels and 180 MiB unpacked, but scaling a strip takes
		// memory for each pixel of its long edge: 3.7 GB for this one.
		{"a strip too tall to scale", header(1, 39_000_000), domain.ErrTooLarge, false},
		{"a strip too wide to scale", header(39_000_000, 1), domain.ErrTooLarge, false},
		{"interlaced, so unpacked in two copies", interlaced, domain.ErrTooLarge, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New().Convert(context.Background(), tt.in)
			assert.ErrorIs(t, err, tt.want)
			assert.Equal(t, tt.unpacked, errors.Is(err, domain.ErrUnpacked))
		})
	}
}

// A file that passes for a picture until its pixels are read has cost the
// work by then, and says so.
func TestConvert_DamagedPixelsAreUnpacked(t *testing.T) {
	good := pngOf(t, corners(200, 200))
	for name, in := range map[string][]byte{
		"a PNG cut short": good[:len(good)-40],
		"a PNG that claims too much": func() []byte {
			p := bytes.Clone(good)
			binary.BigEndian.PutUint32(p[16:], 300)
			binary.BigEndian.PutUint32(p[29:], crc32.ChecksumIEEE(p[12:29]))
			return p
		}(),
	} {
		_, err := New().Convert(context.Background(), in)
		assert.ErrorIs(t, err, domain.ErrUnreadable, name)
		assert.ErrorIs(t, err, domain.ErrUnpacked, name)
	}
}

// A long strip still converts, within what Convert set aside for it.
func TestConvert_LongStrips(t *testing.T) {
	for _, size := range []image.Point{{40, 40_000}, {40_000, 40}, {3, 300_000}} {
		out := decode(t, convert(t, pngOf(t, corners(size.X, size.Y))))
		long := max(size.X, size.Y)
		want := image.Pt(max(1, (size.X*1600+long/2)/long), max(1, (size.Y*1600+long/2)/long))
		assert.Equal(t, want, out.Bounds().Size(), size.String())
	}
}

// need is what Convert sets aside: pictures of an ordinary shape as before,
// and a strip by its long edge.
func TestNeed(t *testing.T) {
	mb := func(w, h, bits int) int64 { return (&source{width: w, height: h, bitsPerPixel: bits}).need() >> 20 }
	assert.InDelta(t, 148+60, mb(6000, 6500, 32), 2, "40 megapixels: the picture and the usual 60 MiB")
	assert.InDelta(t, 51+60, mb(7360, 4912, 12), 2, "a 36-megapixel photo")
	assert.Less(t, mb(1000, 40_000, 32), int64(memoryBudget>>20), "a long screenshot fits")
	assert.Greater(t, mb(4, 10_000_000, 32), int64(900), "measured: 955 MB")
	assert.Greater(t, mb(10_000_000, 4, 32), int64(900), "measured: 839 MB")
	assert.Greater(t, mb(1, 39_000_000, 32), int64(3700), "measured: 3720 MB")
}

func TestJPEGBitsPerPixel(t *testing.T) {
	frame := func(sampling ...byte) []byte {
		f := []byte{8, 0, 1, 0, 1, byte(len(sampling))}
		for i, s := range sampling {
			f = append(f, byte(i), s, 0)
		}
		return f
	}
	assert.Equal(t, 8, jpegBitsPerPixel(frame(0x11), false), "gray")
	assert.Equal(t, 12, jpegBitsPerPixel(frame(0x22, 0x11, 0x11), false), "4:2:0")
	assert.Equal(t, 24, jpegBitsPerPixel(frame(0x11, 0x11, 0x11), false), "4:4:4")
	assert.Equal(t, 60, jpegBitsPerPixel(frame(0x22, 0x11, 0x11), true), "4:2:0 progressive")
	assert.Equal(t, mostJPEGBits, jpegBitsPerPixel([]byte{8, 0}, false), "broken")
	assert.Equal(t, mostJPEGBits, jpegBitsPerPixel(frame(0), false), "broken")
}

func TestConvert_WaitsForItsTurn(t *testing.T) {
	c := New()
	require.NoError(t, c.memory.Acquire(context.Background(), memoryBudget))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() {
		_, err := c.Convert(ctx, jpegOf(t, corners(100, 100)))
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("did not wait: %v", err)
	default:
	}
	cancel()
	assert.ErrorIs(t, <-done, context.Canceled)
	c.memory.Release(memoryBudget)

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			_, err := c.Convert(context.Background(), jpegOf(t, corners(300, 300)))
			assert.NoError(t, err)
		})
	}
	wg.Wait()
	assert.True(t, c.memory.TryAcquire(memoryBudget), "everything was handed back")
}

// Damaged files must give an error, never a panic.
func FuzzConvert(f *testing.F) {
	var b bytes.Buffer
	_ = png.Encode(&b, corners(8, 8))
	f.Add(b.Bytes())
	b = bytes.Buffer{}
	_ = jpeg.Encode(&b, corners(8, 8), nil)
	f.Add(withExif(b.Bytes(), 6))
	f.Add(withSegment(b.Bytes(), 0xE2, append([]byte("ICC_PROFILE\x00\x01\x01"), profile("P3")...)))
	o, _ := encoder.NewLossyEncoderOptions(encoder.PresetDefault, 80)
	e, _ := encoder.NewEncoder(corners(8, 8), o)
	w := bytes.Buffer{}
	_ = e.Encode(&w)
	f.Add(w.Bytes())
	c := New()
	f.Fuzz(func(t *testing.T, in []byte) {
		if out, err := c.Convert(context.Background(), in); err == nil {
			decode(t, out)
		}
	})
}

func deflate(t *testing.T, p []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	_, err := z.Write(p)
	require.NoError(t, err)
	require.NoError(t, z.Close())
	return b.Bytes()
}
