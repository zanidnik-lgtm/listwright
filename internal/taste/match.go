package taste

import (
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/fold"
	"github.com/zanidnik-lgtm/listwright/internal/library"
)

// noise is what makes two releases of the same song differ in their title.
const noise = `feat|ft|featuring|remaster|remastered|live|mono|stereo|version|edit|explicit|bonus|deluxe|anniversary|single|radio|original mix|album version`

var (
	// "(feat. X)", "[Live]", "(2011 Remaster)": a bracketed group with a noise word in it,
	// or a bracketed year alone.
	groupRe = regexp.MustCompile(`[(\[][^)\]]*\b(?:` + noise + `)\b[^)\]]*[)\]]|[(\[]\s*\d{4}\s*[)\]]`)
	// "Song - Remastered 2011", "Song - Live at X", "Song - Radio Edit": a dash, then noise to the end.
	suffixRe = regexp.MustCompile(`\s+[-–—]\s+[^-–—]*\b(?:` + noise + `)\b.*$`)
	// "Song feat. X" with no brackets.
	featRe  = regexp.MustCompile(`\s+(?:feat|ft|featuring)\b\.?\s.*$`)
	punctRe = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	sepRe   = regexp.MustCompile(`\s*(?:,|;|/|\s&\s|\sand\s|\sx\s|\+|\sfeat\.?\s|\sft\.?\s|\sfeaturing\s|\swith\s)\s*`)
)

// CleanTitle reduces a track title to what identifies the song: folded,
// without "feat. X", "- Remastered 2011", "(Live)" and similar, and without
// punctuation. It never returns an empty string for a non-empty title.
func CleanTitle(s string) string {
	f := fold.String(s)
	c := f
	for i := 0; i < 3; i++ { // a title can carry more than one tag
		c = groupRe.ReplaceAllString(c, " ")
		c = suffixRe.ReplaceAllString(c, "")
		c = featRe.ReplaceAllString(c, "")
	}
	out := strings.Join(strings.Fields(punctRe.ReplaceAllString(c, " ")), " ")
	if out == "" { // the title was nothing but tags: keep it as it was
		out = strings.Join(strings.Fields(punctRe.ReplaceAllString(f, " ")), " ")
	}
	return out
}

// ArtistKeys returns the names an artist credit answers to: the whole credit,
// and each artist in it ("Simon & Garfunkel" gives the pair and both names).
func ArtistKeys(s string) []string {
	f := fold.String(s)
	seen := map[string]bool{}
	var out []string
	add := func(x string) {
		x = strings.Join(strings.Fields(punctRe.ReplaceAllString(x, " ")), " ")
		x = strings.TrimPrefix(x, "the ")
		if x != "" && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	add(strings.ReplaceAll(f, "&", " and "))
	for _, part := range sepRe.Split(f, -1) {
		add(part)
	}
	return out
}

func shares(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

// Index is a library prepared for matching.
type Index struct {
	tracks   []library.Track
	byTitle  map[string][]int
	byArtist map[string][]int // every artist key (track and album artist) -> tracks
	keys     [][]string       // artist keys per track
}

// NewIndex prepares tracks for matching. Tracks without a title tag are titled
// from their file name.
func NewIndex(tracks []library.Track) *Index {
	ix := &Index{tracks: tracks, byTitle: map[string][]int{}, byArtist: map[string][]int{}, keys: make([][]string, len(tracks))}
	for i, t := range tracks {
		title := t.Title
		if title == "" {
			title = strings.TrimSuffix(path.Base(t.Path), path.Ext(t.Path))
		}
		ix.byTitle[CleanTitle(title)] = append(ix.byTitle[CleanTitle(title)], i)
		keys := append(ArtistKeys(t.Artist), ArtistKeys(t.AlbumArtist)...)
		ix.keys[i] = keys
		seen := map[string]bool{}
		for _, k := range keys {
			if !seen[k] {
				seen[k] = true
				ix.byArtist[k] = append(ix.byArtist[k], i)
			}
		}
	}
	return ix
}

// Result is how much of a seed the library holds.
type Result struct {
	Total   int             `json:"total"`
	Present []library.Track `json:"-"`       // library tracks, in the seed's order, each once
	Missing []SeedTrack     `json:"missing"` // seed tracks with no match
	Matched int             `json:"matched"`
}

// Match finds each seed track in the library: same cleaned title, and an
// artist in common (or no artist on the seed side). Each library track is used
// once; when several fit, one on the seed's album wins.
func (ix *Index) Match(seed Seed) Result {
	r := Result{Total: len(seed.Tracks), Missing: []SeedTrack{}}
	used := map[int]bool{}
	for _, st := range seed.Tracks {
		cands := ix.byTitle[CleanTitle(st.Title)]
		want := ArtistKeys(st.Artist)
		best := -1
		for _, ci := range cands {
			if used[ci] {
				continue
			}
			if st.Artist != "" && !shares(want, ix.keys[ci]) {
				continue
			}
			if best < 0 {
				best = ci
			}
			if st.Album != "" && fold.Equal(st.Album, ix.tracks[ci].Album) {
				best = ci
				break
			}
		}
		if best < 0 {
			r.Missing = append(r.Missing, st)
			continue
		}
		used[best] = true
		r.Present = append(r.Present, ix.tracks[best])
	}
	r.Matched = len(r.Present)
	return r
}

// ArtistTracks returns the library tracks credited to the artist (track or
// album artist), in album order.
func (ix *Index) ArtistTracks(name string) []library.Track {
	seen := map[int]bool{}
	var idxs []int
	for _, k := range ArtistKeys(name) {
		for _, i := range ix.byArtist[k] {
			if !seen[i] {
				seen[i] = true
				idxs = append(idxs, i)
			}
		}
	}
	out := make([]library.Track, 0, len(idxs))
	for _, i := range idxs {
		out = append(out, ix.tracks[i])
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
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
	})
	return out
}

// seedArtists lists the artists of a seed, most frequent first, with counts.
type artistCount struct {
	Name  string
	Count int
}

func seedArtists(seed Seed) []artistCount {
	counts := map[string]*artistCount{}
	var order []string
	for _, st := range seed.Tracks {
		a := strings.TrimSpace(st.Artist)
		if a == "" {
			continue
		}
		keys := ArtistKeys(a)
		if len(keys) == 0 {
			continue
		}
		k := keys[0]
		if counts[k] == nil {
			counts[k] = &artistCount{Name: a}
			order = append(order, k)
		}
		counts[k].Count++
	}
	out := make([]artistCount, 0, len(order))
	for _, k := range order {
		out = append(out, *counts[k])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

// interleave takes tracks from several artists in turns (limit in all, at most
// perArtist from each), so no one artist fills the list. Within an artist it
// spreads over albums before taking a second track from one.
func interleave(groups [][]library.Track, perArtist, limit int) []library.Track {
	spread := make([][]library.Track, len(groups))
	for gi, g := range groups {
		var albums []string
		byAlbum := map[string][]library.Track{}
		for _, t := range g {
			if _, ok := byAlbum[t.Album]; !ok {
				albums = append(albums, t.Album)
			}
			byAlbum[t.Album] = append(byAlbum[t.Album], t)
		}
		for round := 0; len(spread[gi]) < perArtist; round++ {
			took := false
			for _, al := range albums {
				if round < len(byAlbum[al]) && len(spread[gi]) < perArtist {
					spread[gi] = append(spread[gi], byAlbum[al][round])
					took = true
				}
			}
			if !took {
				break
			}
		}
	}
	var out []library.Track
	for round := 0; len(out) < limit; round++ {
		took := false
		for _, g := range spread {
			if round < len(g) && len(out) < limit {
				out = append(out, g[round])
				took = true
			}
		}
		if !took {
			break
		}
	}
	return out
}
