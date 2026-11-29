package artembed

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func encodePNG(w io.Writer, im *image.NRGBA) error { return png.Encode(w, im) }

// samples returns one of each synthetic file shape.
func samples(t *testing.T) map[string][]byte {
	good := baselineJPEG(t, 8, 8)
	prog := fakeProgressive()
	text := [][]byte{id3Text(3, "TIT2", "T"), id3Text(3, "TPE1", "A"), id3Text(3, "TALB", "B")}
	return map[string][]byte{
		"a.flac": buildFLAC(flacOpts{pics: [][]byte{flacPicBody(3, prog)}, padding: 64, audio: fakeAudio(1, 60)}),
		"b.flac": buildFLAC(flacOpts{pics: [][]byte{flacPicBody(4, good)}, padding: -1, audio: fakeAudio(1, 20), prefix: buildID3(id3Opts{ver: 3, frames: text[:1]})}),
		"a.mp3":  append(buildID3(id3Opts{ver: 3, frames: text, pad: 30}), mp3Audio(1)[:200]...),
		"b.mp3":  append(buildID3(id3Opts{ver: 4, frames: [][]byte{id3Text(4, "TIT2", "T"), id3APIC(4, 3, prog, 0)}, pad: 30, ext: true, footer: true}), mp3Audio(2)[:200]...),
		"c.mp3":  append(buildID3(id3Opts{ver: 2, frames: [][]byte{id3Text(2, "TT2", "T"), id3APIC(2, 3, prog, 0)}, pad: 5}), mp3Audio(3)[:100]...),
		"d.mp3":  append(buildID3(id3Opts{ver: 3, frames: [][]byte{id3Text(3, "TIT2", "T"), id3APIC(3, 3, prog, 0)}, unsync: true}), mp3Audio(3)[:100]...),
		"e.mp3":  mp3Audio(4)[:300],
		"a.m4a":  buildM4A(m4aOpts{moovFirst: true, tables: "both", covr: prog, freeInMeta: 40}),
		"b.m4a":  buildM4A(m4aOpts{tables: "co64", noUdta: true}),
		"c.m4a":  buildM4A(m4aOpts{moovFirst: true, tables: "stco", freeAfterMoov: 64, qtUdtaTrailer: true}),
	}
}

// Every truncation and a batch of random corruptions of every sample: no
// panic, errors are fine, and a nil error from Embed means the output passed
// its own verification (and Inspect agrees).
func TestRobustToGarbage(t *testing.T) {
	jpg := baselineJPEG(t, 8, 8)
	dir := t.TempDir()
	check := func(name string, data []byte) {
		src := write(t, dir, name, data)
		dst := filepath.Join(dir, "out"+filepath.Ext(name))
		os.Remove(dst)
		info, ierr := Inspect(src)
		err := Embed(src, dst, jpg)
		for _, e := range []error{err, ierr} {
			if e != nil && strings.Contains(e.Error(), "internal error") {
				t.Errorf("%s: recovered panic: %v", name, e)
			}
		}
		if errors.Is(err, ErrAlreadyHasArt) && ierr == nil && NeedsArt(info) {
			t.Errorf("%s: ErrAlreadyHasArt although Inspect says art is needed: %+v", name, info)
		}
		if err == nil {
			got, e := Inspect(dst)
			if e != nil || NeedsArt(got) {
				t.Errorf("%s: output not usable: %+v %v", name, got, e)
			}
		} else if _, serr := os.Stat(dst); serr == nil {
			t.Errorf("%s: dst left behind after error %v", name, err)
		}
		os.Remove(dst)
	}
	for name, data := range samples(t) {
		// Sanity: the intact sample works or is refused cleanly.
		check(name, data)
		for n := 0; n < len(data); n++ {
			check(name, data[:n])
		}
		rng := rand.New(rand.NewSource(int64(len(data))))
		for i := 0; i < 150; i++ {
			c := append([]byte(nil), data...)
			for k := 0; k <= rng.Intn(4); k++ {
				c[rng.Intn(len(c))] = byte(rng.Intn(256))
			}
			if rng.Intn(4) == 0 {
				c = c[:rng.Intn(len(c))+1]
			}
			check(name, c)
		}
	}
}

func TestIntactSamplesEmbed(t *testing.T) {
	jpg := baselineJPEG(t, 8, 8)
	for name, data := range samples(t) {
		if name == "e.mp3" {
			continue
		}
		r := run(t, name, data, jpg)
		if r.err != nil {
			t.Errorf("%s: %v", name, r.err)
		}
	}
	// e.mp3 has no tag at all: a new v2.3 tag is created in front.
	r := run(t, "e.mp3", samples(t)["e.mp3"], jpg)
	if r.err != nil || !bytes.HasSuffix(r.dstBytes, samples(t)["e.mp3"]) {
		t.Fatalf("e.mp3: %v", r.err)
	}
}
