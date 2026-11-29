package lastfm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fake is a Last.fm stand-in: no test here talks to the real service.
type fake struct {
	mu    sync.Mutex
	hits  []time.Time
	query []map[string]string
	h     http.HandlerFunc
}

func (f *fake) server(t *testing.T) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.hits = append(f.hits, time.Now())
		q := map[string]string{}
		for k, v := range r.URL.Query() {
			q[k] = v[0]
		}
		f.query = append(f.query, q)
		f.mu.Unlock()
		f.h(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

const similarJSON = `{"similarartists":{"artist":[{"name":"Portishead","match":"1"},{"name":"Tricky","match":0.55},{"name":"","match":"0.1"}]}}`

func client(t *testing.T, s *httptest.Server) *Client {
	return &Client{Key: "SECRETKEY123", BaseURL: s.URL + "/", CacheDir: t.TempDir(), MinInterval: time.Millisecond}
}

func TestSimilarParsesStringAndNumberMatch(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(similarJSON)) }}
	c := client(t, f.server(t))
	got, err := c.Similar(context.Background(), "Massive Attack", 50)
	if err != nil || len(got) != 2 || got[0].Name != "Portishead" || got[0].Match != 1 || got[1].Match != 0.55 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestSingleArtistObjectAndEmpty(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"similarartists":{"artist":{"name":"Only One","match":"0.4"}}}`))
	}}
	got, err := client(t, f.server(t)).Similar(context.Background(), "x", 5)
	if err != nil || len(got) != 1 || got[0].Name != "Only One" {
		t.Fatalf("object form: %+v %v", got, err)
	}
	f2 := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"similarartists":{"artist":[]}}`)) }}
	got, err = client(t, f2.server(t)).Similar(context.Background(), "x", 5)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty: %+v %v", got, err)
	}
}

func TestOnlyTheArtistNameIsSent(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(similarJSON)) }}
	c := client(t, f.server(t))
	if _, err := c.Similar(context.Background(), "Björk", 20); err != nil {
		t.Fatal(err)
	}
	q := f.query[0]
	allowed := map[string]bool{"method": true, "artist": true, "api_key": true, "format": true, "autocorrect": true, "limit": true}
	for k := range q {
		if !allowed[k] {
			t.Errorf("unexpected parameter %q sent to Last.fm", k)
		}
	}
	if q["artist"] != "Björk" || q["method"] != "artist.getsimilar" || q["api_key"] != "SECRETKEY123" {
		t.Errorf("query = %v", q)
	}
}

func TestCacheAvoidsSecondRequestAndHoldsNoKey(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(similarJSON)) }}
	c := client(t, f.server(t))
	c.Similar(context.Background(), "Massive Attack", 50)
	c.Similar(context.Background(), "  massive ATTACK ", 50) // same question once folded
	if c.Requests != 1 || len(f.hits) != 1 {
		t.Fatalf("requests = %d, server hits = %d, want 1", c.Requests, len(f.hits))
	}
	files, _ := os.ReadDir(c.CacheDir)
	if len(files) != 1 {
		t.Fatalf("cache files: %d", len(files))
	}
	data, _ := os.ReadFile(filepath.Join(c.CacheDir, files[0].Name()))
	if strings.Contains(string(data), "SECRETKEY") || strings.Contains(files[0].Name(), "SECRET") {
		t.Fatal("the key reached the cache")
	}
}

func TestRateLimitPacesRequests(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(similarJSON)) }}
	c := client(t, f.server(t))
	c.MinInterval = 60 * time.Millisecond
	for _, a := range []string{"a", "b", "c", "d"} {
		if _, err := c.Similar(context.Background(), a, 5); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i < len(f.hits); i++ {
		if gap := f.hits[i].Sub(f.hits[i-1]); gap < 50*time.Millisecond {
			t.Errorf("requests %d and %d were %v apart", i-1, i, gap)
		}
	}
}

func TestDefaultPaceIsAboutFivePerSecond(t *testing.T) {
	if (&Client{}).interval() != 200*time.Millisecond {
		t.Fatal("default interval is not 200ms")
	}
}

func TestBadKeyIsReportedWhateverTheStatus(t *testing.T) {
	for _, status := range []int{200, 403} {
		f := &fake{h: func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			w.Write([]byte(`{"error":10,"message":"Invalid API key - You must be granted a valid key by last.fm"}`))
		}}
		_, err := client(t, f.server(t)).Similar(context.Background(), "x", 5)
		if !errors.Is(err, ErrBadKey) {
			t.Errorf("status %d: err = %v, want ErrBadKey", status, err)
		}
	}
}

func TestRateLimitedAndUnknownErrorsHideTheKey(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"error":29,"message":"rate"}`)) }}
	if _, err := client(t, f.server(t)).Similar(context.Background(), "x", 5); !errors.Is(err, ErrRate) {
		t.Errorf("err = %v", err)
	}
	f2 := &fake{h: func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"error":8,"message":"operation failed for key SECRETKEY123"}`))
	}}
	_, err := client(t, f2.server(t)).Similar(context.Background(), "x", 5)
	if err == nil || strings.Contains(err.Error(), "SECRETKEY") {
		t.Errorf("err = %v", err)
	}
}

func TestUnknownArtistIsAnEmptyCachedAnswer(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"error":6,"message":"The artist you supplied could not be found"}`))
	}}
	c := client(t, f.server(t))
	for i := 0; i < 2; i++ {
		got, err := c.Similar(context.Background(), "Nobody", 5)
		if err != nil || len(got) != 0 {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if c.Requests != 1 {
		t.Errorf("requests = %d", c.Requests)
	}
}

func TestOfflineIsErrOfflineAndNeverLeaksTheKey(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) {}}
	s := f.server(t)
	c := client(t, s)
	s.Close() // nothing listens any more
	_, err := c.Similar(context.Background(), "x", 5)
	if !errors.Is(err, ErrOffline) || strings.Contains(err.Error(), "SECRETKEY") || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("err = %v", err)
	}
	f5 := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }}
	if _, err := client(t, f5.server(t)).Similar(context.Background(), "x", 5); !errors.Is(err, ErrOffline) {
		t.Errorf("503: %v", err)
	}
}

func TestOfflineFallsBackToAStaleCacheEntry(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(similarJSON)) }}
	s := f.server(t)
	c := client(t, s)
	c.TTL = time.Hour
	if _, err := c.Similar(context.Background(), "Massive Attack", 50); err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(c.CacheDir)
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(filepath.Join(c.CacheDir, files[0].Name()), old, old)
	s.Close()
	got, err := c.Similar(context.Background(), "Massive Attack", 50)
	if err != nil || len(got) != 2 {
		t.Fatalf("stale fallback: %+v %v", got, err)
	}
}

func TestNoKeyMakesNoRequest(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(similarJSON)) }}
	c := client(t, f.server(t))
	c.Key = ""
	if _, err := c.Similar(context.Background(), "x", 5); !errors.Is(err, ErrNoKey) || len(f.hits) != 0 {
		t.Fatalf("err = %v, hits = %d", err, len(f.hits))
	}
}

func TestTopTags(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"toptags":{"tag":[{"name":"Trip-Hop","count":100},{"name":"electronic","count":80},{"name":"Bristol","count":3}]}}`))
	}}
	got, err := client(t, f.server(t)).TopTags(context.Background(), "Massive Attack", 2)
	if err != nil || len(got) != 2 || got[0] != "trip-hop" {
		t.Fatalf("%v %v", got, err)
	}
}

func TestCheckAsksOnceAndSkipsTheCache(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"artist":{"name":"Radiohead"}}`)) }}
	c := client(t, f.server(t))
	for i := 0; i < 2; i++ { // a second check must hit the network again: the cache says nothing about the key
		if err := c.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.query) != 2 || f.query[0]["method"] != "artist.getinfo" || f.query[0]["artist"] != CheckArtist {
		t.Fatalf("queries: %v", f.query)
	}
	if ents, _ := os.ReadDir(c.CacheDir); len(ents) != 0 {
		t.Fatalf("Check cached something: %v", ents)
	}
}

func TestCheckErrors(t *testing.T) {
	f := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"error":10,"message":"Invalid API key - SECRETKEY123"}`)) }}
	if err := client(t, f.server(t)).Check(context.Background()); !errors.Is(err, ErrBadKey) || strings.Contains(err.Error(), "SECRETKEY123") {
		t.Fatalf("bad key: %v", err)
	}
	if err := (&Client{}).Check(context.Background()); !errors.Is(err, ErrNoKey) {
		t.Fatalf("no key: %v", err)
	}
	odd := &fake{h: func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) }}
	if err := client(t, odd.server(t)).Check(context.Background()); err == nil {
		t.Fatal("an empty answer passed as a working key")
	}
}
