package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Selection is the "tick to send" choice: the PC tracks Sync music may copy to
// the player. Paths are relative to a library folder, with forward slashes (the
// same path the track has under MUSIC/ on the player), and are matched without
// regard to case because the player's file system ignores it.
//
// It lives in selection.json beside settings.json, not inside it: it can hold
// tens of thousands of paths and changes far more often than the settings do.
type Selection struct {
	Paths []string `json:"paths"`
}

// SelectionPath is where selection.json lives.
func (s Store) SelectionPath() string { return filepath.Join(s.Dir, "selection.json") }

// CleanSelection trims paths, makes the slashes forward ones, drops empty and
// repeated entries (compared without regard to case; the first spelling is
// kept) and sorts the rest.
func CleanSelection(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, p := range in {
		p = strings.Trim(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/"), "/")
		if p == "" {
			continue
		}
		if k := strings.ToLower(p); !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// LoadSelection reads selection.json. It returns nil when no selection has
// been saved yet: that is the first run, which is different from a saved empty
// selection (nothing ticked).
func (s Store) LoadSelection() (*Selection, error) {
	data, err := os.ReadFile(s.SelectionPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sel Selection
	if err := json.Unmarshal(data, &sel); err != nil {
		return nil, fmt.Errorf("selection.json: %w", err)
	}
	sel.Paths = CleanSelection(sel.Paths)
	return &sel, nil
}

// SaveSelection writes selection.json in one step. Nothing is ever deleted.
func (s Store) SaveSelection(paths []string) error {
	data, err := json.Marshal(Selection{Paths: CleanSelection(paths)})
	if err != nil {
		return err
	}
	return s.writeAtomic(s.SelectionPath(), append(data, '\n'), 0o600)
}
