package artembed

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInspectImage(t *testing.T) {
	base := baselineJPEG(t, 40, 30)
	cases := []struct {
		name string
		b    []byte
		want ArtInfo
	}{
		{"empty", nil, ArtInfo{}},
		{"baseline jpeg", base, ArtInfo{Present: true, Format: "jpeg", Width: 40, Height: 30, Bytes: len(base)}},
		{"progressive jpeg", fakeProgressive(), ArtInfo{Present: true, Format: "jpeg", Progressive: true, Width: 0x30, Height: 0x20, Bytes: len(fakeProgressive())}},
		{"png", pngBytes(t, 12, 7, false), ArtInfo{Present: true, Format: "png", Width: 12, Height: 7, Bytes: len(pngBytes(t, 12, 7, false))}},
		{"interlaced png", interlacedPNG(t), ArtInfo{Present: true, Format: "png", Progressive: true, Width: 8, Height: 8, Bytes: len(interlacedPNG(t))}},
		{"gif", []byte("GIF89a1234"), ArtInfo{Present: true, Format: "other", Bytes: 10}},
		{"jpeg magic only", []byte{0xFF, 0xD8, 0xFF}, ArtInfo{Present: true, Format: "jpeg", Bytes: 3}},
		{"png magic only", pngSig, ArtInfo{Present: true, Format: "png", Bytes: 8}},
	}
	for _, c := range cases {
		if got := InspectImage(c.b); got != c.want {
			t.Errorf("%s: got %+v want %+v", c.name, got, c.want)
		}
	}
	// A progressive marker hidden inside a JPEG comment / EXIF segment must not count.
	b := []byte{0xFF, 0xD8, 0xFF, 0xFE, 0, 8, 0xFF, 0xC2, 0, 5, 0, 0}
	b = append(b, base[2:]...)
	if got := InspectImage(b); got.Progressive || got.Width != 40 {
		t.Errorf("marker inside a segment confused the scan: %+v", got)
	}
	// SOF10 (arithmetic progressive).
	s := fakeProgressive()
	for i := range s {
		if s[i] == 0xFF && s[i+1] == 0xC2 {
			s[i+1] = 0xCA
		}
	}
	if !InspectImage(s).Progressive {
		t.Error("SOF10 not detected")
	}
	// Truncations never panic.
	for _, full := range [][]byte{base, fakeProgressive(), interlacedPNG(t)} {
		for n := 0; n <= len(full); n++ {
			InspectImage(full[:n])
		}
	}
}

func TestPrepareJPEG(t *testing.T) {
	t.Run("small baseline is unchanged", func(t *testing.T) {
		in := baselineJPEG(t, 300, 200)
		out, re, err := PrepareJPEG(in, 600)
		if err != nil || re || !bytes.Equal(out, in) {
			t.Fatalf("re=%v err=%v same=%v", re, err, bytes.Equal(out, in))
		}
	})
	t.Run("large baseline is shrunk", func(t *testing.T) {
		in := baselineJPEG(t, 1200, 800)
		out, re, err := PrepareJPEG(in, 600)
		if err != nil || !re {
			t.Fatalf("re=%v err=%v", re, err)
		}
		a := InspectImage(out)
		if a.Format != "jpeg" || a.Progressive || a.Width != 600 || a.Height != 400 {
			t.Fatalf("%+v", a)
		}
		if _, _, err := image.Decode(bytes.NewReader(out)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("portrait keeps aspect, default max", func(t *testing.T) {
		out, re, err := PrepareJPEG(baselineJPEG(t, 700, 1400), 0)
		a := InspectImage(out)
		if err != nil || !re || a.Width != 300 || a.Height != 600 {
			t.Fatalf("%+v re=%v err=%v", a, re, err)
		}
	})
	t.Run("custom max on a small image", func(t *testing.T) {
		out, re, err := PrepareJPEG(baselineJPEG(t, 100, 100), 50)
		a := InspectImage(out)
		if err != nil || !re || a.Width != 50 || a.Height != 50 {
			t.Fatalf("%+v re=%v err=%v", a, re, err)
		}
	})
	t.Run("png becomes baseline jpeg, never enlarged", func(t *testing.T) {
		out, re, err := PrepareJPEG(pngBytes(t, 120, 80, false), 600)
		a := InspectImage(out)
		if err != nil || !re || a.Format != "jpeg" || a.Progressive || a.Width != 120 || a.Height != 80 {
			t.Fatalf("%+v re=%v err=%v", a, re, err)
		}
	})
	t.Run("alpha is flattened over white", func(t *testing.T) {
		// fully transparent PNG
		im := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		var buf bytes.Buffer
		if err := encodePNG(&buf, im); err != nil {
			t.Fatal(err)
		}
		out, _, err := PrepareJPEG(buf.Bytes(), 600)
		if err != nil {
			t.Fatal(err)
		}
		dec, _, err := image.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		r, g, b, _ := dec.At(8, 8).RGBA()
		if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
			t.Fatalf("not white: %d %d %d", r>>8, g>>8, b>>8)
		}
	})
	t.Run("interlaced png", func(t *testing.T) {
		// A real Adam7 PNG is produced by hand-patching only the flag, which
		// makes the data invalid for Go's decoder: it must error, not panic.
		if _, _, err := PrepareJPEG(interlacedPNG(t), 600); err == nil {
			t.Log("decoder tolerated the patched flag")
		}
	})
	t.Run("progressive jpeg from the Go source tree", func(t *testing.T) {
		p := filepath.Join(runtime.GOROOT(), "src", "image", "testdata", "video-001.progressive.jpeg")
		in, err := os.ReadFile(p)
		if err != nil {
			t.Skip("no progressive sample available: ", err)
		}
		if !InspectImage(in).Progressive {
			t.Fatal("sample not detected as progressive")
		}
		out, re, err := PrepareJPEG(in, 100)
		a := InspectImage(out)
		if err != nil || !re || a.Progressive || a.Width > 100 || a.Height > 100 || a.Width == 0 {
			t.Fatalf("%+v re=%v err=%v", a, re, err)
		}
		// Even when small enough it must be re-encoded, because it is progressive.
		_, re, err = PrepareJPEG(in, 5000)
		if err != nil || !re {
			t.Fatalf("progressive not re-encoded: %v %v", re, err)
		}
	})
	for name, bad := range map[string][]byte{"empty": nil, "text": []byte("not an image"), "fake progressive": fakeProgressive(), "truncated png": pngBytes(t, 10, 10, false)[:40], "gif": []byte("GIF89a")} {
		if _, _, err := PrepareJPEG(bad, 600); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
