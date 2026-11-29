// Package probe writes one test playlist per spelling variant, so that a
// player can show which spellings its firmware accepts.
package probe

import (
	"fmt"
	"path"
	"strings"
	"unicode"

	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/m3u"
)

// Variant is one test playlist: a style and the folder it is written into.
type Variant struct {
	ID    string
	Dir   string // relative to the drive root; "" is the root itself
	Style m3u.Style
	About string
}

// Variants returns the test set for a drive whose music lives in musicDir.
func Variants(musicDir string) []Variant {
	base := m3u.Style{Ext: ".m3u8", Extended: true, CRLF: true}
	with := func(f func(*m3u.Style)) m3u.Style { s := base; f(&s); return s }
	sub := path.Join(musicDir, "Playlists")
	return []Variant{
		{"01", musicDir, base, "m3u8, relative, / , #EXTM3U, CRLF, no BOM (the baseline)"},
		{"02", musicDir, with(func(s *m3u.Style) { s.BOM = true }), "baseline + UTF-8 BOM"},
		{"03", musicDir, with(func(s *m3u.Style) { s.Backslash = true }), "baseline with \\ between folders"},
		{"04", musicDir, with(func(s *m3u.Style) { s.FromRoot = true }), "paths from the drive root: /MUSIC/..."},
		{"05", musicDir, with(func(s *m3u.Style) { s.FromRoot = true; s.Backslash = true }), "paths from the drive root with \\: \\MUSIC\\..."},
		{"06", musicDir, with(func(s *m3u.Style) { s.Ext = ".m3u" }), "baseline as .m3u instead of .m3u8"},
		{"07", musicDir, with(func(s *m3u.Style) { s.Extended = false }), "plain list: no #EXTM3U / #EXTINF lines"},
		{"08", musicDir, with(func(s *m3u.Style) { s.CRLF = false }), "baseline with LF line endings"},
		{"09", "", base, "baseline, written at the drive root instead of the music folder"},
		{"10", sub, base, "baseline, written in a Playlists subfolder (paths start with ../)"},
	}
}

// Pick chooses a few tracks that exercise the hard cases: a non-ASCII path,
// the deepest path, and the first track. It returns at most n tracks.
func Pick(tracks []library.Track, n int) []library.Track {
	var out []library.Track
	seen := map[string]bool{}
	add := func(t library.Track) {
		if len(out) < n && !seen[t.Path] {
			seen[t.Path] = true
			out = append(out, t)
		}
	}
	for _, t := range tracks {
		if hasNonASCII(t.Path) {
			add(t)
			break
		}
	}
	deepest := -1
	for i, t := range tracks {
		if deepest < 0 || strings.Count(t.Path, "/") > strings.Count(tracks[deepest].Path, "/") {
			deepest = i
		}
	}
	if deepest >= 0 {
		add(tracks[deepest])
	}
	for _, t := range tracks {
		add(t)
	}
	return out
}

// FileName is the playlist's file name for a variant.
func FileName(v Variant) string { return fmt.Sprintf("LISTWRIGHT PROBE %s%s", v.ID, v.Style.Ext) }

// Key is the text of the answer sheet written next to the probes.
func Key(vs []Variant, picked []library.Track) string {
	var b strings.Builder
	b.WriteString("Listwright probe - which playlist spellings does this player accept?\r\n\r\n")
	b.WriteString("Eject the player, let it rebuild its database, open Playlists, and note for\r\n")
	b.WriteString("each probe whether it appears and how many of its tracks play.\r\n\r\n")
	for _, v := range vs {
		where := v.Dir
		if where == "" {
			where = "(drive root)"
		}
		fmt.Fprintf(&b, "%s  in %s\r\n    %s\r\n", FileName(v), where, v.About)
	}
	b.WriteString("\r\nEach probe lists these tracks:\r\n")
	for _, t := range picked {
		fmt.Fprintf(&b, "  %s\r\n", t.Path)
	}
	b.WriteString("\r\nRemove the probes afterwards with: listwright clean <drive>\r\n")
	return b.String()
}

func hasNonASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return true
		}
	}
	return false
}
