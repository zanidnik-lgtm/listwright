// Package artcheck is the "Art & lyrics check": a read-only look at a folder
// (a PC library folder or a player's storage) that says which tracks have no
// cover art, which carry a progressive JPEG (the A55 is reported not to show
// those: a user report, not Sony's word), which .lrc lyric files are malformed,
// and which .lrc files belong to no track. It writes nothing.
package artcheck

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/artembed"
	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/lrccheck"
)

// listCap is how many entries each list keeps; the counts are always complete.
const listCap = 300

// Item is one track or file with a problem.
type Item struct {
	Path   string `json:"path"`   // relative to the checked folder, forward slashes
	Detail string `json:"detail"` // what is wrong, in a few words
	Hint   string `json:"hint"`   // how to fix it
	// Fixed is true when a sync with embedding on will put a baseline cover into
	// the copy on the player, so nothing needs doing.
	Fixed bool `json:"fixed"`
}

// LRC is a malformed lyrics file.
type LRC struct {
	Path     string             `json:"path"`
	Problems []lrccheck.Problem `json:"problems"`
}

// Report is everything the check found.
type Report struct {
	Root  string `json:"root"`
	Embed bool   `json:"embed"` // whether embedding was assumed on
	// Tracks is how many audio files were seen; Checked how many had their tags
	// read (FLAC, MP3 and M4A); NotChecked the rest (other formats).
	Tracks     int `json:"tracks"`
	Checked    int `json:"checked"`
	NotChecked int `json:"notChecked"`

	NoArtN       int    `json:"noArtN"`
	NoArt        []Item `json:"noArt"`
	ProgressiveN int    `json:"progressiveN"`
	Progressive  []Item `json:"progressive"`
	// WillFix counts the tracks above that embedding will repair in the copy.
	WillFix int `json:"willFix"`

	LRCFiles   int    `json:"lrcFiles"`
	BadLRCN    int    `json:"badLrcN"`
	BadLRC     []LRC  `json:"badLrc"`
	OrphanN    int    `json:"orphanN"`
	Orphans    []Item `json:"orphans"`
	Unreadable int    `json:"unreadable"`
}

// Clean is true when nothing was flagged.
func (r *Report) Clean() bool {
	return r.NoArtN == 0 && r.ProgressiveN == 0 && r.BadLRCN == 0 && r.OrphanN == 0
}

var coverNames = map[string]bool{"cover.jpg": true, "cover.jpeg": true, "folder.jpg": true, "folder.jpeg": true, "cover.png": true, "folder.png": true}

var skipDirs = map[string]bool{"system volume information": true, "$recycle.bin": true, "lost.dir": true}

// Scan checks everything under root. embed says whether Sync music will embed
// covers (it changes which problems count as "will be fixed in the copy").
func Scan(ctx context.Context, root string, embed bool) (*Report, error) {
	root = filepath.Clean(root)
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return nil, os.ErrNotExist
	}
	r := &Report{Root: root, Embed: embed, NoArt: []Item{}, Progressive: []Item{}, BadLRC: []LRC{}, Orphans: []Item{}}
	type track struct{ rel, dir string }
	var tracks []track
	covers := map[string]bool{} // folder (lower case, relative) -> has a cover file
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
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
			if p != root && (strings.HasPrefix(name, ".") || skipDirs[strings.ToLower(name)]) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || !d.Type().IsRegular() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		dir := strings.ToLower(filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel))))
		if dir == "." {
			dir = ""
		}
		if coverNames[strings.ToLower(name)] {
			covers[dir] = true
		}
		if library.AudioExt[strings.ToLower(filepath.Ext(name))] {
			tracks = append(tracks, track{rel, dir})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(tracks, func(i, j int) bool { return strings.ToLower(tracks[i].rel) < strings.ToLower(tracks[j].rel) })
	r.Tracks = len(tracks)
	for _, t := range tracks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		full := filepath.Join(root, filepath.FromSlash(t.rel))
		if artembed.ContainerOf(full) == "" {
			r.NotChecked++
			continue
		}
		info, ierr := artembed.Inspect(full)
		if ierr != nil {
			r.NotChecked++
			continue
		}
		r.Checked++
		has := covers[t.dir]
		switch {
		case !info.Art.Present:
			it := Item{Path: t.rel, Detail: "no embedded art"}
			it.Fixed, it.Hint = hint(embed, has, "no art")
			r.NoArtN++
			if it.Fixed {
				r.WillFix++
			}
			if len(r.NoArt) < listCap {
				r.NoArt = append(r.NoArt, it)
			}
		case info.Art.Progressive:
			it := Item{Path: t.rel, Detail: "progressive " + strings.ToUpper(info.Art.Format) + " art: the A55 is reported not to show it"}
			it.Fixed, it.Hint = hint(embed, has, "progressive")
			r.ProgressiveN++
			if it.Fixed {
				r.WillFix++
			}
			if len(r.Progressive) < listCap {
				r.Progressive = append(r.Progressive, it)
			}
		}
	}

	lr, err := lrccheck.ScanTree(ctx, root)
	if err != nil {
		return nil, err
	}
	r.LRCFiles, r.Unreadable = lr.Files, len(lr.Unreadable)
	for _, f := range lr.Bad {
		r.BadLRCN++
		if len(r.BadLRC) < listCap {
			r.BadLRC = append(r.BadLRC, LRC{Path: f.Path, Problems: f.Problems})
		}
	}
	for _, o := range lr.Orphans {
		r.OrphanN++
		if len(r.Orphans) < listCap {
			r.Orphans = append(r.Orphans, Item{Path: o, Detail: "no track with this name in the same folder",
				Hint: "Rename the .lrc to match its track (same name, same folder), or delete it"})
		}
	}
	return r, nil
}

// hint returns whether the copy will be fixed, and the short advice.
func hint(embed, hasCover bool, what string) (fixed bool, text string) {
	switch {
	case hasCover && embed:
		return true, "Fixed in the copy on the player: a baseline JPEG from the folder's cover is embedded"
	case hasCover:
		return false, "Turn on “Embed cover art in copies on the player”, or embed the art with a tag editor"
	case embed:
		return false, "Add a cover.jpg to the album folder (or fetch it in Lyrics & art), then sync"
	}
	return false, "Add a cover.jpg to the album folder and turn on “Embed cover art in copies on the player”"
}
