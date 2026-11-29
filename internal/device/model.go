package device

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Drawing bodies the window has. A55 is also the generic fallback.
const (
	BodyA55 = "a55" // the A50-series body: big square-ish screen
	BodyZX  = "zx"  // the ZX300-style body: smaller screen and a button block
)

// Model is what Identify could tell about a player.
type Model struct {
	Body  string `json:"body"`  // which drawing to use: BodyA55 or BodyZX
	Name  string `json:"name"`  // e.g. "NW-A55", "" when nothing identified it
	Known bool   `json:"known"` // false: Body is the generic fallback
}

// A Sony model name as it appears in a volume label or a file on the player:
// NW-A55, NW-ZX300, NW-WM1A, NWZ-A17 ...
var modelRe = regexp.MustCompile(`(?i)\bNWZ?-?(A|ZX|WM|S|E)(\d{1,4}[A-Z]?)\b`)

// Identify names the player from its volume label and from the names of the
// files at its root (the player's own files, when it has any). It is a guess
// from text, not a check against a device: nothing here has been verified on
// a real player, so a miss falls back to the generic A55 drawing.
func Identify(label string, rootNames []string) Model {
	for _, s := range append([]string{label}, rootNames...) {
		if m := modelRe.FindStringSubmatch(s); m != nil {
			series := strings.ToUpper(m[1])
			name := "NW-" + series + strings.ToUpper(m[2])
			body := BodyA55
			if series == "ZX" || series == "WM" { // ZX300, WM1A/WM1Z: the larger-body drawing
				body = BodyZX
			}
			return Model{Body: body, Name: name, Known: true}
		}
	}
	return Model{Body: BodyA55}
}

// maxIdentFile and maxIdentFiles cap how much of the player's own files are read.
const (
	maxIdentFile  = 4096
	maxIdentFiles = 8
)

// identifyRoot reads the names at root (and a few small text files there) and
// calls Identify. It only reads.
func identifyRoot(root, label string) Model {
	ents, err := os.ReadDir(root)
	if err != nil {
		return Identify(label, nil)
	}
	var names []string
	read := 0
	for _, e := range ents {
		names = append(names, e.Name())
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if e.IsDir() || read >= maxIdentFiles || (ext != ".txt" && ext != ".inf" && ext != ".xml" && ext != ".ini") {
			continue
		}
		if fi, err := e.Info(); err != nil || fi.Size() > maxIdentFile {
			continue
		}
		read++
		if data, err := os.ReadFile(filepath.Join(root, e.Name())); err == nil {
			names = append(names, string(data))
		}
	}
	return Identify(label, names)
}
