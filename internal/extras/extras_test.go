package extras

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/coverart"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
	"github.com/zanidnik-lgtm/listwright/internal/lookup"
	"github.com/zanidnik-lgtm/listwright/internal/lyrics"
)

// id3 builds a tiny MP3 with an ID3v2.4 tag: enough for the tag reader.
func id3(artist, title, album string) []byte {
	frame := func(id, text string) []byte {
		body := append([]byte{3}, text...) // 3 = UTF-8 (ID3v2.4)
		f := append([]byte(id), 0, 0, 0, 0, 0, 0)
		binary.BigEndian.PutUint32(f[4:8], uint32(len(body)))
		return append(f, body...)
	}
	var frames []byte
	if title != "" {
		frames = append(frames, frame("TIT2", title)...)
	}
	if artist != "" {
		frames = append(frames, frame("TPE1", artist)...)
	}
	if album != "" {
		frames = append(frames, frame("TALB", album)...)
	}
	n := len(frames)
	hdr := []byte{'I', 'D', '3', 4, 0, 0, byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
	return append(append(hdr, frames...), bytes.Repeat([]byte{0xff, 0xfb, 0x90, 0}, 8)...)
}

func put(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

type lrclib struct {
	hits  int32
	lyric map[string]record // by lower-cased track title
}

type record struct {
	Artist, Track, Synced, Plain string
	Instrumental                 bool
}

func (l *lrclib) server(t *testing.T) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&l.hits, 1)
		if r.URL.Path != "/api/search" {
			http.NotFound(w, r) // no duration is ever known for these fake mp3s
			return
		}
		var out []map[string]any
		if rec, ok := l.lyric[strings.ToLower(r.URL.Query().Get("track_name"))]; ok {
			out = append(out, map[string]any{"artistName": rec.Artist, "trackName": rec.Track, "duration": 200,
				"instrumental": rec.Instrumental, "syncedLyrics": rec.Synced, "plainLyrics": rec.Plain})
		}
		json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(s.Close)
	return s
}

func clients(t *testing.T, base string) Clients {
	return Clients{Lyrics: &lyrics.Client{BaseURL: base, F: &lookup.Fetcher{CacheDir: t.TempDir(), MinInterval: time.Millisecond}}}
}

func sum(t *testing.T, path string) [32]byte {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

func TestScanCountsWhatIsMissing(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "A", "Al", "01.mp3"), id3("A", "One", "Al"))
	put(t, filepath.Join(root, "A", "Al", "02.mp3"), id3("A", "Two", "Al"))
	put(t, filepath.Join(root, "A", "Al", "02.lrc"), []byte("[00:01.00]mine"))
	put(t, filepath.Join(root, "A", "Al", "03.mp3"), id3("", "", ""))
	p, err := Scan(context.Background(), root, Options{Lyrics: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Tracks != 3 || p.LyricsHave != 1 || p.LyricsNeed != 1 || p.LyricsUntagged != 1 {
		t.Fatalf("%+v", p)
	}
	if len(p.NeedLyrics) != 1 || p.NeedLyrics[0].Label != "A - One" {
		t.Fatalf("%+v", p.NeedLyrics)
	}
}

func TestRunWritesLrcBesideTrackRecordsItAndNeverTouchesAudio(t *testing.T) {
	root := t.TempDir()
	track := filepath.Join(root, "A", "Al", "01 - One.mp3")
	put(t, track, id3("Björk", "One", "Al"))
	put(t, filepath.Join(root, "A", "Al", "02 - Two.mp3"), id3("Björk", "Two", "Al"))
	put(t, filepath.Join(root, "A", "Al", "03 - Three.mp3"), id3("Björk", "Three", "Al"))
	put(t, filepath.Join(root, "A", "Al", "04 - Four.mp3"), id3("Björk", "Four", "Al"))
	before := sum(t, track)
	fake := &lrclib{lyric: map[string]record{
		"one":   {"BJORK", "One", "[00:01.00]synced words", "synced words", false}, // artist spelt without the accent
		"two":   {"Björk", "Two", "", "plain words only", false},
		"three": {"Björk", "Three", "", "", true},
	}}
	p, _ := Scan(context.Background(), root, Options{Lyrics: true})
	res := p.Run(context.Background(), clients(t, fake.server(t).URL), nil)
	if res.LyricsFound != 2 || res.LyricsSkipped != 1 || res.LyricsNotFound != 1 || res.Error != "" {
		t.Fatalf("%+v", res)
	}
	got, err := os.ReadFile(filepath.Join(root, "A", "Al", "01 - One.lrc"))
	if err != nil || string(got) != "[00:01.00]synced words\n" || bytes.HasPrefix(got, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("lrc = %q (%v)", got, err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "A", "Al", "02 - Two.lrc")); string(b) != "plain words only\n" {
		t.Fatalf("plain = %q", b)
	}
	for _, n := range []string{"03 - Three.lrc", "04 - Four.lrc"} {
		if _, err := os.Stat(filepath.Join(root, "A", "Al", n)); err == nil {
			t.Fatalf("%s should not exist", n)
		}
	}
	if sum(t, track) != before {
		t.Fatal("an audio file was modified")
	}
	// Unmatched items are listed with a reason, not hidden.
	reasons := map[string]string{}
	for _, e := range res.Unmatched {
		reasons[e.Label] = e.Status + ": " + e.Detail
	}
	if !strings.Contains(reasons["Björk - Three"], "instrumental") || !strings.HasPrefix(reasons["Björk - Four"], "notfound") {
		t.Fatalf("unmatched: %v", reasons)
	}
	// Everything written is recorded in the manifest, so it may be replaced later; nothing else is.
	d, _ := drive.Open(root)
	if e, ok := d.Fetched("A/Al/01 - One.lrc"); !ok || e.Kind != "lyrics" || e.Source != "lrclib" {
		t.Fatalf("not recorded: %+v", e)
	}
	if _, ok := d.Fetched("A/Al/03 - Three.lrc"); ok {
		t.Fatal("recorded a file that was never written")
	}
	if p2, _ := Scan(context.Background(), root, Options{Lyrics: true}); p2.LyricsHave != 2 || p2.LyricsNeed != 2 {
		t.Fatalf("a second scan sees the new files: %+v", p2)
	}
}

func TestAnLrcThatAppearedAfterTheScanIsNeverOverwritten(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "x", "01.mp3"), id3("A", "One", "Al"))
	fake := &lrclib{lyric: map[string]record{"one": {"A", "One", "[00:01.00]new", "new", false}}}
	p, _ := Scan(context.Background(), root, Options{Lyrics: true})
	user := filepath.Join(root, "x", "01.lrc")
	put(t, user, []byte("the user's lyrics"))
	res := p.Run(context.Background(), clients(t, fake.server(t).URL), nil)
	if res.LyricsFound != 0 || res.LyricsSkipped != 1 {
		t.Fatalf("%+v", res)
	}
	if b, _ := os.ReadFile(user); string(b) != "the user's lyrics" {
		t.Fatalf("user's .lrc overwritten: %q", b)
	}
}

func TestAnExistingLrcIsNotEvenAskedFor(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "01.mp3"), id3("A", "One", "Al"))
	put(t, filepath.Join(root, "01.lrc"), []byte("mine"))
	fake := &lrclib{}
	p, _ := Scan(context.Background(), root, Options{Lyrics: true})
	p.Run(context.Background(), clients(t, fake.server(t).URL), nil)
	if atomic.LoadInt32(&fake.hits) != 0 {
		t.Fatal("asked the network about a track that already has lyrics")
	}
}

func TestCancelStopsAndKeepsWhatWasWritten(t *testing.T) {
	root := t.TempDir()
	fake := &lrclib{lyric: map[string]record{}}
	for _, n := range []string{"a", "b", "c", "d"} {
		put(t, filepath.Join(root, n+".mp3"), id3("A", n, "Al"))
		fake.lyric[n] = record{"A", n, "[00:01.00]" + n, n, false}
	}
	p, _ := Scan(context.Background(), root, Options{Lyrics: true})
	ctx, cancel := context.WithCancel(context.Background())
	var seen int
	res := p.Run(ctx, clients(t, fake.server(t).URL), func(pr Progress) {
		seen++
		if pr.Done == 2 {
			cancel() // after two are done
		}
	})
	if !res.Cancelled || res.LyricsFound != 2 {
		t.Fatalf("%+v", res)
	}
	d, _ := drive.Open(root)
	if _, ok := d.Fetched("a.lrc"); !ok {
		t.Fatal("what was written before the cancel is not in the manifest")
	}
	if _, err := os.Stat(filepath.Join(root, "c.lrc")); err == nil {
		t.Fatal("kept going after cancel")
	}
}

func TestOnlyTheGivenFoldersAreCovered(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "A", "One", "01.mp3"), id3("A", "x", "One"))
	put(t, filepath.Join(root, "A", "Two", "01.mp3"), id3("A", "y", "Two"))
	p, _ := Scan(context.Background(), root, Options{Lyrics: true, Dirs: []string{"a/one"}})
	if p.Tracks != 1 || p.NeedLyrics[0].Label != "A - x" {
		t.Fatalf("%+v", p)
	}
}

func TestOfflineStopsTheRunWithAMessage(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "01.mp3"), id3("A", "One", "Al"))
	put(t, filepath.Join(root, "02.mp3"), id3("A", "Two", "Al"))
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	p, _ := Scan(context.Background(), root, Options{Lyrics: true})
	res := p.Run(context.Background(), clients(t, url), nil)
	if !strings.Contains(res.Error, "could not reach") || res.LyricsFound != 0 {
		t.Fatalf("%+v", res)
	}
}

// id3Pic is id3 plus an embedded front picture (an APIC frame).
func id3Pic(artist, title, album string) []byte {
	base := id3(artist, title, album)
	n := int(base[6])<<21 | int(base[7])<<14 | int(base[8])<<7 | int(base[9])
	frames := base[10 : 10+n]
	body := append([]byte{0}, []byte("image/jpeg\x00")...)
	body = append(body, 3, 0)
	body = append(body, 0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3)
	f := append([]byte("APIC"), 0, 0, 0, 0, 0, 0)
	binary.BigEndian.PutUint32(f[4:8], uint32(len(body)))
	frames = append(append([]byte{}, frames...), append(f, body...)...)
	m := len(frames)
	hdr := []byte{'I', 'D', '3', 4, 0, 0, byte(m >> 21 & 0x7f), byte(m >> 14 & 0x7f), byte(m >> 7 & 0x7f), byte(m & 0x7f)}
	return append(append(hdr, frames...), base[10+n:]...)
}

const mbid = "33333333-3333-3333-3333-333333333333"

var coverJPEG = []byte{0xFF, 0xD8, 0xFF, 0xE0, 9, 9, 9}

// artServer is a fake MusicBrainz + Cover Art Archive. Albums named "Known" match with the given score.
type artServer struct {
	mb, caa int32
	score   int
}

func (a *artServer) clients(t *testing.T) Clients {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ws/2/release":
			atomic.AddInt32(&a.mb, 1)
			q := r.URL.Query().Get("query")
			var rels []map[string]any
			if strings.Contains(q, `release:"Known"`) {
				rels = append(rels, map[string]any{"id": mbid, "score": a.score,
					"artist-credit": []map[string]any{{"name": "Artist", "artist": map[string]any{"name": "Artist"}}}})
			}
			json.NewEncoder(w).Encode(map[string]any{"releases": rels})
		case strings.HasPrefix(r.URL.Path, "/caa/release/"):
			atomic.AddInt32(&a.caa, 1)
			w.Write(coverJPEG)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return Clients{Cover: &coverart.Client{MusicBrainzURL: srv.URL, ArchiveURL: srv.URL + "/caa",
		MB:  &lookup.Fetcher{CacheDir: t.TempDir(), MinInterval: time.Millisecond},
		CAA: &lookup.Fetcher{CacheDir: t.TempDir(), MinInterval: time.Millisecond}}}
}

func TestAlbumsWithAnyArtAreNotAskedAbout(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "A", "cover", "01.mp3"), id3("Artist", "x", "Known"))
	put(t, filepath.Join(root, "A", "cover", "cover.jpg"), []byte("x"))
	put(t, filepath.Join(root, "A", "folder", "01.mp3"), id3("Artist", "x", "Known"))
	put(t, filepath.Join(root, "A", "folder", "Folder.JPG"), []byte("x"))
	put(t, filepath.Join(root, "A", "png", "01.mp3"), id3("Artist", "x", "Known"))
	put(t, filepath.Join(root, "A", "png", "scan.png"), []byte("x"))
	put(t, filepath.Join(root, "A", "emb", "01.mp3"), id3Pic("Artist", "x", "Known"))
	put(t, filepath.Join(root, "A", "none", "01.mp3"), id3("Artist", "x", "Known"))
	p, err := Scan(context.Background(), root, Options{Cover: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Albums != 5 || p.ArtHave != 4 || p.ArtNeed != 1 || p.NeedArt[0].Path != "A/none" {
		t.Fatalf("%+v", p)
	}
	as := &artServer{score: 100}
	res := p.Run(context.Background(), as.clients(t), nil)
	if res.ArtFound != 1 || atomic.LoadInt32(&as.mb) != 1 {
		t.Fatalf("%+v mb=%d", res, as.mb)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "A", "none", "cover.jpg")); !bytes.Equal(b, coverJPEG) {
		t.Fatalf("cover.jpg = %v", b)
	}
	d, _ := drive.Open(root)
	if e, ok := d.Fetched("A/none/cover.jpg"); !ok || e.Kind != "cover" || e.Source != "musicbrainz" {
		t.Fatalf("not recorded: %+v", e)
	}
	if p2, _ := Scan(context.Background(), root, Options{Cover: true}); p2.ArtNeed != 0 || p2.ArtHave != 5 {
		t.Fatalf("a second scan sees the new cover: %+v", p2)
	}
}

func TestLowConfidenceAndUnknownAlbumsAreListedNotHidden(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "Known", "01.mp3"), id3("Artist", "x", "Known"))
	put(t, filepath.Join(root, "Other", "01.mp3"), id3("Artist", "x", "Unknown Album"))
	put(t, filepath.Join(root, "Untagged", "01.mp3"), id3("Artist", "x", ""))
	put(t, filepath.Join(root, "Mixed", "01.mp3"), id3("Artist", "x", "Known"))
	put(t, filepath.Join(root, "Mixed", "02.mp3"), id3("Artist", "x", "Other"))
	p, _ := Scan(context.Background(), root, Options{Cover: true})
	if p.ArtNeed != 2 || p.ArtUntagged != 2 {
		t.Fatalf("%+v", p)
	}
	as := &artServer{score: 80} // below the threshold
	res := p.Run(context.Background(), as.clients(t), nil)
	if res.ArtFound != 0 || res.ArtNotFound != 2 || atomic.LoadInt32(&as.caa) != 0 {
		t.Fatalf("%+v caa=%d", res, as.caa)
	}
	for _, e := range res.Unmatched {
		if e.Kind != KindCover || e.Status != "notfound" || e.Detail == "" {
			t.Fatalf("%+v", e)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "Known", "cover.jpg")); err == nil {
		t.Fatal("wrote a cover from a low-confidence match")
	}
}

func TestACoverThatAppearedAfterTheScanIsNeverOverwritten(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "Known", "01.mp3"), id3("Artist", "x", "Known"))
	p, _ := Scan(context.Background(), root, Options{Cover: true})
	mine := filepath.Join(root, "Known", "cover.jpg")
	put(t, mine, []byte("the user's picture"))
	res := p.Run(context.Background(), (&artServer{score: 100}).clients(t), nil)
	if res.ArtFound != 0 || res.ArtSkipped != 1 {
		t.Fatalf("%+v", res)
	}
	if b, _ := os.ReadFile(mine); string(b) != "the user's picture" {
		t.Fatalf("overwritten: %q", b)
	}
}

func TestLyricsAndCoverRunTogetherAndCancelStopsBoth(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "Known", "01.mp3"), id3("Artist", "One", "Known"))
	fake := &lrclib{lyric: map[string]record{"one": {"Artist", "One", "[00:01.00]x", "x", false}}}
	cl := (&artServer{score: 100}).clients(t)
	cl.Lyrics = clients(t, fake.server(t).URL).Lyrics
	p, _ := Scan(context.Background(), root, Options{Lyrics: true, Cover: true})
	var phases []string
	res := p.Run(context.Background(), cl, func(pr Progress) {
		if len(phases) == 0 || phases[len(phases)-1] != pr.Phase {
			phases = append(phases, pr.Phase)
		}
	})
	if res.LyricsFound != 1 || res.ArtFound != 1 || strings.Join(phases, ",") != "lyrics,art" {
		t.Fatalf("%+v %v", res, phases)
	}
	// Cancelled before the art step: no cover is written.
	root2 := t.TempDir()
	put(t, filepath.Join(root2, "Known", "01.mp3"), id3("Artist", "One", "Known"))
	p2, _ := Scan(context.Background(), root2, Options{Cover: true})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := p2.Run(ctx, cl, nil); !r.Cancelled || r.ArtFound != 0 {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(root2, "Known", "cover.jpg")); err == nil {
		t.Fatal("wrote after cancel")
	}
}
