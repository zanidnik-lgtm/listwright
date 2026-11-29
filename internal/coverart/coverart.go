// Package coverart finds the front cover of an album: it asks MusicBrainz which
// release the artist and album names belong to, and only if the answer is
// confident asks the Cover Art Archive for that release's 500-pixel front
// image. Only the artist and album names are sent. MusicBrainz allows one
// request a second and requires a descriptive User-Agent; both are the
// Fetcher's job (internal/lookup).
package coverart

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/fold"
	"github.com/zanidnik-lgtm/listwright/internal/lookup"
)

// Default service roots.
const (
	DefaultMusicBrainzURL = "https://musicbrainz.org"
	DefaultArchiveURL     = "https://coverartarchive.org"
)

// Source names the services in the manifest.
const Source = "musicbrainz"

// MinScore is the lowest MusicBrainz match score that is trusted. Below it,
// or without an artist match, no cover is taken: a wrong cover is worse than none.
const MinScore = 90

// maxTried is how many confident releases are asked for a cover before giving up.
const maxTried = 3

// Result is what was found.
type Result struct {
	JPEG      []byte // the front cover, 500 px
	MBID      string // the release it came from
	NoRelease bool   // no confident match in MusicBrainz
	NoCover   bool   // a confident release, but the archive has no front image for it
}

// Found reports whether there is a picture to write.
func (r Result) Found() bool { return len(r.JPEG) > 0 }

// Client asks MusicBrainz (MB) and the Cover Art Archive (CAA). Each has its
// own Fetcher, so each is paced on its own: MB at one request a second.
type Client struct {
	MusicBrainzURL string
	ArchiveURL     string
	MB             *lookup.Fetcher
	CAA            *lookup.Fetcher
}

func trim(v, def string) string {
	if v != "" {
		return strings.TrimRight(v, "/")
	}
	return def
}

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// lucene quotes a value for a MusicBrainz search phrase.
func lucene(s string) string {
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(strings.TrimSpace(s))
	return `"` + s + `"`
}

type release struct {
	ID           string          `json:"id"`
	Score        json.RawMessage `json:"score"`
	ArtistCredit []struct {
		Name   string `json:"name"`
		Artist struct {
			Name string `json:"name"`
		} `json:"artist"`
	} `json:"artist-credit"`
}

func (r release) score() int {
	f, _ := strconv.ParseFloat(strings.Trim(strings.TrimSpace(string(r.Score)), `"`), 64)
	return int(f)
}

// artistMatches reports whether the credit names the artist, after accent
// and case folding: any single credited name, or all the names joined.
func (r release) artistMatches(artist string) bool {
	var all []string
	for _, c := range r.ArtistCredit {
		for _, n := range []string{c.Name, c.Artist.Name} {
			if n != "" && fold.Equal(n, artist) {
				return true
			}
		}
		if c.Artist.Name != "" {
			all = append(all, c.Artist.Name)
		}
	}
	return len(all) > 1 && fold.Equal(strings.Join(all, " "), artist)
}

// isJPEG reports whether b starts like a JPEG file.
func isJPEG(b []byte) bool { return len(b) > 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF }

// Find looks for the front cover of album by artist.
func (c *Client) Find(ctx context.Context, artist, album string) (Result, error) {
	artist, album = strings.TrimSpace(artist), strings.TrimSpace(album)
	if artist == "" || album == "" {
		return Result{}, errors.New("the album has no artist or album tag")
	}
	q := url.Values{}
	q.Set("query", "artist:"+lucene(artist)+" AND release:"+lucene(album))
	q.Set("fmt", "json")
	q.Set("limit", "10")
	resp, err := c.MB.Get(ctx, trim(c.MusicBrainzURL, DefaultMusicBrainzURL)+"/ws/2/release?"+q.Encode())
	if err != nil {
		return Result{}, err
	}
	if !resp.Found() {
		return Result{NoRelease: true}, nil
	}
	var body struct {
		Releases []release `json:"releases"`
	}
	if json.Unmarshal(resp.Body, &body) != nil {
		return Result{}, errors.New("MusicBrainz sent an answer Listwright could not read")
	}
	var tried int
	for _, r := range body.Releases {
		if r.score() < MinScore || !r.artistMatches(artist) || !uuid.MatchString(r.ID) {
			continue
		}
		if tried++; tried > maxTried {
			break
		}
		img, err := c.CAA.Get(ctx, trim(c.ArchiveURL, DefaultArchiveURL)+"/release/"+r.ID+"/front-500")
		if err != nil {
			return Result{}, err
		}
		if img.Found() && isJPEG(img.Body) {
			return Result{JPEG: img.Body, MBID: r.ID}, nil
		}
	}
	if tried == 0 {
		return Result{NoRelease: true}, nil
	}
	return Result{NoCover: true}, nil
}
