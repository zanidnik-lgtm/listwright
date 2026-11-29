package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/coverart"
	"github.com/zanidnik-lgtm/listwright/internal/extras"
	"github.com/zanidnik-lgtm/listwright/internal/lookup"
	"github.com/zanidnik-lgtm/listwright/internal/lyrics"
	musicsync "github.com/zanidnik-lgtm/listwright/internal/sync"
)

// The "Lyrics & art" feature: the logic is in internal/extras. These bindings
// keep the reviewed plan and the running job. A job shares sy.mu and sy.job
// with Sync music, so the two never write to the same manifest together.

// ExtrasStatus is what the Lyrics & art screen shows while a run goes and after it ends.
type ExtrasStatus struct {
	Phase    string          `json:"phase"` // idle, run, done
	Root     string          `json:"root"`
	Progress extras.Progress `json:"progress"`
	Result   *extras.Result  `json:"result,omitempty"`
	Error    string          `json:"error,omitempty"`
}

// ExtrasRun is what the person chose to fetch.
type ExtrasRun struct {
	Lyrics bool `json:"lyrics"`
	Cover  bool `json:"cover"`
}

// ExtrasPlanView is a plan and whether online lookups are switched on.
type ExtrasPlanView struct {
	*extras.Plan
	Online bool `json:"online"`
}

var errOffSwitch = errors.New("online lookups are off: turn them on in Settings first")

// onlineOn reports whether the person has switched online lookups on.
func (a *App) onlineOn() bool {
	st, err := a.cfg.LoadSettings()
	return err == nil && st.OnlineLookups
}

func envOr(name, def string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return def
}

// extraClients builds the online clients. The service addresses can be pointed
// at a local server with LISTWRIGHT_LRCLIB_URL, LISTWRIGHT_MUSICBRAINZ_URL and
// LISTWRIGHT_COVERART_URL (for tests and demos). MusicBrainz is held to one
// request a second, as its rules say.
func (a *App) extraClients() extras.Clients {
	cache := lookup.DefaultCacheDir()
	ua := lookup.UserAgent(Version)
	return extras.Clients{
		Lyrics: &lyrics.Client{
			BaseURL: envOr("LISTWRIGHT_LRCLIB_URL", lyrics.DefaultBaseURL),
			F:       &lookup.Fetcher{UserAgent: ua, CacheDir: filepath.Join(cache, "lrclib"), MinInterval: 250 * time.Millisecond},
		},
		Cover: &coverart.Client{
			MusicBrainzURL: envOr("LISTWRIGHT_MUSICBRAINZ_URL", coverart.DefaultMusicBrainzURL),
			ArchiveURL:     envOr("LISTWRIGHT_COVERART_URL", coverart.DefaultArchiveURL),
			MB:             &lookup.Fetcher{UserAgent: ua, CacheDir: filepath.Join(cache, "musicbrainz"), MinInterval: 1100 * time.Millisecond},
			CAA:            &lookup.Fetcher{UserAgent: ua, CacheDir: filepath.Join(cache, "coverart"), MinInterval: 250 * time.Millisecond, MaxBody: 6 << 20},
		},
	}
}

// knownRoot reports whether root is a storage the app listed or a configured
// library folder: the page cannot make the app write anywhere else.
func (a *App) knownRoot(root string) bool {
	c := filepath.Clean(root)
	for _, r := range a.allowedRoots() {
		if strings.EqualFold(filepath.Clean(r), c) {
			return true
		}
	}
	return false
}

// ExtrasPlan reads the folder at root (a storage or a PC library folder) and
// says how many tracks have no lyrics. It writes nothing and contacts nothing.
func (a *App) ExtrasPlan(root string) (*ExtrasPlanView, error) {
	if !a.knownRoot(root) {
		return nil, errors.New("choose a storage or one of the PC library folders")
	}
	p, err := extras.Scan(context.Background(), root, extras.Options{})
	if err != nil {
		return nil, err
	}
	a.sy.mu.Lock()
	if a.sy.exPending == nil {
		a.sy.exPending = map[string]*extras.Plan{}
	}
	for id, old := range a.sy.exPending {
		if strings.EqualFold(old.Root, p.Root) {
			delete(a.sy.exPending, id)
		}
	}
	a.sy.exPending[p.ID] = p
	a.sy.mu.Unlock()
	return &ExtrasPlanView{Plan: p, Online: a.onlineOn()}, nil
}

// ExtrasStart runs a plan that ExtrasPlan returned. It returns at once;
// progress arrives as "extras:progress" events and the end as "extras:done".
func (a *App) ExtrasStart(id string, in ExtrasRun) error {
	if !a.onlineOn() {
		return errOffSwitch
	}
	a.sy.mu.Lock()
	if a.sy.job != nil {
		a.sy.mu.Unlock()
		return errors.New("a music sync or another run is already working: wait for it to finish or cancel it")
	}
	p := a.sy.exPending[id]
	if p == nil {
		a.sy.mu.Unlock()
		return errors.New("check the folder first: this plan was not shown, or was already started")
	}
	if !in.Lyrics && !in.Cover {
		a.sy.mu.Unlock()
		return errors.New("choose what to fetch")
	}
	delete(a.sy.exPending, id)
	p.Options.Lyrics, p.Options.Cover = in.Lyrics, in.Cover
	ctx, cancel := context.WithCancel(context.Background())
	a.sy.job = &syncJob{root: p.Root, cancel: cancel}
	a.sy.exLast = ExtrasStatus{Phase: "run", Root: p.Root}
	a.sy.mu.Unlock()

	clients := a.extraClients()
	go func() {
		defer cancel()
		res := p.Run(ctx, clients, func(pr extras.Progress) {
			st := ExtrasStatus{Phase: "run", Root: p.Root, Progress: pr}
			a.sy.mu.Lock()
			a.sy.exLast = st
			a.sy.mu.Unlock()
			a.emit("extras:progress", st)
		})
		final := ExtrasStatus{Phase: "done", Root: p.Root, Result: &res, Error: res.Error}
		a.sy.mu.Lock()
		a.sy.job = nil
		a.sy.exLast = final
		a.sy.mu.Unlock()
		a.emit("extras:done", final)
	}()
	return nil
}

// ExtrasCancel stops a running fetch; what was already written stays, and is recorded.
func (a *App) ExtrasCancel() {
	a.sy.mu.Lock()
	defer a.sy.mu.Unlock()
	if a.sy.job != nil && a.sy.exLast.Phase == "run" {
		a.sy.job.cancel()
	}
}

// ExtrasStatus says whether a fetch is running, and how the last one ended.
func (a *App) ExtrasStatus() ExtrasStatus {
	a.sy.mu.Lock()
	defer a.sy.mu.Unlock()
	if a.sy.exLast.Phase == "" {
		return ExtrasStatus{Phase: "idle"}
	}
	return a.sy.exLast
}

// albumDirs lists the folders (under the root) that a sync plan copies tracks into.
func albumDirs(p *musicsync.Plan) []string {
	seen := map[string]bool{}
	var out []string
	for _, it := range p.Items {
		if (it.Action != musicsync.New && it.Action != musicsync.Changed) || it.Skip || it.Kind != musicsync.Audio {
			continue
		}
		d := filepath.ToSlash(filepath.Dir(filepath.FromSlash(it.Dest)))
		if k := strings.ToLower(d); !seen[k] {
			seen[k] = true
			out = append(out, d)
		}
	}
	return out
}
