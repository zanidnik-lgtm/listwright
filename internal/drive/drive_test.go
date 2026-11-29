package drive

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteRefusesForeignFilesAndCleanRemovesOnlyOwn(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "MUSIC"), 0o755)
	foreign := filepath.Join(root, "MUSIC", "Mine.m3u")
	os.WriteFile(foreign, []byte("x"), 0o644)

	d, _ := Open(root)
	if err := d.Write("MUSIC/Mine.m3u", []byte("y"), false); err == nil {
		t.Fatal("overwrote a playlist listwright did not write")
	}
	if err := d.Write("MUSIC/Jazz.m3u8", []byte("a"), false); err != nil {
		t.Fatal(err)
	}
	// Reopen: ownership survives through the manifest, original case kept.
	d, _ = Open(root)
	if !d.Owns("music/jazz.M3U8") {
		t.Fatal("manifest lost ownership")
	}
	if err := d.Write("MUSIC/Jazz.m3u8", []byte("b"), false); err != nil {
		t.Fatalf("could not rewrite own file: %v", err)
	}
	removed, err := d.Clean()
	if err != nil || len(removed) != 1 || removed[0] != "MUSIC/Jazz.m3u8" {
		t.Fatalf("Clean = %v, %v", removed, err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatal("Clean removed a foreign file")
	}
}
