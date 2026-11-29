package coverart

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/lookup"
)

const (
	id1 = "11111111-1111-1111-1111-111111111111"
	id2 = "22222222-2222-2222-2222-222222222222"
)

var jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3}

type fakeMB struct {
	mu       sync.Mutex
	queries  []string
	uas      []string
	releases []map[string]any
	covers   map[string][]byte // mbid -> front-500 body; absent = 404
	caaHits  []string
}

func (f *fakeMB) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.uas = append(f.uas, r.Header.Get("User-Agent"))
		switch {
		case r.URL.Path == "/ws/2/release":
			f.queries = append(f.queries, r.URL.Query().Get("query"))
			json.NewEncoder(w).Encode(map[string]any{"releases": f.releases})
		case strings.HasPrefix(r.URL.Path, "/caa/release/"):
			f.caaHits = append(f.caaHits, r.URL.Path)
			id := strings.Split(r.URL.Path, "/")[3]
			if b, ok := f.covers[id]; ok {
				w.Write(b)
				return
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

func rel(id string, score int, artist string) map[string]any {
	return map[string]any{"id": id, "score": score, "title": "Al",
		"artist-credit": []map[string]any{{"name": artist, "artist": map[string]any{"name": artist}}}}
}

func client(t *testing.T, f *fakeMB) *Client {
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	ua := lookup.UserAgent("test")
	return &Client{MusicBrainzURL: srv.URL, ArchiveURL: srv.URL + "/caa",
		MB:  &lookup.Fetcher{UserAgent: ua, CacheDir: t.TempDir(), MinInterval: time.Millisecond},
		CAA: &lookup.Fetcher{UserAgent: ua, CacheDir: t.TempDir(), MinInterval: time.Millisecond}}
}

func TestConfidentMatchFetchesTheFrontImage(t *testing.T) {
	f := &fakeMB{releases: []map[string]any{rel(id1, 100, "Björk")}, covers: map[string][]byte{id1: jpeg}}
	r, err := client(t, f).Find(context.Background(), "Björk", `Homo "genic"`)
	if err != nil || !r.Found() || r.MBID != id1 || len(f.caaHits) != 1 || f.caaHits[0] != "/caa/release/"+id1+"/front-500" {
		t.Fatalf("%v %+v %v", err, r, f.caaHits)
	}
	if want := `artist:"Björk" AND release:"Homo \"genic\""`; f.queries[0] != want {
		t.Fatalf("query %q, want %q", f.queries[0], want)
	}
	for _, ua := range f.uas {
		if ua != "Listwright/test (https://github.com/zanidnik-lgtm/listwright)" {
			t.Fatalf("User-Agent %q", ua)
		}
	}
}

func TestLowScoreOrWrongArtistIsNeverAccepted(t *testing.T) {
	f := &fakeMB{releases: []map[string]any{rel(id1, 89, "Björk"), rel(id2, 100, "Someone Else")}, covers: map[string][]byte{id1: jpeg, id2: jpeg}}
	r, err := client(t, f).Find(context.Background(), "Björk", "Al")
	if err != nil || r.Found() || !r.NoRelease {
		t.Fatalf("%v %+v", err, r)
	}
	if len(f.caaHits) != 0 {
		t.Fatalf("the archive was asked about a release that was not trusted: %v", f.caaHits)
	}
	// 90 exactly is trusted.
	f2 := &fakeMB{releases: []map[string]any{rel(id1, 90, "Björk")}, covers: map[string][]byte{id1: jpeg}}
	if r, _ := client(t, f2).Find(context.Background(), "Björk", "Al"); !r.Found() {
		t.Fatalf("score 90 should pass: %+v", r)
	}
}

func TestArtistIsMatchedAfterAccentFolding(t *testing.T) {
	f := &fakeMB{releases: []map[string]any{rel(id1, 98, "BJORK")}, covers: map[string][]byte{id1: jpeg}}
	if r, _ := client(t, f).Find(context.Background(), "Björk", "Al"); !r.Found() {
		t.Fatalf("%+v", r)
	}
}

func TestNextConfidentReleaseIsTriedWhenOneHasNoCover(t *testing.T) {
	f := &fakeMB{releases: []map[string]any{rel(id1, 100, "A"), rel(id2, 95, "A")}, covers: map[string][]byte{id2: jpeg}}
	r, _ := client(t, f).Find(context.Background(), "A", "Al")
	if !r.Found() || r.MBID != id2 || len(f.caaHits) != 2 {
		t.Fatalf("%+v %v", r, f.caaHits)
	}
}

func TestNoFrontImageAndNonJPEG(t *testing.T) {
	f := &fakeMB{releases: []map[string]any{rel(id1, 100, "A")}, covers: map[string][]byte{}}
	if r, err := client(t, f).Find(context.Background(), "A", "Al"); err != nil || r.Found() || !r.NoCover {
		t.Fatalf("%v %+v", err, r)
	}
	f = &fakeMB{releases: []map[string]any{rel(id1, 100, "A")}, covers: map[string][]byte{id1: []byte("<html>not an image</html>")}}
	if r, _ := client(t, f).Find(context.Background(), "A", "Al"); r.Found() {
		t.Fatalf("something that is not a JPEG was taken: %+v", r)
	}
}

func TestBadReleaseIDsAreNotUsedInAURL(t *testing.T) {
	f := &fakeMB{releases: []map[string]any{rel("../../etc/passwd", 100, "A")}, covers: map[string][]byte{}}
	r, _ := client(t, f).Find(context.Background(), "A", "Al")
	if r.Found() || len(f.caaHits) != 0 {
		t.Fatalf("%+v %v", r, f.caaHits)
	}
}

func TestSecondRunAsksNothingAndMusicBrainzIsPaced(t *testing.T) {
	f := &fakeMB{releases: []map[string]any{rel(id1, 100, "A")}, covers: map[string][]byte{id1: jpeg}}
	c := client(t, f)
	c.MB.MinInterval = 90 * time.Millisecond
	start := time.Now()
	for _, al := range []string{"One", "Two", "Three"} { // three different searches
		if _, err := c.Find(context.Background(), "A", al); err != nil {
			t.Fatal(err)
		}
	}
	if el := time.Since(start); el < 170*time.Millisecond {
		t.Fatalf("3 MusicBrainz requests took %v: they must be spaced by the interval", el)
	}
	reqs, _ := c.MB.Stats()
	for _, al := range []string{"One", "Two", "Three"} {
		c.Find(context.Background(), "A", al)
	}
	if again, hits := c.MB.Stats(); again != reqs || hits != 3 {
		t.Fatalf("a repeat run must be served from the cache: %d -> %d requests, %d hits", reqs, again, hits)
	}
	if _, hits := c.CAA.Stats(); hits < 3 {
		t.Fatalf("archive cache hits %d", hits)
	}
}

func TestCancelDuringTheWaitReturnsAtOnce(t *testing.T) {
	f := &fakeMB{releases: []map[string]any{}}
	c := client(t, f)
	c.MB.MinInterval = time.Hour
	if _, err := c.Find(context.Background(), "A", "One"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := c.Find(ctx, "A", "Two"); err == nil || time.Since(start) > time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
}

func TestMissingNamesAreAnError(t *testing.T) {
	if _, err := (&Client{}).Find(context.Background(), "A", ""); err == nil {
		t.Fatal("no album should not reach the network")
	}
}
