package sync

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/drive"
	"github.com/zanidnik-lgtm/listwright/internal/library"
)

// When removal takes tracks off the player, the files Listwright fetched for
// them (.lrc lyrics, cover.jpg) and the folders that end up empty go too. The
// rules, in one place so the plan and the run agree:
//   - a .lrc goes with its track only if the manifest lists it as fetched;
//   - a fetched file in an album folder goes only when no audio file is left
//     anywhere under that folder;
//   - a folder goes only when it is empty, and never MUSIC/ itself.

// lyricsFor returns the fetched .lrc that sits beside the track at dest.
func lyricsFor(d *drive.Drive, music, dest string) (string, bool) {
	lrc := strings.TrimSuffix(dest, path.Ext(dest)) + ".lrc"
	e, ok := d.Fetched(lrc)
	if !ok || !destOK(music, e.Path) {
		return "", false
	}
	return e.Path, true
}

// hasAudio reports whether dir (relative to root) holds an audio file at any
// depth that is not in gone (lower-cased relative paths about to be removed).
// A folder that cannot be read counts as holding audio: when unsure, keep.
func hasAudio(root, dir string, gone map[string]bool) bool {
	found := false
	filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			found = true
			return fs.SkipAll
		}
		if de.IsDir() || !library.AudioExt[strings.ToLower(filepath.Ext(de.Name()))] {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil || !gone[lk(filepath.ToSlash(rel))] {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// coversFor returns the fetched files that sit directly in dir, if dir has no
// audio left once gone is removed.
func coversFor(d *drive.Drive, root, music, dir string, gone map[string]bool) []string {
	if hasAudio(root, dir, gone) {
		return nil
	}
	var out []string
	for _, e := range d.FetchedIn(dir) {
		if destOK(music, e.Path) {
			out = append(out, e.Path)
		}
	}
	return out
}

// emptyAfter reports whether dir (relative to root) holds nothing but folders
// that are themselves empty and files in gone.
func emptyAfter(root, dir string, gone map[string]bool) bool {
	ents, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
	if err != nil {
		return false
	}
	for _, e := range ents {
		rel := dir + "/" + e.Name()
		if e.IsDir() {
			if !emptyAfter(root, rel, gone) {
				return false
			}
		} else if !gone[lk(rel)] {
			return false
		}
	}
	return true
}

// tidyPlan says what removing these tracks would also take away, without
// touching anything: fetched lyrics, fetched covers, and folders left empty.
func tidyPlan(d *drive.Drive, root, music string, tracks []string) (lyrics, covers []string, folders int) {
	gone := map[string]bool{}
	dirs := map[string]string{}
	for _, t := range tracks {
		gone[lk(t)] = true
		dirs[lk(path.Dir(t))] = path.Dir(t)
	}
	for _, t := range tracks {
		if l, ok := lyricsFor(d, music, t); ok {
			lyrics = append(lyrics, l)
			gone[lk(l)] = true
		}
	}
	for _, k := range sortedKeys(dirs) {
		for _, c := range coversFor(d, root, music, dirs[k], gone) {
			if !gone[lk(c)] {
				covers = append(covers, c)
				gone[lk(c)] = true
			}
		}
	}
	// Every folder above a removed file is a candidate, up to but not including MUSIC/.
	all := append(append(append([]string{}, tracks...), lyrics...), covers...)
	cands := map[string]string{}
	for _, f := range all {
		for dir := path.Dir(f); lk(dir) != lk(music) && strings.HasPrefix(lk(dir), lk(music)+"/"); dir = path.Dir(dir) {
			cands[lk(dir)] = dir
		}
	}
	for _, k := range sortedKeys(cands) {
		if emptyAfter(root, cands[k], gone) {
			folders++
		}
	}
	return lyrics, covers, folders
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
