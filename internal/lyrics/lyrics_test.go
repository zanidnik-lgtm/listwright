package lyrics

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

type fake struct {
	mu      sync.Mutex
	gets    []string
	getBody map[string]string // duration -> body; absent means 404
	search  []record
}

func (f *fake) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.gets = append(f.gets, r.URL.Path+"?"+r.URL.RawQuery)
		switch r.URL.Path {
		case "/api/get":
			if b, ok := f.getBody[r.URL.Query().Get("duration")]; ok {
				w.Write([]byte(b))
				return
			}
			http.NotFound(w, r)
		case "/api/search":
			json.NewEncoder(w).Encode(f.search)
		default:
			http.NotFound(w, r)
		}
	})
}

func client(t *testing.T, f *fake) *Client {
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, F: &lookup.Fetcher{CacheDir: t.TempDir(), MinInterval: time.Millisecond, UserAgent: lookup.UserAgent("test")}}
}

func rec(artist, title string, dur float64, synced, plain string) record {
	d, _ := json.Marshal(dur)
	return record{ArtistName: artist, TrackName: title, Duration: d, SyncedLyrics: synced, PlainLyrics: plain}
}

func TestSyncedPreferredOverPlain(t *testing.T) {
	f := &fake{getBody: map[string]string{"200": `{"artistName":"A","trackName":"T","duration":200,"plainLyrics":"words","syncedLyrics":"[00:01.00]words"}`}}
	r, err := client(t, f).Find(context.Background(), Track{Artist: "A", Title: "T", Album: "Al", Duration: 200})
	if err != nil || !r.Found() || !r.Synced || r.Text != "[00:01.00]words" {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestPlainUsedWhenNoSynced(t *testing.T) {
	f := &fake{getBody: map[string]string{"200": `{"artistName":"A","trackName":"T","duration":200,"plainLyrics":"just words","syncedLyrics":null}`}}
	r, _ := client(t, f).Find(context.Background(), Track{Artist: "A", Title: "T", Duration: 200})
	if !r.Found() || r.Synced || r.Text != "just words" {
		t.Fatalf("%+v", r)
	}
}

func TestInstrumentalHasNoLyrics(t *testing.T) {
	f := &fake{getBody: map[string]string{"90": `{"artistName":"A","trackName":"T","duration":90,"instrumental":true,"plainLyrics":null,"syncedLyrics":null}`}}
	r, err := client(t, f).Find(context.Background(), Track{Artist: "A", Title: "T", Duration: 90})
	if err != nil || r.Found() || !r.Instrumental {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestSendsOnlyNamesAndDuration(t *testing.T) {
	f := &fake{getBody: map[string]string{"200": `{"plainLyrics":"x","artistName":"A","trackName":"T"}`}}
	if _, err := client(t, f).Find(context.Background(), Track{Artist: "Björk", Title: "Jóga", Album: "Homogenic", Duration: 200}); err != nil {
		t.Fatal(err)
	}
	if len(f.gets) != 1 {
		t.Fatalf("%v", f.gets)
	}
	u := f.gets[0]
	for _, want := range []string{"artist_name=Bj%C3%B6rk", "track_name=J%C3%B3ga", "album_name=Homogenic", "duration=200"} {
		if !strings.Contains(u, want) {
			t.Fatalf("%s lacks %s", u, want)
		}
	}
}

func TestFallsBackToSearchWhenGetMisses(t *testing.T) {
	f := &fake{search: []record{rec("Other", "T", 200, "", "no"), rec("A", "T", 201, "[00:01.00]hi", "hi")}}
	r, _ := client(t, f).Find(context.Background(), Track{Artist: "A", Title: "T", Duration: 200})
	if !r.Found() || r.Text != "[00:01.00]hi" {
		t.Fatalf("%+v (%v)", r, f.gets)
	}
	if len(f.gets) != 2 {
		t.Fatalf("want get then search: %v", f.gets)
	}
}

func TestSearchRejectsOtherLengthsAndAccentFoldsNames(t *testing.T) {
	f := &fake{search: []record{rec("BJÖRK", "JOGA", 400, "", "far away version"), rec("björk", "Jóga", 304, "", "right one")}}
	r, _ := client(t, f).Find(context.Background(), Track{Artist: "Björk", Title: "Jóga", Duration: 305})
	if r.Text != "right one" {
		t.Fatalf("a 400s candidate is not a 305s track: %+v", r)
	}
	f2 := &fake{search: []record{rec("BJÖRK", "JOGA", 305, "", "folded names match")}}
	r, _ = client(t, f2).Find(context.Background(), Track{Artist: "Björk", Title: "Jóga"})
	if r.Text != "folded names match" {
		t.Fatalf("accent and case folding should match without a length: %+v", r)
	}
}

func TestWithoutLengthOnlyASingleMatchIsTaken(t *testing.T) {
	f := &fake{search: []record{rec("A", "T", 200, "", "one"), rec("A", "T", 250, "", "two")}}
	r, err := client(t, f).Find(context.Background(), Track{Artist: "A", Title: "T"})
	if err != nil || r.Found() || !r.Ambiguous {
		t.Fatalf("two candidates and no length must be ambiguous: %v %+v", err, r)
	}
	if len(f.gets) != 1 || !strings.Contains(f.gets[0], "/api/search") {
		t.Fatalf("without a length there is no /api/get: %v", f.gets)
	}
}

func TestNothingFound(t *testing.T) {
	f := &fake{search: []record{}}
	r, err := client(t, f).Find(context.Background(), Track{Artist: "A", Title: "T", Duration: 10})
	if err != nil || r.Found() || r.Instrumental || r.Ambiguous {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestSecondRunIsServedFromTheCache(t *testing.T) {
	f := &fake{}
	c := client(t, f)
	for i := 0; i < 3; i++ {
		if _, err := c.Find(context.Background(), Track{Artist: "A", Title: "T", Duration: 10}); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.gets) != 2 { // one /api/get and one /api/search, then only cache hits
		t.Fatalf("server saw %v", f.gets)
	}
	if _, hits := c.F.Stats(); hits != 4 {
		t.Fatalf("hits %d", hits)
	}
}

func TestMissingTagsAreAnError(t *testing.T) {
	if _, err := (&Client{F: &lookup.Fetcher{}}).Find(context.Background(), Track{Artist: "A"}); err == nil {
		t.Fatal("no title should not reach the network")
	}
}
