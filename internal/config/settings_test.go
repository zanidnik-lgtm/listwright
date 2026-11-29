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
