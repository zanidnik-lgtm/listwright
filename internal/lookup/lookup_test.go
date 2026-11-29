package lookup

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestUserAgentHasVersionAndRepoOnly(t *testing.T) {
	if got, want := UserAgent("0.1.0"), "Listwright/0.1.0 (https://github.com/zanidnik-lgtm/listwright)"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSendsUserAgentAndCachesAnswersAndNotFound(t *testing.T) {
	var n int32
	var ua atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&n, 1)
		ua.Store(r.Header.Get("User-Agent"))
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("hello"))
	}))
	defer srv.Close()
	f := &Fetcher{UserAgent: UserAgent("9"), CacheDir: t.TempDir(), MinInterval: time.Millisecond}
	for i := 0; i < 3; i++ {
		r, err := f.Get(context.Background(), srv.URL+"/ok")
		if err != nil || !r.Found() || string(r.Body) != "hello" {
			t.Fatalf("ok: %v %+v", err, r)
		}
		r, err = f.Get(context.Background(), srv.URL+"/missing")
		if err != nil || r.Found() || r.Status != 404 {
			t.Fatalf("missing: %v %+v", err, r)
		}
	}
	if got := atomic.LoadInt32(&n); got != 2 {
		t.Fatalf("server saw %d requests, want 2 (one per URL): the rest are cache hits, including the not-found", got)
	}
	if reqs, hits := f.Stats(); reqs != 2 || hits != 4 {
		t.Fatalf("stats: %d requests, %d hits", reqs, hits)
	}
	if got := ua.Load().(string); got != "Listwright/9 (https://github.com/zanidnik-lgtm/listwright)" {
		t.Fatalf("User-Agent %q", got)
	}
}

func TestExpiredCacheIsAskedAgainAndStaleServedOffline(t *testing.T) {
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "boom", 500)
			return
		}
		w.Write([]byte("v"))
	}))
	defer srv.Close()
	f := &Fetcher{CacheDir: t.TempDir(), MinInterval: time.Millisecond, TTL: time.Nanosecond}
	if _, err := f.Get(context.Background(), srv.URL+"/x"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if _, err := f.Get(context.Background(), srv.URL+"/x"); err != nil {
		t.Fatal(err)
	}
	if reqs, _ := f.Stats(); reqs != 2 {
		t.Fatalf("an expired answer must be asked again: %d requests", reqs)
	}
	down.Store(true)
	time.Sleep(5 * time.Millisecond)
	r, err := f.Get(context.Background(), srv.URL+"/x")
	if err != nil || string(r.Body) != "v" {
		t.Fatalf("a failing service should fall back to the old answer: %v %+v", err, r)
	}
}

func TestBusyAndOfflineAreNotCached(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "slow down", 429) }))
	f := &Fetcher{CacheDir: t.TempDir(), MinInterval: time.Millisecond}
	if _, err := f.Get(context.Background(), srv.URL); !errors.Is(err, ErrBusy) {
		t.Fatalf("429 should be ErrBusy, got %v", err)
	}
	srv.Close()
	if _, err := f.Get(context.Background(), srv.URL); !errors.Is(err, ErrOffline) {
		t.Fatalf("a closed server should be ErrOffline, got %v", err)
	}
	if reqs, hits := f.Stats(); reqs != 2 || hits != 0 {
		t.Fatalf("failures must not be cached: %d requests, %d hits", reqs, hits)
	}
}

func TestRequestsArePaced(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("x")) }))
	defer srv.Close()
	f := &Fetcher{MinInterval: 80 * time.Millisecond}
	start := time.Now()
	for _, p := range []string{"/a", "/b", "/c"} {
		if _, err := f.Get(context.Background(), srv.URL+p); err != nil {
			t.Fatal(err)
		}
	}
	if el := time.Since(start); el < 150*time.Millisecond {
		t.Fatalf("3 requests took %v: the 2nd and 3rd should each wait 80ms", el)
	}
}

func TestCancelStopsTheWait(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("x")) }))
	defer srv.Close()
	f := &Fetcher{MinInterval: time.Hour}
	if _, err := f.Get(context.Background(), srv.URL+"/first"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := f.Get(ctx, srv.URL+"/second")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > time.Second {
		t.Fatalf("a cancelled wait should return the context error at once: %v after %v", err, time.Since(start))
	}
}
