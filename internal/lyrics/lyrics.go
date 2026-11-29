// Package lyrics finds lyrics for a track on LRCLIB (https://lrclib.net), a
// public service that needs no key. Only the artist, album and track names and
// the duration in seconds are sent. Synced lyrics (LRC) are preferred over
// plain text; an instrumental track gets none.
package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/fold"
	"github.com/zanidnik-lgtm/listwright/internal/lookup"
)

// DefaultBaseURL is LRCLIB's root.
const DefaultBaseURL = "https://lrclib.net"

// Source names LRCLIB in the manifest.
const Source = "lrclib"

// durationSlack is how far (seconds) a candidate's length may differ from the
// track's and still be the same recording. LRCLIB itself allows two.
const durationSlack = 3

// Track is the only thing about a track that leaves the computer.
type Track struct {
	Artist   string
	Title    string
	Album    string
	Duration int // seconds; 0 when the tags could not give it
}

// Result is what LRCLIB had.
type Result struct {
	Text         string // the lyrics to write: synced if there are any, else plain
	Synced       bool   // Text is in LRC format (timestamps)
	Instrumental bool   // LRCLIB lists it as instrumental: nothing to write
	Ambiguous    bool   // several candidates and no length to choose by: nothing was taken
}

// Found reports whether there is something to write.
func (r Result) Found() bool { return r.Text != "" }

// Client talks to LRCLIB through a Fetcher (pacing, cache, User-Agent).
type Client struct {
	BaseURL string
	F       *lookup.Fetcher
}

func (c *Client) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return DefaultBaseURL
}

type record struct {
	TrackName    string          `json:"trackName"`
	ArtistName   string          `json:"artistName"`
	AlbumName    string          `json:"albumName"`
	Duration     json.RawMessage `json:"duration"`
	Instrumental bool            `json:"instrumental"`
	PlainLyrics  string          `json:"plainLyrics"`
	SyncedLyrics string          `json:"syncedLyrics"`
}

func (r record) seconds() float64 {
	f, _ := strconv.ParseFloat(strings.Trim(strings.TrimSpace(string(r.Duration)), `"`), 64)
	return f
}

func (r record) result() Result {
	if s := strings.TrimSpace(r.SyncedLyrics); s != "" {
		return Result{Text: s, Synced: true}
	}
	if s := strings.TrimSpace(r.PlainLyrics); s != "" {
		return Result{Text: s}
	}
	return Result{Instrumental: r.Instrumental}
}

// Find looks the track up: an exact /api/get when the length is known, then
// /api/search. A search result is taken only if its artist and title match
// after accent folding, and, without a length, only if it is the single
// match: guessing between versions would put the wrong words on a song.
func (c *Client) Find(ctx context.Context, t Track) (Result, error) {
	t.Artist, t.Title, t.Album = strings.TrimSpace(t.Artist), strings.TrimSpace(t.Title), strings.TrimSpace(t.Album)
	if t.Artist == "" || t.Title == "" {
		return Result{}, errors.New("the track has no artist or title tag")
	}
	if t.Duration > 0 {
		q := url.Values{}
		q.Set("artist_name", t.Artist)
		q.Set("track_name", t.Title)
		q.Set("album_name", t.Album)
		q.Set("duration", strconv.Itoa(t.Duration))
		resp, err := c.F.Get(ctx, c.base()+"/api/get?"+q.Encode())
		if err != nil {
			return Result{}, err
		}
		if resp.Found() {
			var r record
			if json.Unmarshal(resp.Body, &r) == nil {
				if res := r.result(); res.Found() || res.Instrumental {
					return res, nil
				}
			}
		}
	}
	q := url.Values{}
	q.Set("artist_name", t.Artist)
	q.Set("track_name", t.Title)
	resp, err := c.F.Get(ctx, c.base()+"/api/search?"+q.Encode())
	if err != nil {
		return Result{}, err
	}
	if !resp.Found() {
		return Result{}, nil
	}
	var all []record
	if json.Unmarshal(resp.Body, &all) != nil {
		return Result{}, errors.New("LRCLIB sent an answer Listwright could not read")
	}
	var match []record
	for _, r := range all {
		if !fold.Equal(r.ArtistName, t.Artist) || !fold.Equal(r.TrackName, t.Title) {
			continue
		}
		if t.Duration > 0 && math.Abs(r.seconds()-float64(t.Duration)) > durationSlack {
			continue
		}
		if res := r.result(); !res.Found() && !res.Instrumental {
			continue
		}
		match = append(match, r)
	}
	if len(match) == 0 {
		return Result{}, nil
	}
	if t.Duration == 0 {
		if len(match) > 1 {
			return Result{Ambiguous: true}, nil
		}
		return match[0].result(), nil
	}
	best := match[0]
	for _, r := range match[1:] {
		bs, rs := best.result(), r.result()
		switch {
		case rs.Found() && !bs.Found():
			best = r
		case rs.Synced && !bs.Synced:
			best = r
		case rs.Synced == bs.Synced && math.Abs(r.seconds()-float64(t.Duration)) < math.Abs(best.seconds()-float64(t.Duration)):
			best = r
		}
	}
	return best.result(), nil
}
