// Package extras adds lyrics (.lrc files) next to music, on a player or in a PC
// library folder. It only ever ADDS files: an audio file is read for its tags
// and length and never written, re-tagged or deleted, and a file that
// Listwright did not write is never replaced. What it wrote is recorded in the
// manifest (internal/drive) at the root it worked in.
//
// The work is in two steps so the person sees the plan first: Scan reads the
// folder and says what is missing (nothing leaves the computer), and Run asks
// the online services (internal/lyrics) and writes what they know.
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

	tracks []trackInfo
}

type trackInfo struct {
	rel      string
	artist   string
	title    string
	album    string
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
	p := &Plan{ID: newID(), Root: root, Options: opts, NeedLyrics: []Item{}, Untagged: []Item{}}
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
	return p, nil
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
	}
	t.duration = library.Duration(path)
	return t
}
