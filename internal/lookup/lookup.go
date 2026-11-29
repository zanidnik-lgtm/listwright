// Package lookup is the one place Listwright asks a public web service a
// question: lyrics from LRCLIB, releases from MusicBrainz, pictures from the
// Cover Art Archive. It paces requests, sends the User-Agent those services
// ask for, and keeps every answer on disk (an answer of "not found" too), so a
// second run asks nothing. Only names and durations ever go in a URL.
package lookup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Repo is where the project lives; it is part of the User-Agent so the
// services can reach the maintainers instead of blocking an unknown client.
const Repo = "https://github.com/zanidnik-lgtm/listwright"

// UserAgent is "Listwright/<version> (<repo>)": no personal data.
func UserAgent(version string) string { return "Listwright/" + version + " (" + Repo + ")" }

var (
	// ErrOffline is a request that could not be made: no internet, or the service is down.
	ErrOffline = errors.New("could not reach the online service: no internet, or the service is down")
	// ErrBusy is a service that asked us to slow down or failed on its side.
	ErrBusy = errors.New("the online service is busy or failing: try again later")
)

// Response is an answer worth keeping: 200 with a body, or 404 (not found).
type Response struct {
	Status int    `json:"status"`
	Body   []byte `json:"body,omitempty"`
}

// Found reports whether the service had something.
func (r Response) Found() bool { return r.Status == http.StatusOK }

// Fetcher makes paced, cached GET requests. Zero values for HTTP, MinInterval
// and TTL get defaults; CacheDir "" turns the cache off.
type Fetcher struct {
	HTTP        *http.Client
	UserAgent   string
	CacheDir    string
	MinInterval time.Duration // between network requests; default 200ms
	TTL         time.Duration // how long a cached answer stays fresh; default 30 days
	MaxBody     int64         // largest answer read; default 8 MB

	mu   sync.Mutex
	last time.Time
	// Requests counts network requests made; CacheHits counts answers served from disk.
	Requests  int
	CacheHits int
}

// DefaultCacheDir is where answers are kept: LISTWRIGHT_CACHE_DIR if set (for
// tests and demos), else <user cache dir>/Listwright/online.
func DefaultCacheDir() string {
	if d := os.Getenv("LISTWRIGHT_CACHE_DIR"); d != "" {
		return d
	}
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "Listwright", "online")
	}
	return filepath.Join(os.TempDir(), "Listwright", "online")
}

func (f *Fetcher) interval() time.Duration {
	if f.MinInterval > 0 {
		return f.MinInterval
	}
	return 200 * time.Millisecond
}

func (f *Fetcher) ttl() time.Duration {
	if f.TTL > 0 {
		return f.TTL
	}
	return 30 * 24 * time.Hour
}

func (f *Fetcher) maxBody() int64 {
	if f.MaxBody > 0 {
		return f.MaxBody
	}
	return 8 << 20
}

// Stats returns the counters.
func (f *Fetcher) Stats() (requests, hits int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Requests, f.CacheHits
}

func cacheName(rawURL string) string {
	sum := sha256.Sum256([]byte(rawURL))
	return hex.EncodeToString(sum[:16]) + ".json"
}

// Get answers a GET of rawURL from the cache or the network. Cancelling ctx
// stops it, including the wait for the pacing interval.
func (f *Fetcher) Get(ctx context.Context, rawURL string) (Response, error) {
	var cpath string
	var stale *Response
	if f.CacheDir != "" {
		cpath = filepath.Join(f.CacheDir, cacheName(rawURL))
		if fi, err := os.Stat(cpath); err == nil {
			if data, err := os.ReadFile(cpath); err == nil {
				var r Response
				if json.Unmarshal(data, &r) == nil && (r.Status == http.StatusOK || r.Status == http.StatusNotFound) {
					if time.Since(fi.ModTime()) < f.ttl() {
						f.mu.Lock()
						f.CacheHits++
						f.mu.Unlock()
						return r, nil
					}
					stale = &r
				}
			}
		}
	}
	r, err := f.fetch(ctx, rawURL)
	if err != nil {
		if stale != nil && (errors.Is(err, ErrOffline) || errors.Is(err, ErrBusy)) {
			return *stale, nil // an old answer beats none
		}
		return Response{}, err
	}
	if cpath != "" && os.MkdirAll(f.CacheDir, 0o755) == nil {
		if data, merr := json.Marshal(r); merr == nil {
			tmp := cpath + ".tmp"
			if os.WriteFile(tmp, data, 0o644) == nil {
				if os.Rename(tmp, cpath) != nil {
					os.Remove(tmp)
				}
			}
		}
	}
	return r, nil
}

// wait paces network requests.
func (f *Fetcher) wait(ctx context.Context) error {
	f.mu.Lock()
	d := time.Until(f.last.Add(f.interval()))
	if d < 0 {
		d = 0
	}
	f.last = time.Now().Add(d)
	f.mu.Unlock()
	if d == 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *Fetcher) fetch(ctx context.Context, rawURL string) (Response, error) {
	if err := f.wait(ctx); err != nil {
		return Response{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Response{}, ErrOffline
	}
	if f.UserAgent != "" {
		req.Header.Set("User-Agent", f.UserAgent)
	}
	hc := f.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	f.mu.Lock()
	f.Requests++
	f.mu.Unlock()
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		return Response{}, ErrOffline // never err itself: a *url.Error carries the URL
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBody()+1))
	if err != nil {
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		return Response{}, ErrOffline
	}
	switch {
	case resp.StatusCode == http.StatusOK:
		if int64(len(body)) > f.maxBody() {
			return Response{}, fmt.Errorf("the answer is larger than %d bytes: ignored", f.maxBody())
		}
		return Response{Status: 200, Body: body}, nil
	case resp.StatusCode == http.StatusNotFound:
		return Response{Status: 404}, nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode >= 500:
		return Response{}, ErrBusy
	}
	return Response{}, fmt.Errorf("the online service answered with HTTP %d", resp.StatusCode)
}
