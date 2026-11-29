package sync

import (
	"bytes"
	"crypto/sha256"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/artembed"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
)

// tinyFLAC is a FLAC the embedder accepts: STREAMINFO, then fake frame bytes.
func tinyFLAC() []byte {
	b := []byte("fLaC")
	b = append(b, 0x80, 0, 0, 34) // last block, STREAMINFO, 34 bytes
	b = append(b, make([]byte, 34)...)
	for i := 0; i < 500; i++ {
		b = append(b, byte(i*7))
	}
	return b
}

func coverBytes(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for x := 0; x < 64; x++ {
		for y := 0; y < 64; y++ {
			img.Set(x, y, color.RGBA{uint8(x * 4), uint8(y * 4), 90, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sum(t *testing.T, p string) [32]byte {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

func TestSyncEmbedsTheCoverInTheCopyOnly(t *testing.T) {
	r := newRig(t)
	pc := filepath.Join(r.lib, "Artist", "Album", "01.flac")
	put(t, pc, string(tinyFLAC()))
	put(t, filepath.Join(r.lib, "Artist", "Album", "cover.jpg"), string(coverBytes(t)))
	put(t, filepath.Join(r.lib, "Artist", "Other", "02.flac"), string(tinyFLAC())) // no cover here
	put(t, filepath.Join(r.lib, "Artist", "Album", "03.ogg"), "OggS....")          // cannot carry art
	before := sum(t, pc)

	p := r.plan(Options{Art: true, Embed: true})
	if p.EmbedTracks != 1 || p.EmbedBytes == 0 || p.Need <= uint64(p.CopyBytes) {
		t.Fatalf("plan should budget the embedding: %+v", p)
	}
	res := r.run(p)
	if res.Embedded != 1 || res.Failed != 0 {
		t.Fatalf("result: %+v", res)
	}
	if sum(t, pc) != before {
		t.Fatal("the PC original was changed")
	}
	info, err := artembed.Inspect(r.onPlayer("Artist/Album/01.flac"))
	if err != nil || !info.Art.Present || info.Art.Progressive {
		t.Fatalf("copy has no baseline art: %+v %v", info, err)
	}
	if info, _ := artembed.Inspect(r.onPlayer("Artist/Other/02.flac")); info.Art.Present {
		t.Fatal("a track with no cover got art")
	}
	found := false
	for _, n := range res.EmbedNotes {
		found = found || filepath.Base(n.Path) == "03.ogg"
	}
	if !found {
		t.Fatalf("the unsupported format was not listed: %+v", res.EmbedNotes)
	}
	// The manifest remembers the copy's own size, so the next plan is quiet.
	d, _ := drive.Open(r.player)
	e, _ := d.Music("MUSIC/Artist/Album/01.flac")
	if e.CopySize == 0 || e.Size == e.CopySize {
		t.Fatalf("copy size not recorded: %+v", e)
	}
	again := r.plan(Options{Art: true, Embed: true})
	if again.Changed != 0 || again.New != 0 || again.Pending() != 0 {
		t.Fatalf("second plan wants work: new %d changed %d", again.New, again.Changed)
	}
}

func TestEmbedOffCopiesByteForByte(t *testing.T) {
	r := newRig(t)
	pc := filepath.Join(r.lib, "A", "B", "01.flac")
	put(t, pc, string(tinyFLAC()))
	put(t, filepath.Join(r.lib, "A", "B", "cover.jpg"), string(coverBytes(t)))
	res := r.run(r.plan(Options{Art: true}))
	if res.Embedded != 0 || sum(t, pc) != sum(t, r.onPlayer("A/B/01.flac")) {
		t.Fatalf("embed was off but the copy differs: %+v", res)
	}
}

func TestEmbedFailureFallsBackToAPlainCopy(t *testing.T) {
	r := newRig(t)
	pc := filepath.Join(r.lib, "A", "B", "01.flac")
	put(t, pc, string(tinyFLAC()))
	put(t, filepath.Join(r.lib, "A", "B", "cover.jpg"), "not an image")
	res := r.run(r.plan(Options{Art: true, Embed: true}))
	if res.Embedded != 0 || res.Copied == 0 || len(res.EmbedNotes) == 0 {
		t.Fatalf("a bad cover should leave a plain copy and a note: %+v", res)
	}
	if sum(t, pc) != sum(t, r.onPlayer("A/B/01.flac")) {
		t.Fatal("fallback copy differs")
	}
}

func TestEmbedCopiesOnlyTouchesCopiesListwrightMade(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "B", "01.flac"), string(tinyFLAC()))
	r.run(r.plan(Options{}))
	mine := r.onPlayer("A/B/01.flac")
	// A file somebody put there by hand, in the same folder.
	own := r.onPlayer("A/B/mine.flac")
	put(t, own, string(tinyFLAC()))
	ownSum := sum(t, own)
	d, _ := drive.Open(r.player)
	if err := d.WriteFetched("MUSIC/A/B/cover.jpg", coverBytes(t), "cover", "musicbrainz"); err != nil {
		t.Fatal(err)
	}
	d.Flush()
	n, _, err := EmbedCopies(t.Context(), r.player, []string{"MUSIC/A/B"})
	if err != nil || n != 1 {
		t.Fatalf("embedded %d, err %v", n, err)
	}
	if info, _ := artembed.Inspect(mine); !info.Art.Present {
		t.Fatal("the copy got no art")
	}
	if sum(t, own) != ownSum {
		t.Fatal("a file Listwright did not copy was modified")
	}
	if again := r.plan(Options{}); again.Changed != 0 {
		t.Fatalf("an embedded copy reads as changed: %d", again.Changed)
	}
}
