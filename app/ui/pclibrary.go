package ui

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/device"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
	"github.com/zanidnik-lgtm/listwright/internal/library"
	musicsync "github.com/zanidnik-lgtm/listwright/internal/sync"
)

// pcScan reads the PC library folders from Settings (cached until rescan, or
// until the folders change). It is the scan Sync music uses, so the Library
// page and the sync always see the same files and the same relative paths.
func (a *App) pcScan(rescan bool) (*musicsync.Scan, error) {
	st, err := a.cfg.LoadSettings()
	if err != nil {
		return nil, err
	}
	if len(st.LibraryFolders) == 0 {
		return nil, errors.New("choose a PC library folder in Settings first")
	}
	key := strings.Join(st.LibraryFolders, "\x00")
	a.sy.mu.Lock()
	sc := a.sy.scan
	if rescan || sc == nil || a.sy.scanKey != key {
		a.sy.mu.Unlock()
		sc, err = musicsync.ScanLibraries(st.LibraryFolders)
		if err != nil {
			return nil, err
		}
		a.sy.mu.Lock()
		a.sy.scan, a.sy.scanKey = sc, key
	}
	a.sy.mu.Unlock()
	return sc, nil
}

// selection returns the saved "tick to send" selection. When none has been
// saved yet (first run) it is seeded from the tracks already on the player at
// root and saved, so nothing changes until the person edits it; with no player
// it is empty and not saved. A damaged selection file is an error: it is never
// replaced by a new seed.
func (a *App) selection(sc *musicsync.Scan, root string) (paths []string, seeded bool, err error) {
	a.sy.selMu.Lock()
	defer a.sy.selMu.Unlock()
	sel, err := a.cfg.LoadSelection()
	if err != nil {
		return nil, false, err
	}
	if sel != nil {
		return sel.Paths, false, nil
	}
	if root == "" {
		return nil, false, nil
	}
	paths = musicsync.SeedSelection(sc, root)
	if err := a.cfg.SaveSelection(paths); err != nil {
		return nil, false, err
	}
	return paths, true, nil
}

// pcRow is one PC track in the Library page.
type pcRow struct {
	Rel         string `json:"rel"`
	Lib         int    `json:"lib"`
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	Album       string `json:"album"`
	AlbumArtist string `json:"albumArtist"`
	Genre       string `json:"genre"`
	Year        int    `json:"year"`
	TrackNo     int    `json:"trackNo"`
	DiscNo      int    `json:"discNo"`
	Format      string `json:"format"`
	Size        int64  `json:"size"`
	OnPlayer    bool   `json:"onPlayer"`
	Selected    bool   `json:"selected"`
}

// PcLibraryView is what the Library page's "PC library" view shows.
type PcLibraryView struct {
	Tracks []pcRow  `json:"tracks"`
	Stale  []string `json:"stale"`  // selected paths that no library folder holds now: kept when saving
	Seeded bool     `json:"seeded"` // the selection was just made from what is on the player
	// NoSelection: nothing saved and no player to start from; the first save makes one.
	NoSelection bool     `json:"noSelection"`
	Problems    int      `json:"problems"` // tracks whose tags could not be read (listed by file name)
	Libs        []string `json:"libs"`
}

// pcTags reads the tags of every audio file of the scan, a few at a time, once per scan.
func (a *App) pcTags(sc *musicsync.Scan) ([]pcRow, int) {
	a.sy.mu.Lock()
	if a.sy.pcFor == sc {
		rows, prob := a.sy.pcRows, a.sy.pcProb
		a.sy.mu.Unlock()
		return rows, prob
	}
	a.sy.mu.Unlock()

	var files []musicsync.Source
	for _, s := range sc.Files {
		if s.Kind == musicsync.Audio {
			files = append(files, s)
		}
	}
	rows := make([]pcRow, len(files))
	bad := make([]bool, len(files))
	var wg sync.WaitGroup
	next := make(chan int)
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				s := files[i]
				t, err := library.ReadFile(s.Abs)
				bad[i] = err != nil
				rows[i] = pcRow{Rel: s.Rel, Lib: s.Lib, Title: t.Title, Artist: t.Artist, Album: t.Album, AlbumArtist: t.AlbumArtist,
					Genre: t.Genre, Year: t.Year, TrackNo: t.TrackNo, DiscNo: t.DiscNo, Format: strings.TrimPrefix(strings.ToLower(filepath.Ext(s.Rel)), "."), Size: s.Size}
			}
		}()
	}
	for i := range files {
		next <- i
	}
	close(next)
	wg.Wait()
	prob := 0
	for _, b := range bad {
		if b {
			prob++
		}
	}
	a.sy.mu.Lock()
	a.sy.pcFor, a.sy.pcRows, a.sy.pcProb = sc, rows, prob
	a.sy.mu.Unlock()
	return rows, prob
}

// PcLibrary lists the tracks of the PC library folders with their tags, whether
// each is on the player at root (when there is one), and whether it is ticked
// to send. Nothing is written except the first-run selection.
func (a *App) PcLibrary(root string, rescan bool) (*PcLibraryView, error) {
	sc, err := a.pcScan(rescan)
	if err != nil {
		return nil, err
	}
	rows, prob := a.pcTags(sc)
	sel, seeded, err := a.selection(sc, root)
	if err != nil {
		return nil, err
	}
	ticked := musicsync.Ticked(sel)
	music := ""
	if root != "" {
		if music = device.MusicDir(root); music == "" {
			music = "MUSIC"
		}
	}
	out := make([]pcRow, len(rows))
	have := make(map[string]bool, len(rows))
	for i, r := range rows {
		k := strings.ToLower(r.Rel)
		have[k] = true
		r.Selected = ticked[k]
		if music != "" {
			r.OnPlayer = fileExists(filepath.Join(root, music, filepath.FromSlash(r.Rel)))
		}
		out[i] = r
	}
	stale := []string{}
	for _, p := range sel {
		if !have[strings.ToLower(p)] {
			stale = append(stale, p)
		}
	}
	return &PcLibraryView{Tracks: out, Stale: stale, Seeded: seeded, NoSelection: root == "" && !a.hasSelection(),
		Problems: prob, Libs: sc.Libs}, nil
}

func (a *App) hasSelection() bool {
	sel, err := a.cfg.LoadSelection()
	return err == nil && sel != nil
}

// PcSaveSelection saves the ticked tracks (library-relative paths).
func (a *App) PcSaveSelection(paths []string) error {
	a.sy.selMu.Lock()
	defer a.sy.selMu.Unlock()
	return a.cfg.SaveSelection(paths)
}

// TrackInfo is the side panel: tags, file facts and the picture of one track.
type TrackInfo struct {
	Path        string `json:"path"` // the full path on this computer (or the player's drive)
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	AlbumArtist string `json:"albumArtist"`
	Album       string `json:"album"`
	Genre       string `json:"genre"`
	Year        int    `json:"year"`
	TrackNo     int    `json:"trackNo"`
	DiscNo      int    `json:"discNo"`
	Format      string `json:"format"`
	Size        int64  `json:"size"`
	Modified    string `json:"modified"`  // RFC 3339
	Art         string `json:"art"`       // a data: URL, "" when there is no picture
	ArtSource   string `json:"artSource"` // "embedded" or the cover file's name
}

func trackInfo(abs string, size int64, mod time.Time) *TrackInfo {
	t, _ := library.ReadFile(abs)
	ti := &TrackInfo{Path: abs, Title: t.Title, Artist: t.Artist, AlbumArtist: t.AlbumArtist, Album: t.Album, Genre: t.Genre, Year: t.Year,
		TrackNo: t.TrackNo, DiscNo: t.DiscNo, Format: strings.TrimPrefix(strings.ToLower(filepath.Ext(abs)), "."), Size: size}
	if !mod.IsZero() {
		ti.Modified = mod.Format(time.RFC3339)
	}
	if mime, data, src := library.ReadArt(abs); mime != "" {
		ti.Art = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
		ti.ArtSource = src
	}
	return ti
}

// PcTrackInfo describes one PC track (by its library-relative path) for the side panel.
func (a *App) PcTrackInfo(rel string) (*TrackInfo, error) {
	sc, err := a.pcScan(false)
	if err != nil {
		return nil, err
	}
	for _, s := range sc.Files {
		if s.Kind == musicsync.Audio && strings.EqualFold(s.Rel, rel) {
			return trackInfo(s.Abs, s.Size, s.ModTime), nil
		}
	}
	return nil, errors.New(rel + " is not in the PC library any more")
}

// PlayerRow is one audio file on the player in the Library page.
type PlayerRow struct {
	library.Track
	Ours bool `json:"ours"` // Listwright copied it
}

// PlayerLibrary lists the audio files the player's storage holds (the music
// folder and anywhere else the drive scan finds), tags read from the player's
// own copies.
func (a *App) PlayerLibrary(root string, refresh bool) ([]PlayerRow, error) {
	c, err := a.scan(root, refresh)
	if err != nil {
		return nil, err
	}
	d, _ := drive.Open(root)
	out := make([]PlayerRow, len(c.tracks))
	for i, t := range c.tracks {
		out[i] = PlayerRow{Track: t}
		if d != nil {
			_, out[i].Ours = d.Music(t.Path)
		}
	}
	return out, nil
}

// knownOnPlayer maps a path the window sent to the one the drive scan found, so
// a path the scan does not list is never handed to a delete.
func (a *App) knownOnPlayer(root string, paths []string) ([]library.Track, error) {
	c, err := a.scan(root, false)
	if err != nil {
		return nil, err
	}
	known := map[string]library.Track{}
	for _, t := range c.tracks {
		known[strings.ToLower(t.Path)] = t
	}
	out := make([]library.Track, 0, len(paths))
	seen := map[string]bool{}
	for _, p := range paths {
		k := strings.ToLower(filepath.ToSlash(p))
		t, ok := known[k]
		if !ok {
			return nil, errors.New(p + " is not an audio file Listwright found on this storage")
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, t)
		}
	}
	return out, nil
}

// PlayerTrackInfo describes one audio file on the player for the side panel.
func (a *App) PlayerTrackInfo(root, rel string) (*TrackInfo, error) {
	ts, err := a.knownOnPlayer(root, []string{rel})
	if err != nil {
		return nil, err
	}
	return trackInfo(filepath.Join(root, filepath.FromSlash(ts[0].Path)), ts[0].Size, ts[0].Added), nil
}

// DeleteFile is one file in a delete confirmation.
type DeleteFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Ours bool   `json:"ours"` // Listwright copied it
}

// DeletePreview is what the confirmation shows before anything is deleted.
type DeletePreview struct {
	Files     []DeleteFile `json:"files"`
	Bytes     int64        `json:"bytes"`
	Foreign   int          `json:"foreign"`   // files Listwright did not copy
	Untick    int          `json:"untick"`    // of them ticked in the PC selection: they will be unticked
	Playlists []string     `json:"playlists"` // playlists on the player that list one of them (reported, never edited)
}

func (a *App) deletePreview(root string, paths []string) (*DeletePreview, []library.Track, error) {
	ts, err := a.knownOnPlayer(root, paths)
	if err != nil {
		return nil, nil, err
	}
	d, err := drive.Open(root)
	if err != nil {
		return nil, nil, err
	}
	pv := &DeletePreview{Files: []DeleteFile{}, Playlists: []string{}}
	gone := map[string]bool{}
	var rels []string
	for _, t := range ts {
		_, ours := d.Music(t.Path)
		pv.Files = append(pv.Files, DeleteFile{Path: t.Path, Size: t.Size, Ours: ours})
		pv.Bytes += t.Size
		if !ours {
			pv.Foreign++
		}
		gone[strings.ToLower(t.Path)] = true
		rels = append(rels, t.Path)
	}
	pv.Playlists = musicsync.PlaylistsListing(root, d, gone)
	if sel, err := a.cfg.LoadSelection(); err == nil && sel != nil {
		_, pv.Untick = untick(sel.Paths, device.MusicDir(root), rels)
	}
	return pv, ts, nil
}

// DeletePreview lists exactly what "Delete from player" would delete.
func (a *App) DeletePreview(root string, paths []string) (*DeletePreview, error) {
	pv, _, err := a.deletePreview(root, paths)
	return pv, err
}

// DeleteOutcome is what a delete did.
type DeleteOutcome struct {
	musicsync.UserDeleteResult
	Unticked int `json:"unticked"` // tracks unticked in the PC selection so they do not come back at the next sync
}

// untick drops from the selection the PC tracks that the deleted player paths
// are copies of (a path under the music folder, without it: the same relative
// path a sync gives). It returns the new selection and how many it dropped.
func untick(sel []string, music string, deleted []string) ([]string, int) {
	drop := map[string]bool{}
	for _, p := range deleted {
		p = filepath.ToSlash(p)
		if music != "" && len(p) > len(music) && strings.EqualFold(p[:len(music)+1], music+"/") {
			drop[strings.ToLower(p[len(music)+1:])] = true
		}
	}
	out := make([]string, 0, len(sel))
	n := 0
	for _, s := range sel {
		if drop[strings.ToLower(s)] {
			n++
			continue
		}
		out = append(out, s)
	}
	return out, n
}

// DeleteFromPlayer deletes the audio files at paths from the storage at root:
// the Library page's explicit, person-started "Delete from player". It may
// delete files Listwright did not copy; sync never does (see
// drive.DeleteMusicByUser). The window must have shown the confirmation first.
func (a *App) DeleteFromPlayer(root string, paths []string) (*DeleteOutcome, error) {
	if err := a.writeBlocked(root); err != nil {
		return nil, err
	}
	_, ts, err := a.deletePreview(root, paths)
	if err != nil {
		return nil, err
	}
	rels := make([]string, len(ts))
	for i, t := range ts {
		rels[i] = t.Path
	}
	res, derr := musicsync.DeleteFromPlayer(root, rels)
	out := &DeleteOutcome{UserDeleteResult: res}
	// Whatever was deleted is no longer wanted on the player: untick it.
	a.sy.selMu.Lock()
	if sel, err := a.cfg.LoadSelection(); err == nil && sel != nil {
		if keep, n := untick(sel.Paths, device.MusicDir(root), res.Deleted); n > 0 {
			if err := a.cfg.SaveSelection(keep); err == nil {
				out.Unticked = n
			}
		}
	}
	a.sy.selMu.Unlock()
	// The player changed: read it again, and drop plans made before.
	a.mu.Lock()
	for pid, old := range a.pending {
		if old.Root == root {
			delete(a.pending, pid)
		}
	}
	a.mu.Unlock()
	a.sy.mu.Lock()
	for id, old := range a.sy.pending {
		if strings.EqualFold(old.Root, root) {
			delete(a.sy.pending, id)
		}
	}
	a.sy.mu.Unlock()
	a.scan(root, true)
	return out, derr
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}
