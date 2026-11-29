package device

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// BodyA55 is the A50-series drawing the window has. Listwright is A55-only for
// now (the NW-A50 series: A55, A56, A57, which share one body).
const BodyA55 = "a55"

// Device is one supported player. To support another, add a row to Devices (and a
// drawing in the window's device.js).
type Device struct {
	ID   string // what the model name is made of, e.g. "A55"
	Name string // "NW-A55"
	Body string
}

// Devices is the one table of supported players: the A50 series only.
var Devices = []Device{
	{"A55", "NW-A55", BodyA55},
	{"A56", "NW-A56", BodyA55},
	{"A57", "NW-A57", BodyA55},
}

// Model is what Identify could tell about a player.
type Model struct {
	Body  string `json:"body"`  // which drawing to use (always BodyA55 today)
	Name  string `json:"name"`  // e.g. "NW-A55", "" when nothing identified it
	Known bool   `json:"known"` // false: Body is the generic fallback
}

// A Sony model name as it appears in a volume label or a file on the player:
// NW-A55, NWZ-A17 ... Only names in Devices count as known.
var modelRe = regexp.MustCompile(`(?i)\bNWZ?-?(A|ZX|WM|S|E)(\d{1,4}[A-Z]?)\b`)

// Identify names the player from its volume label and from the names of the
// files at its root (the player's own files, when it has any). It is a guess
// from text, not a check against a device: nothing here has been verified on
// a real player, so a miss falls back to the generic A50-series drawing.
func Identify(label string, rootNames []string) Model {
	for _, s := range append([]string{label}, rootNames...) {
		for _, m := range modelRe.FindAllStringSubmatch(s, -1) {
			id := strings.ToUpper(m[1] + m[2])
			for _, d := range Devices {
				if d.ID == id && !strings.HasPrefix(strings.ToUpper(m[0]), "NWZ") {
					return Model{Body: d.Body, Name: d.Name, Known: true}
				}
			}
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
