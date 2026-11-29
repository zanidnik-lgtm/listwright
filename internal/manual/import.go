package manual

import (
	"path"
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/m3u"
)

// Imported is a playlist read from a player and matched against its library.
type Imported struct {
	Entries    []Entry `json:"entries"`
	Resolved   int     `json:"resolved"`
	Unresolved int     `json:"unresolved"`
	Cut        int     `json:"cut"` // resolved entries left out because the playlist holds at most 999
}

var driveLetter = regexp.MustCompile(`^[A-Za-z]:`)

func pathKey(p string) string { return strings.ToLower(norm.NFC.String(p)) }

// Resolve turns the lines of a playlist found at playlistRel (relative to the
// drive root, forward slashes) into library paths. A line is tried as relative
// to the playlist, as a path from the drive root and as relative to the MUSIC
// folder, with / or \ between folders and with or without a drive letter, and
// matched without regard to case or Unicode form. Lines that match nothing
// are kept, unresolved, in their place.
func Resolve(playlistRel string, data []byte, tracks []library.Track, musicDir string) Imported {
	index := make(map[string]string, len(tracks))
	for _, t := range tracks {
		index[pathKey(t.Path)] = t.Path
	}
	plDir := path.Dir(strings.ReplaceAll(playlistRel, `\`, "/"))
	if plDir == "." {
		plDir = ""
	}
	var out Imported
	for _, line := range m3u.Parse(data) {
		raw := line
		e := strings.ReplaceAll(strings.TrimSpace(line), `\`, "/")
		e = driveLetter.ReplaceAllString(e, "")
		e = strings.TrimPrefix(e, "file://")
		fromRoot := strings.HasPrefix(e, "/")
		e = strings.TrimLeft(e, "/")
		var cands []string
		if fromRoot {
			cands = []string{e, path.Join(musicDir, e)}
		} else {
			cands = []string{path.Join(plDir, e), e, path.Join(musicDir, e)}
		}
		found := ""
		for _, c := range cands {
			c = path.Clean(c)
			if c == "." || strings.HasPrefix(c, "..") {
				continue
			}
			if real, ok := index[pathKey(c)]; ok {
				found = real
				break
			}
		}
		if found == "" {
			out.Entries = append(out.Entries, Entry{Raw: raw})
			out.Unresolved++
			continue
		}
		if out.Resolved >= Max {
			out.Cut++
			continue
		}
		out.Entries = append(out.Entries, Entry{Path: found})
		out.Resolved++
	}
	if out.Entries == nil {
		out.Entries = []Entry{}
	}
	return out
}
