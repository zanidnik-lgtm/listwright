package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const testLog = "#AUDIOSCROBBLER/1.1\n#TZ/UTC\n#CLIENT/test\n" +
	"A\tAl\tOne\t1\t200\tL\t1700000000\t\n" +
	"A\tAl\tTwo\t2\t200\tS\t1700000300\t\n" +
	"B\tBl\tThree\t1\t180\tL\t1700000600\t\n"

func fakeLastFM(t *testing.T, failScrobble *atomic.Bool, calls *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		calls.Add(1)
		switch r.Form.Get("method") {
		case "auth.getToken":
			json.NewEncoder(w).Encode(map[string]any{"token": "tok123"}) // example test value, not a real credential
		case "auth.getSession":
			if r.Form.Get("token") != "tok123" { // example test value, not a real credential
				w.WriteHeader(403)
				json.NewEncoder(w).Encode(map[string]any{"error": 4, "message": "bad token"}) // example test value, not a real credential
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"name": "listener", "key": "sk-xyz"}}) // example test value, not a real credential
		case "track.scrobble":
			if failScrobble.Load() {
				json.NewEncoder(w).Encode(map[string]any{"error": 11, "message": "service offline"})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"scrobbles": map[string]any{"@attr": map[string]any{"accepted": 2, "ignored": 0}, "scrobble": []any{}}})
		default:
			w.WriteHeader(400)
		}
	}))
}

func TestScrobbleUploadAndArchiveThroughTheBindings(t *testing.T) {
	base := t.TempDir()
	player := filepath.Join(base, "player")
	os.MkdirAll(filepath.Join(player, "MUSIC"), 0o755)
	logPath := filepath.Join(player, ".scrobbler.log")
	os.WriteFile(logPath, []byte(testLog), 0o644)
	var fail atomic.Bool
	var calls atomic.Int32
	srv := fakeLastFM(t, &fail, &calls)
	defer srv.Close()
	t.Setenv("LISTWRIGHT_CONFIG_DIR", filepath.Join(base, "cfg"))
	t.Setenv("LISTWRIGHT_DRIVE", player)
	t.Setenv("LISTWRIGHT_LASTFM_URL", srv.URL+"/2.0/")
	t.Setenv("LISTWRIGHT_LASTFM_AUTH_URL", srv.URL+"/auth/")
	a := New()
	var opened string
	a.OpenURL = func(u string) { opened = u }
	a.Storages()

	logs := a.ScrobbleLogs()
	if len(logs) != 1 || logs[0].Plays != 2 || logs[0].Skipped != 1 || logs[0].Connected {
		t.Fatalf("%+v", logs)
	}
	if _, err := a.ScrobbleSend(player); err == nil {
		t.Fatal("sent without a key, secret or session")
	}
	k, s := "KEY", "SECRET"                                                                                           // example test value, not a real credential
	sv, err := a.SaveSettings(SettingsIn{DeviceColor: "black", DeviceModel: "auto", LastFMKey: &k, LastFMSecret: &s}) // example test value, not a real credential
	if err != nil || !sv.LastFMSecretSet || sv.LastFMConnected {
		t.Fatalf("%+v %v", sv, err)
	}
	if b, _ := json.Marshal(sv); strings.Contains(string(b), "SECRET") {
		t.Fatal("the secret reached the page")
	}
	if err := a.LastFMConnectStart(); err != nil || !strings.HasPrefix(opened, srv.URL+"/auth/") || !strings.Contains(opened, "token=tok123") {
		t.Fatalf("opened %q err %v", opened, err)
	}
	sv, err = a.LastFMConnectFinish()
	if err != nil || !sv.LastFMConnected || sv.LastFMUser != "listener" {
		t.Fatalf("%+v %v", sv, err)
	}
	if _, err := a.ScrobbleArchive(player); err == nil {
		t.Fatal("archived a log that was never sent")
	}

	fail.Store(true)
	res, err := a.ScrobbleSend(player)
	if err != nil || res.Error == "" || res.CanArchive {
		t.Fatalf("a failed upload must not offer the archive: %+v %v", res, err)
	}
	if _, err := a.ScrobbleArchive(player); err == nil {
		t.Fatal("archived after a failed upload")
	}
	fail.Store(false)
	res, err = a.ScrobbleSend(player)
	if err != nil || res.Error != "" || !res.CanArchive || res.Accepted != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	if b, _ := os.ReadFile(logPath); string(b) != testLog {
		t.Fatal("sending changed the log")
	}
	name, err := a.ScrobbleArchive(player)
	if err != nil || !strings.HasPrefix(name, ".scrobbler-") {
		t.Fatalf("%q %v", name, err)
	}
	if _, err := os.Stat(filepath.Join(player, name)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(logPath); err == nil {
		t.Fatal("the log was not renamed")
	}
}
