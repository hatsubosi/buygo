package webpconv

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	domain "github.com/hatsubosi/buygo/api/internal/domain/image"
)

// cover converts in as a cover and gives the WebP, the copy and the copy's
// decoded pixels.
func cover(t *testing.T, in []byte) ([]byte, *domain.Copy, image.Image) {
	t.Helper()
	out, c, err := New().ConvertCover(context.Background(), in)
	require.NoError(t, err)
	require.NotNil(t, c)
	m, err := jpeg.Decode(bytes.NewReader(c.Data))
	require.NoError(t, err)
	assert.Equal(t, image.Pt(c.Width, c.Height), m.Bounds().Size(), "the size told is the size stored")
	return out, c, m
}

func TestConvertCover_WebPIsTheSameAsConvert(t *testing.T) {
	in := jpegOf(t, corners(2000, 1000))
	out, _, _ := cover(t, in)
	assert.Equal(t, convert(t, in), out)
}

func TestConvertCover_CopySizes(t *testing.T) {
	for _, tt := range []struct {
		name         string
		w, h         int
		wantW, wantH int
	}{
		{"wide", 3200, 1600, 1200, 600},
		{"tall", 1000, 2000, 600, 1200},
		{"one pixel over", 1201, 1201, 1200, 1200},
		{"exactly 1200", 1200, 300, 1200, 300},
		{"small is not enlarged", 320, 200, 320, 200},
		{"never zero pixels", 8000, 2, 1200, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, _, m := cover(t, pngOf(t, corners(tt.w, tt.h)))
			assert.Equal(t, image.Pt(tt.wantW, tt.wantH), m.Bounds().Size())
			if tt.wantH > 1 {
				assert.Equal(t, "RGBW", quarters(m), "nothing is cropped away")
			}
		})
	}
}

func TestConvertCover_CopyIsUpright(t *testing.T) {
	_, _, m := cover(t, withExif(jpegOf(t, corners(2000, 1000)), 6))
	assert.Equal(t, image.Pt(600, 1200), m.Bounds().Size())
	assert.Equal(t, "BRWG", quarters(m))
}

func TestConvertCover_TransparencyIsWhite(t *testing.T) {
	clear := image.NewNRGBA(image.Rect(0, 0, 100, 60))
	for y := range 60 {
		for x := range 50 {
			clear.SetNRGBA(x, y, color.NRGBA{R: 200, A: 128})
		}
	}
	for name, in := range map[string][]byte{"PNG": pngOf(t, clear), "WebP": webpOf(t, clear, true)} {
		_, _, m := cover(t, in)
		r, g, b, _ := m.At(75, 30).RGBA()
		assert.True(t, r > 0xF800 && g > 0xF800 && b > 0xF800, "%s: clear is white, got %d %d %d", name, r>>8, g>>8, b>>8)
		r, g, b, _ = m.At(25, 30).RGBA()
		assert.InDelta(t, 227, float64(r>>8), 8, "%s: half red over white", name)
		assert.InDelta(t, 127, float64(g>>8), 8, name)
		assert.InDelta(t, 127, float64(b>>8), 8, name)
	}
}

// app2 is the profile the copy carries, nil when it has none.
func app2Profile(j []byte) []byte { return readJPEGHeader(j).profile }

func TestConvertCover_KeepsTheColourProfile(t *testing.T) {
	p3 := profile("Display P3")
	j := jpegOf(t, corners(100, 100))
	_, c, _ := cover(t, withSegment(j, 0xE2, append([]byte("ICC_PROFILE\x00\x01\x01"), p3...)))
	assert.Equal(t, p3, app2Profile(c.Data))

	large := make([]byte, maxProfile)
	copy(large, p3)
	_, c, _ = cover(t, withPNGChunk(pngOf(t, corners(100, 100)), "iCCP", append([]byte("P3\x00\x00"), deflate(t, large)...)))
	assert.Equal(t, large, app2Profile(c.Data), "the largest profile kept fits one segment")

	_, c, _ = cover(t, withSegment(j, 0xE2, append([]byte("ICC_PROFILE\x00\x01\x01"), profile("sRGB")...)))
	assert.Nil(t, app2Profile(c.Data))
}

// A WebP stored as it came gets a copy too.
func TestConvertCover_FinishedWebP(t *testing.T) {
	done := convert(t, withSegment(jpegOf(t, corners(1600, 800)), 0xE2, append([]byte("ICC_PROFILE\x00\x01\x01"), profile("Display P3")...)))
	out, c, m := cover(t, done)
	assert.Equal(t, done, out, "not compressed again")
	assert.Equal(t, image.Pt(1200, 600), m.Bounds().Size())
	assert.Equal(t, "RGBW", quarters(m))
	assert.Equal(t, profile("Display P3"), app2Profile(c.Data))
}

func TestConvertCover_RefusesAsConvertDoes(t *testing.T) {
	out, c, err := New().ConvertCover(context.Background(), []byte("text"))
	assert.ErrorIs(t, err, domain.ErrUnreadable)
	assert.Nil(t, out)
	assert.Nil(t, c)
}

// peak is how far the heap rose above its level before f.
func peak(f func()) int64 {
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	read := func() int64 {
		metrics.Read(sample)
		return int64(sample[0].Value.Uint64())
	}
	runtime.GC()
	before := read()
	stop, done := make(chan struct{}), make(chan int64)
	go func() {
		top := before
		for {
			select {
			case <-stop:
				done <- max(top, read())
				return
			default:
				top = max(top, read())
				time.Sleep(100 * time.Microsecond)
			}
		}
	}()
	f()
	close(stop)
	return <-done - before
}

// peak's reading counts what the collector has not taken back yet. The
// runtime takes gcstoptheworld from GODEBUG when a process starts, so the
// measuring runs in a child started with gcstoptheworld=2: its collector
// stops the program while it marks and sweeps.
const measuringChild = "WEBPCONV_MEASURING_CHILD"

// The child starts under a context that ends after childTimeout. exec kills
// the child when that context ends, and the test then fails on ctx.Err().
const childTimeout = 2 * time.Minute

// childBinary is the file the measuring child runs. In a build without the
// race detector it is this test binary. In a build with it (raceBuild),
// `go test -race=false -c` builds this package's tests into a temporary
// directory, under a context of its own that ends after childTimeout, and
// the child runs that file.
func childBinary(t *testing.T) string {
	t.Helper()
	if !raceBuild {
		return os.Args[0]
	}
	bin := filepath.Join(t.TempDir(), "webpconv.test")
	ctx, cancel := context.WithTimeout(context.Background(), childTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "go", "test", "-buildvcs=false", "-race=false", "-c", "-o", bin, ".").CombinedOutput() // #nosec G204 -- the go command; the path is under t.TempDir().
	t.Log(string(out))
	require.NoError(t, ctx.Err(), "building the measuring child was still running after %s", childTimeout)
	require.NoError(t, err)
	return bin
}

// Both conversions stay within what need() sets aside for them.
func TestConvert_PeakMemoryStaysWithinNeed(t *testing.T) {
	if os.Getenv(measuringChild) == "" {
		bin := childBinary(t)
		ctx, cancel := context.WithTimeout(context.Background(), childTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "-test.run=^TestConvert_PeakMemoryStaysWithinNeed$", "-test.v") // #nosec G204 -- what childBinary returned.
		cmd.Env = append(os.Environ(), measuringChild+"=1", "GODEBUG=gcstoptheworld=2")
		out, err := cmd.CombinedOutput()
		t.Log(string(out))
		require.NoError(t, ctx.Err(), "the measuring child was still running after %s", childTimeout)
		require.NoError(t, err)
		require.Contains(t, string(out), "--- PASS: TestConvert_PeakMemoryStaysWithinNeed")
		return
	}
	photo := func() []byte {
		m := image.NewYCbCr(image.Rect(0, 0, 7800, 5128), image.YCbCrSubsampleRatio420)
		for i := range m.Y {
			m.Y[i] = byte(i % 251)
		}
		var b bytes.Buffer
		require.NoError(t, jpeg.Encode(&b, m, &jpeg.Options{Quality: 90}))
		return b.Bytes()
	}()
	clear := func() []byte {
		m := image.NewNRGBA(image.Rect(0, 0, 1600, 1600))
		for i := range m.Pix {
			m.Pix[i] = byte(i % 253)
		}
		var b bytes.Buffer
		require.NoError(t, png.Encode(&b, m))
		return b.Bytes()
	}()
	// What Convert would store again as it is: ConvertCover unpacks it only for
	// the copy.
	finished := func() []byte {
		m := image.NewNRGBA(image.Rect(0, 0, 1600, 1600))
		for y := range 1600 {
			for x := range 1600 {
				m.SetNRGBA(x, y, color.NRGBA{uint8(x / 8), uint8(y / 8), 120, uint8((x + y) / 16)})
			}
		}
		var b bytes.Buffer
		require.NoError(t, png.Encode(&b, m))
		out, err := New().Convert(context.Background(), b.Bytes())
		require.NoError(t, err)
		src, err := inspect(out)
		require.NoError(t, err)
		require.True(t, src.finished, "the input takes the shortcut")
		return out
	}()
	old := debug.SetGCPercent(1)
	defer debug.SetGCPercent(old)
	c := New()
	for name, in := range map[string][]byte{
		"40 megapixels, turned": withExif(photo, 6), "1600 square, transparent": clear, "1600 square, finished WebP": finished,
	} {
		src, err := inspect(in)
		require.NoError(t, err)
		for kind, run := range map[string]func() error{
			"Convert": func() error { _, err := c.Convert(context.Background(), in); return err },
			"ConvertCover": func() error {
				_, copied, err := c.ConvertCover(context.Background(), in)
				assert.NotNil(t, copied)
				return err
			},
		} {
			require.NoError(t, run(), "warm-up")
			got := peak(func() { require.NoError(t, run()) })
			t.Logf("%s, %s: peak %d MiB, need %d MiB", name, kind, got>>20, src.need()>>20)
			assert.LessOrEqual(t, got, src.need(), "%s, %s", name, kind)
		}
		// make-previews reads what is stored for the same pictures.
		stored, err := c.Convert(context.Background(), in)
		require.NoError(t, err)
		of, err := inspect(stored)
		require.NoError(t, err)
		again := func() {
			_, err := c.CopyOf(context.Background(), stored)
			require.NoError(t, err)
		}
		again()
		got := peak(again)
		t.Logf("%s, CopyOf: peak %d MiB, need %d MiB", name, got>>20, of.need()>>20)
		assert.LessOrEqual(t, got, of.need(), "%s, CopyOf", name)
	}
}

// The copy made from what is stored is the copy the upload would have made of
// it, and a picture longer than what is stored is refused from its header.
func TestCopyOf(t *testing.T) {
	stored, copied, _ := cover(t, testPNG(t, 1600, 800))
	again, err := New().CopyOf(context.Background(), stored)
	require.NoError(t, err)
	assert.Equal(t, [2]int{copied.Width, copied.Height}, [2]int{again.Width, again.Height})
	assert.Equal(t, []byte{0xff, 0xd8}, again.Data[:2])

	_, err = New().CopyOf(context.Background(), testPNG(t, 1601, 2))
	assert.ErrorIs(t, err, domain.ErrTooLarge)
	_, err = New().CopyOf(context.Background(), []byte("not a picture"))
	assert.ErrorIs(t, err, domain.ErrUnreadable)
}

func testPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, width, height))))
	return b.Bytes()
}
