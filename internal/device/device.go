// Package device finds connected players and describes what is on them.
// It only reads: nothing here writes to a drive.
package device

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/drive"
	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/m3u"
)

// Kinds of storage. The player mounts internal memory and the microSD card as
// two separate drives; which is which is a guess from the volume label.
const (
	Internal = "internal"
	MicroSD  = "microsd"
	Unknown  = "unknown"
)

// Playlist is a playlist file found on a drive.
type Playlist struct {
	Rel    string `json:"rel"` // relative to the drive root, forward slashes
	Name   string `json:"name"`
	Tracks int    `json:"tracks"`
	Owned  bool   `json:"owned"` // written by Listwright (listed in .listwright.json)
}

// Storage is one mounted drive that looks like a player's storage.
type Storage struct {
	Root       string     `json:"root"`
	Label      string     `json:"label"`
	Kind       string     `json:"kind"`
	MusicDir   string     `json:"musicDir"` // the MUSIC folder's real name, "" if the drive has none
	Tracks     int        `json:"tracks"`
	FreeBytes  uint64     `json:"freeBytes"`
	TotalBytes uint64     `json:"totalBytes"`
	Playlists  []Playlist `json:"playlists"`
	Model      Model      `json:"model"`    // which player this looks like (drawing); a guess from the label and root files
	Learning   Learning   `json:"learning"` // what is in the LEARNING folder (Language Study)
	Breakdown  Breakdown  `json:"breakdown"`
	Error      string     `json:"error,omitempty"`
}

// MusicDir returns the name of the MUSIC folder at root (any capitalisation),
// or "" if there is none.
func MusicDir(root string) string {
	ents, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, e := range ents {
		if e.IsDir() && strings.EqualFold(e.Name(), "MUSIC") {
			return e.Name()
		}
	}
	return ""
}

// Space returns the free and total bytes of the drive that holds root.
func Space(root string) (free, total uint64) { return space(root) }

// Detect inspects every candidate root and keeps the ones with a MUSIC folder.
func Detect(candidates []string) []Storage {
	var out []Storage
	seen := map[string]bool{}
	for _, c := range candidates {
		k := strings.ToLower(filepath.Clean(c))
		if seen[k] || MusicDir(c) == "" {
			continue
		}
		seen[k] = true
		out = append(out, Inspect(c))
	}
	Classify(out)
	return out
}

// Inspect describes the drive at root: tracks, free space, playlists.
func Inspect(root string) Storage {
	s := Storage{Root: root, Label: volumeLabel(root), MusicDir: MusicDir(root), Kind: Unknown, Playlists: []Playlist{}}
	s.Model = identifyRoot(root, s.Label)
	s.FreeBytes, s.TotalBytes = space(root)
	d, err := drive.Open(root)
	if err != nil {
		s.Error = err.Error()
	}
	var sz sizes
	s.Tracks, s.Playlists, sz = survey(root, d)
	s.Learning = learning(root, d)
	s.Breakdown = breakdown(s, sz)
	return s
}

// Playlists lists the playlist files on the drive, marking which ones
// Listwright wrote.
func Playlists(root string, d *drive.Drive) []Playlist {
	_, pls, _ := survey(root, d)
	return pls
}

// survey walks root once: it counts audio files and collects m3u/m3u8 files.
func survey(root string, d *drive.Drive) (int, []Playlist, sizes) {
	var sz sizes
	tracks := 0
	pls := []Playlist{}
	filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if e != nil && e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		name := e.Name()
		if e.IsDir() {
			if p != root && library.SkipDir(name) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, "._") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch {
		case library.AudioExt[ext]:
			tracks++
			if !inLearning(root, p) {
				if fi, ierr := e.Info(); ierr == nil {
					sz.music += fi.Size()
				}
			}
		case ext == ".m3u" || ext == ".m3u8":
			if fi, ierr := e.Info(); ierr == nil {
				sz.playlists += fi.Size()
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			pl := Playlist{Rel: rel, Name: name}
			if data, err := os.ReadFile(p); err == nil {
				pl.Tracks = len(m3u.Parse(data))
			}
			pl.Owned = d != nil && d.Owns(rel)
			pls = append(pls, pl)
		}
		return nil
	})
	sort.Slice(pls, func(i, j int) bool { return strings.ToLower(pls[i].Rel) < strings.ToLower(pls[j].Rel) })
	return tracks, pls, sz
}

// Classify guesses internal memory versus microSD from the volume labels.
// The A50 series names its internal storage WALKMAN; this is a guess, so the
// window shows the label and lets the person see which drive is which.
func Classify(ss []Storage) {
	internal := false
	for i := range ss {
		if ss[i].Kind == "" {
			ss[i].Kind = Unknown
		}
	}
	for i := range ss {
		l := strings.ToUpper(ss[i].Label)
		if strings.Contains(l, "WALKMAN") || strings.HasPrefix(l, "NW-") {
			ss[i].Kind = Internal
			internal = true
		}
	}
	for i := range ss {
		if ss[i].Kind != Internal && internal {
			ss[i].Kind = MicroSD
		}
	}
}

// LearningItem is one file in the LEARNING folder.
type LearningItem struct {
	Path string `json:"path"` // relative to the drive root, forward slashes
	Size int64  `json:"size"`
	Ours bool   `json:"ours"` // copied there by Listwright (recorded in the manifest)
}

// Learning describes the LEARNING folder at the storage root, which the player's
// Language Study feature reads.
type Learning struct {
	Dir   string         `json:"dir"` // its real name, "" when the storage has none
	Files int            `json:"files"`
	Bytes int64          `json:"bytes"`
	Items []LearningItem `json:"items"` // the first learningCap files
	More  int            `json:"more"`
}

const learningCap = 300

// learning lists the files in LEARNING. It only reads.
func learning(root string, d *drive.Drive) Learning {
	l := Learning{Items: []LearningItem{}}
	ents, err := os.ReadDir(root)
	if err != nil {
		return l
	}
	for _, e := range ents {
		if e.IsDir() && strings.EqualFold(e.Name(), drive.LearningDir) {
			l.Dir = e.Name()
		}
	}
	if l.Dir == "" {
		return l
	}
	filepath.WalkDir(filepath.Join(root, l.Dir), func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			return nil
		}
		fi, ierr := e.Info()
		if ierr != nil || !fi.Mode().IsRegular() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		l.Files++
		l.Bytes += fi.Size()
		if len(l.Items) < learningCap {
			ours := false
			if d != nil {
				_, ours = d.Music(rel)
			}
			l.Items = append(l.Items, LearningItem{Path: rel, Size: fi.Size(), Ours: ours})
		} else {
			l.More++
		}
		return nil
	})
	return l
}

// sizes are the bytes survey adds up on the way.
type sizes struct{ music, playlists int64 }

func inLearning(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && drive.InLearning(filepath.ToSlash(rel))
}

// Breakdown says what the used space of a storage is made of. Music is every
// audio file outside LEARNING, Playlists the m3u/m3u8 files, Learning the
// LEARNING folder; Other is the rest of what is used (art, lyrics, system and
// other folders). The pieces add up to Total.
type Breakdown struct {
	Music     int64 `json:"music"`
	Playlists int64 `json:"playlists"`
	Learning  int64 `json:"learning"`
	Other     int64 `json:"other"`
	Free      int64 `json:"free"`
	Total     int64 `json:"total"`
}

func breakdown(s Storage, sz sizes) Breakdown {
	b := Breakdown{Music: sz.music, Playlists: sz.playlists, Learning: s.Learning.Bytes, Free: int64(s.FreeBytes), Total: int64(s.TotalBytes)}
	used := b.Total - b.Free
	b.Other = used - b.Music - b.Playlists - b.Learning
	if b.Other < 0 { // the drive reports less used than the files add up to (compression, rounding)
		b.Other = 0
		b.Total = b.Music + b.Playlists + b.Learning + b.Free
	}
	return b
}
