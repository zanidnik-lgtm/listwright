package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModsPageAndBackup(t *testing.T) {
	base := t.TempDir()
	player := filepath.Join(base, "player")
	os.MkdirAll(filepath.Join(player, "MUSIC"), 0o755)
	os.MkdirAll(filepath.Join(player, "wampy"), 0o755)
	os.WriteFile(filepath.Join(player, "wampy", "config.ini"), []byte("a=b"), 0o644)
	t.Setenv("LISTWRIGHT_CONFIG_DIR", filepath.Join(base, "cfg"))
	t.Setenv("LISTWRIGHT_DRIVE", player)
	a := New()
	a.Storages()
	v, err := a.Mods()
	if err != nil || len(v.Mods) != 3 || v.Mods[0].State != "installed" {
		t.Fatalf("%+v %v", v, err)
	}
	dest := filepath.Join(base, "backup")
	os.MkdirAll(dest, 0o755)
	a.PickBackupDir = func() (string, error) { return dest, nil }
	if _, err := a.ModsBackupWampy(filepath.Join(base, "elsewhere")); err == nil {
		t.Fatal("backed up an unknown folder")
	}
	out, err := a.ModsBackupWampy(player)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "config.ini")); err != nil {
		t.Fatal(err)
	}
}
