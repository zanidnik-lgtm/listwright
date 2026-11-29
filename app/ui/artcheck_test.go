package ui

import (
	"path/filepath"
	"testing"
)

func TestArtCheckOnlyReadsKnownFolders(t *testing.T) {
	base := t.TempDir()
	lib := filepath.Join(base, "pc")
	id3Mp3(t, filepath.Join(lib, "Art", "Al", "01.mp3"), "Art", "Song", "Al")
	t.Setenv("LISTWRIGHT_CONFIG_DIR", filepath.Join(base, "cfg"))
	a := New()
	if _, err := a.ArtCheck(lib, true); err == nil {
		t.Fatal("checked a folder that is not a library folder or storage")
	}
	if _, err := a.AddLibraryFolderPath(lib); err != nil {
		t.Fatal(err)
	}
	r, err := a.ArtCheck(lib, true)
	if err != nil || r.Tracks != 1 || r.NoArtN != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}
