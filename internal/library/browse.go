package library

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/fold"
)

// Album is one album of an artist.
type Album struct {
	Name   string  `json:"name"`
	Year   int     `json:"year"`
	Tracks []Track `json:"tracks"`
}

// Artist groups albums under an album artist (or the track artist when the
// album artist is not tagged).
type Artist struct {
	Name       string  `json:"name"`
	TrackCount int     `json:"trackCount"`
	Albums     []Album `json:"albums"`
}

// Unknown names used when a tag is empty.
const (
	UnknownArtist = "(unknown artist)"
	UnknownAlbum  = "(unknown album)"
)

// Group arranges tracks as artist, album, track. A non-empty query keeps only
// tracks whose artist, album artist, album, title or path contains every word
// of it, ignoring case and accents ("bjork" finds Björk).
func Group(tracks []Track, query string) []Artist {
	words := strings.Fields(fold.String(query))
	byArtist := map[string]map[string][]Track{}
	for _, t := range tracks {
		if len(words) > 0 {
			hay := fold.String(t.Artist + "\x00" + t.AlbumArtist + "\x00" + t.Album + "\x00" + t.Title + "\x00" + t.Path)
			ok := true
			for _, w := range words {
				if !strings.Contains(hay, w) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
		}
		a := t.AlbumArtist
		if a == "" {
			a = t.Artist
		}
		if a == "" {
			a = UnknownArtist
		}
		al := t.Album
		if al == "" {
			al = UnknownAlbum
		}
		if byArtist[a] == nil {
			byArtist[a] = map[string][]Track{}
		}
		byArtist[a][al] = append(byArtist[a][al], t)
	}
	out := make([]Artist, 0, len(byArtist))
	for name, albums := range byArtist {
		ar := Artist{Name: name}
		for an, ts := range albums {
			sort.SliceStable(ts, func(i, j int) bool {
				if ts[i].DiscNo != ts[j].DiscNo {
					return ts[i].DiscNo < ts[j].DiscNo
				}
				if ts[i].TrackNo != ts[j].TrackNo {
					return ts[i].TrackNo < ts[j].TrackNo
				}
				return ts[i].Path < ts[j].Path
			})
			year := 0
			for _, t := range ts {
				if t.Year != 0 {
					year = t.Year
					break
				}
			}
			ar.Albums = append(ar.Albums, Album{Name: an, Year: year, Tracks: ts})
			ar.TrackCount += len(ts)
		}
		sort.Slice(ar.Albums, func(i, j int) bool {
			if ar.Albums[i].Year != ar.Albums[j].Year {
				return ar.Albums[i].Year < ar.Albums[j].Year
			}
			return strings.ToLower(ar.Albums[i].Name) < strings.ToLower(ar.Albums[j].Name)
		})
		out = append(out, ar)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// CountAudio counts the audio files under root without reading their tags.
func CountAudio(root string) int {
	n := 0
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (strings.HasPrefix(name, ".") || skipDirs[strings.ToLower(name)]) {
				return fs.SkipDir
			}
			return nil
		}
		if AudioExt[strings.ToLower(filepath.Ext(name))] && !strings.HasPrefix(name, "._") {
			n++
		}
		return nil
	})
	return n
}

// SkipDir reports whether a folder is hidden or a system folder that holds no music.
func SkipDir(name string) bool {
	return strings.HasPrefix(name, ".") || skipDirs[strings.ToLower(name)]
}
