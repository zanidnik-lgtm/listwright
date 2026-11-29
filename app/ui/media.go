package ui

import (
	"net/http"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/plan"
	"github.com/zanidnik-lgtm/listwright/internal/rules"
)

// allowedRoots are the folders preview audio may be read from: the storages
// Storages last listed, and the configured PC library folders. Storages is cached here because listing walks the
// drives, and this runs on every range request. The page cannot add to the
// list: a root only becomes known when the app itself detects or is shown it.
func (a *App) allowedRoots() []string {
	a.kmu.Lock()
	roots := append([]string(nil), a.roots...)
	a.kmu.Unlock()
	if st, err := a.cfg.LoadSettings(); err == nil {
		roots = append(roots, st.LibraryFolders...)
	}
	return roots
}

// Media is the handler for /media/<id>: the main window mounts it behind the assets.
func (a *App) Media() http.Handler { return a.media }

// MediaURL returns the address the player bar can load a track from. It
// refuses anything that is not a playable file inside a known library.
func (a *App) MediaURL(root, rel string) (string, error) { return a.media.URL(root, rel) }

// RulePlaylist is the full list a smart playlist would hold, in order (up to
// the player's limit), for "Play this list". It reads tags from the cache.
func (a *App) RulePlaylist(root string, r rules.Rule) ([]library.Track, error) {
	c, err := a.scan(root, false)
	if err != nil {
		return nil, err
	}
	if r.Name == "" {
		r.Name = "untitled"
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	out := r.Apply(c.tracks, time.Now())
	if len(out) > plan.MaxTracks {
		out = out[:plan.MaxTracks]
	}
	if out == nil {
		out = []library.Track{}
	}
	return out, nil
}
