package mods

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCatalogHoldsTheClaimsVerbatim(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Mods) != 3 || c.Firmware.Latest != "1.02" || !strings.Contains(c.Firmware.Warning, "can't be reverted") {
		t.Fatalf("%+v", c)
	}
	byID := map[string]Mod{}
	for _, m := range c.Mods {
		byID[m.ID] = m
		if m.Name == "" || m.Author == "" || m.Link == "" || m.What == "" || len(m.Good) == 0 || len(m.Bad) == 0 {
			t.Errorf("incomplete card: %+v", m)
		}
	}
	if len(byID["wampy"].Good) != 7 || len(byID["wampy"].Bad) != 6 || byID["wampy"].Bad[3] != "a bad font or oversized skin can crash it" {
		t.Errorf("wampy lines: %+v", byID["wampy"])
	}
	if len(byID["walkman-one"].Good) != 4 || len(byID["walkman-one"].Bad) != 4 || byID["walkman-one"].Detect.Kind != "none" {
		t.Errorf("walkman one: %+v", byID["walkman-one"])
	}
	if len(byID["scrobbler"].Good) != 3 || len(byID["scrobbler"].Bad) != 2 {
		t.Errorf("scrobbler: %+v", byID["scrobbler"])
	}
	if !strings.Contains(c.Note, "never downloads, ships or runs any installer, UPG or flasher") {
		t.Error("the never-install note is missing")
	}
}

func TestCheckDetectsByFolderAndFile(t *testing.T) {
	c, _ := Load()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "WAMPY"), 0o755)
	os.WriteFile(filepath.Join(root, ".scrobbler.log"), []byte("x"), 0o644)
	got := map[string]Status{}
	for _, s := range Check(c, []string{root}) {
		got[s.ID] = s
	}
	if got["wampy"].State != Installed || got["scrobbler"].State != Installed || got["walkman-one"].State != CannotTell {
		t.Fatalf("%+v", got)
	}
	empty := map[string]Status{}
	for _, s := range Check(c, []string{t.TempDir()}) {
		empty[s.ID] = s
	}
	if empty["wampy"].State != NotDetected || empty["scrobbler"].State != NotDetected {
		t.Fatalf("%+v", empty)
	}
}

func TestBackupWampyOnlyReadsThePlayer(t *testing.T) {
	root, dest := t.TempDir(), t.TempDir()
	w := filepath.Join(root, "wampy")
	os.MkdirAll(filepath.Join(w, "bookmarks"), 0o755)
	os.MkdirAll(filepath.Join(w, "skins", "Cassette"), 0o755)
	os.MkdirAll(filepath.Join(w, "skins", "Winamp Classic"), 0o755)
	os.WriteFile(filepath.Join(w, "config.ini"), []byte("[main]\r\nfont=x\r\n"), 0o644)
	os.WriteFile(filepath.Join(w, "bookmarks", "a.bm"), []byte("1"), 0o644)
	os.WriteFile(filepath.Join(w, "skins", "Cassette", "big.bin"), []byte("skin data"), 0o644)
	out, err := BackupWampy(root, dest, time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "config.ini")); !strings.Contains(string(b), "font=x") {
		t.Fatal("config.ini not copied")
	}
	if _, err := os.Stat(filepath.Join(out, "bookmarks", "a.bm")); err != nil {
		t.Fatal(err)
	}
	sk, _ := os.ReadFile(filepath.Join(out, "skins.txt"))
	if !strings.Contains(string(sk), "Cassette") || !strings.Contains(string(sk), "Winamp Classic") {
		t.Fatalf("skins.txt: %q", sk)
	}
	if _, err := os.Stat(filepath.Join(out, "skins", "Cassette")); err == nil {
		t.Fatal("skins were copied, only their names should be")
	}
	if _, err := BackupWampy(root, filepath.Join(root, "backups"), time.Now()); err == nil {
		t.Fatal("a backup folder on the player was accepted")
	}
	if _, err := BackupWampy(t.TempDir(), dest, time.Now()); err == nil {
		t.Fatal("backed up a storage without wampy")
	}
}
