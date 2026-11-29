package ui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTestLastFMKeyUsesTheTypedKeyAndTheFakeServer(t *testing.T) {
	var hits int32
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		gotKey = r.URL.Query().Get("api_key")
		if gotKey != "goodkey" {
			w.Write([]byte(`{"error":10,"message":"Invalid API key"}`))
			return
		}
		w.Write([]byte(`{"artist":{"name":"Radiohead"}}`))
	}))
	defer srv.Close()
	t.Setenv("LISTWRIGHT_CONFIG_DIR", filepath.Join(t.TempDir(), "cfg"))
	t.Setenv("LISTWRIGHT_LASTFM_URL", srv.URL+"/")
	t.Setenv("LISTWRIGHT_CACHE_DIR", t.TempDir())
	a := New()

	if r := a.TestLastFMKey("  goodkey "); !r.OK || atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("good key: %+v hits %d", r, hits)
	}
	if r := a.TestLastFMKey("badkey"); r.OK || strings.Contains(r.Message, "badkey") || r.Message == "" {
		t.Fatalf("bad key: %+v", r)
	}
	if r := a.TestLastFMKey(""); r.OK { // nothing typed, nothing saved
		t.Fatalf("empty key passed: %+v", r)
	}
	if atomic.LoadInt32(&hits) != 2 {
		t.Fatalf("an empty key must not reach the network: %d hits", hits)
	}
}

func TestSaveSettingsWritesWizardFields(t *testing.T) {
	t.Setenv("LISTWRIGHT_CONFIG_DIR", filepath.Join(t.TempDir(), "cfg"))
	a := New()
	sv, err := a.Settings()
	if err != nil || sv.Onboarded || !sv.SyncArt || sv.SyncRemove {
		t.Fatalf("first run: %+v %v", sv, err)
	}
	yes, no := true, false
	sv, err = a.SaveSettings(SettingsIn{DeviceColor: "black", DeviceModel: "auto", Onboarded: &yes, SyncArt: &no, SyncRemove: &yes})
	if err != nil || !sv.Onboarded || sv.SyncArt || !sv.SyncRemove {
		t.Fatalf("saved: %+v %v", sv, err)
	}
	// A save that names none of them keeps them.
	sv, err = a.SaveSettings(SettingsIn{DeviceColor: "red", DeviceModel: "auto"})
	if err != nil || !sv.Onboarded || sv.SyncArt || !sv.SyncRemove {
		t.Fatalf("kept: %+v %v", sv, err)
	}
}
