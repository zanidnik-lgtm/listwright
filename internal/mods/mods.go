// Package mods describes the third-party mods people run on the NW-A55 (wampy,
// Walkman One, scrobbler) and detects the ones that leave a trace in the
// player's storage. It never downloads, ships or runs an installer, UPG or
// flasher: it detects, describes, links and backs up. The descriptions are in
// mods.json (embedded), so they are easy to edit.
package mods

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

//go:embed mods.json
var modsJSON []byte

// Detect says how a mod can be recognised on the storage.
type Detect struct {
	Kind  string `json:"kind"` // "folder", "file" or "none" (cannot be detected over USB)
	Name  string `json:"name"`
	Label string `json:"label"`
}

// Mod is one card.
type Mod struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Author string   `json:"author"`
	Link   string   `json:"link"`
	What   string   `json:"what"`
	Does   string   `json:"does"`
	Good   []string `json:"good"`
	Bad    []string `json:"bad"`
	Detect Detect   `json:"detect"`
	Backup bool     `json:"backup,omitempty"`
}

// Firmware is the "Sony firmware" card.
type Firmware struct {
	Title     string `json:"title"`
	Latest    string `json:"latest"`
	Date      string `json:"date"`
	Text      string `json:"text"`
	Warning   string `json:"warning"`
	Link      string `json:"link"`
	LinkLabel string `json:"linkLabel"`
	LinkNote  string `json:"linkNote"`
}

// Catalog is the whole data file.
type Catalog struct {
	Note     string   `json:"note"`
	Device   string   `json:"device"`
	Mods     []Mod    `json:"mods"`
	Firmware Firmware `json:"firmware"`
}

// Load parses the embedded catalog.
func Load() (Catalog, error) {
	var c Catalog
	if err := json.Unmarshal(modsJSON, &c); err != nil {
		return c, fmt.Errorf("mods.json: %w", err)
	}
	return c, nil
}

// Status states.
const (
	Installed   = "installed"
	NotDetected = "notdetected"
	CannotTell  = "cannot" // nothing identifies it over USB
)

// Status is a mod's state on the connected storages.
type Status struct {
	Mod
	State  string   `json:"state"`
	Where  []string `json:"where"`  // storage roots where it was seen
	Detail string   `json:"detail"` // e.g. "found the wampy/ folder"
}

var archived = regexp.MustCompile(`^\.scrobbler-\d{4}-\d{2}-\d{2}\.log$`)

// Check looks for each mod's trace at the root of each storage. It only reads.
func Check(c Catalog, roots []string) []Status {
	out := make([]Status, 0, len(c.Mods))
	for _, m := range c.Mods {
		st := Status{Mod: m, State: NotDetected, Where: []string{}}
		if m.Detect.Kind == "none" {
			st.State, st.Detail = CannotTell, "Can't detect over USB: "+strings.ToLower(m.Detect.Label[:1])+m.Detect.Label[1:]+"."
			out = append(out, st)
			continue
		}
		for _, root := range roots {
			ents, err := os.ReadDir(root)
			if err != nil {
				continue
			}
			for _, e := range ents {
				match := false
				switch m.Detect.Kind {
				case "folder":
					match = e.IsDir() && strings.EqualFold(e.Name(), m.Detect.Name)
				case "file":
					match = !e.IsDir() && strings.EqualFold(e.Name(), m.Detect.Name)
					if !match && m.ID == "scrobbler" && !e.IsDir() && archived.MatchString(e.Name()) {
						match = true // a log Listwright archived: the scrobbler has run here
					}
				}
				if match {
					st.State = Installed
					st.Where = append(st.Where, root)
					st.Detail = "Found " + m.Detect.Label + "."
					break
				}
			}
		}
		if st.State == NotDetected {
			st.Detail = "Not found: looked for " + m.Detect.Label + " at the root of each connected storage."
		}
		out = append(out, st)
	}
	return out
}

// maxBackup caps how much a wampy backup copies (config, bookmarks).
const maxBackup = 64 << 20

// BackupWampy copies wampy/config.ini and wampy/bookmarks/ from the storage at
// root into a new timestamped folder under dest (on the PC), and writes the names
// of the folders in wampy/skins/ to skins.txt (the skins themselves are not
// copied). It only reads the player. dest must not be on that storage. It returns
// the folder it made.
func BackupWampy(root, dest string, now time.Time) (string, error) {
	if dest == "" {
		return "", errors.New("choose a folder on this computer for the backup")
	}
	if inside(root, dest) {
		return "", errors.New("the backup folder must be on this computer, not on the player")
	}
	if fi, err := os.Stat(dest); err != nil || !fi.IsDir() {
		return "", errors.New("that backup folder does not exist")
	}
	src := ""
	if ents, err := os.ReadDir(root); err == nil {
		for _, e := range ents {
			if e.IsDir() && strings.EqualFold(e.Name(), "wampy") {
				src = filepath.Join(root, e.Name())
			}
		}
	}
	if src == "" {
		return "", errors.New("there is no wampy folder on this storage")
	}
	out := filepath.Join(dest, "wampy-backup-"+now.Format("20060102-150405"))
	if err := os.Mkdir(out, 0o755); err != nil {
		return "", err
	}
	var total int64
	copied := 0
	if n, err := copyFileCapped(filepath.Join(src, findName(src, "config.ini", "config.ini")), filepath.Join(out, "config.ini"), &total); err == nil && n {
		copied++
	}
	if bm := filepath.Join(src, findName(src, "bookmarks", "bookmarks")); isDir(bm) {
		err := filepath.WalkDir(bm, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rel, rerr := filepath.Rel(bm, p)
			if rerr != nil {
				return nil
			}
			target := filepath.Join(out, "bookmarks", rel)
			if d.IsDir() {
				return os.MkdirAll(target, 0o755)
			}
			if !d.Type().IsRegular() {
				return nil
			}
			if ok, cerr := copyFileCapped(p, target, &total); cerr != nil {
				return cerr
			} else if ok {
				copied++
			}
			return nil
		})
		if err != nil {
			return out, err
		}
	}
	var names []string
	if sk := filepath.Join(src, findName(src, "skins", "skins")); isDir(sk) {
		if ents, err := os.ReadDir(sk); err == nil {
			for _, e := range ents {
				names = append(names, e.Name())
			}
		}
	}
	sort.Strings(names)
	list := "Skins found in wampy/skins on the player (names only; the skins themselves are not copied):\r\n" + strings.Join(names, "\r\n") + "\r\n"
	if err := os.WriteFile(filepath.Join(out, "skins.txt"), []byte(list), 0o644); err != nil {
		return out, err
	}
	if copied == 0 && len(names) == 0 {
		return out, errors.New("the wampy folder holds no config.ini, bookmarks or skins to back up")
	}
	return out, nil
}

func findName(dir, want, def string) string {
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			if strings.EqualFold(e.Name(), want) {
				return e.Name()
			}
		}
	}
	return def
}

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

// copyFileCapped copies src to dst unless src is missing; ok reports a copy. The
// running total across a backup may not pass maxBackup.
func copyFileCapped(src, dst string, total *int64) (ok bool, err error) {
	fi, err := os.Stat(src)
	if err != nil || !fi.Mode().IsRegular() {
		return false, nil
	}
	if *total+fi.Size() > maxBackup {
		return false, fmt.Errorf("the backup would pass %d MB: it was stopped", maxBackup>>20)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, err
	}
	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return false, err
	}
	n, err := io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	*total += n
	return err == nil, err
}

// inside reports whether child is root or lies within it.
func inside(root, child string) bool {
	r, c := strings.ToLower(filepath.Clean(root)), strings.ToLower(filepath.Clean(child))
	if x, err := filepath.EvalSymlinks(root); err == nil {
		r = strings.ToLower(x)
	}
	if x, err := filepath.EvalSymlinks(child); err == nil {
		c = strings.ToLower(x)
	}
	rel, err := filepath.Rel(r, c)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
