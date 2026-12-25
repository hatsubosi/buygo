package webpconv

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"slices"
)

// The readers below only look for what Convert needs and stop quietly at
// anything odd: whether a file is a picture is for its decoder to say.

type jpegHeader struct {
	exif, profile []byte
	bitsPerPixel  int
}

// readJPEGHeader reads the segments before the pixels.
func readJPEGHeader(file []byte) jpegHeader {
	h := jpegHeader{bitsPerPixel: mostJPEGBits}
	parts := map[byte][]byte{}
	for rest := file[2:]; len(rest) >= 4 && rest[0] == 0xFF; {
		marker := rest[1]
		if marker == 0xFF { // padding
			rest = rest[1:]
			continue
		}
		size := int(binary.BigEndian.Uint16(rest[2:]))
		if marker == 0xDA || size < 2 || len(rest) < 2+size {
			break
		}
		data := rest[4 : 2+size]
		rest = rest[2+size:]
		switch {
		case marker >= 0xC0 && marker <= 0xC2:
			h.bitsPerPixel = jpegBitsPerPixel(data, marker == 0xC2)
		case marker == 0xE1 && h.exif == nil:
			if t, ok := bytes.CutPrefix(data, []byte("Exif\x00\x00")); ok {
				h.exif = t
			}
		case marker == 0xE2:
			if p, ok := bytes.CutPrefix(data, []byte("ICC_PROFILE\x00")); ok && len(p) > 2 {
				parts[p[0]] = p[2:]
			}
		}
	}
	for i := byte(1); len(parts[i]) > 0; i++ {
		h.profile = append(h.profile, parts[i]...)
	}
	return h
}

// mostJPEGBits is four full-size channels in a progressive file.
const mostJPEGBits = 160

// jpegBitsPerPixel is a frame's memory: a byte for each sample, and for a
// progressive picture four more, as the whole is kept until its last pass.
func jpegBitsPerPixel(frame []byte, progressive bool) int {
	if len(frame) < 6 || len(frame) < 6+3*int(frame[5]) {
		return mostJPEGBits
	}
	samples, widest, tallest := 0, 0, 0
	for i := range int(frame[5]) {
		s := frame[7+3*i]
		across, down := int(s>>4), int(s&15)
		samples += across * down
		widest, tallest = max(widest, across), max(tallest, down)
	}
	if samples == 0 {
		return mostJPEGBits
	}
	bits := (8*samples + widest*tallest - 1) / (widest * tallest)
	if progressive {
		bits *= 5
	}
	return bits
}

// readPNGHeader reads the chunks beside the pixels, some of which may follow
// them.
func readPNGHeader(file []byte) (exif, profile []byte) {
	for rest := file[8:]; len(rest) >= 12; {
		size := int(binary.BigEndian.Uint32(rest))
		if size > len(rest)-12 {
			return exif, profile
		}
		data := rest[8 : 8+size]
		switch string(rest[4:8]) {
		case "eXIf":
			exif = data
		case "iCCP":
			// name, 0, compression method, the compressed profile
			if i := bytes.IndexByte(data, 0); i >= 0 && len(data) > i+2 {
				if z, err := zlib.NewReader(bytes.NewReader(data[i+2:])); err == nil {
					if p, err := io.ReadAll(io.LimitReader(z, maxProfile+1)); err == nil {
						profile = p
					}
				}
			}
		}
		rest = rest[12+size:]
	}
	return exif, profile
}

// pngBitsPerPixel is what the decoder uses at most, from the header chunk's
// depth and whether the picture is interlaced: such a file comes in seven
// passes, each unpacked on its own before it is copied into the whole, and
// the last pass is half the picture. The decoder has already accepted the
// header.
func pngBitsPerPixel(file []byte) int {
	bits := 32
	if depth := file[24]; depth == 16 {
		bits = 64
	}
	if interlaced := file[28] != 0; interlaced {
		bits += bits / 2
	}
	return bits
}

type webpHeader struct {
	exif, profile []byte
	// plain: a lossy picture stored exactly as container or the encoder would.
	plain bool
}

// readWebPHeader reads the chunks of a picture of this size. For plain the
// whole file must be what those chunks give when put together again, so there
// is no room for metadata, a second picture or bytes in between. Bytes hidden
// inside the compressed picture itself cannot be told from it and stay.
func readWebPHeader(file []byte, width, height int) webpHeader {
	chunks, err := webpChunks(file)
	if err != nil {
		return webpHeader{}
	}
	var h webpHeader
	var alpha, picture []chunk
	for _, c := range chunks {
		switch c.id {
		case "VP8 ":
			picture = []chunk{c}
		case "ALPH":
			alpha = []chunk{c}
		case "ICCP":
			h.profile = c.data
		case "EXIF":
			h.exif = bytes.TrimPrefix(c.data, []byte("Exif\x00\x00"))
		}
	}
	if picture == nil || (h.profile != nil && usableProfile(h.profile) == nil) {
		return h
	}
	if len(chunks) == 1 {
		h.plain = bytes.Equal(file, riff(picture))
	} else {
		h.plain = bytes.Equal(file, container(width, height, alpha != nil, h.profile, append(alpha, picture...)))
	}
	return h
}

// chunk is one part of a WebP file.
type chunk struct {
	id   string
	data []byte
}

// webpChunks splits a WebP file; bytes left over are an error.
func webpChunks(file []byte) ([]chunk, error) {
	bad := errors.New("webp: broken container")
	if len(file) < 12 || int64(binary.LittleEndian.Uint32(file[4:])) != int64(len(file))-8 {
		return nil, bad
	}
	var out []chunk
	for rest := file[12:]; len(rest) > 0; {
		if len(rest) < 8 {
			return nil, bad
		}
		size := int64(binary.LittleEndian.Uint32(rest[4:]))
		padded := size + size%2
		if padded > int64(len(rest)-8) {
			return nil, bad
		}
		out = append(out, chunk{string(rest[:4]), rest[8 : 8+size]})
		rest = rest[8+padded:]
	}
	return out, nil
}

// container is a WebP file with a colour profile around an encoded picture's
// chunks.
func container(width, height int, alpha bool, profile []byte, chunks []chunk) []byte {
	const flagProfile, flagAlpha = 0x20, 0x10
	head := make([]byte, 10)
	if profile != nil {
		head[0] |= flagProfile
	}
	if alpha {
		head[0] |= flagAlpha
	}
	// #nosec G115 -- the three low bytes are what is wanted.
	put24 := func(b []byte, v int) { b[0], b[1], b[2] = byte(v), byte(v>>8), byte(v>>16) }
	put24(head[4:], width-1)
	put24(head[7:], height-1)
	all := []chunk{{"VP8X", head}}
	if profile != nil {
		all = append(all, chunk{"ICCP", profile})
	}
	all = append(all, slices.DeleteFunc(chunks, func(c chunk) bool { return c.id == "VP8X" })...)

	return riff(all)
}

func riff(chunks []chunk) []byte {
	out := []byte("RIFF\x00\x00\x00\x00WEBP")
	for _, c := range chunks {
		out = append(out, c.id...)
		out = binary.LittleEndian.AppendUint32(out, uint32(len(c.data))) // #nosec G115 -- at most a few MiB.
		out = append(out, c.data...)
		if len(c.data)%2 == 1 {
			out = append(out, 0)
		}
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8)) // #nosec G115 -- at most a few MiB.
	return out
}

// orientation reads an EXIF block's orientation, 1 (upright) when it has none
// that makes sense.
func orientation(exif []byte) int {
	if len(exif) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.LittleEndian
	if string(exif[:2]) == "MM" {
		order = binary.BigEndian
	}
	at := int64(order.Uint32(exif[4:]))
	if at+2 > int64(len(exif)) {
		return 1
	}
	entries := exif[at+2:]
	for range order.Uint16(exif[at:]) {
		if len(entries) < 12 {
			break
		}
		if order.Uint16(entries) == 0x0112 {
			if o := int(order.Uint16(entries[8:])); o >= 1 && o <= 8 {
				return o
			}
			break
		}
		entries = entries[12:]
	}
	return 1
}

// withProfile puts a colour profile into a JPEG, as one APP2 segment right
// after the start marker; a profile of at most maxProfile fits one. A nil
// profile leaves the file as it is.
func withProfile(jpg, profile []byte) []byte {
	if profile == nil {
		return jpg
	}
	const head = "ICC_PROFILE\x00\x01\x01" // part 1 of 1
	out := append(make([]byte, 0, len(jpg)+len(profile)+4+len(head)), jpg[:2]...)
	out = append(out, 0xFF, 0xE2)
	out = binary.BigEndian.AppendUint16(out, uint16(2+len(head)+len(profile))) // #nosec G115 -- at most maxProfile and a few bytes.
	out = append(append(out, head...), profile...)
	return append(out, jpg[2:]...)
}

// maxProfile is the largest colour profile kept; a camera's or screen's is a
// few KB.
const maxProfile = 32 << 10

// usableProfile is p when the picture needs it to look right: an RGB profile
// that is not sRGB, which browsers assume without one. Otherwise nil.
func usableProfile(p []byte) []byte {
	if len(p) < 128 || len(p) > maxProfile || string(p[16:20]) != "RGB " || string(p[36:40]) != "acsp" ||
		bytes.Contains(p, []byte("sRGB")) {
		return nil
	}
	return p
}
