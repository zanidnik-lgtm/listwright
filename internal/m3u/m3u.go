// Package m3u writes and reads playlist files.
//
// Exactly which spelling the A50-series firmware accepts (slashes, relative
// vs root paths, BOM, .m3u vs .m3u8, folder) is not yet verified on a device.
// Style captures every one of those choices so that `listwright probe` can write
// one playlist per variant and the device can tell us which ones work.
package m3u

import (
	"bufio"
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/library"
)

// Style is how a playlist file is spelled.
type Style struct {
	Ext       string `json:"ext"`       // ".m3u8" or ".m3u"
	BOM       bool   `json:"bom"`       // UTF-8 byte-order mark at the start
	Backslash bool   `json:"backslash"` // "\" instead of "/" between folders
	FromRoot  bool   `json:"fromRoot"`  // "/MUSIC/a.flac" instead of a path relative to the playlist
	Extended  bool   `json:"extended"`  // #EXTM3U header and #EXTINF lines
	CRLF      bool   `json:"crlf"`      // Windows line endings
}

// bom is the UTF-8 byte-order mark.
var bom = []byte{0xEF, 0xBB, 0xBF}

// Default is the best guess until the probe results are in.
var Default = Style{Ext: ".m3u8", Extended: true, CRLF: true}

// TrackPath spells a track's path as seen from a playlist in playlistDir.
// Both arguments are relative to the drive root with forward slashes.
func TrackPath(playlistDir, track string, s Style) (string, error) {
	var p string
	if s.FromRoot {
		p = "/" + strings.TrimPrefix(track, "/")
	} else {
		dir := playlistDir
		if dir == "" {
			dir = "."
		}
		rel, err := filepath.Rel(filepath.FromSlash(dir), filepath.FromSlash(track))
		if err != nil {
			return "", err
		}
		p = filepath.ToSlash(rel)
	}
	if s.Backslash {
		p = strings.ReplaceAll(p, "/", `\`)
	}
	return p, nil
}

// Render builds the bytes of a playlist file for tracks, written into
// playlistDir (relative to the drive root, forward slashes).
func Render(playlistDir string, tracks []library.Track, s Style) ([]byte, error) {
	nl := "\n"
	if s.CRLF {
		nl = "\r\n"
	}
	var b bytes.Buffer
	if s.BOM {
		b.Write(bom)
	}
	if s.Extended {
		b.WriteString("#EXTM3U" + nl)
	}
	for _, t := range tracks {
		p, err := TrackPath(playlistDir, t.Path, s)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.Path, err)
		}
		if s.Extended {
			label := t.Title
			if t.Artist != "" {
				label = t.Artist + " - " + t.Title
			}
			b.WriteString("#EXTINF:-1," + oneLine(label) + nl)
		}
		b.WriteString(p + nl)
	}
	return b.Bytes(), nil
}

// Parse returns the entries of an existing playlist, skipping comments.
func Parse(data []byte) []string {
	data = bytes.TrimPrefix(data, bom)
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// SafeName turns a playlist name into a file name that every filesystem the
// player can be formatted with (FAT32, exFAT) accepts.
func SafeName(name string) string {
	r := strings.NewReplacer(`<`, "_", `>`, "_", `:`, "_", `"`, "_", `/`, "_",
		`\`, "_", `|`, "_", `?`, "_", `*`, "_")
	s := strings.TrimRight(strings.TrimSpace(r.Replace(name)), ". ")
	if s == "" {
		s = "playlist"
	}
	return s
}

func oneLine(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}
