package artembed

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png" // register the PNG decoder
	"math"
)

const (
	defaultMaxSide = 600
	jpegQuality    = 88
	maxPixels      = 120_000_000 // refuse decompression bombs
)

var pngSig = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// InspectImage classifies image bytes. Progressive detection scans the JPEG
// marker stream for SOF2 / SOF10 (and the differential variants SOF6 / SOF14),
// because image.DecodeConfig does not report it; PNG interlacing is byte 12 of
// the IHDR chunk data. It never panics.
func InspectImage(b []byte) ArtInfo {
	a := ArtInfo{Bytes: len(b)}
	if len(b) == 0 {
		return a
	}
	a.Present = true
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		a.Format = "jpeg"
		scanJPEG(b, &a)
	case bytes.HasPrefix(b, pngSig):
		a.Format = "png"
		if len(b) >= 24 && string(b[12:16]) == "IHDR" {
			a.Width = int(binary.BigEndian.Uint32(b[16:20]))
			a.Height = int(binary.BigEndian.Uint32(b[20:24]))
			if len(b) >= 29 && b[28] == 1 {
				a.Progressive = true
			}
		}
	default:
		a.Format = "other"
	}
	return a
}

func isSOF(m byte) bool {
	return m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC
}

func scanJPEG(b []byte, a *ArtInfo) {
	i := 2
	for i+1 < len(b) {
		if b[i] != 0xFF {
			i++
			continue
		}
		for i < len(b) && b[i] == 0xFF {
			i++
		}
		if i >= len(b) {
			return
		}
		m := b[i]
		i++
		switch {
		case m == 0x00 || m == 0x01 || (m >= 0xD0 && m <= 0xD8):
			continue
		case m == 0xD9:
			return
		}
		if i+2 > len(b) {
			return
		}
		l := int(b[i])<<8 | int(b[i+1])
		if l < 2 {
			return
		}
		if isSOF(m) {
			if l >= 8 && i+7 <= len(b) {
				a.Height = int(b[i+3])<<8 | int(b[i+4])
				a.Width = int(b[i+5])<<8 | int(b[i+6])
			}
			a.Progressive = m == 0xC2 || m == 0xC6 || m == 0xCA || m == 0xCE
			return
		}
		if m == 0xDA { // start of scan before any frame header: invalid
			return
		}
		i += l
	}
}

// PrepareJPEG turns img (JPEG or PNG) into a baseline JPEG whose longest side
// is at most max pixels (600 when max <= 0). A baseline JPEG that is already
// small enough is returned unchanged with reencoded=false. Otherwise the image
// is decoded, flattened over white if it has alpha, shrunk with an area
// average (never enlarged) and encoded with the standard library's baseline
// JPEG encoder at quality 88.
func PrepareJPEG(img []byte, max int) (out []byte, reencoded bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, reencoded, err = nil, false, fmt.Errorf("artembed: image decode failed: %v", r)
		}
	}()
	if max <= 0 {
		max = defaultMaxSide
	}
	if len(img) == 0 {
		return nil, false, errors.New("artembed: empty image")
	}
	info := InspectImage(img)
	if info.Format != "jpeg" && info.Format != "png" {
		return nil, false, errors.New("artembed: image is neither JPEG nor PNG")
	}
	cfg, _, cerr := image.DecodeConfig(bytes.NewReader(img))
	if cerr != nil {
		return nil, false, fmt.Errorf("artembed: unreadable image: %w", cerr)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, false, errors.New("artembed: image has no size")
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, false, errors.New("artembed: image is too large")
	}
	if info.Format == "jpeg" && !info.Progressive && cfg.Width <= max && cfg.Height <= max {
		return img, false, nil
	}
	src, _, derr := image.Decode(bytes.NewReader(img))
	if derr != nil {
		return nil, false, fmt.Errorf("artembed: unreadable image: %w", derr)
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	// Flatten over white into an opaque RGBA.
	flat := image.NewRGBA(image.Rect(0, 0, sw, sh))
	for i := range flat.Pix {
		flat.Pix[i] = 0xFF
	}
	draw.Draw(flat, flat.Bounds(), src, b.Min, draw.Over)

	dw, dh := sw, sh
	if sw > max || sh > max {
		if sw >= sh {
			dw = max
			dh = int(math.Round(float64(sh) * float64(max) / float64(sw)))
		} else {
			dh = max
			dw = int(math.Round(float64(sw) * float64(max) / float64(sh)))
		}
		if dw < 1 {
			dw = 1
		}
		if dh < 1 {
			dh = 1
		}
	}
	var res image.Image = flat
	if dw != sw || dh != sh {
		res = resizeArea(flat, dw, dh)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, res, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, false, fmt.Errorf("artembed: jpeg encode: %w", err)
	}
	outInfo := InspectImage(buf.Bytes())
	if outInfo.Format != "jpeg" || outInfo.Progressive || outInfo.Width != dw || outInfo.Height != dh {
		return nil, false, errors.New("artembed: re-encoded image failed verification")
	}
	return buf.Bytes(), true, nil
}

type axisWeight struct {
	first int
	w     []float64
}

func axisWeights(srcN, dstN int) []axisWeight {
	out := make([]axisWeight, dstN)
	scale := float64(srcN) / float64(dstN)
	for d := 0; d < dstN; d++ {
		lo := float64(d) * scale
		hi := float64(d+1) * scale
		i0 := int(math.Floor(lo))
		i1 := int(math.Ceil(hi))
		if i1 > srcN {
			i1 = srcN
		}
		if i0 >= i1 {
			i0 = i1 - 1
		}
		ws := make([]float64, i1-i0)
		var sum float64
		for i := i0; i < i1; i++ {
			w := math.Min(float64(i+1), hi) - math.Max(float64(i), lo)
			if w < 0 {
				w = 0
			}
			ws[i-i0] = w
			sum += w
		}
		if sum == 0 {
			ws[0], sum = 1, 1
		}
		for k := range ws {
			ws[k] /= sum
		}
		out[d] = axisWeight{first: i0, w: ws}
	}
	return out
}

// resizeArea shrinks an opaque RGBA image by exact area averaging.
func resizeArea(src *image.RGBA, dw, dh int) *image.RGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	xw := axisWeights(sw, dw)
	yw := axisWeights(sh, dh)
	// Horizontal pass into float rows: tmp[y][dx*3+c].
	tmp := make([]float32, sh*dw*3)
	for y := 0; y < sh; y++ {
		row := src.Pix[y*src.Stride:]
		for dx := 0; dx < dw; dx++ {
			var r, g, b float64
			aw := xw[dx]
			for k, w := range aw.w {
				p := (aw.first + k) * 4
				r += w * float64(row[p])
				g += w * float64(row[p+1])
				b += w * float64(row[p+2])
			}
			o := (y*dw + dx) * 3
			tmp[o], tmp[o+1], tmp[o+2] = float32(r), float32(g), float32(b)
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for dy := 0; dy < dh; dy++ {
		aw := yw[dy]
		for dx := 0; dx < dw; dx++ {
			var r, g, b float64
			for k, w := range aw.w {
				o := ((aw.first+k)*dw + dx) * 3
				r += w * float64(tmp[o])
				g += w * float64(tmp[o+1])
				b += w * float64(tmp[o+2])
			}
			p := dy*dst.Stride + dx*4
			dst.Pix[p] = uint8(clamp255(r))
			dst.Pix[p+1] = uint8(clamp255(g))
			dst.Pix[p+2] = uint8(clamp255(b))
			dst.Pix[p+3] = 0xFF
		}
	}
	return dst
}

func clamp255(v float64) float64 {
	v = math.Round(v)
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}
