package ui

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"

	"github.com/zanidnik-lgtm/listwright/internal/config"
	"github.com/zanidnik-lgtm/listwright/internal/extras"
	musicsync "github.com/zanidnik-lgtm/listwright/internal/sync"
)

// syncState is the music sync the window is working on. The logic is in
// internal/sync; this only keeps the reviewed plan and the running job.
type syncState struct {
	mu      sync.Mutex
	scan    *musicsync.Scan
	scanKey string
	pending map[string]*musicsync.Plan
	job     *syncJob
	last    SyncStatus

	// The PC library page: tags read once per scan, and the lock that keeps the
	// saved selection from being written by two calls at once.
	selMu  sync.Mutex
	pcFor  *musicsync.Scan
	pcRows []pcRow
	pcProb int

	// "Lyrics & art" shares the job slot with the sync: only one writer at a time.
	exPending map[string]*extras.Plan
	exLast    ExtrasStatus
}

type syncJob struct {
	root   string
	cancel context.CancelFunc
}

// SyncStatus is what the window shows while a sync runs and after it ends.
type SyncStatus struct {
	Phase    string             `json:"phase"` // idle, copy, remove, rescan, done
	Root     string             `json:"root"`
	Progress musicsync.Progress `json:"progress"`
	Result   *musicsync.Result  `json:"result,omitempty"`
	Error    string             `json:"error,omitempty"`
	// Lyrics and cover art are fetched after the copy when the person asked for it.
	Extras       extras.Progress `json:"extras"`
	ExtrasResult *extras.Result  `json:"extrasResult,omitempty"`
	// Covers fetched after the copy are then embedded in the copies that lack art.
	LateEmbedded   int                   `json:"lateEmbedded"`
	LateEmbedNotes []musicsync.EmbedNote `json:"lateEmbedNotes,omitempty"`
}

func (a *App) emit(event string, data ...any) {
	if a.Emit != nil {
		a.Emit(event, data...)
	}
}

// writeBlocked refuses a write to root while a sync is running there: two
// writers would overwrite each other's record of what Listwright put on the drive.
func (a *App) writeBlocked(root string) error {
	a.sy.mu.Lock()
	defer a.sy.mu.Unlock()
	if a.sy.job != nil && strings.EqualFold(a.sy.job.root, root) {
		return errors.New("a music sync is running on this storage: wait for it to finish or cancel it")
	}
	return nil
}

// LibFolder is a PC library folder and whether it can be read now.
type LibFolder struct {
	Path string `json:"path"`
	OK   bool   `json:"ok"`
}

func libFolders(st config.Settings) []LibFolder {
	out := []LibFolder{}
	for _, f := range st.LibraryFolders {
		fi, err := os.Stat(f)
		out = append(out, LibFolder{Path: f, OK: err == nil && fi.IsDir()})
	}
	return out
}

func (a *App) editLibraries(fn func(*config.Settings) error) (SettingsView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := a.cfg.LoadSettings()
	if err != nil {
		st = config.DefaultSettings()
	}
	if err := fn(&st); err != nil {
		return SettingsView{}, err
	}
	if err := a.cfg.SaveSettings(st); err != nil {
		return SettingsView{}, err
	}
	st, _ = a.cfg.LoadSettings()
	return settingsView(a, st), nil
}

// AddLibraryFolderPath adds a PC folder to the library folders.
func (a *App) AddLibraryFolderPath(dir string) (SettingsView, error) {
	dir = strings.TrimSpace(dir)
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return SettingsView{}, errors.New("that is not a folder on this computer")
	}
	return a.editLibraries(func(st *config.Settings) error {
		st.LibraryFolders = append(st.LibraryFolders, dir)
		return nil
	})
}

// AddLibraryFolder opens the folder dialog and adds what the person picks.
func (a *App) AddLibraryFolder() (SettingsView, error) {
	if a.PickLibraryDir == nil {
		return SettingsView{}, errors.New("no folder dialog here: type the path instead")
	}
	dir, err := a.PickLibraryDir()
	if err != nil || dir == "" {
		return a.Settings()
	}
	return a.AddLibraryFolderPath(dir)
}

// RemoveLibraryFolder takes a folder out of the library folders (nothing is deleted).
func (a *App) RemoveLibraryFolder(dir string) (SettingsView, error) {
	return a.editLibraries(func(st *config.Settings) error {
		var keep []string
		for _, f := range st.LibraryFolders {
			if !strings.EqualFold(f, dir) {
				keep = append(keep, f)
			}
		}
		st.LibraryFolders = keep
		return nil
	})
}

// SyncIn is what the person chose on the Sync music screen.
type SyncIn struct {
	musicsync.Options
	Rescan bool `json:"rescan"` // read the PC folders again
}

// SyncPlanView is a plan plus the first files of it, for the review.
type SyncPlanView struct {
	*musicsync.Plan
	List []musicsync.Item `json:"list"`
	More int              `json:"more"`
}

// SyncPlan compares the PC library folders with the storage at root. It writes nothing.
func (a *App) SyncPlan(root string, in SyncIn) (*SyncPlanView, error) {
	if err := a.writeBlocked(root); err != nil {
		return nil, err
	}
	sc, err := a.pcScan(in.Rescan)
	if err != nil {
		return nil, err
	}
	// Tick to send: only the saved selection is synced. The first time, it is
	// what the player already holds (so nothing changes until it is edited).
	sel, _, err := a.selection(sc, root)
	if err != nil {
		return nil, err
	}
	in.Options.Selective, in.Options.Include = true, sel

	p, err := musicsync.Build(sc, root, in.Options, musicsync.DefaultEnv())
	if err != nil {
		return nil, err
	}
	a.sy.mu.Lock()
	if a.sy.pending == nil {
		a.sy.pending = map[string]*musicsync.Plan{}
	}
	for id, old := range a.sy.pending {
		if strings.EqualFold(old.Root, root) {
			delete(a.sy.pending, id)
		}
	}
	a.sy.pending[p.ID] = p
	a.sy.mu.Unlock()
	list, more := p.List(300)
	return &SyncPlanView{Plan: p, List: list, More: more}, nil
}

// SyncStart runs a plan that SyncPlan returned and the person confirmed. It
// returns at once; progress arrives as "sync:progress" events and the end as
// "sync:done" (SyncStatus answers the same questions).
func (a *App) SyncStart(id string) error { return a.SyncStartWith(id, ExtrasRun{}) }

// SyncStartWith is SyncStart plus the optional step after the copy: fetch
// missing lyrics for the albums that were just copied.
func (a *App) SyncStartWith(id string, ex ExtrasRun) error {
	if (ex.Lyrics || ex.Cover) && !a.onlineOn() {
		return errOffSwitch
	}
	a.sy.mu.Lock()
	if a.sy.job != nil {
		a.sy.mu.Unlock()
		return errors.New("a music sync is already running")
	}
	p := a.sy.pending[id]
	delete(a.sy.pending, id)
	if p == nil {
		a.sy.mu.Unlock()
		return errors.New("review the sync first: this plan was not shown, or was already started")
	}
	if p.Pending() == 0 {
		a.sy.mu.Unlock()
		return errors.New("nothing to do")
	}
	if !p.Fits {
		a.sy.mu.Unlock()
		return errors.New("the plan does not fit on the player: untick some tracks in the PC library")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.sy.job = &syncJob{root: p.Root, cancel: cancel}
	a.sy.last = SyncStatus{Phase: "copy", Root: p.Root}
	a.sy.mu.Unlock()

	set := func(s SyncStatus) {
		a.sy.mu.Lock()
		a.sy.last = s
		a.sy.mu.Unlock()
		a.emit("sync:progress", s)
	}
	dirs := albumDirs(p)
	go func() {
		res, err := p.Run(ctx, func(pr musicsync.Progress) {
			if pr.Phase == "done" { // Run's last report: the status becomes "done" only after the rescan
				return
			}
			set(SyncStatus{Phase: pr.Phase, Root: p.Root, Progress: pr})
		})
		final := SyncStatus{Phase: "rescan", Root: p.Root, Result: &res}
		if err != nil {
			final.Error = err.Error()
		}
		if (ex.Lyrics || ex.Cover) && err == nil && !res.Cancelled && !res.NoSpace && len(dirs) > 0 {
			xp, serr := extras.Scan(ctx, p.Root, extras.Options{Lyrics: ex.Lyrics, Cover: ex.Cover, Dirs: dirs})
			if serr != nil {
				final.Error = "lyrics and art: " + serr.Error()
			} else {
				xr := xp.Run(ctx, a.extraClients(), func(pr extras.Progress) {
					set(SyncStatus{Phase: pr.Phase, Root: p.Root, Result: &res, Extras: pr}) // "lyrics" or "art"
				})
				final.ExtrasResult = &xr
				if xr.Error != "" && final.Error == "" {
					final.Error = "lyrics and art: " + xr.Error
				}
			}
		}
		set(final)
		// The tracks on the player changed: read them again, and drop plans made before.
		a.mu.Lock()
		for pid, old := range a.pending {
			if old.Root == p.Root {
				delete(a.pending, pid)
			}
		}
		a.mu.Unlock()
		if _, serr := a.scan(p.Root, true); serr != nil && final.Error == "" {
			final.Error = "the sync finished but the player could not be read again: " + serr.Error()
		}
		cancel()
		final.Phase = "done"
		a.sy.mu.Lock()
		a.sy.job = nil
		a.sy.last = final
		a.sy.mu.Unlock()
		a.emit("sync:done", final)
	}()
	return nil
}

// SyncCancel stops a running sync. The file being copied is deleted and
// nothing half-written stays on the player.
func (a *App) SyncCancel() {
	a.sy.mu.Lock()
	defer a.sy.mu.Unlock()
	if a.sy.job != nil {
		a.sy.job.cancel()
	}
}

// SyncStatus says whether a sync is running, and how the last one ended.
func (a *App) SyncStatus() SyncStatus {
	a.sy.mu.Lock()
	defer a.sy.mu.Unlock()
	if a.sy.last.Phase == "" {
		return SyncStatus{Phase: "idle"}
	}
	return a.sy.last
}

// StudyPlan plans "Send to Language Study": copy the tracks at paths (relative to
// the storage root, as the Library lists them) into the LEARNING folder. It
// writes nothing. The returned plan is reviewed and started like a sync (SyncStart).
func (a *App) StudyPlan(root string, paths []string) (*SyncPlanView, error) {
	if err := a.writeBlocked(root); err != nil {
		return nil, err
	}
	c, err := a.scan(root, false)
	if err != nil {
		return nil, err
	}
	known := map[string]string{}
	for _, t := range c.tracks {
		known[strings.ToLower(t.Path)] = t.Path
	}
	real := make([]string, 0, len(paths))
	for _, p := range paths {
		r, ok := known[strings.ToLower(p)]
		if !ok {
			return nil, errors.New(p + " is not a track on this storage")
		}
		real = append(real, r)
	}
	p, err := musicsync.BuildStudy(root, real, musicsync.DefaultEnv())
	if err != nil {
		return nil, err
	}
	a.sy.mu.Lock()
	if a.sy.pending == nil {
		a.sy.pending = map[string]*musicsync.Plan{}
	}
	for id, old := range a.sy.pending {
		if strings.EqualFold(old.Root, root) {
			delete(a.sy.pending, id)
		}
	}
	a.sy.pending[p.ID] = p
	a.sy.mu.Unlock()
	list, more := p.List(300)
	return &SyncPlanView{Plan: p, List: list, More: more}, nil
}
