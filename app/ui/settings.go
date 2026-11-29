package ui

import "github.com/zanidnik-lgtm/listwright/internal/config"

// SettingsView is what the Settings screen shows. The Last.fm key is never
// sent back to the page: only whether one is saved, and its last four characters.
type SettingsView struct {
	DeviceColor   string   `json:"deviceColor"`
	DeviceModel   string   `json:"deviceModel"`
	Colours       []string `json:"colours"`
	LastFMKeySet  bool     `json:"lastfmKeySet"`
	LastFMKeyTail string   `json:"lastfmKeyTail"`
	Path          string   `json:"path"`
	// PC folders that Sync music copies from.
	LibraryFolders []LibFolder `json:"libraryFolders"`
	// OnlineLookups is the switch for lyrics and cover art lookups.
	OnlineLookups bool `json:"onlineLookups"`
}

func settingsView(a *App, st config.Settings) SettingsView {
	v := SettingsView{DeviceColor: st.DeviceColor, DeviceModel: st.DeviceModel, Colours: config.Colours, LastFMKeySet: st.LastFMKey != "", Path: a.cfg.SettingsPath(), LibraryFolders: libFolders(st), OnlineLookups: st.OnlineLookups}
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
	DeviceColor    string  `json:"deviceColor"`
	DeviceModel    string  `json:"deviceModel"`
	LastFMKey      *string `json:"lastfmKey"`
	ClearLastFMKey bool    `json:"clearLastfmKey"`
	OnlineLookups  *bool   `json:"onlineLookups"` // nil keeps the saved choice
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
		st.LastFMKey = *in.LastFMKey
	}
	if in.OnlineLookups != nil {
		st.OnlineLookups = *in.OnlineLookups
	}
	if err := a.cfg.SaveSettings(st); err != nil {
		return SettingsView{}, err
	}
	st, _ = a.cfg.LoadSettings()
	return settingsView(a, st), nil
}
