package ui

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/device"
	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/manual"
	"github.com/zanidnik-lgtm/listwright/internal/plan"
)

// Thin bindings for manual playlists: the rules (999, one storage, order,
// name clashes, resolving imported lines) live in internal/manual.

func (a *App) mstore() manual.Store { return manual.Store{Dir: a.cfg.Dir} }

// storageKey identifies the storage at root (see manual.StorageKey).
func (a *App) storageKey(root string) string {
	for _, s := range a.Storages() {
		if filepath.Clean(s.Root) == filepath.Clean(root) {
			return manual.StorageKey(s)
		}
	}
	s := device.Inspect(root)
	return manual.StorageKey(s)
}

func (a *App) smartNames() []string {
	f, err := a.cfg.Load()
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range f.Playlists {
		out = append(out, r.Name)
	}
	return out
}

// ManualEntry is one line of a playlist as the window shows it.
type ManualEntry struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Album   string `json:"album"`
	Raw     string `json:"raw"`     // an imported line that matched no file
	Missing bool   `json:"missing"` // true for Raw lines and for files that are no longer on the drive
}

// ManualView is a playlist plus what the window needs to draw it.
type ManualView struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Origin     string        `json:"origin"`
	Count      int           `json:"count"`
	Max        int           `json:"max"`
	Unresolved int           `json:"unresolved"`
	Entries    []ManualEntry `json:"entries"`
}

func viewOf(p *manual.Playlist, tracks []library.Track) ManualView {
	by := map[string]library.Track{}
	for _, t := range tracks {
		by[strings.ToLower(t.Path)] = t
	}
	v := ManualView{ID: p.ID, Name: p.Name, Origin: p.Origin, Count: p.Count(), Max: manual.Max, Unresolved: p.Unresolved(), Entries: []ManualEntry{}}
	for _, e := range p.Entries {
		me := ManualEntry{Path: e.Path, Raw: e.Raw}
		if e.Path == "" {
			me.Missing = true
		} else if t, ok := by[strings.ToLower(e.Path)]; ok {
			me.Title, me.Artist, me.Album = t.Title, t.Artist, t.Album
			if me.Artist == "" {
				me.Artist = t.AlbumArtist
			}
		} else {
			me.Missing, me.Title = true, path.Base(e.Path)
		}
		v.Entries = append(v.Entries, me)
	}
	return v
}

// ManualSummary is one row of the playlist picker.
type ManualSummary struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Origin     string `json:"origin"`
	Count      int    `json:"count"`
	Unresolved int    `json:"unresolved"`
}

// ManualList lists the manual playlists of the storage at root.
func (a *App) ManualList(root string) ([]ManualSummary, error) {
	key := a.storageKey(root)
	a.mu.Lock()
	defer a.mu.Unlock()
	f, err := a.mstore().Load()
	if err != nil {
		return nil, err
	}
	out := []ManualSummary{}
	for i := range f.Playlists {
		p := &f.Playlists[i]
		if p.Storage == key {
			out = append(out, ManualSummary{ID: p.ID, Name: p.Name, Origin: p.Origin, Count: p.Count(), Unresolved: p.Unresolved()})
		}
	}
	return out, nil
}

// edit loads manual.json, finds playlist id on this storage, runs fn and saves.
func (a *App) edit(root, id string, fn func(f *manual.File, p *manual.Playlist, c *scanned) error) (ManualView, error) {
	c, err := a.scan(root, false)
	if err != nil {
		return ManualView{}, err
	}
	key := a.storageKey(root)
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.mstore()
	f, err := st.Load()
	if err != nil {
		return ManualView{}, err
	}
	p := f.Find(id)
	if p == nil {
		return ManualView{}, errors.New("no such playlist")
	}
	if p.Storage != key {
		return ManualView{}, errors.New("this playlist belongs to another storage: internal memory and microSD can't be mixed")
	}
	if err := fn(f, p, c); err != nil {
		return ManualView{}, err
	}
	if err := st.Save(f); err != nil {
		return ManualView{}, err
	}
	return viewOf(p, c.tracks), nil
}

// ManualGet returns one playlist.
func (a *App) ManualGet(root, id string) (ManualView, error) {
	return a.edit(root, id, func(*manual.File, *manual.Playlist, *scanned) error { return nil })
}

// ManualCreate makes an empty playlist on the storage at root.
func (a *App) ManualCreate(root, name string) (ManualView, error) {
	key := a.storageKey(root)
	smart := a.smartNames()
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.mstore()
	f, err := st.Load()
	if err != nil {
		return ManualView{}, err
	}
	p, err := f.Create(name, key, "", smart)
	if err != nil {
		return ManualView{}, err
	}
	if err := st.Save(f); err != nil {
		return ManualView{}, err
	}
	return viewOf(p, nil), nil
}

// ManualRename renames a playlist (the file name follows on the next write).
func (a *App) ManualRename(root, id, name string) (ManualView, error) {
	smart := a.smartNames()
	return a.edit(root, id, func(f *manual.File, p *manual.Playlist, _ *scanned) error {
		name = strings.TrimSpace(name)
		if err := f.CheckName(name, id, smart); err != nil {
			return err
		}
		p.Name = name
		return nil
	})
}

// ManualDelete removes a playlist from Listwright. Files already written stay on the player.
func (a *App) ManualDelete(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.mstore()
	f, err := st.Load()
	if err != nil {
		return err
	}
	if !f.Delete(id) {
		return errors.New("no such playlist")
	}
	return st.Save(f)
}

// ManualAddResult is a playlist after an add.
type ManualAddResult struct {
	View  ManualView `json:"view"`
	Added int        `json:"added"`
	Dup   int        `json:"dup"` // already in the playlist
}

// ManualAdd inserts tracks (paths from the library) at position at; at < 0 appends.
func (a *App) ManualAdd(root, id string, at int, paths []string) (ManualAddResult, error) {
	var res ManualAddResult
	v, err := a.edit(root, id, func(_ *manual.File, p *manual.Playlist, c *scanned) error {
		known := map[string]string{}
		for _, t := range c.tracks {
			known[strings.ToLower(t.Path)] = t.Path
		}
		real := make([]string, 0, len(paths))
		for _, pth := range paths {
			r, ok := known[strings.ToLower(pth)]
			if !ok {
				return fmt.Errorf("%s is not on this storage", pth)
			}
			real = append(real, r)
		}
		var err error
		res.Added, res.Dup, err = p.Add(at, real)
		return err
	})
	res.View = v
	return res, err
}

// ManualMove reorders: the entry at from goes to position to.
func (a *App) ManualMove(root, id string, from, to int) (ManualView, error) {
	return a.edit(root, id, func(_ *manual.File, p *manual.Playlist, _ *scanned) error { return p.Move(from, to) })
}

// ManualRemove takes the entry at idx out of the playlist.
func (a *App) ManualRemove(root, id string, idx int) (ManualView, error) {
	return a.edit(root, id, func(_ *manual.File, p *manual.Playlist, _ *scanned) error { return p.Remove(idx) })
}

// ManualImportResult says what an import found.
type ManualImportResult struct {
	View       ManualView `json:"view"`
	Resolved   int        `json:"resolved"`
	Unresolved int        `json:"unresolved"`
	Cut        int        `json:"cut"`
}

// ManualImport copies a playlist found on the player into a new Listwright
// playlist called "<name> (copy)". The original file is only read.
func (a *App) ManualImport(root, rel string) (ManualImportResult, error) {
	clean := path.Clean(strings.TrimPrefix(filepath.ToSlash(rel), "/"))
	ext := strings.ToLower(path.Ext(clean))
	if strings.HasPrefix(clean, "..") || (ext != ".m3u" && ext != ".m3u8") {
		return ManualImportResult{}, errors.New("that is not a playlist on this drive")
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(clean)))
	if err != nil {
		return ManualImportResult{}, err
	}
	c, err := a.scan(root, false)
	if err != nil {
		return ManualImportResult{}, err
	}
	imp := manual.Resolve(clean, data, c.tracks, device.MusicDir(root))
	key := a.storageKey(root)
	smart := a.smartNames()
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.mstore()
	f, err := st.Load()
	if err != nil {
		return ManualImportResult{}, err
	}
	base := strings.TrimSuffix(path.Base(clean), path.Ext(clean))
	name := base + " (copy)"
	for n := 2; f.CheckName(name, "", smart) != nil && n < 100; n++ {
		name = fmt.Sprintf("%s (copy %d)", base, n)
	}
	p, err := f.Create(name, key, "import", smart)
	if err != nil {
		return ManualImportResult{}, err
	}
	p.Entries = imp.Entries
	if err := st.Save(f); err != nil {
		return ManualImportResult{}, err
	}
	return ManualImportResult{View: viewOf(p, c.tracks), Resolved: imp.Resolved, Unresolved: imp.Unresolved, Cut: imp.Cut}, nil
}

// fixedFor returns the manual playlists of the storage at root as plan input.
func (a *App) fixedFor(root string) ([]plan.Fixed, error) {
	key := a.storageKey(root)
	a.mu.Lock()
	defer a.mu.Unlock()
	f, err := a.mstore().Load()
	if err != nil {
		return nil, err
	}
	var out []plan.Fixed
	for i := range f.Playlists {
		p := &f.Playlists[i]
		if p.Storage != key {
			continue
		}
		kind := "manual"
		if p.Origin == "taste" {
			kind = "taste"
		}
		out = append(out, plan.Fixed{Name: p.Name, Kind: kind, Paths: p.Paths()})
	}
	return out, nil
}
