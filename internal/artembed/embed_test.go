package artembed

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/dhowden/tag"
)

type result struct {
	src, dst  string
	srcBytes  []byte
	dstBytes  []byte
	err       error
	jpg       []byte
	infoAfter Info
}

// run copies srcBytes to a temp dir, embeds, and checks the invariants shared
// by every case: the source is untouched, a failure writes nothing, a success
// is inspectable, baseline, and within Overhead.
func run(t *testing.T, name string, srcBytes, jpg []byte) result {
	t.Helper()
	dir := t.TempDir()
	r := result{srcBytes: srcBytes, jpg: jpg}
	r.src = write(t, dir, name, srcBytes)
	r.dst = filepath.Join(dir, "out"+filepath.Ext(name))
	r.err = Embed(r.src, r.dst, jpg)
	after, err := os.ReadFile(r.src)
	if err != nil || hash(after) != hash(srcBytes) {
		t.Fatal("source file was modified")
	}
	if r.err != nil {
		if _, err := os.Stat(r.dst); !os.IsNotExist(err) {
			t.Fatalf("dst exists after failed Embed (%v)", r.err)
		}
		return r
	}
	r.dstBytes, err = os.ReadFile(r.dst)
	if err != nil {
		t.Fatal(err)
	}
	r.infoAfter, err = Inspect(r.dst)
	if err != nil {
		t.Fatalf("Inspect after Embed: %v", err)
	}
	if NeedsArt(r.infoAfter) || r.infoAfter.Art.Format != "jpeg" || r.infoAfter.Art.Progressive {
		t.Fatalf("art after Embed not usable: %+v", r.infoAfter)
	}
	if grow := int64(len(r.dstBytes) - len(srcBytes)); grow > Overhead(len(jpg)) {
		t.Fatalf("grew by %d, Overhead says %d", grow, Overhead(len(jpg)))
	}
	return r
}

func tagsOf(t *testing.T, b []byte) (title, artist, album string) {
	t.Helper()
	m, err := tag.ReadFrom(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("dhowden/tag: %v", err)
	}
	if m.Picture() == nil {
		t.Fatal("dhowden/tag sees no picture")
	}
	return m.Title(), m.Artist(), m.Album()
}

// ---- FLAC ---------------------------------------------------------------

type flacLayout struct {
	types []byte
	lens  []int
	last  bool
}

func readFlacLayout(t *testing.T, b []byte) flacLayout {
	t.Helper()
	f, err := parseFLAC(b)
	if err != nil {
		t.Fatal(err)
	}
	var l flacLayout
	for _, bl := range f.blocks {
		l.types = append(l.types, bl.typ)
		l.lens = append(l.lens, len(bl.body))
	}
	l.last = b[f.audioStart-4-l.lens[len(l.lens)-1]]&0x80 != 0
	return l
}

func TestEmbedFLAC(t *testing.T) {
	jpg := baselineJPEG(t, 16, 16)
	audio := fakeAudio(1, 1000)
	prog := fakeProgressive()
	good := baselineJPEG(t, 8, 8)
	cases := []struct {
		name      string
		opts      flacOpts
		wantErr   error
		wantTypes []byte
		wantPics  int
		sameSize  bool
	}{
		{"padding absorbs", flacOpts{padding: 4096, audio: audio}, nil, []byte{0, 4, 6, 1}, 1, true},
		{"padding too small is dropped", flacOpts{padding: 8, audio: audio}, nil, []byte{0, 4, 6}, 1, false},
		{"no padding", flacOpts{padding: -1, audio: audio}, nil, []byte{0, 4, 6}, 1, false},
		{"progressive front replaced", flacOpts{pics: [][]byte{flacPicBody(3, prog)}, padding: 4096, audio: audio}, nil, []byte{0, 4, 6, 1}, 1, true},
		{"progressive front replaced, no padding", flacOpts{pics: [][]byte{flacPicBody(3, prog)}, padding: -1, audio: audio}, nil, []byte{0, 4, 6}, 1, false},
		{"interlaced png front replaced", flacOpts{pics: [][]byte{flacPicBody(3, interlacedPNG(t))}, padding: 1000, audio: audio}, nil, []byte{0, 4, 6, 1}, 1, true},
		{"back cover kept", flacOpts{pics: [][]byte{flacPicBody(4, good)}, padding: 4096, audio: audio}, nil, []byte{0, 4, 6, 6, 1}, 2, true},
		{"progressive back cover dropped", flacOpts{pics: [][]byte{flacPicBody(4, prog)}, padding: 4096, audio: audio}, nil, []byte{0, 4, 6, 1}, 1, true},
		{"good front is an error", flacOpts{pics: [][]byte{flacPicBody(3, good)}, padding: 4096, audio: audio}, ErrAlreadyHasArt, nil, 0, false},
		{"good png front is an error", flacOpts{pics: [][]byte{flacPicBody(3, pngBytes(t, 8, 8, false))}, padding: 4096, audio: audio}, ErrAlreadyHasArt, nil, 0, false},
		{"id3 prefix kept", flacOpts{padding: 4096, audio: audio, prefix: buildID3(id3Opts{ver: 3, frames: [][]byte{id3Text(3, "TIT2", "x")}})}, nil, []byte{0, 4, 6, 1}, 1, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := buildFLAC(c.opts)
			r := run(t, "a.flac", src, jpg)
			if c.wantErr != nil {
				if !errors.Is(r.err, c.wantErr) {
					t.Fatalf("err = %v, want %v", r.err, c.wantErr)
				}
				return
			}
			if r.err != nil {
				t.Fatal(r.err)
			}
			l := readFlacLayout(t, r.dstBytes)
			if !bytes.Equal(l.types, c.wantTypes) {
				t.Fatalf("block types %v, want %v", l.types, c.wantTypes)
			}
			if !l.last {
				t.Fatal("last-block flag not set on the final block")
			}
			if r.infoAfter.Pictures != c.wantPics {
				t.Fatalf("pictures = %d, want %d", r.infoAfter.Pictures, c.wantPics)
			}
			if c.sameSize && len(r.dstBytes) != len(src) {
				t.Fatalf("size %d, want unchanged %d (padding should absorb)", len(r.dstBytes), len(src))
			}
			if !bytes.HasSuffix(r.dstBytes, audio) {
				t.Fatal("audio payload changed")
			}
			if !bytes.HasPrefix(r.dstBytes, c.opts.prefix) {
				t.Fatal("prefix changed")
			}
			if len(c.opts.prefix) == 0 { // dhowden/tag reads the leading ID3 tag of a prefixed FLAC instead
				if title, artist, album := tagsOf(t, r.dstBytes); title != "Flac Title" || artist != "Flac Artist" || album != "Flac Album" {
					t.Fatalf("tags: %q %q %q", title, artist, album)
				}
			}
			// STREAMINFO is first and byte-identical.
			if !bytes.Equal(r.dstBytes[len(c.opts.prefix):len(c.opts.prefix)+8], src[len(c.opts.prefix):len(c.opts.prefix)+8]) {
				t.Fatal("STREAMINFO header changed")
			}
		})
	}
}

func TestEmbedFLACFrontFirst(t *testing.T) {
	good := baselineJPEG(t, 8, 8)
	src := buildFLAC(flacOpts{pics: [][]byte{flacPicBody(4, good)}, padding: 4096, audio: fakeAudio(2, 100)})
	r := run(t, "a.flac", src, baselineJPEG(t, 16, 16))
	if r.err != nil {
		t.Fatal(r.err)
	}
	pics, _ := flacPictures(r.dstBytes)
	if len(pics) != 2 || pics[0].typ != 3 || pics[1].typ != 4 || !bytes.Equal(pics[1].data, good) {
		t.Fatalf("picture order wrong: %d pictures", len(pics))
	}
}

// ---- MP3 ----------------------------------------------------------------

func frameRaws(t *testing.T, b []byte, skipPics bool) [][]byte {
	t.Helper()
	tg, err := parseID3(b)
	if err != nil || tg == nil {
		t.Fatalf("parseID3: %v", err)
	}
	var out [][]byte
	for _, f := range tg.frames {
		if skipPics && isPicID(f.id) {
			continue
		}
		out = append(out, f.raw)
	}
	return out
}

func TestEmbedMP3(t *testing.T) {
	jpg := baselineJPEG(t, 16, 16)
	audio := mp3Audio(3)
	prog := fakeProgressive()
	good := baselineJPEG(t, 8, 8)
	text := func(v byte) [][]byte {
		return [][]byte{id3Text(v, "TIT2", "Mp3 Title"), id3Text(v, "TPE1", "Mp3 Artist"), id3Text(v, "TALB", "Mp3 Album")}
	}
	withPic := func(v byte, pic []byte) [][]byte { return append(text(v), id3APIC(v, 3, pic, 0)) }
	cases := []struct {
		name     string
		tag      []byte // nil = no tag
		wantErr  error
		wantVer  byte
		wantPics int
		keepSize bool // audio must start at the same offset
	}{
		{"no tag", nil, nil, 3, 1, false},
		{"v2.3 text only", buildID3(id3Opts{ver: 3, frames: text(3), pad: 2000}), nil, 3, 1, true},
		{"v2.3 no padding", buildID3(id3Opts{ver: 3, frames: text(3)}), nil, 3, 1, false},
		{"v2.4 text only", buildID3(id3Opts{ver: 4, frames: text(4), pad: 2000}), nil, 4, 1, true},
		{"v2.4 progressive apic replaced", buildID3(id3Opts{ver: 4, frames: withPic(4, prog), pad: 1500}), nil, 4, 1, true},
		{"v2.3 progressive apic replaced", buildID3(id3Opts{ver: 3, frames: withPic(3, prog), pad: 100}), nil, 3, 1, false},
		{"v2.3 interlaced png replaced", buildID3(id3Opts{ver: 3, frames: withPic(3, interlacedPNG(t)), pad: 1500}), nil, 3, 1, true},
		{"v2.4 ext header and footer", buildID3(id3Opts{ver: 4, frames: text(4), pad: 0, ext: true, footer: true}), nil, 4, 1, false},
		{"v2.3 ext header", buildID3(id3Opts{ver: 3, frames: text(3), pad: 1500, ext: true}), nil, 3, 1, true},
		{"v2.3 whole-tag unsync", buildID3(id3Opts{ver: 3, frames: withPic(3, prog), pad: 10, unsync: true}), nil, 3, 1, false},
		{"v2.4 tag-level unsync", buildID3(id3Opts{ver: 4, frames: withPic(4, prog), pad: 10, unsync: true}), nil, 4, 1, false},
		{"v2.2 pic", buildID3(id3Opts{ver: 2, frames: [][]byte{id3Text(2, "TT2", "Mp3 Title"), id3Text(2, "TP1", "Mp3 Artist"), id3Text(2, "TAL", "Mp3 Album"), id3APIC(2, 3, prog, 0)}, pad: 1500}), nil, 2, 1, true},
		{"back cover kept", buildID3(id3Opts{ver: 3, frames: append(text(3), id3APIC(3, 4, good, 0)), pad: 1500}), nil, 3, 2, true},
		{"good front is an error", buildID3(id3Opts{ver: 3, frames: withPic(3, good), pad: 10}), ErrAlreadyHasArt, 0, 0, false},
		{"good v2.4 front is an error", buildID3(id3Opts{ver: 4, frames: withPic(4, good), pad: 10}), ErrAlreadyHasArt, 0, 0, false},
		{"garbage frame area refused", append(buildID3(id3Opts{ver: 3, frames: text(3), pad: 0})[:10:10], append([]byte{'T', 'I', 'T', '2', 0x7F, 0xFF, 0xFF, 0xFF, 0, 0}, bytes.Repeat([]byte{1}, 20)...)...), ErrUnsupportedLayout, 0, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tagBytes := c.tag
			if c.name == "garbage frame area refused" {
				// fix the size field to cover what follows the header
				tagBytes = append([]byte(nil), c.tag...)
				copy(tagBytes[6:10], syncsafeEncode(len(tagBytes)-10))
			}
			src := append(append([]byte(nil), tagBytes...), audio...)
			r := run(t, "a.mp3", src, jpg)
			if c.wantErr != nil {
				if !errors.Is(r.err, c.wantErr) {
					t.Fatalf("err = %v, want %v", r.err, c.wantErr)
				}
				return
			}
			if r.err != nil {
				t.Fatal(r.err)
			}
			if !bytes.HasSuffix(r.dstBytes, audio) {
				t.Fatal("audio payload (incl. ID3v1 trailer) changed")
			}
			if r.dstBytes[3] != c.wantVer {
				t.Fatalf("tag version 2.%d, want 2.%d", r.dstBytes[3], c.wantVer)
			}
			if r.infoAfter.Pictures != c.wantPics {
				t.Fatalf("pictures = %d, want %d", r.infoAfter.Pictures, c.wantPics)
			}
			if c.keepSize && len(r.dstBytes) != len(src) {
				t.Fatalf("size %d, want unchanged %d", len(r.dstBytes), len(src))
			}
			if c.tag != nil {
				a, b := frameRaws(t, src, true), frameRaws(t, r.dstBytes, true)
				if len(a) != len(b) {
					t.Fatalf("non-picture frames: %d before, %d after", len(a), len(b))
				}
				for i := range a {
					if !bytes.Equal(a[i], b[i]) {
						t.Fatalf("frame %d changed", i)
					}
				}
				if title, artist, album := tagsOf(t, r.dstBytes); title != "Mp3 Title" || artist != "Mp3 Artist" || album != "Mp3 Album" {
					t.Fatalf("tags: %q %q %q", title, artist, album)
				}
			} else {
				tagsOf(t, r.dstBytes)
			}
			// the new picture sits first and is the exact jpeg
			pics, _ := mp3Pictures(r.dstBytes)
			if pics[0].typ != 3 || !bytes.Equal(pics[0].data, jpg) {
				t.Fatal("new front cover is not the first picture")
			}
		})
	}
}

// ---- M4A ----------------------------------------------------------------

func TestEmbedM4A(t *testing.T) {
	jpg := baselineJPEG(t, 16, 16)
	prog := fakeProgressive()
	good := baselineJPEG(t, 8, 8)
	cases := []struct {
		name      string
		o         m4aOpts
		wantErr   error
		wantMoved bool // mdat moves (moov first, no absorbing free)
	}{
		{"moov first stco", m4aOpts{moovFirst: true, tables: "stco"}, nil, true},
		{"moov first co64", m4aOpts{moovFirst: true, tables: "co64"}, nil, true},
		{"moov first stco+co64", m4aOpts{moovFirst: true, tables: "both"}, nil, true},
		{"mdat first stco", m4aOpts{tables: "stco"}, nil, false},
		{"mdat first co64", m4aOpts{tables: "co64"}, nil, false},
		{"moov first, progressive covr replaced", m4aOpts{moovFirst: true, tables: "stco", covr: prog}, nil, true},
		{"mdat first, progressive covr replaced", m4aOpts{tables: "both", covr: prog}, nil, false},
		{"moov first, no udta at all", m4aOpts{moovFirst: true, tables: "stco", noUdta: true}, nil, true},
		{"mdat first, no udta at all", m4aOpts{tables: "co64", noUdta: true}, nil, false},
		{"free in meta absorbs", m4aOpts{moovFirst: true, tables: "stco", freeInMeta: 4000}, nil, false},
		{"free after moov absorbs", m4aOpts{moovFirst: true, tables: "stco", freeAfterMoov: 4000}, nil, false},
		{"free after moov too small", m4aOpts{moovFirst: true, tables: "co64", freeAfterMoov: 16}, nil, true},
		{"free in meta too small", m4aOpts{moovFirst: true, tables: "stco", freeInMeta: 16}, nil, true},
		{"qt udta trailer kept", m4aOpts{moovFirst: true, tables: "stco", qtUdtaTrailer: true}, nil, true},
		{"good covr is an error", m4aOpts{moovFirst: true, tables: "stco", covr: good}, ErrAlreadyHasArt, false},
		{"fragmented refused", m4aOpts{moovFirst: true, tables: "stco", moof: true}, ErrUnsupportedLayout, false},
		{"no moov refused", m4aOpts{noMoov: true}, ErrUnsupportedLayout, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := buildM4A(c.o)
			r := run(t, "a.m4a", src, jpg)
			if c.wantErr != nil {
				if !errors.Is(r.err, c.wantErr) {
					t.Fatalf("err = %v, want %v", r.err, c.wantErr)
				}
				return
			}
			if r.err != nil {
				t.Fatal(r.err)
			}
			if r.infoAfter.Pictures != 1 {
				t.Fatalf("pictures = %d", r.infoAfter.Pictures)
			}
			offs, err := m4aChunkOffsets(r.dstBytes)
			if err != nil {
				t.Fatal(err)
			}
			if len(offs) != 2 {
				t.Fatalf("offsets %v", offs)
			}
			for i, want := range [][]byte{chunkA, chunkB} {
				o := offs[i]
				if o < 0 || o+int64(len(want)) > int64(len(r.dstBytes)) || !bytes.Equal(r.dstBytes[o:o+int64(len(want))], want) {
					t.Fatalf("chunk offset %d (=%d) does not point at its chunk", i, o)
				}
			}
			srcOffs, _ := m4aChunkOffsets(src)
			if moved := srcOffs[0] != offs[0]; moved != c.wantMoved {
				t.Fatalf("mdat moved = %v, want %v (src %v, dst %v)", moved, c.wantMoved, srcOffs, offs)
			}
			if !c.wantMoved && c.o.moovFirst && len(r.dstBytes) != len(src) {
				t.Fatalf("free should absorb the growth: %d vs %d", len(r.dstBytes), len(src))
			}
			if title, artist, album := tagsOf(t, r.dstBytes); (!c.o.noUdta && (title != "M4A Title" || artist != "M4A Artist" || album != "M4A Album")) || (c.o.noUdta && title != "") {
				t.Fatalf("tags: %q %q %q", title, artist, album)
			}
			if got, _ := m4aAudioHash(r.dstBytes); got != hash2(src, t) {
				t.Fatal("mdat payload changed")
			}
			pics, _ := m4aPictures(r.dstBytes)
			if len(pics) != 1 || !bytes.Equal(pics[0].data, jpg) {
				t.Fatal("covr is not the new jpeg")
			}
		})
	}
}

func hash2(src []byte, t *testing.T) [32]byte {
	h, err := m4aAudioHash(src)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// ---- misc ---------------------------------------------------------------

func TestEmbedRefusals(t *testing.T) {
	dir := t.TempDir()
	jpg := baselineJPEG(t, 8, 8)
	flac := write(t, dir, "a.flac", buildFLAC(flacOpts{padding: 100, audio: fakeAudio(1, 50)}))
	ogg := write(t, dir, "a.ogg", []byte("OggS"))
	if err := Embed(flac, flac, jpg); err == nil {
		t.Fatal("dst == src accepted")
	}
	if err := Embed(flac, filepath.Join(dir, ".", "a.flac"), jpg); err == nil {
		t.Fatal("dst == src (unclean path) accepted")
	}
	if err := Embed(ogg, filepath.Join(dir, "o.ogg"), jpg); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ogg: %v", err)
	}
	for name, bad := range map[string][]byte{"progressive": fakeProgressive(), "png": pngBytes(t, 4, 4, false), "empty": nil, "garbage": []byte("hello")} {
		out := filepath.Join(dir, "x-"+name+".flac")
		if err := Embed(flac, out, bad); err == nil {
			t.Fatalf("%s image accepted", name)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Fatalf("%s: dst written", name)
		}
	}
	if err := Embed(filepath.Join(dir, "missing.flac"), filepath.Join(dir, "m.flac"), jpg); err == nil {
		t.Fatal("missing source accepted")
	}
}

func TestInspectAndNeedsArt(t *testing.T) {
	dir := t.TempDir()
	good := baselineJPEG(t, 20, 10)
	cases := []struct {
		name  string
		file  string
		data  []byte
		pics  int
		needs bool
		fmt   string
	}{
		{"flac none", "a.flac", buildFLAC(flacOpts{padding: -1, audio: fakeAudio(1, 10)}), 0, true, ""},
		{"flac good", "a.flac", buildFLAC(flacOpts{pics: [][]byte{flacPicBody(3, good)}, padding: -1}), 1, false, "jpeg"},
		{"flac progressive", "a.flac", buildFLAC(flacOpts{pics: [][]byte{flacPicBody(3, fakeProgressive())}, padding: -1}), 1, true, "jpeg"},
		{"flac gif front", "a.flac", buildFLAC(flacOpts{pics: [][]byte{flacPicBody(3, []byte("GIF89a...."))}, padding: -1}), 1, true, "other"},
		{"flac back cover only, good", "a.flac", buildFLAC(flacOpts{pics: [][]byte{flacPicBody(4, good)}, padding: -1}), 1, false, "jpeg"},
		{"flac bad front + good front picks the good", "a.flac", buildFLAC(flacOpts{pics: [][]byte{flacPicBody(3, fakeProgressive()), flacPicBody(3, good)}, padding: -1}), 2, false, "jpeg"},
		{"mp3 none", "a.mp3", append(buildID3(id3Opts{ver: 3, frames: [][]byte{id3Text(3, "TIT2", "x")}}), mp3Audio(1)...), 0, true, ""},
		{"mp3 raw audio", "a.mp3", mp3Audio(1), 0, true, ""},
		{"mp3 good", "a.mp3", buildID3(id3Opts{ver: 3, frames: [][]byte{id3APIC(3, 3, good, 0)}}), 1, false, "jpeg"},
		{"mp3 v2.2 png", "a.mp3", buildID3(id3Opts{ver: 2, frames: [][]byte{id3APIC(2, 3, pngBytes(t, 4, 4, false), 0)}}), 1, false, "png"},
		{"mp3 interlaced", "a.mp3", buildID3(id3Opts{ver: 4, frames: [][]byte{id3APIC(4, 3, interlacedPNG(t), 0)}}), 1, true, "png"},
		{"mp3 v2.4 unsync frame flag", "a.mp3", buildID3(id3Opts{ver: 4, frames: [][]byte{id3RawFrame(4, "APIC", unsync(append([]byte("\x00image/jpeg\x00\x03\x00"), good...)), 0x0002)}}), 1, false, "jpeg"},
		{"m4a none", "a.m4a", buildM4A(m4aOpts{moovFirst: true, tables: "stco"}), 0, true, ""},
		{"m4a good", "a.m4a", buildM4A(m4aOpts{moovFirst: true, tables: "stco", covr: good}), 1, false, "jpeg"},
		{"m4a progressive", "a.m4a", buildM4A(m4aOpts{tables: "co64", covr: fakeProgressive()}), 1, true, "jpeg"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := write(t, dir, c.file, c.data)
			info, err := Inspect(p)
			if err != nil {
				t.Fatal(err)
			}
			if info.Pictures != c.pics || info.Art.Format != c.fmt || NeedsArt(info) != c.needs {
				t.Fatalf("got %+v needs=%v", info, NeedsArt(info))
			}
			if c.pics > 0 && !c.needs && (info.Art.Width == 0 || info.Art.Bytes == 0) {
				t.Fatalf("size info missing: %+v", info.Art)
			}
		})
	}
	if _, err := Inspect(write(t, dir, "x.ogg", []byte("OggS"))); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ogg: %v", err)
	}
	if _, err := Inspect(filepath.Join(dir, "nope.flac")); err == nil {
		t.Fatal("missing file accepted")
	}
	if !NeedsArt(Info{}) || NeedsArt(Info{Art: ArtInfo{Present: true, Format: "png"}}) || !NeedsArt(Info{Art: ArtInfo{Present: true, Format: "jpeg", Progressive: true}}) {
		t.Fatal("NeedsArt table wrong")
	}
}

func TestContainerOf(t *testing.T) {
	for p, want := range map[string]Container{
		"a.flac": FLAC, "A.FLAC": FLAC, "x/y.mp3": MP3, "a.m4a": M4A, "a.mp4": M4A, "a.m4b": M4A,
		"a.ogg": "", "a.opus": "", "a.wav": "", "a.dsf": "", "a.wma": "", "a.aac": "", "a.ape": "", "a.alac": "", "noext": "",
	} {
		if got := ContainerOf(p); got != want {
			t.Errorf("ContainerOf(%q) = %q, want %q", p, got, want)
		}
	}
}

func TestOverheadMonotonic(t *testing.T) {
	if Overhead(-5) <= 0 || Overhead(1000) <= 1000 || Overhead(2000) <= Overhead(1000) {
		t.Fatal("Overhead is not a sensible bound")
	}
}

// A v2.4 tag-level-unsync tag with a JPEG full of FF bytes: the worst case for
// growth must stay inside Overhead.
func TestOverheadWorstCaseUnsync(t *testing.T) {
	jpg := baselineJPEG(t, 16, 16)
	src := append(buildID3(id3Opts{ver: 4, frames: [][]byte{id3Text(4, "TIT2", "t")}, unsync: true}), mp3Audio(5)...)
	r := run(t, "a.mp3", src, jpg)
	if r.err != nil {
		t.Fatal(r.err)
	}
	pics, _ := mp3Pictures(r.dstBytes)
	if len(pics) != 1 || !bytes.Equal(pics[0].data, jpg) {
		t.Fatal("unsynchronised picture did not round-trip")
	}
}
