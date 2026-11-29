// Package config keeps the person's rules and playlist style in one JSON file
// in the user's config folder, in the same format the command-line tool reads
// (see examples/rules.json).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/m3u"
	"github.com/zanidnik-lgtm/listwright/internal/rules"
)

// Store is a config folder.
type Store struct{ Dir string }

// Default is os.UserConfigDir()/Listwright.
func Default() (Store, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return Store{}, err
	}
	return Store{Dir: filepath.Join(d, "Listwright")}, nil
}

// RulesPath is where rules.json lives.
func (s Store) RulesPath() string { return filepath.Join(s.Dir, "rules.json") }

// Load reads the rules file. A missing file is an empty one.
func (s Store) Load() (*rules.File, error) {
	f, err := rules.Load(s.RulesPath())
	if errors.Is(err, os.ErrNotExist) {
		return &rules.File{Playlists: []rules.Rule{}}, nil
	}
	if err != nil {
		return nil, err
	}
	if f.Playlists == nil {
		f.Playlists = []rules.Rule{}
	}
	return f, nil
}

// Validate checks every rule and that no two playlists would share a file name.
func Validate(f *rules.File) error {
	seen := map[string]string{}
	for _, r := range f.Playlists {
		if err := r.Validate(); err != nil {
			return err
		}
		k := strings.ToLower(m3u.SafeName(r.Name))
		if prev, dup := seen[k]; dup {
			return fmt.Errorf("%q and %q would be written to the same file", prev, r.Name)
		}
		seen[k] = r.Name
	}
	return nil
}

// Save validates f and writes it, replacing the old file in one step.
func (s Store) Save(f *rules.File) error {
	if err := Validate(f); err != nil {
		return err
	}
	if f.Playlists == nil {
		f.Playlists = []rules.Rule{}
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	tmp := s.RulesPath() + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.RulesPath())
}

// SetStyle stores the playlist spelling the probe chose, and the folder to
// write playlists into ("" means the drive's MUSIC folder).
func (s Store) SetStyle(style m3u.Style, dir string) error {
	f, err := s.Load()
	if err != nil {
		return err
	}
	f.Style = &style
	f.Dir = dir
	return s.Save(f)
}
