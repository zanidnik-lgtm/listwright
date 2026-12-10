package ui

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestUntickMapsPlayerPathsToSelectionPaths(t *testing.T) {
	sel := []string{"A/1.mp3", "B/2.mp3", "C/3.mp3"}
	got, n := untick(sel, "MUSIC", []string{"MUSIC/a/1.MP3", "Podcasts/ep.mp3", "MUSIC/C/3.mp3"})
	if n != 2 || !reflect.DeepEqual(got, []string{"B/2.mp3"}) {
		t.Fatalf("%v %d", got, n)
	}
}

func TestLibraryPageSelectionAndDeleteThroughTheBindings(t *testing.T) {
	base := t.TempDir()
	player := filepath.Join(base, "player")
	lib := filepath.Join(base, "pc")
	os.MkdirAll(filepath.Join(player, "MUSIC"), 0o755)
	writeFile(t, filepath.Join(lib, "A", "1.mp3"))
	writeFile(t, filepath.Join(lib, "A", "2.mp3"))
	writeFile(t, filepath.Join(player, "MUSIC", "A", "1.mp3")) // already on the player (put there by hand)
	writeFile(t, filepath.Join(player, "MUSIC", "Sony", "pre.mp3"))
	t.Setenv("LISTWRIGHT_CONFIG_DIR", filepath.Join(base, "cfg"))
	t.Setenv("LISTWRIGHT_DRIVE", player)
	a := New()
	a.Storages()
	if _, err := a.AddLibraryFolderPath(lib); err != nil {
		t.Fatal(err)
	}

	v, err := a.PcLibrary(player, false)
	if err != nil || len(v.Tracks) != 2 || !v.Seeded {
		t.Fatalf("%+v %v", v, err)
	}
	for _, r := range v.Tracks {
		if r.Selected != (r.Rel == "A/1.mp3") || r.OnPlayer != (r.Rel == "A/1.mp3") {
			t.Fatalf("first run must tick what is on the player: %+v", r)
		}
	}
	v, _ = a.PcLibrary(player, false)
	if v.Seeded {
		t.Fatal("seeded twice")
	}
	if err := a.PcSaveSelection([]string{"A/1.mp3", "A/2.mp3"}); err != nil {
		t.Fatal(err)
	}

	// Delete a track Listwright did not copy, and a non-audio path is refused.
	pv, err := a.DeletePreview(player, []string{"MUSIC/A/1.mp3", "MUSIC/Sony/pre.mp3"})
	if err != nil || len(pv.Files) != 2 || pv.Foreign != 2 || pv.Untick != 1 {
		t.Fatalf("%+v %v", pv, err)
	}
	if _, err := a.DeletePreview(player, []string{"../x.mp3"}); err == nil {
		t.Fatal("a path the scan does not list was accepted")
	}
	out, err := a.DeleteFromPlayer(player, []string{"MUSIC/A/1.mp3", "MUSIC/Sony/pre.mp3"})
	if err != nil || len(out.Deleted) != 2 || out.Unticked != 1 || out.RemovedFolders != 2 {
		t.Fatalf("%+v %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(player, "MUSIC")); err != nil {
		t.Fatal("the music folder was removed")
	}
	v, _ = a.PcLibrary(player, false)
	for _, r := range v.Tracks {
		if r.Selected != (r.Rel == "A/2.mp3") {
			t.Fatalf("the deleted track must be unticked so it does not come back: %+v", r)
		}
	}
	rows, err := a.PlayerLibrary(player, true)
	if err != nil || len(rows) != 0 {
		t.Fatalf("%v %v", rows, err)
	}
}
