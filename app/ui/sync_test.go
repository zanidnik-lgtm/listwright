package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSyncThroughTheBindings(t *testing.T) {
	base := t.TempDir()
	player := filepath.Join(base, "player")
	lib := filepath.Join(base, "pc")
	os.MkdirAll(filepath.Join(player, "MUSIC"), 0o755)
	writeFile(t, filepath.Join(lib, "Artist", "Album", "1.mp3"))
	t.Setenv("LISTWRIGHT_CONFIG_DIR", filepath.Join(base, "cfg"))
	t.Setenv("LISTWRIGHT_DRIVE", player)

	a := New()
	var events []string
	a.Emit = func(ev string, _ ...any) { events = append(events, ev) }
	a.Storages()

	if _, err := a.SyncPlan(player, SyncIn{}); err == nil {
		t.Fatal("planned without a library folder")
	}
	if _, err := a.AddLibraryFolderPath(filepath.Join(base, "nope")); err == nil {
		t.Fatal("accepted a folder that does not exist")
	}
	sv, err := a.AddLibraryFolderPath(lib)
	if err != nil || len(sv.LibraryFolders) != 1 || !sv.LibraryFolders[0].OK {
		t.Fatalf("%+v %v", sv, err)
	}
	// Saving the colour must not drop the folders.
	if sv, err = a.SaveSettings(SettingsIn{DeviceColor: "red", DeviceModel: "auto"}); err != nil || len(sv.LibraryFolders) != 1 {
		t.Fatalf("settings save lost the library folders: %+v %v", sv, err)
	}

	if err := a.SyncStart("not-a-plan"); err == nil {
		t.Fatal("started a plan that was never reviewed")
	}
	pv, err := a.SyncPlan(player, SyncIn{})
	if err != nil || pv.New != 1 || len(pv.List) != 1 {
		t.Fatalf("%+v %v", pv, err)
	}
	if err := a.SyncStart(pv.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.SyncStart(pv.ID); err == nil {
		t.Fatal("a plan started twice")
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.SyncStatus().Phase != "done" {
		if time.Now().After(deadline) {
			t.Fatalf("never finished: %+v", a.SyncStatus())
		}
		time.Sleep(20 * time.Millisecond)
	}
	st := a.SyncStatus()
	if st.Result == nil || st.Result.Copied != 1 || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if _, err := os.Stat(filepath.Join(player, "MUSIC", "Artist", "Album", "1.mp3")); err != nil {
		t.Fatal("not copied")
	}
	if len(events) == 0 || events[len(events)-1] != "sync:done" {
		t.Fatalf("events %v", events)
	}
	if sum, _ := a.ScanLibrary(player, false); sum.Tracks != 1 {
		t.Fatalf("player not rescanned: %+v", sum)
	}
}
