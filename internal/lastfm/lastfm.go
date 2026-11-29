// Package lastfm is a small Last.fm client: similar artists and top tags, and
// nothing else. Only artist names ever leave the computer (plus the person's
// own API key, which is never logged, cached or put in an error). Answers are
// cached on disk, requests are paced to about five a second, and a network
// failure is reported as ErrOffline so the caller can fall back to the offline
// engine.
package lastfm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/fold"
)

// DefaultBaseURL is Last.fm's API root.
const DefaultBaseURL = "https://ws.audioscrobbler.com/2.0/"

var (
	ErrNoKey   = errors.New("no Last.fm API key: add yours in Settings")
	ErrBadKey  = errors.New("Last.fm does not accept this API key: check it in Settings")
	ErrRate    = errors.New("Last.fm says too many requests: wait a minute and try again")
	ErrOffline = errors.New("could not reach Last.fm: no internet, or Last.fm is down")
)

// Similar is an artist Last.fm lists as close to another one.
type Similar struct {
	Name  string  `json:"name"`
	Match float64 `json:"match"` // 0..1
}

// Client talks to Last.fm. Zero values for BaseURL, HTTP, MinInterval and TTL
// get defaults; CacheDir "" turns the cache off.
type Client struct {
	Key         string
	BaseURL     string
	HTTP        *http.Client
	CacheDir    string
	MinInterval time.Duration // between network requests; default 200ms (5 a second)
	TTL         time.Duration // how long a cached answer is fresh; default 30 days

	mu   sync.Mutex
	last time.Time
	// Requests counts network requests made (cache hits excluded).
	Requests int
}

func (c *Client) base() string {
	if c.BaseURL != "" {
		return c.BaseURL
	}
	return DefaultBaseURL
}

func (c *Client) interval() time.Duration {
	if c.MinInterval > 0 {
		return c.MinInterval
	}
	return 200 * time.Millisecond
}

func (c *Client) ttl() time.Duration {
	if c.TTL > 0 {
		return c.TTL
	}
	return 30 * 24 * time.Hour
}

// Similar returns the artists Last.fm lists as similar to artist, best first.
func (c *Client) Similar(ctx context.Context, artist string, limit int) ([]Similar, error) {
	body, err := c.get(ctx, "artist.getsimilar", artist, limit)
	if err != nil {
		return nil, err
	}
	var r struct {
		Similar struct {
			Artist json.RawMessage `json:"artist"`
		} `json:"similarartists"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("Last.fm sent an answer Listwright could not read")
	}
	type row struct {
		Name  string          `json:"name"`
		Match json.RawMessage `json:"match"`
	}
	var rows []row
	if len(r.Similar.Artist) > 0 {
		if err := json.Unmarshal(r.Similar.Artist, &rows); err != nil { // a single artist can arrive as an object
			var one row
			if err2 := json.Unmarshal(r.Similar.Artist, &one); err2 != nil {
				return nil, fmt.Errorf("Last.fm sent an answer Listwright could not read")
			}
			rows = []row{one}
		}
	}
	out := make([]Similar, 0, len(rows))
	for _, x := range rows {
		if strings.TrimSpace(x.Name) == "" {
			continue
		}
		out = append(out, Similar{Name: x.Name, Match: number(x.Match)})
	}
	return out, nil
}

// TopTags returns an artist's most used tags, most used first.
func (c *Client) TopTags(ctx context.Context, artist string, limit int) ([]string, error) {
	body, err := c.get(ctx, "artist.gettoptags", artist, 0)
	if err != nil {
		return nil, err
	}
	var r struct {
		Top struct {
			Tag json.RawMessage `json:"tag"`
		} `json:"toptags"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("Last.fm sent an answer Listwright could not read")
	}
	var tags []struct {
		Name string `json:"name"`
	}
	if len(r.Top.Tag) > 0 {
		if err := json.Unmarshal(r.Top.Tag, &tags); err != nil {
			var one struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(r.Top.Tag, &one) == nil {
				tags = append(tags, one)
			}
		}
	}
	var out []string
	for _, t := range tags {
		if n := strings.TrimSpace(t.Name); n != "" {
			out = append(out, strings.ToLower(n))
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// number reads a JSON number or a numeric string.
func number(raw json.RawMessage) float64 {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

// cacheName names the cache file for one question. It holds the method, the
// folded artist and the limit: never the key.
func cacheName(method, artist string, limit int) string {
	sum := sha256.Sum256([]byte(method + "\x00" + fold.String(strings.TrimSpace(artist)) + "\x00" + strconv.Itoa(limit)))
	return hex.EncodeToString(sum[:16]) + ".json"
}

func (c *Client) get(ctx context.Context, method, artist string, limit int) ([]byte, error) {
	artist = strings.TrimSpace(artist)
	if artist == "" {
		return nil, errors.New("no artist name")
	}
	var cpath string
	var stale []byte
	if c.CacheDir != "" {
		cpath = filepath.Join(c.CacheDir, cacheName(method, artist, limit))
		if fi, err := os.Stat(cpath); err == nil {
			if data, err := os.ReadFile(cpath); err == nil && json.Valid(data) {
				if time.Since(fi.ModTime()) < c.ttl() {
					return data, nil // a cache hit costs no request and no wait
				}
				stale = data
			}
		}
	}
	if strings.TrimSpace(c.Key) == "" {
		if stale != nil {
			return stale, nil
		}
		return nil, ErrNoKey
	}
	body, err := c.fetch(ctx, method, artist, limit)
	if err != nil {
		if errors.Is(err, ErrOffline) && stale != nil {
			return stale, nil // offline: an old answer beats none
		}
		return nil, err
	}
	if cpath != "" {
		if os.MkdirAll(c.CacheDir, 0o755) == nil {
			tmp := cpath + ".tmp"
			if os.WriteFile(tmp, body, 0o644) == nil {
				os.Rename(tmp, cpath)
			}
		}
	}
	return body, nil
}

// wait paces network requests.
func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	d := time.Until(c.last.Add(c.interval()))
	if d < 0 {
		d = 0
	}
	c.last = time.Now().Add(d)
	c.mu.Unlock()
	if d == 0 {
		return nil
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

func (c *Client) fetch(ctx context.Context, method, artist string, limit int) ([]byte, error) {
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("method", method)
	q.Set("artist", artist) // the only thing about the person's music that is sent
	q.Set("api_key", c.Key)
	q.Set("format", "json")
	q.Set("autocorrect", "1")
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+"?"+q.Encode(), nil)
	if err != nil {
		return nil, ErrOffline
	}
	req.Header.Set("User-Agent", "Listwright (playlist tool)")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	c.mu.Lock()
	c.Requests++
	c.mu.Unlock()
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrOffline // never err itself: a *url.Error carries the URL, and the URL carries the key
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, ErrOffline
	}
	// Last.fm reports errors in the body, whatever the HTTP status.
	var e struct {
		Error   int    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error != 0 {
		switch e.Error {
		case 10, 26, 4:
			return nil, ErrBadKey
		case 29:
			return nil, ErrRate
		case 6: // artist not found: a real answer, cache it as empty
			return []byte(`{}`), nil
		case 11, 16:
			return nil, ErrOffline // Last.fm is temporarily down
		}
		return nil, fmt.Errorf("Last.fm error %d: %s", e.Error, strings.ReplaceAll(e.Message, c.Key, "…"))
	}
	if resp.StatusCode >= 500 {
		return nil, ErrOffline
	}
	if resp.StatusCode != http.StatusOK || !json.Valid(body) {
		return nil, fmt.Errorf("Last.fm answered with HTTP %d and something that is not JSON", resp.StatusCode)
	}
	return body, nil
}

// CheckArtist is the well-known artist Check asks about.
const CheckArtist = "Radiohead"

// Check makes one real request (artist.getInfo for a well-known artist) to see
// whether the key is accepted. It never reads or writes the cache, because a
// cached answer would say nothing about the key. Errors are ErrNoKey, ErrBadKey,
// ErrRate or ErrOffline, none of which contain the key.
func (c *Client) Check(ctx context.Context) error {
	if strings.TrimSpace(c.Key) == "" {
		return ErrNoKey
	}
	fresh := &Client{Key: c.Key, BaseURL: c.BaseURL, HTTP: c.HTTP, MinInterval: c.MinInterval}
	body, err := fresh.fetch(ctx, "artist.getinfo", CheckArtist, 0)
	if err != nil {
		return err
	}
	var r struct {
		Artist struct {
			Name string `json:"name"`
		} `json:"artist"`
	}
	if json.Unmarshal(body, &r) != nil || r.Artist.Name == "" {
		return errors.New("Last.fm answered, but not with what a working key gets: try again later")
	}
	return nil
}
