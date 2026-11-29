package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/config"
	"github.com/zanidnik-lgtm/listwright/internal/device"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/media"
	"github.com/zanidnik-lgtm/listwright/internal/plan"
	"github.com/zanidnik-lgtm/listwright/internal/probe"
	"github.com/zanidnik-lgtm/listwright/internal/rules"
)

// Version is shown in the window.
const Version = "0.1.0"

// App is what the window can call. The methods are thin: the work is in
// internal/. Everything that writes to a player goes through internal/drive,
// and a build is only written from a plan that ReviewPlan has produced.

type App struct {
	// PickDir opens a folder dialog; main sets it. Nil in tests and the dev harness.
	PickDir func() (string, error)

	ctx context.Context
	cfg config.Store

	mu      sync.Mutex
	extra   []string              // folders picked by hand
	libs    map[string]*scanned   // library cache by drive root
	pending map[string]*plan.Plan // reviewed plans by id

	// Emit sends an event to the window; main sets it. Nil in tests.
	Emit func(event string, data ...any)
	// PickLibraryDir opens a folder dialog for a PC library folder; main sets it.
	PickLibraryDir func() (string, error)

	sy syncState

	// Hardware reads USB and WPD facts for the firmware tag and battery; New sets the
	// system one (nil off Windows), tests set a fake.
	Hardware device.Hardware
	hwMu     sync.Mutex
	hwAt     time.Time
	hwLast   device.HardwareStatus
	// PickBackupDir opens a folder dialog for a backup on this computer; main sets it.
	PickBackupDir func() (string, error)
	// OpenURL opens an address in the browser; main sets it. Nil in tests.
	OpenURL       func(url string)
	scrobbleToken string                  // the Last.fm sign-in token waiting for approval
	scrobbled     map[string]scrobbleSent // logs sent in full, by storage root

	kmu   sync.Mutex
	roots []string // the storage roots Storages last listed: preview audio may be served from them
	media *media.Server
}

type scanned struct {
	tracks   []library.Track
	problems int
}

func New() *App {
	a := &App{libs: map[string]*scanned{}, pending: map[string]*plan.Plan{}}
	a.media = media.New(a.allowedRoots)
	a.Hardware = device.SystemHardware()
	if dir := os.Getenv("LISTWRIGHT_CONFIG_DIR"); dir != "" { // for tests and demos
		a.cfg = config.Store{Dir: dir}
	} else if s, err := config.Default(); err == nil {
		a.cfg = s
	} else {
		a.cfg = config.Store{Dir: filepath.Join(os.TempDir(), "Listwright")}
	}
	return a
}

// Startup keeps the window context (needed for dialogs).
func (a *App) Startup(ctx context.Context) { a.ctx = ctx }

// Info is shown in the footer.
type Info struct {
	Version    string `json:"version"`
	ConfigPath string `json:"configPath"`
	MaxTracks  int    `json:"maxTracks"`
}

func (a *App) Info() Info {
	return Info{Version: Version, ConfigPath: a.cfg.RulesPath(), MaxTracks: plan.MaxTracks}
}

// Storages lists the connected players and any folder picked by hand.
func (a *App) Storages() []device.Storage {
	cands := device.Candidates()
	if env := os.Getenv("LISTWRIGHT_DRIVE"); env != "" { // for tests and demos
		cands = append(cands, filepath.SplitList(env)...)
	}
	out := device.Detect(cands)
	a.mu.Lock()
	extra := append([]string(nil), a.extra...)
	a.mu.Unlock()
	have := map[string]bool{}
	for _, s := range out {
		have[filepath.Clean(s.Root)] = true
	}
	for _, e := range extra {
		if !have[filepath.Clean(e)] {
			out = append(out, device.Inspect(e))
		}
	}
	device.Classify(out)
	roots := make([]string, 0, len(out))
	for _, s := range out {
		roots = append(roots, s.Root)
	}
	a.kmu.Lock()
	a.roots = roots
	a.kmu.Unlock()
	return out
}

// PickFolder lets the person choose a drive or folder by hand.
func (a *App) PickFolder() (*device.Storage, error) {
	if a.PickDir == nil {
		return nil, errors.New("no folder dialog here")
	}
	dir, err := a.PickDir()
	if err != nil || dir == "" {
		return nil, err
	}
	a.mu.Lock()
	a.extra = append(a.extra, dir)
	a.mu.Unlock()
	s := device.Inspect(dir)
	s.Kind = device.Unknown
	return &s, nil
}

// LibrarySummary is returned after a scan.
type LibrarySummary struct {
	Tracks   int `json:"tracks"`
	Problems int `json:"problems"`
}

func (a *App) scan(root string, refresh bool) (*scanned, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.libs[root]; c != nil && !refresh {
		return c, nil
	}
	tracks, problems, err := library.Scan(root)
	if err != nil {
		return nil, err
	}
	c := &scanned{tracks: tracks, problems: len(problems)}
	a.libs[root] = c
	return c, nil
}

// ScanLibrary reads the tags of every track on the drive (cached unless refresh).
func (a *App) ScanLibrary(root string, refresh bool) (LibrarySummary, error) {
	c, err := a.scan(root, refresh)
	if err != nil {
		return LibrarySummary{}, err
	}
	return LibrarySummary{Tracks: len(c.tracks), Problems: c.problems}, nil
}

// Library returns the drive's tracks grouped as artist, album, track.
func (a *App) Library(root, query string) ([]library.Artist, error) {
	c, err := a.scan(root, false)
	if err != nil {
		return nil, err
	}
	return library.Group(c.tracks, query), nil
}

// Fields lists the condition fields and the operators each takes.
func (a *App) Fields() []rules.FieldSpec { return rules.Fields() }

// RulesView is the saved rules and where they live.
type RulesView struct {
	Path string      `json:"path"`
	File *rules.File `json:"file"`
}

func (a *App) Rules() (RulesView, error) {
	f, err := a.cfg.Load()
	if err != nil {
		return RulesView{}, err
	}
	return RulesView{Path: a.cfg.RulesPath(), File: f}, nil
}

// SaveRules validates and saves the smart playlists. Only the playlists are
// replaced: the format the probe chose stays as it is on disk.
func (a *App) SaveRules(f rules.File) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if mf, err := a.mstore().Load(); err == nil {
		for _, r := range f.Playlists {
			if err := mf.CheckName(r.Name, "", nil); err != nil && strings.TrimSpace(r.Name) != "" {
				return fmt.Errorf("%q: %w (a manual playlist)", r.Name, err)
			}
		}
	}
	return a.cfg.SetPlaylists(f.Playlists)
}

// PreviewRule counts what a rule matches on the drive's library.
func (a *App) PreviewRule(root string, r rules.Rule) (plan.Preview, error) {
	c, err := a.scan(root, false)
	if err != nil {
		return plan.Preview{}, err
	}
	return plan.PreviewRule(r, c.tracks, time.Now(), 100)
}

// ReviewPlan compares the saved rules with the drive. It writes nothing.
func (a *App) ReviewPlan(root string) (*plan.Plan, error) {
	f, err := a.cfg.Load()
	if err != nil {
		return nil, err
	}
	c, err := a.scan(root, false)
	if err != nil {
		return nil, err
	}
	fixed, err := a.fixedFor(root)
	if err != nil {
		return nil, err
	}
	p, err := plan.BuildAll(root, f, fixed, c.tracks, time.Now())
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	for id, old := range a.pending {
		if old.Root == root {
			delete(a.pending, id)
		}
	}
	a.pending[p.ID] = p
	a.mu.Unlock()
	return p, nil
}

func (a *App) peek(id string) *plan.Plan {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pending[id]
}

// WritePlan writes a plan that ReviewPlan returned, exactly as it was shown.
func (a *App) WritePlan(id string) (plan.Result, error) {
	if p := a.peek(id); p != nil {
		if err := a.writeBlocked(p.Root); err != nil {
			return plan.Result{}, err
		}
	}
	a.mu.Lock()
	p := a.pending[id]
	delete(a.pending, id)
	a.mu.Unlock()
	if p == nil {
		return plan.Result{}, errors.New("review the changes first: this plan was not shown, or was already written")
	}
	return p.Write()
}

// ProbeInfo describes the probes written to the player.
type ProbeInfo struct {
	Variants []ProbeVariant `json:"variants"`
	Files    int            `json:"files"`
}

type ProbeVariant struct {
	ID    string `json:"id"`
	File  string `json:"file"`
	Dir   string `json:"dir"`
	About string `json:"about"`
}

func probeVariants(root string) []ProbeVariant {
	var out []ProbeVariant
	for _, v := range probe.Variants(device.MusicDir(root)) {
		out = append(out, ProbeVariant{ID: v.ID, File: probe.FileName(v), Dir: v.Dir, About: v.About})
	}
	return out
}

// ProbeVariants lists the ten probes without writing anything.
func (a *App) ProbeVariants(root string) []ProbeVariant { return probeVariants(root) }

// ProbeWrite writes the probe playlists and the answer sheet to the drive.
func (a *App) ProbeWrite(root string) (ProbeInfo, error) {
	if err := a.writeBlocked(root); err != nil {
		return ProbeInfo{}, err
	}
	c, err := a.scan(root, false)
	if err != nil {
		return ProbeInfo{}, err
	}
	if len(c.tracks) == 0 {
		return ProbeInfo{}, fmt.Errorf("no music found on %s: copy a few tracks over first", root)
	}
	files, err := probe.Files(device.MusicDir(root), probe.Pick(c.tracks, 3))
	if err != nil {
		return ProbeInfo{}, err
	}
	d, err := drive.Open(root)
	if err != nil {
		return ProbeInfo{}, err
	}
	for _, f := range files {
		if err := d.Write(f.Rel, f.Data, false); err != nil {
			return ProbeInfo{}, err
		}
	}
	return ProbeInfo{Variants: probeVariants(root), Files: len(files)}, nil
}

// ProbeChoose says which spelling the ticks point to. It saves nothing.
func (a *App) ProbeChoose(root string, results []probe.Result) (probe.Choice, error) {
	return probe.Choose(device.MusicDir(root), results)
}

// ProbeSave saves the chosen spelling (and folder) in the config, where both
// the window and the command-line tool pick it up.
func (a *App) ProbeSave(root string, results []probe.Result) (probe.Choice, error) {
	c, err := probe.Choose(device.MusicDir(root), results)
	if err != nil {
		return probe.Choice{}, err
	}
	if err := a.cfg.SetStyle(c.Style, c.Dir); err != nil {
		return probe.Choice{}, err
	}
	return c, nil
}

// ProbeRemove deletes the probe files, and only those, from the drive.
func (a *App) ProbeRemove(root string) ([]string, error) {
	if err := a.writeBlocked(root); err != nil {
		return nil, err
	}
	d, err := drive.Open(root)
	if err != nil {
		return nil, err
	}
	removed := []string{}
	var rels []string
	for _, v := range probe.Variants(device.MusicDir(root)) {
		rels = append(rels, filepath.ToSlash(filepath.Join(v.Dir, probe.FileName(v))))
	}
	rels = append(rels, probe.KeyFile)
	for _, rel := range rels {
		if !d.Owns(rel) {
			continue
		}
		if err := d.Remove(rel); err != nil {
			return removed, err
		}
		removed = append(removed, rel)
	}
	return removed, nil
}
