// Package sync copies music from folders on the PC to a player and keeps the
// copy tidy. A library folder is mirrored under MUSIC/ on the player:
//
//	D:\Music\Radiohead\OK Computer\01.flac -> MUSIC/Radiohead/OK Computer/01.flac
//
// Nothing here copies until a Plan has been built and Run is called on it.
// Everything that lands on the drive is recorded in the drive's manifest
// (internal/drive), and the only music Listwright ever removes is a file that
// record says it copied itself.
package sync

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"time"

	"github.com/zanidnik-lgtm/listwright/internal/library"
)

// Kind says what a file is.
type Kind string

const (
	Audio Kind = "audio"
	Art   Kind = "art" // cover.jpg, folder.jpg, *.png next to the tracks
)

// Source is one file in a PC library folder.
type Source struct {
	Lib     int       // index into Scan.Libs
	Abs     string    // where it is on the PC
	Rel     string    // path under the library folder, forward slashes: this is also its path under MUSIC/
	Size    int64     //
	ModTime time.Time //
	Kind    Kind      //
}

// Collision is two files that would land on the same path on the player. The
// first one found is kept; the other is left out of the plan.
type Collision struct {
	Rel     string `json:"rel"`
	Kept    string `json:"kept"`
	Dropped string `json:"dropped"`
}

// Skip is a file or folder that cannot be synced, with the reason.
type Skip struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Scan is what the PC library folders hold.
type Scan struct {
	Libs       []string // the folders, cleaned
	Files      []Source // sorted by Rel; collisions already resolved
	Collisions []Collision
	Skipped    []Skip
	// Incomplete is set when part of a folder could not be read. A file that is
	// missing from an incomplete scan may only be unreadable, so nothing is
	// ever removed from the player on the strength of it.
	Incomplete bool
}

func isArt(name string) bool {
	l := strings.ToLower(name)
	switch l {
	case "cover.jpg", "cover.jpeg", "folder.jpg", "folder.jpeg":
		return true
	}
	return filepath.Ext(l) == ".png"
}

var skipDirs = map[string]bool{"system volume information": true, "$recycle.bin": true, "lost.dir": true}

// nameProblem says why a file name cannot go on the player's (FAT or exFAT)
// file system, or "" if it can.
func nameProblem(seg string) string {
	switch {
	case strings.ContainsAny(seg, `<>:"|?*`) || strings.IndexFunc(seg, func(r rune) bool { return r < 32 }) >= 0:
		return "the name has a character the player's file system does not allow"
	case strings.HasSuffix(seg, " ") || strings.HasSuffix(seg, "."):
		return "the name ends in a space or a dot"
	case utf8.RuneCountInString(seg) > 255:
		return "the name is longer than 255 characters"
	}
	return ""
}

// ScanLibraries walks the library folders. A folder that is missing is an
// error, so a disk that is unplugged never reads as an empty library.
func ScanLibraries(libs []string) (*Scan, error) {
	sc := &Scan{}
	seen := map[string]string{} // lower-cased Rel -> abs of the file kept
	for i, raw := range libs {
		lib := filepath.Clean(raw)
		fi, err := os.Stat(lib)
		if err != nil || !fi.IsDir() {
			return nil, fmt.Errorf("the library folder %s is not available: connect it, or remove it in Settings", lib)
		}
		sc.Libs = append(sc.Libs, lib)

		var found []Source
		audioDirs := map[string]bool{}
		err = filepath.WalkDir(lib, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				sc.Skipped = append(sc.Skipped, Skip{p, "could not be read: " + err.Error()})
				sc.Incomplete = true
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if p != lib && (strings.HasPrefix(name, ".") || skipDirs[strings.ToLower(name)]) {
					return fs.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(name, ".") { // ._ files, .DS_Store and the like
				return nil
			}
			ext := strings.ToLower(filepath.Ext(name))
			var kind Kind
			switch {
			case library.AudioExt[ext]:
				kind = Audio
			case isArt(name):
				kind = Art
			default:
				return nil
			}
			if !d.Type().IsRegular() { // links are not followed
				sc.Skipped = append(sc.Skipped, Skip{p, "is a link, not a file"})
				return nil
			}
			info, err := d.Info()
			if err != nil {
				sc.Skipped = append(sc.Skipped, Skip{p, "could not be read: " + err.Error()})
				sc.Incomplete = true
				return nil
			}
			rel, err := filepath.Rel(lib, p)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			for _, seg := range strings.Split(rel, "/") {
				if why := nameProblem(seg); why != "" {
					sc.Skipped = append(sc.Skipped, Skip{p, why})
					return nil
				}
			}
			found = append(found, Source{Lib: i, Abs: p, Rel: rel, Size: info.Size(), ModTime: info.ModTime(), Kind: kind})
			if kind == Audio {
				audioDirs[strings.ToLower(filepath.ToSlash(filepath.Dir(rel)))] = true
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		sort.SliceStable(found, func(a, b int) bool { return strings.ToLower(found[a].Rel) < strings.ToLower(found[b].Rel) })
		for _, s := range found {
			// Art only counts where there is music beside it.
			if s.Kind == Art && !audioDirs[strings.ToLower(filepath.ToSlash(filepath.Dir(s.Rel)))] {
				continue
			}
			k := strings.ToLower(s.Rel)
			if kept, dup := seen[k]; dup {
				sc.Collisions = append(sc.Collisions, Collision{Rel: s.Rel, Kept: kept, Dropped: s.Abs})
				continue
			}
			seen[k] = s.Abs
			sc.Files = append(sc.Files, s)
		}
	}
	sort.SliceStable(sc.Files, func(a, b int) bool { return strings.ToLower(sc.Files[a].Rel) < strings.ToLower(sc.Files[b].Rel) })
	return sc, nil
}
