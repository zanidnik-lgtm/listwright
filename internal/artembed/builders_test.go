package artembed

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// ---- images -------------------------------------------------------------

func gradient(w, h int) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetNRGBA(x, y, color.NRGBA{uint8(x * 255 / w), uint8(y * 255 / h), 128, 255})
		}
	}
	return im
}

func baselineJPEG(t testing.TB, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, gradient(w, h), &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// fakeProgressive is a marker-level SOF2 stream: enough for InspectImage, not
// decodable.
func fakeProgressive() []byte {
	b := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 16, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0}
	b = append(b, 0xFF, 0xC2, 0, 17, 8, 0, 0x20, 0, 0x30, 3, 1, 0x22, 0, 2, 0x11, 1, 3, 0x11, 1)
	b = append(b, 0xFF, 0xDA, 0, 12, 3, 1, 0, 2, 0x11, 3, 0x11, 0, 63, 0, 0x12, 0x34, 0xFF, 0xD9)
	return b
}

func pngBytes(t testing.TB, w, h int, alpha bool) []byte {
	t.Helper()
	im := gradient(w, h)
	if alpha {
		for i := 3; i < len(im.Pix); i += 4 {
			im.Pix[i] = 100
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func interlacedPNG(t testing.TB) []byte {
	b := pngBytes(t, 8, 8, false)
	b[28] = 1 // IHDR interlace method (CRC is not checked by InspectImage)
	return b
}

// ---- files on disk ------------------------------------------------------

func write(t testing.TB, dir, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func hash(b []byte) [32]byte { return sha256.Sum256(b) }

func be32b(v int) []byte { return binary.BigEndian.AppendUint32(nil, uint32(v)) }
func le32b(v int) []byte { return binary.LittleEndian.AppendUint32(nil, uint32(v)) }

func fakeAudio(seed int64, n int) []byte {
	r := rand.New(rand.NewSource(seed))
	b := make([]byte, n)
	r.Read(b)
	copy(b, []byte{0xFF, 0xFB, 0x90, 0x00})
	return b
}

// ---- FLAC ---------------------------------------------------------------

type flacOpts struct {
	pics    [][]byte // picture block bodies, in order, placed after the vorbis comment
	padding int      // -1 = no padding block
	audio   []byte
	prefix  []byte
}

func vorbisBody(title, artist, album string) []byte {
	var b bytes.Buffer
	vendor := "test"
	b.Write(le32b(len(vendor)))
	b.WriteString(vendor)
	cs := []string{"TITLE=" + title, "ARTIST=" + artist, "ALBUM=" + album}
	b.Write(le32b(len(cs)))
	for _, c := range cs {
		b.Write(le32b(len(c)))
		b.WriteString(c)
	}
	return b.Bytes()
}

func flacPicBody(typ int, data []byte) []byte {
	var b bytes.Buffer
	mime := "image/jpeg"
	b.Write(be32b(typ))
	b.Write(be32b(len(mime)))
	b.WriteString(mime)
	b.Write(be32b(3))
	b.WriteString("abc")
	b.Write(be32b(10))
	b.Write(be32b(10))
	b.Write(be32b(24))
	b.Write(be32b(0))
	b.Write(be32b(len(data)))
	b.Write(data)
	return b.Bytes()
}

func buildFLAC(o flacOpts) []byte {
	type blk struct {
		typ  byte
		body []byte
	}
	blocks := []blk{{0, bytes.Repeat([]byte{0x11}, 34)}, {4, vorbisBody("Flac Title", "Flac Artist", "Flac Album")}}
	for _, p := range o.pics {
		blocks = append(blocks, blk{6, p})
	}
	if o.padding >= 0 {
		blocks = append(blocks, blk{1, make([]byte, o.padding)})
	}
	var b bytes.Buffer
	b.Write(o.prefix)
	b.WriteString("fLaC")
	for i, bl := range blocks {
		h := bl.typ
		if i == len(blocks)-1 {
			h |= 0x80
		}
		b.Write([]byte{h, byte(len(bl.body) >> 16), byte(len(bl.body) >> 8), byte(len(bl.body))})
		b.Write(bl.body)
	}
	b.Write(o.audio)
	return b.Bytes()
}

// ---- MP3 ----------------------------------------------------------------

func id3Text(ver byte, id, text string) []byte {
	return id3RawFrame(ver, id, append([]byte{0}, text...), 0)
}

func id3APIC(ver byte, typ byte, data []byte, flags uint16) []byte {
	var p bytes.Buffer
	if ver == 2 {
		p.Write([]byte{0, 'J', 'P', 'G', typ, 0})
	} else {
		p.Write([]byte{0})
		p.WriteString("image/jpeg\x00")
		p.Write([]byte{typ, 0})
	}
	p.Write(data)
	id := "APIC"
	if ver == 2 {
		id = "PIC"
	}
	return id3RawFrame(ver, id, p.Bytes(), flags)
}

func id3RawFrame(ver byte, id string, payload []byte, flags uint16) []byte {
	var b bytes.Buffer
	b.WriteString(id)
	n := len(payload)
	switch ver {
	case 2:
		b.Write([]byte{byte(n >> 16), byte(n >> 8), byte(n)})
	case 3:
		b.Write(be32b(n))
		b.Write([]byte{byte(flags >> 8), byte(flags)})
	default:
		b.Write(syncsafeEncode(n))
		b.Write([]byte{byte(flags >> 8), byte(flags)})
	}
	b.Write(payload)
	return b.Bytes()
}

type id3Opts struct {
	ver    byte
	frames [][]byte
	pad    int
	ext    bool
	footer bool
	unsync bool // tag-level unsync flag; for v2.2/v2.3 the body is unsynchronised
}

func buildID3(o id3Opts) []byte {
	var body bytes.Buffer
	flags := byte(0)
	if o.ext {
		flags |= 0x40
		if o.ver == 3 {
			body.Write([]byte{0, 0, 0, 6, 0, 0, 0, 0, 0, 0})
		} else {
			body.Write([]byte{0, 0, 0, 6, 1, 0})
		}
	}
	for _, f := range o.frames {
		body.Write(f)
	}
	body.Write(make([]byte, o.pad))
	bb := body.Bytes()
	if o.unsync {
		flags |= 0x80
		if o.ver < 4 {
			bb = unsync(bb)
		}
	}
	if o.footer {
		flags |= 0x10
	}
	var out bytes.Buffer
	out.WriteString("ID3")
	out.Write([]byte{o.ver, 0, flags})
	out.Write(syncsafeEncode(len(bb)))
	out.Write(bb)
	if o.footer {
		out.WriteString("3DI")
		out.Write([]byte{o.ver, 0, flags})
		out.Write(syncsafeEncode(len(bb)))
	}
	return out.Bytes()
}

func mp3Audio(seed int64) []byte {
	a := fakeAudio(seed, 3000)
	v1 := make([]byte, 128)
	copy(v1, "TAG")
	return append(a, v1...)
}

// ---- M4A ----------------------------------------------------------------

func tbox(typ string, parts ...[]byte) []byte {
	var body []byte
	for _, p := range parts {
		body = append(body, p...)
	}
	return append(append(be32b(8+len(body)), typ...), body...)
}

func mp4Item(name, text string) []byte {
	return tbox(name, tbox("data", []byte{0, 0, 0, 1, 0, 0, 0, 0}, []byte(text)))
}

var (
	chunkA = append([]byte("CHUNK-A-"), bytes.Repeat([]byte{0xA1}, 40)...)
	chunkB = append([]byte("CHUNK-B-"), bytes.Repeat([]byte{0xB2}, 56)...)
)

type m4aOpts struct {
	moovFirst     bool
	tables        string // "stco", "co64" or "both"
	covr          []byte // image bytes of an existing covr, nil = none
	noUdta        bool
	freeInMeta    int // size of a free box after ilst inside meta, 0 = none
	freeAfterMoov int // size of a top-level free box right after moov, 0 = none
	moof          bool
	noMoov        bool
	qtUdtaTrailer bool
}

func chunkTableBox(kind string, offs ...int64) []byte {
	p := []byte{0, 0, 0, 0}
	p = append(p, be32b(len(offs))...)
	for _, o := range offs {
		if kind == "co64" {
			p = binary.BigEndian.AppendUint64(p, uint64(o))
		} else {
			p = binary.BigEndian.AppendUint32(p, uint32(o))
		}
	}
	return tbox(kind, p)
}

func trakBox(kind string, offs ...int64) []byte {
	stbl := tbox("stbl", tbox("stsd", make([]byte, 8)), chunkTableBox(kind, offs...))
	return tbox("trak", tbox("tkhd", make([]byte, 84)), tbox("mdia", tbox("mdhd", make([]byte, 24)), tbox("minf", stbl)))
}

func buildMoov(o m4aOpts, base int64) []byte {
	a, b := base, base+int64(len(chunkA))
	var traks [][]byte
	switch o.tables {
	case "co64":
		traks = append(traks, trakBox("co64", a, b))
	case "both":
		traks = append(traks, trakBox("stco", a), trakBox("co64", b))
	default:
		traks = append(traks, trakBox("stco", a, b))
	}
	parts := [][]byte{tbox("mvhd", make([]byte, 100))}
	parts = append(parts, traks...)
	if !o.noUdta {
		items := mp4Item("\xa9nam", "M4A Title")
		items = append(items, mp4Item("\xa9ART", "M4A Artist")...)
		items = append(items, mp4Item("\xa9alb", "M4A Album")...)
		if o.covr != nil {
			items = append(items, tbox("covr", tbox("data", []byte{0, 0, 0, 13, 0, 0, 0, 0}, o.covr))...)
		}
		meta := [][]byte{{0, 0, 0, 0}, tbox("hdlr", make([]byte, 8), []byte("mdirappl"), make([]byte, 9)), tbox("ilst", items)}
		if o.freeInMeta > 0 {
			meta = append(meta, tbox("free", make([]byte, o.freeInMeta-8)))
		}
		udta := [][]byte{tbox("meta", meta...)}
		if o.qtUdtaTrailer {
			udta = append(udta, make([]byte, 4))
		}
		parts = append(parts, tbox("udta", udta...))
	}
	return tbox("moov", parts...)
}

func buildM4A(o m4aOpts) []byte {
	ftyp := tbox("ftyp", []byte("M4A "), make([]byte, 4), []byte("M4A mp42isom"))
	mdat := tbox("mdat", chunkA, chunkB)
	var free []byte
	if o.freeAfterMoov > 0 {
		free = tbox("free", make([]byte, o.freeAfterMoov-8))
	}
	var out []byte
	switch {
	case o.noMoov:
		out = append(append(out, ftyp...), mdat...)
	case o.moovFirst:
		moovLen := len(buildMoov(o, 0))
		base := int64(len(ftyp) + moovLen + len(free) + 8)
		out = append(append(append(append(out, ftyp...), buildMoov(o, base)...), free...), mdat...)
	default:
		base := int64(len(ftyp) + 8)
		out = append(append(append(append(out, ftyp...), mdat...), buildMoov(o, base)...), free...)
	}
	if o.moof {
		out = append(out, tbox("moof", tbox("mfhd", make([]byte, 8)))...)
	}
	return out
}
