package sync

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/device"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
	"github.com/zanidnik-lgtm/listwright/internal/m3u"
)

// Ticked turns a saved selection into a lookup by lower-cased library-relative path.
func Ticked(paths []string) map[string]bool {
	m := make(map[string]bool, len(paths))
	for _, p := range paths {
		m[lk(strings.Trim(strings.ReplaceAll(p, `\`, "/"), "/"))] = true
	}
	return m
}

// SeedSelection is the first-run selection: the PC tracks that are already on
// the player at the path a sync would give them. Nothing changes on the player
// until the person edits it. New music that appears on the PC later is not in it.
func SeedSelection(sc *Scan, root string) []string {
	music := device.MusicDir(root)
	if music == "" {
		music = "MUSIC"
	}
	var out []string
	for _, s := range sc.Files {
		if s.Kind != Audio {
			continue
		}
		if fi, err := os.Stat(filepath.Join(root, music, filepath.FromSlash(s.Rel))); err == nil && fi.Mode().IsRegular() {
			out = append(out, s.Rel)
		}
	}
	return out
}

// UserDeleteResult says what "Delete from player" did.
type UserDeleteResult struct {
	Deleted        []string `json:"deleted"`
	Bytes          int64    `json:"bytes"`
	Failed         []string `json:"failed"`         // "path: why"
	Forgotten      int      `json:"forgotten"`      // deleted files Listwright had copied: dropped from its record
	RemovedFolders int      `json:"removedFolders"` // empty folders under the music folder
	Playlists      []string `json:"playlists"`      // playlists on the player that listed a deleted track (not edited)
}

// DeleteFromPlayer deletes the audio files at rels (relative to the storage
// root) because the person asked for it on the Library page. It may delete a
// file Listwright did not copy: that is the one exception to the sync rule, it
// goes through drive.DeleteMusicByUser, and sync never calls this. Folders left
// empty under the music folder are removed, Listwright's record is updated, and
// playlists that point at a deleted track are listed but not changed.
func DeleteFromPlayer(root string, rels []string) (UserDeleteResult, error) {
	res := UserDeleteResult{Deleted: []string{}, Failed: []string{}, Playlists: []string{}}
	d, err := drive.Open(root)
	if err != nil {
		return res, err
	}
	music := device.MusicDir(root)
	dirs := map[string]bool{}
	gone := map[string]bool{}
	for _, rel := range rels {
		rel = filepath.ToSlash(rel) // a leading "/" or ".." is refused by the drive below
		full := filepath.Join(root, filepath.FromSlash(rel))
		var size int64
		if fi, err := os.Lstat(full); err == nil {
			size = fi.Size()
		} else if drive.SafeRel(rel) {
			res.Failed = append(res.Failed, rel+": not on the player (any more)")
			continue
		}
		_, ours := d.Music(rel)
		if err := d.DeleteMusicByUser(rel); err != nil {
			res.Failed = append(res.Failed, rel+": "+err.Error())
			continue
		}
		res.Deleted = append(res.Deleted, rel)
		res.Bytes += size
		gone[lk(rel)] = true
		if ours {
			res.Forgotten++
		}
		dirs[path.Dir(rel)] = true
	}
	// Deepest folders first, so a parent that becomes empty goes in the same pass.
	var dl []string
	for dir := range dirs {
		dl = append(dl, dir)
	}
	sort.Slice(dl, func(i, j int) bool { return len(dl[i]) > len(dl[j]) })
	if music != "" {
		for _, dir := range dl {
			res.RemovedFolders += d.PruneEmptyDirs(music, dir)
		}
	}
	if err := d.Flush(); err != nil {
		return res, err
	}
	if len(gone) > 0 {
		res.Playlists = PlaylistsListing(root, d, gone)
	}
	return res, nil
}

// PlaylistsListing returns the playlists on the player (their path) that list at
// least one of the tracks in gone (lower-cased paths relative to the root).
func PlaylistsListing(root string, d *drive.Drive, gone map[string]bool) []string {
	out := []string{}
	for _, pl := range device.Playlists(root, d) {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(pl.Rel)))
		if err != nil {
			continue
		}
		dir := path.Dir(pl.Rel)
		for _, e := range m3u.Parse(data) {
			e = strings.ReplaceAll(e, `\`, "/")
			var p string
			if strings.HasPrefix(e, "/") {
				p = path.Clean(strings.TrimPrefix(e, "/"))
			} else {
				p = path.Join(dir, e)
			}
			if gone[lk(p)] {
				out = append(out, pl.Rel)
				break
			}
		}
	}
	return out
}
