package ui

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func id3Mp3(t *testing.T, p, artist, title, album string) {
	t.Helper()
	frame := func(id, text string) []byte {
		body := append([]byte{3}, text...)
		f := append([]byte(id), 0, 0, 0, 0, 0, 0)
		binary.BigEndian.PutUint32(f[4:8], uint32(len(body)))
		return append(f, body...)
	}
	frames := append(append(frame("TIT2", title), frame("TPE1", artist)...), frame("TALB", album)...)
	n := len(frames)
	hdr := []byte{'I', 'D', '3', 4, 0, 0, byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, append(append(hdr, frames...), bytes.Repeat([]byte{0xff, 0xfb, 0x90, 0}, 8)...), 0o644); err != nil {
		t.Fatal(err)
	}
}

func waitExtras(t *testing.T, a *App) ExtrasStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for a.ExtrasStatus().Phase != "done" {
		if time.Now().After(deadline) {
			t.Fatalf("never finished: %+v", a.ExtrasStatus())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return a.ExtrasStatus()
}

func TestExtrasThroughTheBindingsNeedsTheSwitchAndAKnownFolder(t *testing.T) {
	base := t.TempDir()
	lib := filepath.Join(base, "pc")
	id3Mp3(t, filepath.Join(lib, "Art", "Al", "01.mp3"), "Art", "Song", "Al")
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/api/search" {
			json.NewEncoder(w).Encode([]map[string]any{{"artistName": "Art", "trackName": "Song", "duration": 100, "syncedLyrics": "[00:01.00]la"}})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	t.Setenv("LISTWRIGHT_CONFIG_DIR", filepath.Join(base, "cfg"))
	t.Setenv("LISTWRIGHT_CACHE_DIR", filepath.Join(base, "cache"))
	t.Setenv("LISTWRIGHT_LRCLIB_URL", srv.URL)
	a := New()
	if _, err := a.ExtrasPlan(lib); err == nil {
		t.Fatal("planned a folder that is not a library folder or storage")
	}
	if _, err := a.AddLibraryFolderPath(lib); err != nil {
		t.Fatal(err)
	}
	pv, err := a.ExtrasPlan(lib)
	if err != nil || pv.LyricsNeed != 1 || pv.Online {
		t.Fatalf("%+v %v", pv, err)
	}
	if err := a.ExtrasStart(pv.ID, ExtrasRun{Lyrics: true}); err == nil {
		t.Fatal("went online with the switch off")
	}
	if hits != 0 {
		t.Fatal("the server was asked with the switch off")
	}
	on := true
	if sv, err := a.SaveSettings(SettingsIn{DeviceColor: "black", DeviceModel: "auto", OnlineLookups: &on}); err != nil || !sv.OnlineLookups {
		t.Fatalf("%+v %v", sv, err)
	}
	// Saving other settings keeps the switch.
	if sv, _ := a.SaveSettings(SettingsIn{DeviceColor: "red", DeviceModel: "auto"}); !sv.OnlineLookups {
		t.Fatal("the switch was lost by an unrelated save")
	}
	if err := a.ExtrasStart(pv.ID, ExtrasRun{Lyrics: true}); err != nil {
		t.Fatal(err)
	}
	st := waitExtras(t, a)
	if st.Result == nil || st.Result.LyricsFound != 1 || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if b, _ := os.ReadFile(filepath.Join(lib, "Art", "Al", "01.lrc")); string(b) != "[00:01.00]la\n" {
		t.Fatalf("lrc %q", b)
	}
	if err := a.ExtrasStart(pv.ID, ExtrasRun{Lyrics: true}); err == nil {
		t.Fatal("a plan ran twice")
	}
}

func TestSyncCanFetchLyricsForTheAlbumsItCopied(t *testing.T) {
	base := t.TempDir()
	player := filepath.Join(base, "player")
	lib := filepath.Join(base, "pc")
	os.MkdirAll(filepath.Join(player, "MUSIC"), 0o755)
	id3Mp3(t, filepath.Join(lib, "Art", "Al", "01.mp3"), "Art", "Song", "Al")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/search" {
			json.NewEncoder(w).Encode([]map[string]any{{"artistName": "Art", "trackName": "Song", "duration": 100, "plainLyrics": "la la"}})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	t.Setenv("LISTWRIGHT_CONFIG_DIR", filepath.Join(base, "cfg"))
	t.Setenv("LISTWRIGHT_CACHE_DIR", filepath.Join(base, "cache"))
	t.Setenv("LISTWRIGHT_LRCLIB_URL", srv.URL)
	t.Setenv("LISTWRIGHT_DRIVE", player)
	a := New()
	a.Storages()
	if _, err := a.AddLibraryFolderPath(lib); err != nil {
		t.Fatal(err)
	}
	a.PcSaveSelection([]string{"Art/Al/01.mp3"}) // tick to send: only ticked tracks are copied
	pv, err := a.SyncPlan(player, SyncIn{})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SyncStartWith(pv.ID, ExtrasRun{Lyrics: true}); err == nil {
		t.Fatal("asked for lyrics with the switch off")
	}
	on := true
	a.SaveSettings(SettingsIn{DeviceColor: "black", DeviceModel: "auto", OnlineLookups: &on})
	if err := a.SyncStartWith(pv.ID, ExtrasRun{Lyrics: true}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.SyncStatus().Phase != "done" {
		if time.Now().After(deadline) {
			t.Fatalf("never finished: %+v", a.SyncStatus())
		}
		time.Sleep(10 * time.Millisecond)
	}
	st := a.SyncStatus()
	if st.ExtrasResult == nil || st.ExtrasResult.LyricsFound != 1 || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if b, _ := os.ReadFile(filepath.Join(player, "MUSIC", "Art", "Al", "01.lrc")); string(b) != "la la\n" {
		t.Fatalf("lrc %q", b)
	}
	if _, err := os.Stat(filepath.Join(lib, "Art", "Al", "01.lrc")); err == nil {
		t.Fatal("the PC folder was written by a sync")
	}
}

func TestCoverArtThroughTheBindings(t *testing.T) {
	base := t.TempDir()
	lib := filepath.Join(base, "pc")
	id3Mp3(t, filepath.Join(lib, "Art", "Al", "01.mp3"), "Art", "Song", "Al")
	const mbid = "44444444-4444-4444-4444-444444444444"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ws/2/release":
			json.NewEncoder(w).Encode(map[string]any{"releases": []map[string]any{{"id": mbid, "score": 100,
				"artist-credit": []map[string]any{{"name": "Art", "artist": map[string]any{"name": "Art"}}}}}})
		case r.URL.Path == "/caa/release/"+mbid+"/front-500":
			w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 1})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("LISTWRIGHT_CONFIG_DIR", filepath.Join(base, "cfg"))
	t.Setenv("LISTWRIGHT_CACHE_DIR", filepath.Join(base, "cache"))
	t.Setenv("LISTWRIGHT_MUSICBRAINZ_URL", srv.URL)
	t.Setenv("LISTWRIGHT_COVERART_URL", srv.URL+"/caa")
	a := New()
	a.AddLibraryFolderPath(lib)
	on := true
	a.SaveSettings(SettingsIn{DeviceColor: "black", DeviceModel: "auto", OnlineLookups: &on})
	pv, err := a.ExtrasPlan(lib)
	if err != nil || pv.ArtNeed != 1 {
		t.Fatalf("%+v %v", pv, err)
	}
	if err := a.ExtrasStart(pv.ID, ExtrasRun{}); err == nil {
		t.Fatal("started with nothing chosen")
	}
	if err := a.ExtrasStart(pv.ID, ExtrasRun{Cover: true}); err != nil {
		t.Fatal(err)
	}
	st := waitExtras(t, a)
	if st.Result == nil || st.Result.ArtFound != 1 || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if _, err := os.Stat(filepath.Join(lib, "Art", "Al", "cover.jpg")); err != nil {
		t.Fatal("no cover.jpg")
	}
}
