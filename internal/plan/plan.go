// Package plan works out what a build would do to a drive, before it does it.
// The review screen shows a Plan; Write puts exactly that plan on the drive,
// through internal/drive, which only replaces files Listwright wrote itself.
package plan

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/device"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/m3u"
	"github.com/zanidnik-lgtm/listwright/internal/rules"
)

// MaxTracks is the player's limit per playlist (Sony NW-A50 help guide).
const MaxTracks = 999

// Status says what writing an item will do.
type Status string

const (
	New       Status = "new"       // no such file yet
	Updated   Status = "updated"   // Listwright wrote it before and the content differs
	Unchanged Status = "unchanged" // Listwright wrote it before and it is identical
	Blocked   Status = "blocked"   // a playlist Listwright did not write has this name: left alone
	Empty     Status = "empty"     // no track matches: nothing to write
	Clash     Status = "clash"     // another rule already writes this file name
)

// Item is one playlist the rules would produce.
type Item struct {
	Name    string `json:"name"`
	Rel     string `json:"rel"` // path on the drive, forward slashes
	Status  Status `json:"status"`
	Tracks  int    `json:"tracks"`  // tracks that would be written
	Matched int    `json:"matched"` // tracks the rule matched, before the 999 cut
	Cut     bool   `json:"cut"`     // Matched > MaxTracks
	Kind    string `json:"kind"`    // "smart", "manual" or "taste": where the list came from
	Missing int    `json:"missing"` // listed tracks no longer on the drive (left out)
	data    []byte
}

// Plan is the result of comparing the rules with the drive.
type Plan struct {
	ID      string            `json:"id"`
	Root    string            `json:"root"`
	Dir     string            `json:"dir"`
	Style   m3u.Style         `json:"style"`
	Items   []Item            `json:"items"`
	Foreign []device.Playlist `json:"foreign"` // playlists on the drive that Listwright did not write
}

// Result is what Write did.
type Result struct {
	Written []string `json:"written"`
}

// Fixed is a playlist with an explicit, ordered track list (a manual playlist,
// or one made from the taste screen). Paths are relative to the drive root.
type Fixed struct {
	Name  string
	Kind  string
	Paths []string
}

// Build compares every rule with the drive. It reads the drive and writes nothing.
func Build(root string, f *rules.File, tracks []library.Track, now time.Time) (*Plan, error) {
	return BuildAll(root, f, nil, tracks, now)
}

// BuildAll is Build plus fixed lists. Smart and fixed playlists share one set
// of file names, so a clash between them is reported, never written.
func BuildAll(root string, f *rules.File, fixed []Fixed, tracks []library.Track, now time.Time) (*Plan, error) {
	d, err := drive.Open(root)
	if err != nil {
		return nil, err
	}
	style := m3u.Default
	if f.Style != nil {
		style = *f.Style
	}
	dir := f.Dir
	if dir == "" {
		dir = device.MusicDir(root)
	}
	dir = path.Clean(strings.Trim(strings.ReplaceAll(dir, `\`, "/"), "/"))
	if dir == "." {
		dir = "" // the drive root
	}

	p := &Plan{Root: root, Dir: dir, Style: style, Items: []Item{}}
	taken := map[string]bool{}
	add := func(it Item, list []library.Track) error {
		it.Matched = len(list)
		switch {
		case len(list) == 0:
			it.Status = Empty
		case taken[strings.ToLower(it.Rel)]:
			it.Status = Clash
		default:
			taken[strings.ToLower(it.Rel)] = true
			if len(list) > MaxTracks {
				it.Cut = true
				list = list[:MaxTracks]
			}
			it.Tracks = len(list)
			data, err := m3u.Render(dir, list, style)
			if err != nil {
				return err
			}
			it.data = data
			it.Status = classify(d, root, it.Rel, data)
		}
		p.Items = append(p.Items, it)
		return nil
	}
	for _, r := range f.Playlists {
		if err := r.Validate(); err != nil {
			return nil, err
		}
		it := Item{Name: r.Name, Kind: "smart", Rel: path.Join(dir, m3u.SafeName(r.Name)+style.Ext)}
		if err := add(it, r.Apply(tracks, now)); err != nil {
			return nil, err
		}
	}
	byPath := map[string]library.Track{}
	for _, t := range tracks {
		byPath[strings.ToLower(t.Path)] = t
	}
	for _, fx := range fixed {
		kind := fx.Kind
		if kind == "" {
			kind = "manual"
		}
		it := Item{Name: fx.Name, Kind: kind, Rel: path.Join(dir, m3u.SafeName(fx.Name)+style.Ext)}
		var list []library.Track
		for _, pth := range fx.Paths {
			if t, ok := byPath[strings.ToLower(pth)]; ok {
				list = append(list, t)
			} else {
				it.Missing++
			}
		}
		if err := add(it, list); err != nil {
			return nil, err
		}
	}
	for _, pl := range device.Playlists(root, d) {
		if !pl.Owned {
			p.Foreign = append(p.Foreign, pl)
		}
	}
	if p.Foreign == nil {
		p.Foreign = []device.Playlist{}
	}
	var id [8]byte
	rand.Read(id[:])
	p.ID = hex.EncodeToString(id[:])
	return p, nil
}

func classify(d *drive.Drive, root, rel string, data []byte) Status {
	old, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	switch {
	case err != nil:
		return New
	case !d.Owns(rel):
		return Blocked
	case bytes.Equal(old, data):
		return Unchanged
	}
	return Updated
}

// Pending is the number of files Write would put on the drive.
func (p *Plan) Pending() int {
	n := 0
	for _, it := range p.Items {
		if it.Status == New || it.Status == Updated {
			n++
		}
	}
	return n
}

// Write puts the new and updated files of this plan on the drive, byte for
// byte as they were reviewed. It never forces: drive.Write refuses a file it
// does not own, and Write stops at the first refusal.
func (p *Plan) Write() (Result, error) {
	res := Result{Written: []string{}}
	d, err := drive.Open(p.Root)
	if err != nil {
		return res, err
	}
	for _, it := range p.Items {
		if it.Status != New && it.Status != Updated {
			continue
		}
		if err := d.Write(it.Rel, it.data, false); err != nil {
			return res, fmt.Errorf("%s: %w", it.Rel, err)
		}
		res.Written = append(res.Written, it.Rel)
	}
	return res, nil
}

// Preview is what the editor shows for one rule.
type Preview struct {
	Total  int             `json:"total"`  // tracks that match, ignoring the limit
	Kept   int             `json:"kept"`   // tracks the playlist would hold, after the limit
	Over   bool            `json:"over"`   // Kept is more than the player takes
	Sample []library.Track `json:"sample"` // the first tracks, in the rule's order
}

// PreviewRule counts what r matches. A rule without a name is accepted here,
// because the editor previews while it is being typed.
func PreviewRule(r rules.Rule, tracks []library.Track, now time.Time, sample int) (Preview, error) {
	check := r
	if strings.TrimSpace(check.Name) == "" {
		check.Name = "untitled"
	}
	if err := check.Validate(); err != nil {
		return Preview{}, err
	}
	all := r
	all.Limit = 0
	all.Sort = "path"
	total := len(all.Apply(tracks, now))
	kept := r.Apply(tracks, now)
	pv := Preview{Total: total, Kept: len(kept), Over: len(kept) > MaxTracks}
	if len(kept) > sample {
		kept = kept[:sample]
	}
	pv.Sample = kept
	if pv.Sample == nil {
		pv.Sample = []library.Track{}
	}
	return pv, nil
}
