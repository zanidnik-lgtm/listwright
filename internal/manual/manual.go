// Package manual keeps the playlists a person builds by hand: an ordered list
// of tracks on one storage, saved in the config folder and written to the
// player through the same review as smart playlists. The player's limits are
// enforced here, not only in the window: at most 999 tracks, one storage.
package manual

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/device"
	"github.com/zanidnik-lgtm/listwright/internal/m3u"
)

// Max is the player's limit per playlist.
const Max = 999

// ErrFull is returned when an add would pass Max.
var ErrFull = errors.New("a playlist holds at most 999 tracks")

// Entry is one line of a playlist. Path is a track's path relative to the
// drive root (forward slashes). An entry with no Path is a line of an imported
// playlist that could not be matched to a file; Raw keeps it as it was.
type Entry struct {
	Path string `json:"path,omitempty"`
	Raw  string `json:"raw,omitempty"`
}

// Playlist is one manual playlist.
type Playlist struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Storage string  `json:"storage"`          // see StorageKey: internal memory and microSD never mix
	Origin  string  `json:"origin,omitempty"` // "", "import" or "taste"
	Entries []Entry `json:"entries"`
}

// Count is the number of tracks the playlist will write (unresolved lines excluded).
func (p *Playlist) Count() int {
	n := 0
	for _, e := range p.Entries {
		if e.Path != "" {
			n++
		}
	}
	return n
}

// Unresolved is the number of imported lines that matched no file.
func (p *Playlist) Unresolved() int { return len(p.Entries) - p.Count() }

// Paths lists the track paths in order.
func (p *Playlist) Paths() []string {
	out := make([]string, 0, len(p.Entries))
	for _, e := range p.Entries {
		if e.Path != "" {
			out = append(out, e.Path)
		}
	}
	return out
}

// StorageKey names a storage in a way that survives the drive letter changing
// between plugs: internal memory and microSD by kind, anything else by volume
// label (or, with no label, its path).
func StorageKey(s device.Storage) string {
	switch s.Kind {
	case device.Internal, device.MicroSD:
		return s.Kind
	}
	if s.Label != "" {
		return "vol:" + s.Label
	}
	return "root:" + s.Root
}

// File is everything saved in manual.json.
type File struct {
	Playlists []Playlist `json:"playlists"`
}

// Store is the config folder's manual.json.
type Store struct{ Dir string }

// Path is where manual.json lives.
func (s Store) Path() string { return filepath.Join(s.Dir, "manual.json") }

// Load reads the file; a missing file is an empty one.
func (s Store) Load() (*File, error) {
	data, err := os.ReadFile(s.Path())
	if errors.Is(err, os.ErrNotExist) {
		return &File{Playlists: []Playlist{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", s.Path(), err)
	}
	if f.Playlists == nil {
		f.Playlists = []Playlist{}
	}
	return &f, nil
}

// Save writes the file in one step.
func (s Store) Save(f *File) error {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	tmp := s.Path() + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path())
}

// Find returns the playlist with this id, or nil.
func (f *File) Find(id string) *Playlist {
	for i := range f.Playlists {
		if f.Playlists[i].ID == id {
			return &f.Playlists[i]
		}
	}
	return nil
}

func newID() string {
	var b [6]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func fileKey(name string) string { return strings.ToLower(m3u.SafeName(name)) }

// CheckName says whether name can be used: it must be non-empty and must not
// write to the same file as another manual playlist (except skipID) or one of
// the smart playlists named in smart.
func (f *File) CheckName(name, skipID string, smart []string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("a playlist needs a name")
	}
	k := fileKey(name)
	if k == "" {
		return errors.New("that name has no usable letters")
	}
	for _, p := range f.Playlists {
		if p.ID != skipID && fileKey(p.Name) == k {
			return fmt.Errorf("there is already a playlist called %q", p.Name)
		}
	}
	for _, n := range smart {
		if fileKey(n) == k {
			return fmt.Errorf("a smart playlist called %q already writes that file", n)
		}
	}
	return nil
}

// Create adds an empty playlist on a storage.
func (f *File) Create(name, storage, origin string, smart []string) (*Playlist, error) {
	name = strings.TrimSpace(name)
	if err := f.CheckName(name, "", smart); err != nil {
		return nil, err
	}
	f.Playlists = append(f.Playlists, Playlist{ID: newID(), Name: name, Storage: storage, Origin: origin, Entries: []Entry{}})
	return &f.Playlists[len(f.Playlists)-1], nil
}

// Delete removes a playlist from the file. A copy already written to a player
// stays there until the next build or clean.
func (f *File) Delete(id string) bool {
	for i := range f.Playlists {
		if f.Playlists[i].ID == id {
			f.Playlists = append(f.Playlists[:i], f.Playlists[i+1:]...)
			return true
		}
	}
	return false
}

// Add inserts tracks at position at (clamped; at < 0 appends). It refuses the
// whole add, changing nothing, if the playlist would pass Max. Tracks already in
// the playlist are skipped and counted in dup. paths must come from the
// playlist's own storage; the caller checks that against the library.
func (p *Playlist) Add(at int, paths []string) (added, dup int, err error) {
	have := map[string]bool{}
	for _, e := range p.Entries {
		if e.Path != "" {
			have[strings.ToLower(e.Path)] = true
		}
	}
	var fresh []Entry
	for _, pth := range paths {
		k := strings.ToLower(pth)
		if pth == "" || have[k] {
			dup++
			continue
		}
		have[k] = true
		fresh = append(fresh, Entry{Path: pth})
	}
	if p.Count()+len(fresh) > Max {
		return 0, dup, fmt.Errorf("%w: %d + %d would be %d", ErrFull, p.Count(), len(fresh), p.Count()+len(fresh))
	}
	if at < 0 || at > len(p.Entries) {
		at = len(p.Entries)
	}
	p.Entries = append(p.Entries[:at], append(fresh, p.Entries[at:]...)...)
	return len(fresh), dup, nil
}

// Move takes the entry at from and puts it at to (both indexes into Entries).
func (p *Playlist) Move(from, to int) error {
	n := len(p.Entries)
	if from < 0 || from >= n || to < 0 || to >= n {
		return fmt.Errorf("no such position (%d to %d of %d)", from, to, n)
	}
	e := p.Entries[from]
	rest := append(append([]Entry{}, p.Entries[:from]...), p.Entries[from+1:]...)
	p.Entries = append(rest[:to], append([]Entry{e}, rest[to:]...)...)
	return nil
}

// Remove deletes the entry at idx.
func (p *Playlist) Remove(idx int) error {
	if idx < 0 || idx >= len(p.Entries) {
		return fmt.Errorf("no such position %d", idx)
	}
	p.Entries = append(p.Entries[:idx], p.Entries[idx+1:]...)
	return nil
}
