package taste

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/lastfm"
	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/manual"
)

// Proposal is a playlist the taste screen suggests. Its Because line states
// only facts: which artists, how many tracks, and where the match came from.
type Proposal struct {
	Name    string      `json:"name"`
	Kind    string      `json:"kind"` // "owned", "more" or "lastfm"
	Seed    string      `json:"seed"`
	Because string      `json:"because"`
	Tracks  []TrackRef  `json:"tracks"`
	Total   int         `json:"total"`   // tracks in the playlist
	Missing []SeedTrack `json:"missing"` // seed tracks not in the library ("owned" only)
}

// TrackRef is a library track as the screen lists it.
type TrackRef struct {
	Path   string `json:"path"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
}

func refs(ts []library.Track) []TrackRef {
	out := make([]TrackRef, 0, len(ts))
	for _, t := range ts {
		a := t.Artist
		if a == "" {
			a = t.AlbumArtist
		}
		out = append(out, TrackRef{Path: t.Path, Title: t.Title, Artist: a})
	}
	return out
}

// Stat is how much of one seed the library holds.
type Stat struct {
	ID      string      `json:"id"`
	Total   int         `json:"total"`
	Matched int         `json:"matched"`
	Missing []SeedTrack `json:"missing"`
}

// Stats matches every seed against the library.
func Stats(ix *Index, seeds []Seed) []Stat {
	out := make([]Stat, 0, len(seeds))
	for _, s := range seeds {
		r := ix.Match(s)
		out = append(out, Stat{ID: s.ID, Total: r.Total, Matched: r.Matched, Missing: r.Missing})
	}
	return out
}

func joinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// names returns up to n distinct artist names, then "k more".
func shortList(names []string, n int) string {
	if len(names) <= n {
		return joinNames(names)
	}
	return joinNames(append(append([]string{}, names[:n]...), fmt.Sprintf("%d more", len(names)-n)))
}

// MoreLimit is how many tracks a "more from your artists" playlist holds.
const MoreLimit = 60

// Offline builds playlists from the music already on the player, with no
// network: for every seed, the tracks of it that you own (in the seed's
// order), and other tracks by the seed's artists that you own.
func Offline(ix *Index, seeds []Seed) []Proposal {
	var out []Proposal
	for _, s := range seeds {
		r := ix.Match(s)
		if r.Matched == 0 {
			continue
		}
		present := r.Present
		if len(present) > manual.Max {
			present = present[:manual.Max]
		}
		out = append(out, Proposal{
			Name: s.Name + ": what you own", Kind: "owned", Seed: s.ID,
			Because: fmt.Sprintf("You own %d of the %d tracks in “%s”, in its order.", r.Matched, r.Total, s.Name),
			Tracks:  refs(present), Total: len(present), Missing: r.Missing,
		})

		have := map[string]bool{}
		for _, t := range r.Present {
			have[t.Path] = true
		}
		var groups [][]library.Track
		var names []string
		for _, a := range seedArtists(s) {
			var rest []library.Track
			for _, t := range ix.ArtistTracks(a.Name) {
				if !have[t.Path] {
					rest = append(rest, t)
				}
			}
			if len(rest) > 0 {
				groups = append(groups, rest)
				names = append(names, libraryName(rest[0], a.Name))
			}
			if len(groups) == 12 {
				break
			}
		}
		more := interleave(groups, 6, MoreLimit)
		if len(more) > 0 {
			out = append(out, Proposal{
				Name: "More from " + s.Name, Kind: "more", Seed: s.ID,
				Because: fmt.Sprintf("Other tracks you own by %s, artists who appear in “%s”.", shortList(names, 4), s.Name),
				Tracks:  refs(more), Total: len(more),
			})
		}
	}
	return out
}

// libraryName is how the library spells an artist (falling back to the seed's spelling).
func libraryName(t library.Track, fallback string) string {
	if t.Artist != "" {
		return t.Artist
	}
	if t.AlbumArtist != "" {
		return t.AlbumArtist
	}
	return fallback
}

// Similarity is the part of the Last.fm client the engine uses (a fake in tests).
type Similarity interface {
	Similar(ctx context.Context, artist string, limit int) ([]lastfm.Similar, error)
	TopTags(ctx context.Context, artist string, limit int) ([]string, error)
}

// LastFMOptions tunes the Last.fm engine.
type LastFMOptions struct {
	SeedArtists   int  // artists of each seed to expand (default 8)
	SimilarLimit  int  // similar artists asked for per artist (default 50)
	MaxArtists    int  // most artists sent to Last.fm in one run (default 40)
	PlaylistLimit int  // tracks per suggested playlist (default 40)
	UseTags       bool // add Last.fm's top tags to the because line
}

func (o *LastFMOptions) defaults() {
	if o.SeedArtists <= 0 {
		o.SeedArtists = 8
	}
	if o.SimilarLimit <= 0 {
		o.SimilarLimit = 50
	}
	if o.MaxArtists <= 0 {
		o.MaxArtists = 40
	}
	if o.PlaylistLimit <= 0 {
		o.PlaylistLimit = 40
	}
}

// ErrNothingSimilar is returned when no seed produced any similar artist the
// library holds.
var ErrNothingSimilar = errors.New("none of the artists Last.fm lists as similar are in your library")

// LastFM expands each seed's artists with Last.fm's similar artists and builds
// a playlist per seed from the similar artists that ARE in the library. Only
// artist names are sent. The first bad-key, rate-limit or offline answer stops
// the run and is returned as the error (lastfm.ErrBadKey, ErrOffline ...).
func LastFM(ctx context.Context, sim Similarity, ix *Index, seeds []Seed, opt LastFMOptions) ([]Proposal, error) {
	opt.defaults()
	asked := map[string]bool{}
	similar := map[string][]lastfm.Similar{} // by first artist key
	tags := map[string][]string{}
	queries := 0
	ask := func(name string) ([]lastfm.Similar, error) {
		k := ArtistKeys(name)[0]
		if s, ok := similar[k]; ok {
			return s, nil
		}
		if queries >= opt.MaxArtists {
			return nil, nil
		}
		queries++
		s, err := sim.Similar(ctx, name, opt.SimilarLimit)
		if err != nil {
			return nil, err
		}
		similar[k] = s
		asked[k] = true
		return s, nil
	}

	var out []Proposal
	for _, s := range seeds {
		seedArts := seedArtists(s)
		if len(seedArts) > opt.SeedArtists {
			seedArts = seedArts[:opt.SeedArtists]
		}
		if len(seedArts) == 0 {
			continue
		}
		isSeedArtist := map[string]bool{}
		for _, a := range seedArtists(s) {
			for _, k := range ArtistKeys(a.Name) {
				isSeedArtist[k] = true
			}
		}
		type cand struct {
			name    string
			score   float64
			because map[string]bool
		}
		cands := map[string]*cand{} // by library artist key
		total := 0
		for _, a := range seedArts {
			total += a.Count
		}
		for _, a := range seedArts {
			rows, err := ask(a.Name)
			if err != nil {
				return nil, err
			}
			weight := float64(a.Count) / float64(total)
			for _, row := range rows {
				keys := ArtistKeys(row.Name)
				if len(keys) == 0 || isSeedArtist[keys[0]] || len(ix.byArtist[keys[0]]) == 0 {
					continue // not in the library, or already one of the seed's own artists
				}
				c := cands[keys[0]]
				if c == nil {
					c = &cand{name: row.Name, because: map[string]bool{}}
					cands[keys[0]] = c
				}
				c.score += row.Match * weight
				c.because[a.Name] = true
			}
		}
		if len(cands) == 0 {
			continue
		}
		list := make([]*cand, 0, len(cands))
		for _, c := range cands {
			list = append(list, c)
		}
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].score != list[j].score {
				return list[i].score > list[j].score
			}
			return list[i].name < list[j].name
		})
		if len(list) > 12 {
			list = list[:12]
		}
		var groups [][]library.Track
		var names, via []string
		viaSeen := map[string]bool{}
		for _, c := range list {
			groups = append(groups, ix.ArtistTracks(c.name))
			names = append(names, c.name)
			for _, a := range seedArts {
				if c.because[a.Name] && !viaSeen[a.Name] {
					viaSeen[a.Name] = true
					via = append(via, a.Name)
				}
			}
		}
		tracks := interleave(groups, 6, opt.PlaylistLimit)
		because := fmt.Sprintf("Last.fm lists %s as similar to %s (from “%s”), and you own %d tracks by them.",
			shortList(names, 4), shortList(via, 3), s.Name, countTracks(groups))
		if opt.UseTags {
			var all []string
			for _, a := range seedArts[:min(3, len(seedArts))] {
				k := ArtistKeys(a.Name)[0]
				if _, ok := tags[k]; !ok {
					t, err := sim.TopTags(ctx, a.Name, 5)
					if err != nil {
						return nil, err
					}
					tags[k] = t
				}
				all = append(all, tags[k]...)
			}
			if top := topTags(all, 3); len(top) > 0 {
				because += " Top Last.fm tags of your seed artists: " + strings.Join(top, ", ") + "."
			}
		}
		out = append(out, Proposal{Name: "Like " + s.Name, Kind: "lastfm", Seed: s.ID, Because: because, Tracks: refs(tracks), Total: len(tracks)})
	}
	if len(out) == 0 && len(seeds) > 0 {
		return nil, ErrNothingSimilar
	}
	return out, nil
}

func countTracks(groups [][]library.Track) int {
	n := 0
	for _, g := range groups {
		n += len(g)
	}
	return n
}

func topTags(all []string, n int) []string {
	count := map[string]int{}
	var order []string
	for _, t := range all {
		if count[t] == 0 {
			order = append(order, t)
		}
		count[t]++
	}
	sort.SliceStable(order, func(i, j int) bool { return count[order[i]] > count[order[j]] })
	if len(order) > n {
		order = order[:n]
	}
	return order
}
