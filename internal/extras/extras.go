// Package extras adds lyrics (.lrc files) and missing cover art (cover.jpg)
// next to music, on a player or in a PC library folder. It only ever ADDS files: an audio file is read for its tags
// and length and never written, re-tagged or deleted, and a file that
// Listwright did not write is never replaced. What it wrote is recorded in the
// manifest (internal/drive) at the root it worked in.
//
// The work is in two steps so the person sees the plan first: Scan reads the
// folder and says what is missing (nothing leaves the computer), and Run asks
// the online services (internal/lyrics, internal/coverart) and writes what they
// know.
package extras

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/dhowden/tag"

	"github.com/zanidnik-lgtm/listwright/internal/fold"
	"github.com/zanidnik-lgtm/listwright/internal/library"
)

// Kinds of file this package adds.
const (
	KindLyrics = "lyrics"
	KindCover  = "cover"
)

// Options choose what a plan covers.
type Options struct {
	Lyrics bool `json:"lyrics"`
	Cover  bool `json:"cover"`
	// Dirs, when not empty, limits the plan to these folders (paths under the
	// root, forward slashes, compared without regard to case). "Sync music"
	// uses it to cover only the albums it just copied.
	Dirs []string `json:"dirs,omitempty"`
}

// Item is one thing the plan would look up.
type Item struct {
	Path   string `json:"path"`   // the track (for lyrics), relative to the root
	Label  string `json:"label"`  // "Artist - Title"
	Reason string `json:"reason"` // set when it cannot be looked up
}

// Plan is what is missing in one folder. It holds no network results.
type Plan struct {
	ID      string  `json:"id"`
	Root    string  `json:"root"`
	Options Options `json:"options"`

	Tracks         int `json:"tracks"`
	LyricsHave     int `json:"lyricsHave"`     // already have a .lrc next to them
	LyricsNeed     int `json:"lyricsNeed"`     // no .lrc and tags to look up with
	LyricsUntagged int `json:"lyricsUntagged"` // no .lrc, but no artist or title tag

	NeedLyrics []Item `json:"needLyrics"` // first few, for the review
	MoreLyrics int    `json:"moreLyrics"`
	Untagged   []Item `json:"untagged"`

	// An album is a folder with tracks. It "has art" if a .jpg/.jpeg/.png is in
	// the folder or a track carries an embedded picture.
	Albums      int    `json:"albums"`
	ArtHave     int    `json:"artHave"`
	ArtNeed     int    `json:"artNeed"`     // no art, and tags to look up with
	ArtUntagged int    `json:"artUntagged"` // no art, but no album/artist tag, or the folder mixes albums
	NeedArt     []Item `json:"needArt"`
	MoreArt     int    `json:"moreArt"`
	UntaggedArt []Item `json:"untaggedArt"`

	tracks []trackInfo
	albums []albumInfo // folders that need art and can be looked up
}

type albumInfo struct {
	dir    string // relative to the root, forward slashes ("" is the root itself)
	artist string
	album  string
}

type trackInfo struct {
	rel      string
	artist   string
	title    string
	album    string
	albumArt string // album artist tag
	embedded bool   // the file carries a picture
	duration int
	hasLRC   bool
}

// listCap is how many items a plan lists; the counts are always complete.
const listCap = 200

func newID() string {
	var b [8]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

var skipDirs = map[string]bool{"system volume information": true, "$recycle.bin": true, "lost.dir": true}

func dirKey(rel string) string {
	d := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel)))
	if d == "." {
		d = ""
	}
	return strings.ToLower(d)
}

// Scan reads the tracks under root and works out what is missing. It writes
// nothing and contacts nothing. Cancelling ctx stops it.
func Scan(ctx context.Context, root string, opts Options) (*Plan, error) {
	root = filepath.Clean(root)
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return nil, errors.New("that folder is not available: connect it, or check the path")
	}
	only := map[string]bool{}
	for _, d := range opts.Dirs {
		only[strings.ToLower(strings.Trim(filepath.ToSlash(d), "/"))] = true
	}
	p := &Plan{ID: newID(), Root: root, Options: opts, NeedLyrics: []Item{}, Untagged: []Item{}, NeedArt: []Item{}, UntaggedArt: []Item{}}
	imageDirs := map[string]bool{} // folders that hold a picture file
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || skipDirs[strings.ToLower(name)]) {
				return fs.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if (ext == ".jpg" || ext == ".jpeg" || ext == ".png") && !strings.HasPrefix(name, ".") {
			if rel, rerr := filepath.Rel(root, path); rerr == nil {
				imageDirs[dirKey(filepath.ToSlash(rel))] = true
			}
			return nil
		}
		if !library.AudioExt[ext] || strings.HasPrefix(name, ".") || !d.Type().IsRegular() {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if len(only) > 0 && !only[dirKey(rel)] {
			return nil
		}
		t := readTags(path)
		t.rel = rel
		_, lerr := os.Lstat(lrcPath(path))
		t.hasLRC = lerr == nil
		p.tracks = append(p.tracks, t)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(p.tracks, func(i, j int) bool { return strings.ToLower(p.tracks[i].rel) < strings.ToLower(p.tracks[j].rel) })
	p.Tracks = len(p.tracks)
	for _, t := range p.tracks {
		switch {
		case t.hasLRC:
			p.LyricsHave++
		case t.artist == "" || t.title == "":
			p.LyricsUntagged++
			if len(p.Untagged) < listCap {
				p.Untagged = append(p.Untagged, Item{Path: t.rel, Label: t.rel, Reason: "no artist or title tag"})
			}
		default:
			p.LyricsNeed++
			if len(p.NeedLyrics) < listCap {
				p.NeedLyrics = append(p.NeedLyrics, Item{Path: t.rel, Label: t.artist + " - " + t.title})
			} else {
				p.MoreLyrics++
			}
		}
	}
	p.scanAlbums(imageDirs)
	return p, nil
}

type albumAgg struct {
	dir      string
	tracks   int
	embedded bool
	names    map[string]string // folded album name -> as tagged
	artists  map[string]int    // artist -> tracks
	aartists map[string]int    // album artist -> tracks
}

func top(m map[string]int) string {
	best, n := "", 0
	for k, v := range m {
		if v > n || (v == n && k < best) {
			best, n = k, v
		}
	}
	return best
}

// scanAlbums groups the tracks by folder and decides which folders need art.
func (p *Plan) scanAlbums(imageDirs map[string]bool) {
	groups := map[string]*albumAgg{}
	var order []string
	for _, t := range p.tracks {
		k := dirKey(t.rel)
		g := groups[k]
		if g == nil {
			dir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(t.rel)))
			if dir == "." {
				dir = ""
			}
			g = &albumAgg{dir: dir, names: map[string]string{}, artists: map[string]int{}, aartists: map[string]int{}}
			groups[k] = g
			order = append(order, k)
		}
		g.tracks++
		g.embedded = g.embedded || t.embedded
		if t.album != "" {
			g.names[fold.String(t.album)] = t.album
		}
		if t.albumArt != "" {
			g.aartists[t.albumArt]++
		}
		if t.artist != "" {
			g.artists[t.artist]++
		}
	}
	sort.Strings(order)
	p.Albums = len(order)
	for _, k := range order {
		g := groups[k]
		label := g.dir
		if label == "" {
			label = "(top folder)"
		}
		if imageDirs[k] || g.embedded {
			p.ArtHave++
			continue
		}
		artist := top(g.aartists)
		if artist == "" {
			artist = top(g.artists)
		}
		var album, why string
		switch {
		case len(g.names) > 1:
			why = "the folder mixes several albums"
		case len(g.names) == 0:
			why = "no album tag"
		case artist == "":
			why = "no artist tag"
		default:
			for _, n := range g.names {
				album = n
			}
		}
		if why != "" {
			p.ArtUntagged++
			if len(p.UntaggedArt) < listCap {
				p.UntaggedArt = append(p.UntaggedArt, Item{Path: g.dir, Label: label, Reason: why})
			}
			continue
		}
		p.ArtNeed++
		p.albums = append(p.albums, albumInfo{dir: g.dir, artist: artist, album: album})
		if len(p.NeedArt) < listCap {
			p.NeedArt = append(p.NeedArt, Item{Path: g.dir, Label: artist + " - " + album})
		} else {
			p.MoreArt++
		}
	}
}

// lrcPath is the lyrics file for a track: the same name with .lrc.
func lrcPath(track string) string {
	return strings.TrimSuffix(track, filepath.Ext(track)) + ".lrc"
}

// readTags reads what a lookup needs. The file is opened read-only.
func readTags(path string) trackInfo {
	var t trackInfo
	f, err := os.Open(path)
	if err != nil {
		return t
	}
	m, err := tag.ReadFrom(f)
	f.Close()
	if err == nil {
		t.title = strings.TrimSpace(m.Title())
		t.artist = strings.TrimSpace(m.Artist())
		if t.artist == "" {
			t.artist = strings.TrimSpace(m.AlbumArtist())
		}
		t.album = strings.TrimSpace(m.Album())
		t.albumArt = strings.TrimSpace(m.AlbumArtist())
		t.embedded = m.Picture() != nil
	}
	t.duration = library.Duration(path)
	return t
}
