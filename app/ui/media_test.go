package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("not really audio"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The page can ask the backend to scan any folder; that must not make the
// folder's audio readable through /media.
func TestPreviewOnlyServesDetectedStorages(t *testing.T) {
	base := t.TempDir()
	player := filepath.Join(base, "player")
	other := filepath.Join(base, "other")
	writeFile(t, filepath.Join(player, "MUSIC", "A", "1.mp3"))
	writeFile(t, filepath.Join(other, "private", "secret.mp3"))
	t.Setenv("LISTWRIGHT_CONFIG_DIR", filepath.Join(base, "cfg"))
	t.Setenv("LISTWRIGHT_DRIVE", player)

	a := New()
	if _, err := a.MediaURL(player, "MUSIC/A/1.mp3"); err == nil {
		t.Fatal("served a root before Storages listed it")
	}
	ss := a.Storages()
	found := false
	for _, s := range ss {
		found = found || filepath.Clean(s.Root) == filepath.Clean(player)
	}
	if !found {
		t.Fatalf("test drive not listed: %+v", ss)
	}
	if _, err := a.MediaURL(player, "MUSIC/A/1.mp3"); err != nil {
		t.Fatalf("a detected storage should preview: %v", err)
	}

	// Scanning an arbitrary folder does not open it up.
	if _, err := a.ScanLibrary(other, false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.MediaURL(other, "private/secret.mp3"); err == nil {
		t.Fatal("an arbitrary scanned folder became readable through /media")
	}
	if _, err := a.MediaURL(base, "other/private/secret.mp3"); err == nil {
		t.Fatal("the parent of a storage became readable through /media")
	}
	if _, err := a.MediaURL(player, "../other/private/secret.mp3"); err == nil {
		t.Fatal("path traversal out of a storage was accepted")
	}
}
