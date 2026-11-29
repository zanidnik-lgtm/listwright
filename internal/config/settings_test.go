package config

import (
	"os"
	"strings"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/m3u"
	"github.com/zanidnik-lgtm/listwright/internal/rules"
)

func TestSettingsDefaultsAndRoundTrip(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	st, err := s.LoadSettings()
	if err != nil || st.DeviceColor != "black" || st.DeviceModel != "auto" || st.LastFMKey != "" {
		t.Fatalf("defaults = %+v, %v", st, err)
	}
	if err := s.SaveSettings(Settings{DeviceColor: "blue", DeviceModel: "zx", LastFMKey: "  abc123  "}); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadSettings()
	if err != nil || got.DeviceColor != "blue" || got.DeviceModel != "zx" || got.LastFMKey != "abc123" {
		t.Fatalf("round trip = %+v, %v", got, err)
	}
}

func TestSettingsRejectBadValues(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for _, bad := range []Settings{
		{DeviceColor: "pink"},
		{DeviceModel: "walkman"},
		{LastFMKey: "abc&method=x"},
		{LastFMKey: "a b"},
	} {
		if err := s.SaveSettings(bad); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
}

func TestSettingsStayOutOfRulesFile(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.SaveSettings(Settings{LastFMKey: "secretkey"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(&rules.File{Playlists: []rules.Rule{{Name: "A"}}}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(s.RulesPath())
	if strings.Contains(string(data), "secretkey") || strings.Contains(string(data), "lastfm") {
		t.Fatalf("rules.json holds settings:\n%s", data)
	}
}

func TestSetPlaylistsKeepsStyleAndDir(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	style := m3u.Style{Ext: ".m3u", Backslash: true}
	if err := s.SetStyle(style, "Lists"); err != nil {
		t.Fatal(err)
	}
	// A window that loaded its rules before the probe ran saves them without a style.
	if err := s.SetPlaylists([]rules.Rule{{Name: "Jazz"}}); err != nil {
		t.Fatal(err)
	}
	f, err := s.Load()
	if err != nil || f.Style == nil || f.Style.Ext != ".m3u" || !f.Style.Backslash || f.Dir != "Lists" || len(f.Playlists) != 1 {
		t.Fatalf("after SetPlaylists: %+v, %v", f, err)
	}
}

func TestOnboardedMigration(t *testing.T) {
	cases := []struct {
		name, json string
		want       bool
	}{
		{"no field, library folder", `{"deviceColor":"black","deviceModel":"auto","libraryFolders":["D:/Music"]}`, true},
		{"no field, key", `{"deviceColor":"black","deviceModel":"auto","lastfmKey":"abc123"}`, true},
		{"no field, nothing set", `{"deviceColor":"blue","deviceModel":"auto"}`, false},
		{"no field, only online switch", `{"deviceColor":"black","deviceModel":"auto","onlineLookups":true}`, false},
		{"explicit false wins", `{"onboarded":false,"libraryFolders":["D:/Music"]}`, false},
		{"explicit true", `{"onboarded":true}`, true},
	}
	for _, c := range cases {
		s := Store{Dir: t.TempDir()}
		if err := os.WriteFile(s.SettingsPath(), []byte(c.json), 0o600); err != nil {
			t.Fatal(err)
		}
		st, err := s.LoadSettings()
		if err != nil || st.Onboarded != c.want {
			t.Errorf("%s: onboarded=%v err=%v, want %v", c.name, st.Onboarded, err, c.want)
		}
		if !st.SyncArt || st.SyncRemove {
			t.Errorf("%s: sync defaults = art %v remove %v, want art on, remove off", c.name, st.SyncArt, st.SyncRemove)
		}
	}
	// No file at all: the wizard runs.
	if st, err := (Store{Dir: t.TempDir()}).LoadSettings(); err != nil || st.Onboarded {
		t.Errorf("missing file: %+v %v", st, err)
	}
	// Once saved, the answer sticks.
	s := Store{Dir: t.TempDir()}
	st, _ := s.LoadSettings()
	st.Onboarded = true
	if err := s.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.LoadSettings(); !got.Onboarded {
		t.Error("onboarded did not persist")
	}
}
