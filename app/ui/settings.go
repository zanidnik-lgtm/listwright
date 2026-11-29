package ui

import (
	"context"
	"strings"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/config"
)

// SettingsView is what the Settings screen shows. The Last.fm key is never
// sent back to the page: only whether one is saved, and its last four characters.
type SettingsView struct {
	DeviceColor   string   `json:"deviceColor"`
	DeviceModel   string   `json:"deviceModel"`
	Colours       []string `json:"colours"`
	LastFMKeySet  bool     `json:"lastfmKeySet"`
	LastFMKeyTail string   `json:"lastfmKeyTail"`
	// The shared secret and session key are never sent to the page: only whether
	// they are saved, and the Last.fm user name of the session.
	LastFMSecretSet bool   `json:"lastfmSecretSet"`
	LastFMConnected bool   `json:"lastfmConnected"`
	LastFMUser      string `json:"lastfmUser"`
	// PC folders that Sync music copies from.
	LibraryFolders []LibFolder `json:"libraryFolders"`
	// OnlineLookups is the switch for lyrics and cover art lookups.
	OnlineLookups bool `json:"onlineLookups"`
	// Onboarded is false until the first-run wizard is finished or skipped.
	Onboarded bool `json:"onboarded"`
	// SyncRemove and SyncArt are the starting choices on the Sync music screen.
	SyncRemove bool `json:"syncRemove"`
	SyncArt    bool `json:"syncArt"`
	// EmbedArt puts the album cover inside the copies Sync music makes.
	EmbedArt bool `json:"embedArt"`
}

func settingsView(a *App, st config.Settings) SettingsView {
	v := SettingsView{DeviceColor: st.DeviceColor, DeviceModel: st.DeviceModel, Colours: config.Colours, LastFMKeySet: st.LastFMKey != "", LibraryFolders: libFolders(st), OnlineLookups: st.OnlineLookups, Onboarded: st.Onboarded, SyncRemove: st.SyncRemove, SyncArt: st.SyncArt, EmbedArt: st.EmbedArt,
		LastFMSecretSet: st.LastFMSecret != "", LastFMConnected: st.LastFMSession != "", LastFMUser: st.LastFMUser}
	if n := len(st.LastFMKey); n > 4 {
		v.LastFMKeyTail = st.LastFMKey[n-4:]
	}
	return v
}

// Settings returns the saved preferences.
func (a *App) Settings() (SettingsView, error) {
	st, err := a.cfg.LoadSettings()
	if err != nil {
		return SettingsView{}, err
	}
	return settingsView(a, st), nil
}

// SettingsIn is a change to the preferences. A nil LastFMKey keeps the saved key.
type SettingsIn struct {
	DeviceColor       string  `json:"deviceColor"`
	DeviceModel       string  `json:"deviceModel"`
	LastFMKey         *string `json:"lastfmKey"`
	ClearLastFMKey    bool    `json:"clearLastfmKey"`
	LastFMSecret      *string `json:"lastfmSecret"` // nil keeps the saved secret
	ClearLastFMSecret bool    `json:"clearLastfmSecret"`
	OnlineLookups     *bool   `json:"onlineLookups"` // nil keeps the saved choice
	Onboarded         *bool   `json:"onboarded"`     // nil keeps the saved choice
	SyncRemove        *bool   `json:"syncRemove"`    // nil keeps the saved choice
	SyncArt           *bool   `json:"syncArt"`       // nil keeps the saved choice
	EmbedArt          *bool   `json:"embedArt"`      // nil keeps the saved choice
}

// SaveSettings validates and saves the preferences.
func (a *App) SaveSettings(in SettingsIn) (SettingsView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := a.cfg.LoadSettings()
	if err != nil {
		st = config.DefaultSettings() // an unreadable file is replaced by what the person now saves
	}
	st.DeviceColor, st.DeviceModel = in.DeviceColor, in.DeviceModel
	if in.ClearLastFMKey {
		st.LastFMKey = ""
	} else if in.LastFMKey != nil {
		if *in.LastFMKey != st.LastFMKey {
			st.LastFMSession, st.LastFMUser = "", "" // a session belongs to the key it was made with
		}
		st.LastFMKey = *in.LastFMKey
	}
	if in.ClearLastFMSecret {
		st.LastFMSecret, st.LastFMSession, st.LastFMUser = "", "", ""
	} else if in.LastFMSecret != nil && *in.LastFMSecret != st.LastFMSecret {
		st.LastFMSecret = *in.LastFMSecret
		st.LastFMSession, st.LastFMUser = "", "" // a session belongs to the key and secret it was made with
	}
	if st.LastFMKey == "" || in.ClearLastFMKey {
		st.LastFMSession, st.LastFMUser = "", ""
	}
	if in.OnlineLookups != nil {
		st.OnlineLookups = *in.OnlineLookups
	}
	if in.Onboarded != nil {
		st.Onboarded = *in.Onboarded
	}
	if in.SyncRemove != nil {
		st.SyncRemove = *in.SyncRemove
	}
	if in.SyncArt != nil {
		st.SyncArt = *in.SyncArt
	}
	if in.EmbedArt != nil {
		st.EmbedArt = *in.EmbedArt
	}
	if err := a.cfg.SaveSettings(st); err != nil {
		return SettingsView{}, err
	}
	st, _ = a.cfg.LoadSettings()
	return settingsView(a, st), nil
}

// KeyTest is the answer to "Test key".
type KeyTest struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// TestLastFMKey makes one real request to Last.fm with key (the one typed in
// the page; when empty, the saved one) and says whether it is accepted. It is
// only ever called by the Test key button.
func (a *App) TestLastFMKey(key string) KeyTest {
	c, err := a.lastfmClient()
	if err != nil {
		return KeyTest{Message: err.Error()}
	}
	if k := strings.TrimSpace(key); k != "" {
		c.Key = k
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := c.Check(ctx); err != nil {
		return KeyTest{Message: err.Error()}
	}
	return KeyTest{OK: true, Message: "Last.fm accepted this key."}
}
