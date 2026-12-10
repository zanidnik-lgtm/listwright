// Package drive writes playlists onto the player and remembers which files
// it wrote, so it never overwrites or deletes a playlist it did not make. It
// also remembers the music files "Sync music" copied there, which are the only
// music files Listwright will ever remove.
package drive

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/library"
)

// ManifestName is the file at the drive root listing what Listwright wrote.
const ManifestName = ".listwright.json"

// Drive is the player's storage, mounted at Root.
type Drive struct {
	Root    string
	owned   map[string]string // lower-cased key -> path as written (relative to Root, forward slashes)
	music   map[string]MusicEntry
	fetched map[string]FetchedEntry
}

// MusicEntry records one file that Sync music copied from the PC. Size and MTime
// are those of the PC file at the time, so the next sync can tell whether it
// changed; the copy on the player gets its own modification time (the copy time,
// which the "added" rule field relies on).
type MusicEntry struct {
	Path  string `json:"path"`  // relative to the drive root, forward slashes
	Size  int64  `json:"size"`  // size of the PC file when it was copied
	MTime int64  `json:"mtime"` // modification time of the PC file, unix nanoseconds
	// CopySize is the size of the copy on the player when it differs from Size
	// because Listwright embedded cover art in it; 0 means the copy is byte for
	// byte the PC file. Older manifests have no such field.
	CopySize int64  `json:"copySize,omitempty"`
	Kind     string `json:"kind,omitempty"` // "audio" or "art"
	From     string `json:"from,omitempty"` // the PC library folder it came from
}

// FetchedEntry records a file Listwright downloaded next to the music: a .lrc
// of lyrics or a cover.jpg. Only a file recorded here may ever be replaced.
type FetchedEntry struct {
	Path   string `json:"path"`             // relative to the root, forward slashes
	Kind   string `json:"kind"`             // "lyrics" or "cover"
	Source string `json:"source,omitempty"` // "lrclib" or "musicbrainz"
	Size   int64  `json:"size"`
}

// The manifest is read leniently: a file written before "music" existed has no
// such field, and a program that does not know the field ignores it.
type manifest struct {
	Files []string     `json:"files"`
	Music []MusicEntry `json:"music,omitempty"`
	// Fetched lists lyrics and covers downloaded by the "Lyrics & art" feature.
	// Older versions ignore the field; a manifest without it reads as empty.
	Fetched []FetchedEntry `json:"fetched,omitempty"`
}

// Open reads the manifest at root, if there is one.
func Open(root string) (*Drive, error) {
	d := &Drive{Root: root, owned: map[string]string{}, music: map[string]MusicEntry{}, fetched: map[string]FetchedEntry{}}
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
	for _, e := range m.Music {
		if musicRel(e.Path) {
			e.Path = clean(e.Path)
			d.music[key(e.Path)] = e
		}
	}
	for _, e := range m.Fetched {
		if safeRel(e.Path) {
			e.Path = clean(e.Path)
			d.fetched[key(e.Path)] = e
		}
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
	for _, e := range d.music {
		m.Music = append(m.Music, e)
	}
	sort.Slice(m.Music, func(i, j int) bool { return m.Music[i].Path < m.Music[j].Path })
	for _, e := range d.fetched {
		m.Fetched = append(m.Fetched, e)
	}
	sort.Slice(m.Fetched, func(i, j int) bool { return m.Fetched[i].Path < m.Fetched[j].Path })
	var data []byte
	var err error
	if len(m.Music) > 0 || len(m.Fetched) > 0 { // a big library: keep the file compact
		data, err = json.Marshal(m)
	} else {
		data, err = json.MarshalIndent(m, "", "  ")
	}
	if err != nil {
		return err
	}
	// Write beside the manifest and rename, so a cut cable cannot leave half a file.
	full := filepath.Join(d.Root, ManifestName)
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, full); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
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

// safeRel reports whether rel is a plain path inside the drive: not absolute,
// no drive letter, no ".." or empty segment.
func safeRel(rel string) bool {
	rel = filepath.ToSlash(rel)
	if rel == "" || strings.HasPrefix(rel, "/") || strings.ContainsAny(rel, ":"+"\\"+"\x00") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || strings.TrimRight(seg, " .") == "" {
			return false
		}
	}
	return true
}

// SafeRel is safeRel for callers outside the package.
func SafeRel(rel string) bool { return safeRel(rel) }

// musicRel is safeRel plus: the path lies inside the MUSIC folder or the
// LEARNING folder (Language Study), any capitalisation. Nothing outside those
// two is ever recorded or removed.
func musicRel(rel string) bool {
	if !safeRel(rel) {
		return false
	}
	first, rest, ok := strings.Cut(filepath.ToSlash(rel), "/")
	return ok && rest != "" && (strings.EqualFold(first, "MUSIC") || strings.EqualFold(first, LearningDir))
}

// LearningDir is the folder at the storage root the player's Language Study
// feature reads. "Send to Language Study" copies into it.
const LearningDir = "LEARNING"

// InLearning reports whether rel lies inside the LEARNING folder.
func InLearning(rel string) bool {
	first, rest, ok := strings.Cut(filepath.ToSlash(rel), "/")
	return ok && rest != "" && strings.EqualFold(first, LearningDir)
}

// Music returns the record of a file Sync music copied to rel.
func (d *Drive) Music(rel string) (MusicEntry, bool) {
	e, ok := d.music[key(rel)]
	return e, ok
}

// MusicEntries lists every file Sync music copied, sorted by path.
func (d *Drive) MusicEntries() []MusicEntry {
	out := make([]MusicEntry, 0, len(d.music))
	for _, e := range d.music {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// RecordMusic notes that Listwright copied the file at e.Path. The change is
// kept in memory until Flush, so a long copy does not rewrite the manifest for
// every file. A path that is not inside the drive is refused.
func (d *Drive) RecordMusic(e MusicEntry) error {
	if !musicRel(e.Path) {
		return fmt.Errorf("%q is not a path inside the MUSIC folder", e.Path)
	}
	e.Path = clean(e.Path)
	d.music[key(e.Path)] = e
	return nil
}

// RemoveMusic deletes a music file that Sync music copied, and forgets it. A
// file that is not in the manifest is never touched; a missing file only
// loses its record. The change reaches the manifest at the next Flush.
func (d *Drive) RemoveMusic(rel string) error {
	k := key(rel)
	e, ok := d.music[k]
	if !ok {
		return fmt.Errorf("%s was not copied by listwright; leaving it alone", rel)
	}
	if !musicRel(e.Path) {
		return fmt.Errorf("%s is not a path inside the MUSIC folder", e.Path)
	}
	err := os.Remove(filepath.Join(d.Root, filepath.FromSlash(e.Path)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(d.music, k)
	return nil
}

// DeleteMusicByUser deletes one audio file that the person chose to delete,
// whoever put it on the player (Sony's own music and files copied by hand
// included). It is a deliberate, narrow exception to "Listwright only removes
// what it wrote", and nothing but the Library page's "Delete from player" may
// call it: sync and every other path use RemoveMusic, which keeps the old rule.
//
// What it refuses: a path that is not a plain path inside the storage (absolute,
// "..", a drive letter, backslashes), anything whose extension is not audio, a
// link (the file or any folder above it), anything that is not a regular file,
// and the manifest. The record of a file Listwright copied is dropped; the change
// reaches the manifest at the next Flush. A file that is already gone is not an error.
func (d *Drive) DeleteMusicByUser(rel string) error {
	if !safeRel(rel) {
		return fmt.Errorf("%q is not a path inside the storage", rel)
	}
	rel = clean(rel)
	if !library.AudioExt[strings.ToLower(filepath.Ext(rel))] {
		return fmt.Errorf("%s is not an audio file: only audio can be deleted here", rel)
	}
	if strings.EqualFold(rel, ManifestName) {
		return errors.New("the manifest is not a music file")
	}
	// No link anywhere on the way: the delete must land inside this storage.
	cur := d.Root
	segs := strings.Split(rel, "/")
	for i, seg := range segs {
		cur = filepath.Join(cur, seg)
		fi, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			delete(d.music, key(rel))
			return nil
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 || (i < len(segs)-1 && !fi.IsDir()) || (i == len(segs)-1 && !fi.Mode().IsRegular()) {
			return fmt.Errorf("%s is a link or not a plain file: left alone", rel)
		}
	}
	if err := os.Remove(cur); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(d.music, key(rel))
	return nil
}

// PruneEmptyDirs removes dir (relative to the root) if it is empty, then each
// parent in turn, stopping at the first folder that is not empty. Only folders
// strictly inside the folder under (the music folder, relative to the root) are
// ever removed: never under itself, never the storage root. It returns how many
// folders it removed. A folder that is a link is left alone.
func (d *Drive) PruneEmptyDirs(under, dir string) int {
	under, dir = strings.Trim(clean(under), "/"), strings.Trim(clean(dir), "/")
	if under == "" || !safeRel(under) || !safeRel(dir) {
		return 0
	}
	n := 0
	for strings.HasPrefix(strings.ToLower(dir), strings.ToLower(under)+"/") {
		full := filepath.Join(d.Root, filepath.FromSlash(dir))
		fi, err := os.Lstat(full)
		if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || os.Remove(full) != nil { // os.Remove fails on a folder with anything in it
			break
		}
		n++
		dir = path.Dir(dir)
	}
	return n
}

// Flush writes the manifest to the drive.
func (d *Drive) Flush() error { return d.save() }

// ErrNotOurs is returned when a download would replace a file Listwright did not write.
var ErrNotOurs = errors.New("a file is already there that Listwright did not write")

// Fetched returns the record of a downloaded file at rel.
func (d *Drive) Fetched(rel string) (FetchedEntry, bool) {
	e, ok := d.fetched[key(rel)]
	return e, ok
}

// WriteFetched adds a downloaded file (lyrics or a cover) at rel. It never
// replaces a file Listwright did not write: if rel exists and is not in the
// record, it returns ErrNotOurs and touches nothing. A file recorded earlier
// may be replaced. The file is written under a temporary name and renamed, and
// the record reaches the manifest at the next Flush.
func (d *Drive) WriteFetched(rel string, data []byte, kind, source string) error {
	if !safeRel(rel) {
		return fmt.Errorf("%q is not a path inside the storage", rel)
	}
	rel = clean(rel)
	full := filepath.Join(d.Root, filepath.FromSlash(rel))
	if _, err := os.Lstat(full); err == nil {
		if _, ours := d.fetched[key(rel)]; !ours {
			return ErrNotOurs
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp := full + ".lwpart"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if _, ours := d.fetched[key(rel)]; !ours {
		// Recheck: rename would replace a file somebody created since the first look.
		if _, err := os.Lstat(full); err == nil {
			os.Remove(tmp)
			return ErrNotOurs
		}
	}
	if err := os.Rename(tmp, full); err != nil {
		os.Remove(tmp)
		return err
	}
	d.fetched[key(rel)] = FetchedEntry{Path: rel, Kind: kind, Source: source, Size: int64(len(data))}
	return nil
}

// FetchedIn lists the downloaded files that sit directly in the folder dir
// (relative to the root, forward slashes), sorted by path.
func (d *Drive) FetchedIn(dir string) []FetchedEntry {
	dir = strings.ToLower(strings.Trim(clean(dir), "/"))
	var out []FetchedEntry
	for _, e := range d.fetched {
		parent := ""
		if i := strings.LastIndex(e.Path, "/"); i >= 0 {
			parent = e.Path[:i]
		}
		if strings.ToLower(parent) == dir {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// RemoveFetched deletes a downloaded file and forgets it. A file that is not in
// the record is never touched; a missing file only loses its record. The change
// reaches the manifest at the next Flush. If the delete fails the record stays.
func (d *Drive) RemoveFetched(rel string) error {
	k := key(rel)
	e, ok := d.fetched[k]
	if !ok {
		return fmt.Errorf("%s was not downloaded by listwright; leaving it alone", rel)
	}
	if !safeRel(e.Path) {
		return fmt.Errorf("%s is not a path inside the storage", e.Path)
	}
	err := os.Remove(filepath.Join(d.Root, filepath.FromSlash(e.Path)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(d.fetched, k)
	return nil
}

// OnPlayerSize is how big the copy on the player should be: what was recorded
// when art was embedded, else the size of the PC file.
func (e MusicEntry) OnPlayerSize() int64 {
	if e.CopySize > 0 {
		return e.CopySize
	}
	return e.Size
}

var scrobbleArchive = regexp.MustCompile(`^\.scrobbler-\d{4}-\d{2}-\d{2}\.log$`)

// ScrobblerLog is the name of the log the scrobbler mod writes at the storage root.
const ScrobblerLog = ".scrobbler.log"

// ArchiveScrobblerLog renames the scrobbler's own log at the storage root to
// archive (".scrobbler-YYYY-MM-DD.log"). It is the one write to a file Listwright
// did not create, so it is narrow: only ".scrobbler.log" can be the source, only
// that archive name pattern can be the target, and an existing target is never
// replaced. The caller must have asked the person first.
func ArchiveScrobblerLog(root, archive string) error {
	if !scrobbleArchive.MatchString(archive) {
		return fmt.Errorf("%q is not an archive name for the scrobbler log", archive)
	}
	src := filepath.Join(root, ScrobblerLog)
	dst := filepath.Join(root, archive)
	if fi, err := os.Lstat(src); err != nil || !fi.Mode().IsRegular() {
		return errors.New("there is no " + ScrobblerLog + " at the root of this storage")
	}
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("%s already exists on the player: it was not replaced", archive)
	}
	return os.Rename(src, dst)
}
