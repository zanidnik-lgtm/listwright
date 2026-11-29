package artcheck

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func put(t *testing.T, p string, b []byte) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// flac builds a FLAC with STREAMINFO and, when pic is not nil, a front-cover picture block.
func flac(pic []byte) []byte {
	b := []byte("fLaC")
	if pic == nil {
		b = append(b, 0x80, 0, 0, 34)
		b = append(b, make([]byte, 34)...)
	} else {
		b = append(b, 0x00, 0, 0, 34)
		b = append(b, make([]byte, 34)...)
		mime := "image/jpeg"
		body := []byte{0, 0, 0, 3, 0, 0, 0, byte(len(mime))}
		body = append(body, mime...)
		body = append(body, 0, 0, 0, 0)                                      // description length
		body = append(body, 0, 0, 0, 8, 0, 0, 0, 8, 0, 0, 0, 24, 0, 0, 0, 0) // w h depth colours
		body = append(body, byte(len(pic)>>24), byte(len(pic)>>16), byte(len(pic)>>8), byte(len(pic)))
		body = append(body, pic...)
		b = append(b, 0x86, byte(len(body)>>16), byte(len(body)>>8), byte(len(body)))
		b = append(b, body...)
	}
	return append(b, bytes.Repeat([]byte{0xAB}, 200)...)
}

func baseline(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(1, 1, color.White)
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, nil)
	return buf.Bytes()
}

// progressive is a stub with a SOF2 marker: enough for the marker scan.
func progressive() []byte {
	return []byte{0xFF, 0xD8, 0xFF, 0xC2, 0, 11, 8, 0, 8, 0, 8, 1, 1, 0x11, 0, 0xFF, 0xD9}
}

func TestScanFlagsArtAndLyricsProblems(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "A", "none", "01.flac"), flac(nil))
	put(t, filepath.Join(root, "A", "none", "cover.jpg"), baseline(t))
	put(t, filepath.Join(root, "A", "bare", "01.flac"), flac(nil))
	put(t, filepath.Join(root, "A", "prog", "01.flac"), flac(progressive()))
	put(t, filepath.Join(root, "A", "ok", "01.flac"), flac(baseline(t)))
	put(t, filepath.Join(root, "A", "ok", "02.ogg"), []byte("OggS"))
	put(t, filepath.Join(root, "A", "ok", "01.lrc"), []byte("[00:10.00]a\n[00:05.00]b\n"))
	put(t, filepath.Join(root, "A", "ok", "ghost.lrc"), []byte("[00:10.00]a\n"))

	r, err := Scan(context.Background(), root, true)
	if err != nil {
		t.Fatal(err)
	}
	if r.Tracks != 5 || r.Checked != 4 || r.NotChecked != 1 {
		t.Fatalf("counts: %+v", r)
	}
	if r.NoArtN != 2 || r.ProgressiveN != 1 || r.WillFix != 1 {
		t.Fatalf("art: noart %d prog %d fix %d", r.NoArtN, r.ProgressiveN, r.WillFix)
	}
	for _, it := range r.NoArt {
		if (filepath.Base(filepath.Dir(it.Path)) == "none") != it.Fixed {
			t.Errorf("fixed flag wrong for %+v", it)
		}
		if it.Hint == "" {
			t.Errorf("no hint: %+v", it)
		}
	}
	if r.BadLRCN != 1 || r.OrphanN != 1 || r.Orphans[0].Path != "A/ok/ghost.lrc" {
		t.Fatalf("lyrics: bad %d orphans %+v", r.BadLRCN, r.Orphans)
	}
	off, _ := Scan(context.Background(), root, false)
	if off.WillFix != 0 {
		t.Fatalf("with embedding off nothing is fixed: %d", off.WillFix)
	}
}

func TestScanNeverWritesAndReportsAMissingFolder(t *testing.T) {
	if _, err := Scan(context.Background(), filepath.Join(t.TempDir(), "nope"), true); err == nil {
		t.Fatal("a missing folder must be an error")
	}
	root := t.TempDir()
	p := filepath.Join(root, "x.flac")
	put(t, p, flac(nil))
	before, _ := os.ReadFile(p)
	Scan(context.Background(), root, true)
	after, _ := os.ReadFile(p)
	if !bytes.Equal(before, after) {
		t.Fatal("the check wrote to a file")
	}
}
