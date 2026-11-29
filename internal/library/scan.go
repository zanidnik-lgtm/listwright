// Package library scans a player's drive and reads each track's tags.
package library

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dhowden/tag"
)

// Track is one audio file on the drive. Path is relative to the drive root
// and always uses forward slashes; the playlist writer decides how it is
// spelled on disk.
type Track struct {
	Path        string    `json:"path"`
	Title       string    `json:"title"`
	Artist      string    `json:"artist"`
	Album       string    `json:"album"`
	AlbumArtist string    `json:"albumArtist"`
	Genre       string    `json:"genre"`
	Year        int       `json:"year"`
	TrackNo     int       `json:"trackNo"`
	DiscNo      int       `json:"discNo"`
	Format      string    `json:"format"`
	Size        int64     `json:"size"`
	Added       time.Time `json:"added"` // file modification time: when it was copied over
	Tagged      bool      `json:"tagged"`
}

// AudioExt lists the extensions the A50-series players play.
var AudioExt = map[string]bool{
	".mp3": true, ".flac": true, ".m4a": true, ".aac": true, ".mp4": true,
	".ogg": true, ".wav": true, ".aif": true, ".aiff": true, ".wma": true,
	".dsf": true, ".dff": true, ".ape": true, ".alac": true,
}

var skipDirs = map[string]bool{
	"system volume information": true,
	"$recycle.bin":              true,
	"lost.dir":                  true,
}

// Scan walks root and returns every audio file it finds, sorted by path.
// Files whose tags cannot be read are still returned, titled from the file
// name; the problems are returned alongside, keyed by path.
func Scan(root string) ([]Track, map[string]error, error) {
	var tracks []Track
	problems := map[string]error{}

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			problems[p] = err
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (strings.HasPrefix(name, ".") || skipDirs[strings.ToLower(name)]) {
				return fs.SkipDir
			}
			// The player's Language Study folder is not part of the music library:
			// it would double every track in smart playlists.
			if filepath.Dir(p) == root && strings.EqualFold(name, "LEARNING") {
				return fs.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if !AudioExt[ext] || strings.HasPrefix(name, "._") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			problems[p] = err
			return nil
		}
		t, terr := readTrack(p)
		t.Path = filepath.ToSlash(rel)
		t.Format = strings.TrimPrefix(ext, ".")
		if terr != nil {
			problems[t.Path] = terr
		}
		tracks = append(tracks, t)
		return nil
	})
	sort.Slice(tracks, func(i, j int) bool { return tracks[i].Path < tracks[j].Path })
	return tracks, problems, err
}

func readTrack(p string) (Track, error) {
	var t Track
	if fi, err := os.Stat(p); err == nil {
		t.Size = fi.Size()
		t.Added = fi.ModTime()
	}
	base := filepath.Base(p)
	t.Title = strings.TrimSuffix(base, filepath.Ext(base))

	f, err := os.Open(p)
	if err != nil {
		return t, err
	}
	defer f.Close()
	m, err := tag.ReadFrom(f)
	if err != nil {
		return t, err
	}
	t.Tagged = true
	if s := strings.TrimSpace(m.Title()); s != "" {
		t.Title = s
	}
	t.Artist = strings.TrimSpace(m.Artist())
	t.Album = strings.TrimSpace(m.Album())
	t.AlbumArtist = strings.TrimSpace(m.AlbumArtist())
	t.Genre = strings.TrimSpace(m.Genre())
	t.Year = m.Year()
	t.TrackNo, _ = m.Track()
	t.DiscNo, _ = m.Disc()
	return t, nil
}
