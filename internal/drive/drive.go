// Package drive writes playlists onto the player and remembers which files
// it wrote, so it never overwrites or deletes a playlist it did not make.
package drive

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ManifestName is the file at the drive root listing what Listwright wrote.
const ManifestName = ".listwright.json"

// Drive is the player's storage, mounted at Root.
type Drive struct {
	Root  string
	owned map[string]string // lower-cased key -> path as written (relative to Root, forward slashes)
}

type manifest struct {
	Files []string `json:"files"`
}

// Open reads the manifest at root, if there is one.
func Open(root string) (*Drive, error) {
	d := &Drive{Root: root, owned: map[string]string{}}
	data, err := os.ReadFile(filepath.Join(root, ManifestName))
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestName, err)
	}
	for _, f := range m.Files {
		d.owned[key(f)] = clean(f)
	}
	return d, nil
}

// Owns reports whether Listwright wrote rel.
func (d *Drive) Owns(rel string) bool { _, ok := d.owned[key(rel)]; return ok }

// Write puts data at rel (relative to the root, forward slashes). An existing
// file that Listwright did not write is left alone unless force is set.
func (d *Drive) Write(rel string, data []byte, force bool) error {
	full := filepath.Join(d.Root, filepath.FromSlash(rel))
	if _, err := os.Stat(full); err == nil && !d.Owns(rel) && !force {
		return fmt.Errorf("%s already exists and was not written by listwright (use --force to replace it)", rel)
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return err
	}
	d.owned[key(rel)] = clean(rel)
	return d.save()
}

// Clean deletes every file Listwright wrote and empties the manifest. It returns
// the paths it removed.
func (d *Drive) Clean() ([]string, error) {
	var removed []string
	for k, rel := range d.owned {
		err := os.Remove(filepath.Join(d.Root, filepath.FromSlash(rel)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return removed, err
		}
		removed = append(removed, rel)
		delete(d.owned, k)
	}
	sort.Strings(removed)
	return removed, d.save()
}

func (d *Drive) save() error {
	m := manifest{Files: []string{}}
	for _, f := range d.owned {
		m.Files = append(m.Files, f)
	}
	sort.Strings(m.Files)
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(d.Root, ManifestName), data, 0o644)
}

func clean(rel string) string { return strings.TrimPrefix(filepath.ToSlash(rel), "/") }

func key(rel string) string { return strings.ToLower(clean(rel)) }

// Remove deletes one file Listwright wrote and drops it from the manifest.
// A file that is not in the manifest is never touched.
func (d *Drive) Remove(rel string) error {
	k := key(rel)
	own, ok := d.owned[k]
	if !ok {
		return fmt.Errorf("%s was not written by listwright; leaving it alone", rel)
	}
	err := os.Remove(filepath.Join(d.Root, filepath.FromSlash(own)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(d.owned, k)
	return d.save()
}
