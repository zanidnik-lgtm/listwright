package probe

import (
	"fmt"
	"path"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/m3u"
)

// KeyFile is the answer sheet's file name, written at the drive root.
const KeyFile = "LISTWRIGHT PROBE KEY.txt"

// File is one file the probe writes to the drive.
type File struct {
	Rel  string
	Data []byte
}

// Files renders every probe playlist and the answer sheet for a drive whose
// music lives in musicDir. The caller writes them through internal/drive.
func Files(musicDir string, picked []library.Track) ([]File, error) {
	vs := Variants(musicDir)
	var out []File
	for _, v := range vs {
		data, err := m3u.Render(v.Dir, picked, v.Style)
		if err != nil {
			return nil, err
		}
		out = append(out, File{Rel: path.Join(v.Dir, FileName(v)), Data: data})
	}
	return append(out, File{Rel: KeyFile, Data: []byte(Key(vs, picked))}), nil
}

// Result is what the person saw on the player for one probe.
type Result struct {
	ID       string `json:"id"`
	Appeared bool   `json:"appeared"`
	Played   bool   `json:"played"`
}

// Choice is the spelling to use from now on.
type Choice struct {
	ID    string    `json:"id"`
	Style m3u.Style `json:"style"`
	// Dir is the folder to put playlists in: "" for the drive's MUSIC folder,
	// "." for the drive root, otherwise a folder such as MUSIC/Playlists.
	Dir   string   `json:"dir"`
	Notes []string `json:"notes"`
}

// Choose picks the spelling that played. Probes 01 to 08 differ only in how
// the file is spelled and all sit in the music folder, so they win over 09 and
// 10, which change where the playlist lives. Among equals the lowest number
// wins: it is the nearest to the baseline.
func Choose(musicDir string, rs []Result) (Choice, error) {
	vs := Variants(musicDir)
	got := map[string]Result{}
	for _, r := range rs {
		got[r.ID] = r
	}
	var notes []string
	for _, v := range vs {
		if r := got[v.ID]; r.Appeared && !r.Played {
			notes = append(notes, fmt.Sprintf("Probe %s appeared but did not play (%s).", v.ID, v.About))
		}
	}
	for _, v := range vs {
		if !got[v.ID].Played {
			continue
		}
		c := Choice{ID: v.ID, Style: v.Style, Notes: notes}
		switch {
		case v.Dir == musicDir:
			c.Dir = ""
		case v.Dir == "":
			c.Dir = "."
		default:
			c.Dir = v.Dir
		}
		return c, nil
	}
	var seen []string
	for _, v := range vs {
		if got[v.ID].Appeared {
			seen = append(seen, v.ID)
		}
	}
	if len(seen) > 0 {
		return Choice{}, fmt.Errorf("probes %s appeared on the player but none played: the tracks were not found, so the paths are wrong in every spelling tried", strings.Join(seen, ", "))
	}
	return Choice{}, fmt.Errorf("no probe played: tick at least one that played")
}
