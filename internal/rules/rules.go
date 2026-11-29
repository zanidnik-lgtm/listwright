// Package rules turns saved playlist rules into track lists.
package rules

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/fold"
	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/m3u"
)

// Cond is one condition, e.g. {"field":"genre","op":"is","value":"Jazz"}.
type Cond struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

// Rule is one smart playlist.
type Rule struct {
	Name  string `json:"name"`
	Match string `json:"match,omitempty"` // "all" (default) or "any"
	Conds []Cond `json:"conditions"`
	Sort  string `json:"sort,omitempty"` // "album" (default), "path", "added", "year", "shuffle"
	Limit int    `json:"limit,omitempty"`
}

// File is a rules file: the playlists, and how to write them.
type File struct {
	Dir       string     `json:"dir,omitempty"` // folder on the drive, default "MUSIC"
	Style     *m3u.Style `json:"style,omitempty"`
	Playlists []Rule     `json:"playlists"`
}

var stringFields = map[string]func(library.Track) string{
	"title":       func(t library.Track) string { return t.Title },
	"artist":      func(t library.Track) string { return t.Artist },
	"album":       func(t library.Track) string { return t.Album },
	"albumartist": func(t library.Track) string { return t.AlbumArtist },
	"genre":       func(t library.Track) string { return t.Genre },
	"format":      func(t library.Track) string { return t.Format },
	"path":        func(t library.Track) string { return t.Path },
}

var stringOps = map[string]bool{"is": true, "is_not": true, "contains": true, "not_contains": true}

// Load reads and validates a rules file.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, r := range f.Playlists {
		if err := r.Validate(); err != nil {
			return nil, err
		}
	}
	return &f, nil
}

// Validate reports the first thing wrong with a rule.
func (r Rule) Validate() error {
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("a playlist has no name")
	}
	if r.Match != "" && r.Match != "all" && r.Match != "any" {
		return fmt.Errorf("%q: match must be \"all\" or \"any\"", r.Name)
	}
	switch r.Sort {
	case "", "album", "path", "added", "year", "shuffle":
	default:
		return fmt.Errorf("%q: unknown sort %q", r.Name, r.Sort)
	}
	for _, c := range r.Conds {
		f := strings.ToLower(c.Field)
		switch {
		case stringFields[f] != nil:
			if !stringOps[c.Op] {
				return fmt.Errorf("%q: %s takes is, is_not, contains or not_contains, not %q", r.Name, f, c.Op)
			}
		case f == "year":
			if c.Op != "is" && c.Op != "gte" && c.Op != "lte" {
				return fmt.Errorf("%q: year takes is, gte or lte, not %q", r.Name, c.Op)
			}
			if _, err := strconv.Atoi(c.Value); err != nil {
				return fmt.Errorf("%q: year %q is not a number", r.Name, c.Value)
			}
		case f == "added":
			if c.Op != "within_days" {
				return fmt.Errorf("%q: added takes within_days, not %q", r.Name, c.Op)
			}
			if _, err := strconv.Atoi(c.Value); err != nil {
				return fmt.Errorf("%q: within_days %q is not a number", r.Name, c.Value)
			}
		default:
			return fmt.Errorf("%q: unknown field %q", r.Name, c.Field)
		}
	}
	return nil
}

// Apply returns the tracks that match r, sorted and limited. now is passed
// in so that "added within N days" is testable.
func (r Rule) Apply(tracks []library.Track, now time.Time) []library.Track {
	var out []library.Track
	for _, t := range tracks {
		if r.matches(t, now) {
			out = append(out, t)
		}
	}
	sortTracks(out, r.Sort)
	if r.Limit > 0 && len(out) > r.Limit {
		out = out[:r.Limit]
	}
	return out
}

func (r Rule) matches(t library.Track, now time.Time) bool {
	if len(r.Conds) == 0 {
		return true
	}
	any := r.Match == "any"
	for _, c := range r.Conds {
		ok := cond(c, t, now)
		if any && ok {
			return true
		}
		if !any && !ok {
			return false
		}
	}
	return !any
}

func cond(c Cond, t library.Track, now time.Time) bool {
	f := strings.ToLower(c.Field)
	if get := stringFields[f]; get != nil {
		v, want := fold.String(get(t)), fold.String(c.Value) // accents and case do not matter
		switch c.Op {
		case "is":
			return v == want
		case "is_not":
			return v != want
		case "contains":
			return strings.Contains(v, want)
		case "not_contains":
			return !strings.Contains(v, want)
		}
		return false
	}
	n, _ := strconv.Atoi(c.Value)
	switch f {
	case "year":
		if t.Year == 0 {
			return false
		}
		switch c.Op {
		case "is":
			return t.Year == n
		case "gte":
			return t.Year >= n
		case "lte":
			return t.Year <= n
		}
	case "added":
		return !t.Added.IsZero() && now.Sub(t.Added) <= time.Duration(n)*24*time.Hour
	}
	return false
}

func sortTracks(ts []library.Track, by string) {
	switch by {
	case "path":
		sort.SliceStable(ts, func(i, j int) bool { return ts[i].Path < ts[j].Path })
	case "added":
		sort.SliceStable(ts, func(i, j int) bool { return ts[i].Added.After(ts[j].Added) })
	case "year":
		sort.SliceStable(ts, func(i, j int) bool {
			if ts[i].Year != ts[j].Year {
				return ts[i].Year < ts[j].Year
			}
			return albumLess(ts[i], ts[j])
		})
	case "shuffle":
		rand.Shuffle(len(ts), func(i, j int) { ts[i], ts[j] = ts[j], ts[i] })
	default:
		sort.SliceStable(ts, func(i, j int) bool { return albumLess(ts[i], ts[j]) })
	}
}

func albumLess(a, b library.Track) bool {
	aa, ba := artistKey(a), artistKey(b)
	if aa != ba {
		return aa < ba
	}
	if a.Album != b.Album {
		return strings.ToLower(a.Album) < strings.ToLower(b.Album)
	}
	if a.DiscNo != b.DiscNo {
		return a.DiscNo < b.DiscNo
	}
	if a.TrackNo != b.TrackNo {
		return a.TrackNo < b.TrackNo
	}
	return a.Path < b.Path
}

func artistKey(t library.Track) string {
	if t.AlbumArtist != "" {
		return strings.ToLower(t.AlbumArtist)
	}
	return strings.ToLower(t.Artist)
}
