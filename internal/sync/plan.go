package sync

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/artembed"
	"github.com/zanidnik-lgtm/listwright/internal/device"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
)

// Action says what a sync would do with one file.
type Action string

const (
	New     Action = "new"     // not on the player: copy
	Changed Action = "changed" // Listwright copied it before and the PC file differs: replace
	Present Action = "present" // already there and the same
	Foreign Action = "foreign" // on the player at this path, not copied by Listwright, and different: left alone
	Remove  Action = "remove"  // copied by Listwright, no longer on the PC: remove (only if asked)
)

// Reserve is kept free on top of what a sync needs (manifest, file system overhead).
const Reserve = 8 << 20

// ErrNoSpace is returned when the player does not have room for the plan.
var ErrNoSpace = errors.New("not enough free space on the player")

// Env holds what the plan asks of the outside world, so tests can fake it.
type Env struct {
	// Free returns the bytes free on the drive that holds root.
	Free func(root string) (uint64, error)
}

// DefaultEnv asks the operating system.
func DefaultEnv() Env {
	return Env{Free: func(root string) (uint64, error) {
		free, total := device.Space(root)
		if total == 0 {
			return 0, fmt.Errorf("cannot read the free space of %s", root)
		}
		return free, nil
	}}
}

// Options choose what the plan includes.
type Options struct {
	Art     bool     `json:"art"`     // copy cover.jpg, folder.jpg and *.png next to the tracks
	Remove  bool     `json:"remove"`  // remove from the player what Listwright copied and is no longer on the PC
	Exclude []string `json:"exclude"` // "Artist" or "Artist/Album" (first folders of the path): not copied
	// Embed puts the album's cover inside each copy that has no usable art of its
	// own (see internal/artembed). The PC original is never changed.
	Embed bool `json:"embed"`
	// Selective turns on "tick to send": only the tracks in Include are synced.
	// Include holds library-relative paths (forward slashes, matched without case).
	// A PC track that is not in Include is never copied, and one Listwright copied
	// earlier is treated like a file gone from the PC: removed only when Remove is
	// on, and only because the drive's record says Listwright wrote it. A cover is
	// kept for as long as some ticked track sits in its folder. Exclude still works
	// on top of this. The window fills both fields from the saved selection.
	Selective bool     `json:"-"`
	Include   []string `json:"-"`
}

// Item is one file in a plan.
type Item struct {
	Action Action `json:"action"`
	Dest   string `json:"dest"` // path on the player, relative to its root, forward slashes
	Size   int64  `json:"size"`
	Kind   Kind   `json:"kind"`
	Skip   bool   `json:"excluded,omitempty"` // deselected: shown, not copied

	src      Source
	embedEst int64
	cover    string // PC path of the album's cover, when Embed is on and the folder has one
}

// Album and Artist are the groups the review lets the person deselect. They are
// the first two folders of a path (Radiohead / OK Computer), whatever they are.
type Album struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Files    int    `json:"files"`
	Bytes    int64  `json:"bytes"`
	Excluded bool   `json:"excluded"`
}

type Artist struct {
	Key      string  `json:"key"`
	Name     string  `json:"name"`
	Files    int     `json:"files"`
	Bytes    int64   `json:"bytes"`
	Excluded bool    `json:"excluded"`
	Albums   []Album `json:"albums"`
}

// LooseKey is the group of files that sit directly in a library folder.
const LooseKey = "."

// Plan is what a sync would do. Build reads and writes nothing; Run does the work.
type Plan struct {
	ID       string   `json:"id"`
	Root     string   `json:"root"`
	MusicDir string   `json:"musicDir"`
	Libs     []string `json:"libs"`
	Options  Options  `json:"options"`

	New     int `json:"new"`
	Changed int `json:"changed"`
	Present int `json:"present"`
	Foreign int `json:"foreign"`
	Remove  int `json:"remove"` // files that will be removed (needs Options.Remove)
	// What removing tracks also takes away: lyrics and covers Listwright fetched
	// for them, and folders left empty. Counted from the same rules Run follows.
	RemoveLyrics  int `json:"removeLyrics"`
	RemoveCovers  int `json:"removeCovers"`
	RemoveFolders int `json:"removeFolders"`
	Removable     int `json:"removable"` // files that could be removed: copied by Listwright, gone from the PC
	Orphaned      int `json:"orphaned"`  // copied by Listwright from a folder that is no longer a library: never removed
	Excluded      int `json:"excluded"`  // new or changed files the person deselected
	// With Options.Selective: PC tracks that are ticked, and PC tracks that are not.
	Selected   int `json:"selected"`
	Unselected int `json:"unselected"`

	CopyBytes   int64  `json:"copyBytes"`
	RemoveBytes int64  `json:"removeBytes"`
	Free        uint64 `json:"free"`
	Need        uint64 `json:"need"`
	Fits        bool   `json:"fits"`
	// EmbedBytes is the most embedding can add on top of CopyBytes (counted in Need).
	EmbedBytes int64 `json:"embedBytes"`
	// EmbedTracks is how many tracks to copy may get a cover embedded; the rest of
	// the plan's tracks are in a format that cannot carry one or have no cover.
	EmbedTracks int `json:"embedTracks"`

	Artists       []Artist    `json:"artists"`
	Collisions    []Collision `json:"collisions"`
	Skipped       []Skip      `json:"skipped"`
	RemoveBlocked string      `json:"removeBlocked,omitempty"` // why removal is off although it was asked for

	Items    []Item `json:"-"`
	env      Env
	libs     []string
	hasCover map[string]bool // folders (lower case) with a cover file, when Embed is on
}

func lk(s string) string { return strings.ToLower(s) }

// groupKeys returns the artist and album keys of a path under MUSIC/.
func groupKeys(rel string) (artist, album string) {
	parts := strings.Split(rel, "/")
	if len(parts) == 1 {
		return LooseKey, ""
	}
	if len(parts) >= 3 {
		return parts[0], parts[0] + "/" + parts[1]
	}
	return parts[0], ""
}

func sameSource(e drive.MusicEntry, s Source) bool {
	d := time.Unix(0, e.MTime).Sub(s.ModTime)
	if d < 0 {
		d = -d
	}
	return e.Size == s.Size && d <= 2*time.Second // 2s: FAT and exFAT store times that coarsely
}

// inside reports whether child is root or lies in it. Links are resolved when they can be.
func inside(root, child string) bool {
	r, c := filepath.Clean(root), filepath.Clean(child)
	if x, err := filepath.EvalSymlinks(r); err == nil {
		r = x
	}
	if x, err := filepath.EvalSymlinks(c); err == nil {
		c = x
	}
	rel, err := filepath.Rel(lk(r), lk(c))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Build compares the PC library with the player at root. It writes nothing.
func Build(sc *Scan, root string, o Options, env Env) (*Plan, error) {
	if env.Free == nil {
		env = DefaultEnv()
	}
	for _, lib := range sc.Libs {
		if inside(root, lib) || inside(lib, root) {
			return nil, fmt.Errorf("%s and the player at %s overlap: a library folder cannot be on the player", lib, root)
		}
	}
	d, err := drive.Open(root)
	if err != nil {
		return nil, err
	}
	music := device.MusicDir(root)
	if music == "" {
		music = "MUSIC"
	}
	p := &Plan{Root: root, MusicDir: music, Libs: sc.Libs, Options: o, Collisions: sc.Collisions, Skipped: sc.Skipped, env: env, libs: sc.Libs,
		Items: []Item{}, Artists: []Artist{}}
	if p.Collisions == nil {
		p.Collisions = []Collision{}
	}
	if p.Skipped == nil {
		p.Skipped = []Skip{}
	}
	var idb [8]byte
	rand.Read(idb[:])
	p.ID = hex.EncodeToString(idb[:])

	excl := map[string]bool{}
	for _, k := range o.Exclude {
		excl[lk(k)] = true
	}
	covers := map[string]Source{} // folder -> the cover file next to its tracks
	if o.Embed {
		covers = coversByDir(sc.Files)
		p.hasCover = map[string]bool{}
		for k := range covers {
			p.hasCover[k] = true
		}
	}
	desired := map[string]bool{} // every PC file, whatever the options: a file is "gone" only if it is in none
	groups := map[string]*Artist{}
	var order []string

	var ticked, tickedDirs map[string]bool
	if o.Selective {
		ticked = Ticked(o.Include)
		tickedDirs = map[string]bool{} // folders that hold at least one ticked track
		for _, s := range sc.Files {
			if s.Kind == Audio && ticked[lk(s.Rel)] {
				tickedDirs[dirKey(s.Rel)] = true
			}
		}
	}

	for _, s := range sc.Files {
		dest := music + "/" + s.Rel
		unticked := o.Selective && ((s.Kind == Audio && !ticked[lk(s.Rel)]) || (s.Kind == Art && !tickedDirs[dirKey(s.Rel)]))
		if o.Selective && s.Kind == Audio {
			if unticked {
				p.Unselected++
			} else {
				p.Selected++
			}
		}
		// An unticked file is not "wanted": if Listwright copied it before, it is
		// a removal candidate below, like a file that is gone from the PC.
		if !unticked {
			desired[lk(dest)] = true
		}
		if unticked || (s.Kind == Art && !o.Art) {
			continue
		}
		full := filepath.Join(root, filepath.FromSlash(dest))
		entry, owned := d.Music(dest)
		fi, serr := os.Stat(full)
		exists := serr == nil
		it := Item{Dest: dest, Size: s.Size, Kind: s.Kind, src: s}
		if o.Embed && s.Kind == Audio && artembed.ContainerOf(s.Abs) != "" {
			if c, ok := covers[dirKey(s.Rel)]; ok {
				it.cover = c.Abs
				it.embedEst = embedEstimate(c.Size)
			}
		}
		switch {
		case !exists:
			it.Action = New
		case !fi.Mode().IsRegular():
			it.Action = Foreign
		case owned:
			if sameSource(entry, s) && fi.Size() == entry.OnPlayerSize() {
				it.Action = Present
			} else {
				it.Action = Changed
			}
		case fi.Size() == s.Size:
			it.Action = Present // put there by hand: it stays theirs, and is never adopted
		default:
			it.Action = Foreign
		}
		switch it.Action {
		case Present:
			p.Present++
		case Foreign:
			p.Foreign++
		case New, Changed:
			ak, bk := groupKeys(s.Rel)
			a := groups[lk(ak)]
			if a == nil {
				a = &Artist{Key: ak, Name: ak, Albums: []Album{}} // never null in JSON: the review screen reads albums.length
				if ak == LooseKey {
					a.Name = "(files directly in the library folder)"
				}
				groups[lk(ak)] = a
				order = append(order, lk(ak))
			}
			a.Files++
			a.Bytes += s.Size
			if bk != "" {
				idx := -1
				for i := range a.Albums {
					if lk(a.Albums[i].Key) == lk(bk) {
						idx = i
					}
				}
				if idx < 0 {
					a.Albums = append(a.Albums, Album{Key: bk, Name: strings.TrimPrefix(bk, ak+"/")})
					idx = len(a.Albums) - 1
				}
				a.Albums[idx].Files++
				a.Albums[idx].Bytes += s.Size
			}
			if excl[lk(ak)] || (bk != "" && excl[lk(bk)]) {
				it.Skip = true
				p.Excluded++
			} else {
				if it.Action == New {
					p.New++
				} else {
					p.Changed++
				}
				p.CopyBytes += s.Size
				if it.cover != "" {
					p.EmbedTracks++
					p.EmbedBytes += it.embedEst
				}
			}
		}
		p.Items = append(p.Items, it)
	}

	// What could be removed: files Listwright copied that no PC library holds any more.
	libSet := map[string]bool{}
	for _, l := range sc.Libs {
		libSet[lk(filepath.Clean(l))] = true
	}
	var removals []Item
	for _, e := range d.MusicEntries() {
		if desired[lk(e.Path)] || drive.InLearning(e.Path) { // Language Study copies are not part of the MUSIC mirror
			continue
		}
		if e.From == "" || !libSet[lk(filepath.Clean(e.From))] || !strings.HasPrefix(lk(e.Path), lk(music)+"/") {
			p.Orphaned++ // its folder is no longer a library (or this is not the MUSIC folder): not ours to judge
			continue
		}
		var size int64
		if fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(e.Path))); err == nil {
			size = fi.Size()
		}
		removals = append(removals, Item{Action: Remove, Dest: e.Path, Size: size, Kind: Kind(e.Kind)})
	}
	p.Removable = len(removals)
	if o.Remove {
		switch {
		case sc.Incomplete:
			p.RemoveBlocked = "part of the PC library could not be read, so a missing file might only be unreadable"
		default:
			var tracks []string
			for _, it := range removals {
				p.Remove++
				p.RemoveBytes += it.Size
				p.Items = append(p.Items, it)
				if it.Kind == Audio {
					tracks = append(tracks, it.Dest)
				}
			}
			var lyr, cov []string
			lyr, cov, p.RemoveFolders = tidyPlan(d, root, music, tracks)
			p.RemoveLyrics, p.RemoveCovers = len(lyr), len(cov)
		}
	}

	for _, k := range order {
		a := groups[k]
		a.Excluded = excl[k]
		sort.Slice(a.Albums, func(i, j int) bool { return lk(a.Albums[i].Name) < lk(a.Albums[j].Name) })
		for i := range a.Albums {
			a.Albums[i].Excluded = a.Excluded || excl[lk(a.Albums[i].Key)]
		}
		p.Artists = append(p.Artists, *a)
	}
	sort.Slice(p.Artists, func(i, j int) bool { return lk(p.Artists[i].Name) < lk(p.Artists[j].Name) })
	sort.SliceStable(p.Items, func(i, j int) bool { return lk(p.Items[i].Dest) < lk(p.Items[j].Dest) })

	free, err := env.Free(root)
	if err != nil {
		return nil, err
	}
	p.Free = free
	p.Need = uint64(p.CopyBytes + p.EmbedBytes)
	p.Fits = p.Need == 0 || free >= p.Need+Reserve
	return p, nil
}

// Pending is the number of files Run would copy or remove.
func (p *Plan) Pending() int { return p.New + p.Changed + p.Remove }

// List returns up to limit of the files the sync would act on (copy, replace,
// remove) or deliberately leaves alone (foreign), for the review screen, and how
// many more there are.
func (p *Plan) List(limit int) (items []Item, more int) {
	items = []Item{}
	for _, it := range p.Items {
		if it.Action == Present || it.Skip {
			continue
		}
		if len(items) < limit {
			items = append(items, it)
		} else {
			more++
		}
	}
	return items, more
}
