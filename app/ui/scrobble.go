package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/config"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
	"github.com/zanidnik-lgtm/listwright/internal/scrobble"
)

// Scrobble upload. The scrobbler mod (unknown321's) writes .scrobbler.log at the
// storage root; Listwright only reads that file's documented format (nothing of
// the mod's code), sends the plays to Last.fm with track.scrobble, and, after
// the person confirms, renames the log. Signing the request needs the API's
// shared secret and a session key: that is why this one feature needs more than
// the API key.

// ScrobbleLog is a scrobbler log found on a storage.
type ScrobbleLog struct {
	Root      string `json:"root"`
	Plays     int    `json:"plays"`   // listened plays: what would be sent
	Skipped   int    `json:"skipped"` // lines the player marked as skipped
	Bad       int    `json:"bad"`     // lines that could not be read
	TZ        string `json:"tz"`
	Size      int64  `json:"size"`
	Connected bool   `json:"connected"` // a Last.fm session is saved
	Error     string `json:"error,omitempty"`
}

// ScrobbleResult is what ScrobbleSend did.
type ScrobbleResult struct {
	Root     string   `json:"root"`
	Sent     int      `json:"sent"`
	Accepted int      `json:"accepted"`
	Ignored  int      `json:"ignored"`
	Batches  int      `json:"batches"`
	Why      []string `json:"why"` // why Last.fm ignored some plays (a few examples)
	Error    string   `json:"error,omitempty"`
	// CanArchive is true only when every batch went through.
	CanArchive bool `json:"canArchive"`
}

type scrobbleSent struct {
	size int64
	mod  time.Time
}

// ScrobbleLogs lists the scrobbler logs on the connected storages.
func (a *App) ScrobbleLogs() []ScrobbleLog {
	st, _ := a.cfg.LoadSettings()
	out := []ScrobbleLog{}
	for _, root := range a.allowedRoots() {
		p := filepath.Join(root, drive.ScrobblerLog)
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		l := ScrobbleLog{Root: root, Size: fi.Size(), Connected: st.LastFMSession != ""}
		log, err := scrobble.ReadLogFile(p, time.Local)
		if err != nil {
			l.Error = err.Error()
		} else {
			l.Plays, l.Skipped, l.Bad, l.TZ = len(log.Plays), log.Skipped, len(log.Bad), log.TZ
		}
		out = append(out, l)
	}
	return out
}

func (a *App) scrobbleClient() (*scrobble.Client, config.Settings, error) {
	st, err := a.cfg.LoadSettings()
	if err != nil {
		return nil, st, err
	}
	if st.LastFMKey == "" || st.LastFMSecret == "" {
		return nil, st, errors.New("sending plays needs both the API key and the shared secret from your Last.fm API account: add them in Settings")
	}
	return &scrobble.Client{APIKey: st.LastFMKey, Secret: st.LastFMSecret, SessionKey: st.LastFMSession}, st, nil
}

// LastFMConnectStart begins the desktop sign-in: it asks Last.fm for a token and
// opens Last.fm's approval page in the browser. The person approves there, then
// presses "I've approved it" (LastFMConnectFinish).
func (a *App) LastFMConnectStart() error {
	c, _, err := a.scrobbleClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tok, err := c.GetToken(ctx)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.scrobbleToken = tok
	a.mu.Unlock()
	if a.OpenURL == nil {
		return errors.New("cannot open a browser here")
	}
	a.OpenURL(c.AuthURL(tok)) // only ever the address the client built
	return nil
}

// LastFMConnectFinish completes the sign-in after the person approved the app
// on Last.fm, and saves the session key.
func (a *App) LastFMConnectFinish() (SettingsView, error) {
	c, _, err := a.scrobbleClient()
	if err != nil {
		return SettingsView{}, err
	}
	a.mu.Lock()
	tok := a.scrobbleToken
	a.mu.Unlock()
	if tok == "" {
		return SettingsView{}, errors.New("press Connect first")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sk, user, err := c.GetSession(ctx, tok)
	if err != nil {
		return SettingsView{}, err
	}
	a.mu.Lock()
	a.scrobbleToken = ""
	a.mu.Unlock()
	return a.editLibraries(func(st *config.Settings) error {
		st.LastFMSession, st.LastFMUser = sk, user
		return nil
	})
}

// LastFMDisconnect forgets the saved session key (the key and secret stay).
func (a *App) LastFMDisconnect() (SettingsView, error) {
	return a.editLibraries(func(st *config.Settings) error {
		st.LastFMSession, st.LastFMUser = "", ""
		return nil
	})
}

// ScrobbleSend sends the plays in the scrobbler log at root to Last.fm, in
// batches of 50. The log is not changed; archiving it is a separate, confirmed step.
func (a *App) ScrobbleSend(root string) (ScrobbleResult, error) {
	res := ScrobbleResult{Root: root}
	if !a.knownRoot(root) {
		return res, errors.New("choose one of the connected storages")
	}
	c, _, err := a.scrobbleClient()
	if err != nil {
		return res, err
	}
	if c.SessionKey == "" {
		return res, scrobble.ErrNoSession
	}
	p := filepath.Join(root, drive.ScrobblerLog)
	fi, err := os.Stat(p)
	if err != nil {
		return res, errors.New("there is no scrobbler log on this storage")
	}
	log, err := scrobble.ReadLogFile(p, time.Local)
	if err != nil {
		return res, err
	}
	res.Sent = len(log.Plays)
	if len(log.Plays) == 0 {
		return res, errors.New("the log holds no listened plays")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	br, serr := c.Scrobble(ctx, log.Plays)
	res.Accepted, res.Ignored, res.Batches = br.Accepted, br.Ignored, br.Batches
	for _, ig := range br.IgnoredPlays {
		if len(res.Why) < 5 {
			res.Why = append(res.Why, ig.Play.Artist+" - "+ig.Play.Title+": "+ig.Reason)
		}
	}
	if serr != nil {
		res.Error = serr.Error()
		return res, nil
	}
	res.CanArchive = true
	a.mu.Lock()
	if a.scrobbled == nil {
		a.scrobbled = map[string]scrobbleSent{}
	}
	a.scrobbled[strings.ToLower(filepath.Clean(root))] = scrobbleSent{fi.Size(), fi.ModTime()}
	a.mu.Unlock()
	return res, nil
}

// ScrobbleArchive renames the scrobbler log to .scrobbler-<date>.log. It is only
// allowed after ScrobbleSend sent that very file with every batch accepted, and
// the page must have asked the person to confirm.
func (a *App) ScrobbleArchive(root string) (string, error) {
	if !a.knownRoot(root) {
		return "", errors.New("choose one of the connected storages")
	}
	if err := a.writeBlocked(root); err != nil {
		return "", err
	}
	p := filepath.Join(root, drive.ScrobblerLog)
	fi, err := os.Stat(p)
	if err != nil {
		return "", errors.New("there is no scrobbler log on this storage")
	}
	a.mu.Lock()
	sent, ok := a.scrobbled[strings.ToLower(filepath.Clean(root))]
	a.mu.Unlock()
	if !ok || sent.size != fi.Size() || !sent.mod.Equal(fi.ModTime()) {
		return "", errors.New("this log has not been sent to Last.fm (or it changed since): send it first")
	}
	name := scrobble.ArchiveName(time.Now())
	if err := drive.ArchiveScrobblerLog(root, name); err != nil {
		return "", err
	}
	a.mu.Lock()
	delete(a.scrobbled, strings.ToLower(filepath.Clean(root)))
	a.mu.Unlock()
	return name, nil
}
