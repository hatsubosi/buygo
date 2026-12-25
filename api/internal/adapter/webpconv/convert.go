// Package webpconv turns an uploaded picture into the WebP the site shows
// (A-16b), in pure Go.
package webpconv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"log/slog"

	"github.com/kolesa-team/go-webp/v2/decoder"
	"github.com/kolesa-team/go-webp/v2/encoder"
	"golang.org/x/image/draw"
	"golang.org/x/sync/semaphore"

	domain "github.com/hatsubosi/buygo/api/internal/domain/image"
)

const (
	// maxLongEdge is the same in the browser (shrink-image.ts).
	maxLongEdge = 1600
	// quality was picked by looking at photos and at packaging with small
	// print.
	quality = 85
	// maxCopyEdge and copyQuality are those of the JPEG copy of a cover.
	maxCopyEdge = 1200
	copyQuality = 85
	// maxKept is the largest finished WebP stored without compressing it
	// again.
	maxKept = 1 << 20

	// memoryBudget is how much memory conversions may take in all. Those that
	// do not fit wait for others to finish; one that never fits is refused.
	memoryBudget = 240 << 20
	// scratch is what a conversion takes besides the unpacked picture, at
	// most (measured), so four run at a time.
	scratch = 60 << 20
	// perEdgePixel is what scaling takes for each pixel of the long edge:
	// draw keeps 16 bytes of weights for every source pixel a result pixel is
	// made from, four of them when shrinking, and 32 bytes for each pixel of
	// one column (shrink). Next to nothing for a photo, 3.7 GB for a strip one
	// pixel wide and 39 million tall.
	perEdgePixel = 4*16 + 32
)

// Converter is a domain.Converter. Use one for the whole process: it is what
// keeps conversions at the same moment within the memory budget.
type Converter struct {
	memory *semaphore.Weighted
}

var _ domain.Converter = (*Converter)(nil)

// New creates a Converter with nothing running.
func New() *Converter {
	return &Converter{memory: semaphore.NewWeighted(memoryBudget)}
}

// Convert implements domain.Converter. The size is read from the header and
// checked before any pixel is unpacked. A lossy WebP that already is what
// would be stored is returned as it is, so it does not lose quality again.
func (c *Converter) Convert(ctx context.Context, file []byte) ([]byte, error) {
	webp, _, err := c.convert(ctx, file, false)
	return webp, err
}

// ConvertCover implements domain.Converter. The copy is made after the WebP
// is encoded, within the same share of the memory budget.
func (c *Converter) ConvertCover(ctx context.Context, file []byte) ([]byte, *domain.Copy, error) {
	return c.convert(ctx, file, true)
}

// CopyOf makes the JPEG copy of a cover from the picture stored for it, for
// admin make-previews. The size is read from the header first: a long edge
// over maxLongEdge is not one this converter stores, and is refused as too
// large.
func (c *Converter) CopyOf(ctx context.Context, stored []byte) (*domain.Copy, error) {
	src, err := inspect(stored)
	if err != nil {
		return nil, err
	}
	if src.width <= 0 || src.height <= 0 {
		return nil, domain.ErrUnreadable
	}
	if max(src.width, src.height) > maxLongEdge {
		return nil, domain.ErrTooLarge
	}
	need := src.need()
	if need > memoryBudget {
		return nil, domain.ErrTooLarge
	}
	if err := c.memory.Acquire(ctx, need); err != nil {
		return nil, err
	}
	defer c.memory.Release(need)
	m, err := src.decode()
	if err != nil {
		return nil, unreadable(err)
	}
	if m.Bounds().Size() != image.Pt(src.width, src.height) {
		return nil, unreadable(fmt.Errorf("header says %dx%d, pixels are %v", src.width, src.height, m.Bounds().Size()))
	}
	copied := makeCopy(turn(shrink(m, maxLongEdge), src.orientation), src.profile)
	if copied == nil {
		return nil, errors.New("image: the JPEG copy could not be made")
	}
	return copied, nil
}

func (c *Converter) convert(ctx context.Context, file []byte, cover bool) ([]byte, *domain.Copy, error) {
	src, err := inspect(file)
	if err != nil {
		return nil, nil, err
	}
	if src.width <= 0 || src.height <= 0 {
		return nil, nil, domain.ErrUnreadable
	}
	if src.width > domain.MaxPixels/src.height {
		return nil, nil, domain.ErrTooLarge
	}
	need := src.need()
	if need > memoryBudget {
		return nil, nil, domain.ErrTooLarge
	}
	if err := c.memory.Acquire(ctx, need); err != nil {
		return nil, nil, err
	}
	defer c.memory.Release(need)

	// From here on the work is done whatever comes of it.
	m, err := src.decode()
	if err != nil {
		return nil, nil, unpacked(unreadable(err))
	}
	// The header's size is what the limits were checked against.
	if m.Bounds().Size() != image.Pt(src.width, src.height) {
		return nil, nil, unpacked(unreadable(fmt.Errorf("header says %dx%d, pixels are %v", src.width, src.height, m.Bounds().Size())))
	}
	if src.finished {
		if !cover {
			return file, nil, nil
		}
		return file, makeCopy(shrink(m, maxLongEdge), src.profile), nil
	}
	small := turn(shrink(m, maxLongEdge), src.orientation)
	out, err := encode(ctx, small, src.profile)
	if err != nil {
		return nil, nil, unpacked(err)
	}
	if !cover {
		return out, nil, nil
	}
	return out, makeCopy(small, src.profile), nil
}

func unpacked(cause error) error {
	return fmt.Errorf("%w: %w", domain.ErrUnpacked, cause)
}

func unreadable(cause error) error {
	return fmt.Errorf("%w: %w", domain.ErrUnreadable, cause)
}

// source is what a file's header says.
type source struct {
	width, height int
	// bitsPerPixel is how much memory unpacking takes.
	bitsPerPixel int
	orientation  int    // EXIF, 1 to 8
	profile      []byte // ICC, nil for sRGB
	finished     bool   // already what Convert would store
	decode       func() (image.Image, error)
}

// need is the memory converting takes at most: the unpacked picture, what
// every conversion takes besides, and what grows with the picture's edges
// and not its area, which is the two rows a decoder keeps of its own and
// what scaling the long edge takes.
func (s *source) need() int64 {
	w, h := int64(s.width), int64(s.height)
	rows := 2 * w * int64((s.bitsPerPixel+7)/8)
	return w*h*int64(s.bitsPerPixel)/8 + scratch + rows + perEdgePixel*max(w, h)
}

func inspect(file []byte) (*source, error) {
	switch {
	case bytes.HasPrefix(file, []byte("\xFF\xD8\xFF")):
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(file))
		if err != nil {
			return nil, unreadable(err)
		}
		h := readJPEGHeader(file)
		return &source{
			width: cfg.Width, height: cfg.Height, bitsPerPixel: h.bitsPerPixel,
			orientation: orientation(h.exif), profile: usableProfile(h.profile),
			decode: func() (image.Image, error) { return jpeg.Decode(bytes.NewReader(file)) },
		}, nil
	case bytes.HasPrefix(file, []byte("\x89PNG\r\n\x1a\n")):
		cfg, err := png.DecodeConfig(bytes.NewReader(file))
		if err != nil {
			return nil, unreadable(err)
		}
		exif, profile := readPNGHeader(file)
		return &source{
			width: cfg.Width, height: cfg.Height, bitsPerPixel: pngBitsPerPixel(file),
			orientation: orientation(exif), profile: usableProfile(profile),
			decode: func() (image.Image, error) { return png.Decode(bytes.NewReader(file)) },
		}, nil
	case len(file) >= 12 && string(file[:4]) == "RIFF" && string(file[8:12]) == "WEBP":
		d, err := decoder.NewDecoderBytes(file, &decoder.Options{})
		if err != nil {
			return nil, unreadable(err)
		}
		f := d.GetFeatures()
		h := readWebPHeader(file, f.Width, f.Height)
		return &source{
			width: f.Width, height: f.Height, bitsPerPixel: 32,
			orientation: orientation(h.exif), profile: usableProfile(h.profile),
			finished: h.plain && len(file) <= maxKept && max(f.Width, f.Height) <= maxLongEdge,
			decode:   d.Decode,
		}, nil
	}
	return nil, domain.ErrUnreadable
}

const (
	// strip is how many rows or columns shrink works on at once.
	strip = 64
	// stripMemory is what the scaler may keep for a strip of columns; a tall
	// picture gets narrower strips, down to one column.
	stripMemory = 16 << 20
)

// shrink returns m with its long edge at most longEdge. It scales first
// the width and then the height, a strip at a time: draw's scaler keeps 32
// bytes for each pixel of the result's width and the source's height, 300 MB
// for a 36-megapixel photo.
func shrink(m image.Image, longEdge int) *image.RGBA {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	if long := max(w, h); long > longEdge {
		w, h = max(1, (w*longEdge+long/2)/long), max(1, (h*longEdge+long/2)/long)
	}
	if w == b.Dx() && h == b.Dy() {
		out := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(out, out.Bounds(), m, b.Min, draw.Src)
		return out
	}
	narrow := image.NewRGBA(image.Rect(0, 0, w, b.Dy()))
	for y := 0; y < b.Dy(); y += strip {
		end := min(y+strip, b.Dy())
		draw.CatmullRom.Scale(narrow, image.Rect(0, y, w, end),
			m, image.Rect(b.Min.X, b.Min.Y+y, b.Max.X, b.Min.Y+end), draw.Src, nil)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	columns := min(strip, max(1, stripMemory/(32*b.Dy())))
	for x := 0; x < w; x += columns {
		end := min(x+columns, w)
		draw.CatmullRom.Scale(out, image.Rect(x, 0, end, h), narrow, image.Rect(x, 0, end, b.Dy()), draw.Src, nil)
	}
	return out
}

// makeCopy gives the JPEG copy of the upright picture m, nil when it could
// not be encoded. It writes over m's pixels, so m is of no other use after.
func makeCopy(m *image.RGBA, profile []byte) *domain.Copy {
	if max(m.Rect.Dx(), m.Rect.Dy()) > maxCopyEdge {
		m = shrink(m, maxCopyEdge)
	}
	// JPEG has no transparency. The pixels are alpha-premultiplied, so what
	// white adds to each channel is what the alpha lacks.
	for i := 0; i < len(m.Pix); i += 4 {
		if a := m.Pix[i+3]; a != 0xFF {
			rest := 0xFF - a
			m.Pix[i] += rest
			m.Pix[i+1] += rest
			m.Pix[i+2] += rest
			m.Pix[i+3] = 0xFF
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, m, &jpeg.Options{Quality: copyQuality}); err != nil {
		slog.Warn("The JPEG copy of a cover was not made", "error", err)
		return nil
	}
	return &domain.Copy{Data: withProfile(out.Bytes(), profile), Width: m.Rect.Dx(), Height: m.Rect.Dy()}
}

// turn applies an EXIF orientation.
func turn(m *image.RGBA, orientation int) *image.RGBA {
	if orientation == 1 {
		return m
	}
	w, h := m.Rect.Dx(), m.Rect.Dy()
	outW, outH := w, h
	if orientation >= 5 {
		outW, outH = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, outW, outH))
	for y := range h {
		for x := range w {
			var tx, ty int
			switch orientation {
			case 2:
				tx, ty = w-1-x, y
			case 3:
				tx, ty = w-1-x, h-1-y
			case 4:
				tx, ty = x, h-1-y
			case 5:
				tx, ty = y, x
			case 6:
				tx, ty = h-1-y, x
			case 7:
				tx, ty = h-1-y, w-1-x
			case 8:
				tx, ty = y, w-1-x
			}
			from, to := m.PixOffset(x, y), out.PixOffset(tx, ty)
			copy(out.Pix[to:to+4], m.Pix[from:from+4])
		}
	}
	return out
}

func encode(ctx context.Context, m *image.RGBA, profile []byte) ([]byte, error) {
	opts, err := encoder.NewLossyEncoderOptions(encoder.PresetDefault, quality)
	if err != nil {
		return nil, fmt.Errorf("webp options: %w", err)
	}
	e, err := encoder.NewEncoder(m, opts)
	if err != nil {
		return nil, fmt.Errorf("webp encoder: %w", err)
	}
	defer e.Release()
	var out bytes.Buffer
	if err := e.EncodeContext(ctx, &out); err != nil {
		return nil, fmt.Errorf("webp encode: %w", err)
	}
	if profile == nil {
		return out.Bytes(), nil
	}
	chunks, err := webpChunks(out.Bytes())
	if err != nil {
		return nil, err
	}
	return container(m.Rect.Dx(), m.Rect.Dy(), !m.Opaque(), profile, chunks), nil
}
