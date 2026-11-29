package drive

import (
	"encoding/json"
	"errors"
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

func TestRemoveOnlyOwnFile(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "MUSIC"), 0o755)
	foreign := filepath.Join(root, "MUSIC", "Mine.m3u")
	os.WriteFile(foreign, []byte("x"), 0o644)

	d, _ := Open(root)
	if err := d.Remove("MUSIC/Mine.m3u"); err == nil {
		t.Fatal("removed a foreign file")
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatal("foreign file is gone")
	}
	d.Write("MUSIC/A.m3u8", []byte("a"), false)
	d.Write("MUSIC/B.m3u8", []byte("b"), false)
	if err := d.Remove("music/a.M3U8"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "MUSIC", "A.m3u8")); err == nil {
		t.Fatal("A.m3u8 still there")
	}
	d, _ = Open(root)
	if d.Owns("MUSIC/A.m3u8") || !d.Owns("MUSIC/B.m3u8") {
		t.Fatal("manifest not updated correctly")
	}
}

func TestManifestWithoutMusicStillLoads(t *testing.T) {
	root := t.TempDir()
	old := `{"files": ["MUSIC/Jazz.m3u8"]}`
	os.WriteFile(filepath.Join(root, ManifestName), []byte(old), 0o644)
	d, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Owns("MUSIC/Jazz.m3u8") || len(d.MusicEntries()) != 0 {
		t.Fatal("old manifest misread")
	}
	// Saving a playlist keeps the format readable by a version that does not know "music".
	if err := d.Write("MUSIC/B.m3u8", []byte("b"), false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(root, ManifestName))
	var generic map[string]any
	if err := json.Unmarshal(data, &generic); err != nil {
		t.Fatal(err)
	}
	if _, has := generic["music"]; has {
		t.Fatal("an empty music list should not appear in the manifest")
	}
}

func TestMusicRecordsSurviveAndPlaylistWritesKeepThem(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "MUSIC", "A"), 0o755)
	f := filepath.Join(root, "MUSIC", "A", "1.mp3")
	os.WriteFile(f, []byte("x"), 0o644)

	d, _ := Open(root)
	if err := d.RecordMusic(MusicEntry{Path: "MUSIC/A/1.mp3", Size: 1, MTime: 42, Kind: "audio", From: `D:\Music`}); err != nil {
		t.Fatal(err)
	}
	if err := d.Flush(); err != nil {
		t.Fatal(err)
	}
	// A playlist written later (even by a fresh Drive) must not drop the music records.
	d2, _ := Open(root)
	if err := d2.Write("MUSIC/P.m3u8", []byte("p"), false); err != nil {
		t.Fatal(err)
	}
	d3, _ := Open(root)
	e, ok := d3.Music("music/a/1.MP3")
	if !ok || e.Size != 1 || e.MTime != 42 || e.From != `D:\Music` || e.Path != "MUSIC/A/1.mp3" {
		t.Fatalf("record lost or changed: %+v %v", e, ok)
	}
	if d3.Owns("MUSIC/A/1.mp3") {
		t.Fatal("a copied music file must not count as a written playlist")
	}
	// Clean removes playlists only, never music.
	if _, err := d3.Clean(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatal("Clean removed a music file")
	}
	d4, _ := Open(root)
	if _, ok := d4.Music("MUSIC/A/1.mp3"); !ok {
		t.Fatal("Clean dropped the music record")
	}
}

func TestRemoveMusicOnlyTouchesRecordedFiles(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "MUSIC"), 0o755)
	mine := filepath.Join(root, "MUSIC", "mine.mp3")
	byHand := filepath.Join(root, "MUSIC", "byhand.mp3")
	os.WriteFile(mine, []byte("m"), 0o644)
	os.WriteFile(byHand, []byte("h"), 0o644)
	d, _ := Open(root)
	d.RecordMusic(MusicEntry{Path: "MUSIC/mine.mp3", Size: 1})
	if err := d.RemoveMusic("MUSIC/byhand.mp3"); err == nil {
		t.Fatal("removed a file that was never recorded")
	}
	if _, err := os.Stat(byHand); err != nil {
		t.Fatal("file put there by hand is gone")
	}
	if err := d.RemoveMusic("MUSIC/MINE.mp3"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mine); err == nil {
		t.Fatal("recorded file still there")
	}
	if err := d.RemoveMusic("MUSIC/mine.mp3"); err == nil {
		t.Fatal("record should be gone")
	}
}

func TestMusicPathsOutsideTheDriveAreRefused(t *testing.T) {
	root := t.TempDir()
	d, _ := Open(root)
	for _, p := range []string{"../x.mp3", "MUSIC/../../x.mp3", "/abs.mp3", `C:\x.mp3`, "MUSIC/a:b.mp3", "", "MUSIC//a.mp3", "MUSIC/.. /a.mp3", "DCIM/x.jpg", "MUSIC", "Other/MUSIC/a.mp3"} {
		if err := d.RecordMusic(MusicEntry{Path: p}); err == nil {
			t.Errorf("recorded %q", p)
		}
	}
	// A hand-edited manifest with such a path is ignored on load, and cannot make us delete anything.
	outside := filepath.Join(filepath.Dir(root), "victim.mp3")
	os.WriteFile(outside, []byte("v"), 0o644)
	defer os.Remove(outside)
	bad := `{"files":[],"music":[{"path":"../victim.mp3","size":1}]}`
	os.WriteFile(filepath.Join(root, ManifestName), []byte(bad), 0o644)
	d, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	// ... nor can an entry outside MUSIC/ (a hand-edited manifest) make us delete a photo.
	os.MkdirAll(filepath.Join(root, "DCIM"), 0o755)
	photo := filepath.Join(root, "DCIM", "x.jpg")
	os.WriteFile(photo, []byte("p"), 0o644)
	os.WriteFile(filepath.Join(root, ManifestName), []byte(`{"files":[],"music":[{"path":"DCIM/x.jpg","size":1}]}`), 0o644)
	d, _ = Open(root)
	if err := d.RemoveMusic("DCIM/x.jpg"); err == nil {
		t.Fatal("removed a file outside MUSIC/")
	}
	if _, err := os.Stat(photo); err != nil {
		t.Fatal("a file outside MUSIC/ was deleted")
	}
	if err := d.RemoveMusic("../victim.mp3"); err == nil {
		t.Fatal("removal outside the drive was allowed")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("file outside the drive was deleted")
	}
}

func TestFetchedFilesAreAddedNeverOverwrittenUnlessOurs(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "Album"), 0o755)
	mine := filepath.Join(root, "Album", "01.lrc")
	os.WriteFile(mine, []byte("the user's own"), 0o644)

	d, _ := Open(root)
	if err := d.WriteFetched("Album/01.lrc", []byte("downloaded"), "lyrics", "lrclib"); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("overwrote a file Listwright did not write: %v", err)
	}
	if b, _ := os.ReadFile(mine); string(b) != "the user's own" {
		t.Fatalf("file changed: %q", b)
	}
	if err := d.WriteFetched("Album/02.lrc", []byte("a"), "lyrics", "lrclib"); err != nil {
		t.Fatal(err)
	}
	if err := d.Flush(); err != nil {
		t.Fatal(err)
	}
	// The record survives a reopen, so a later run may replace its own file but not the user's.
	d, _ = Open(root)
	if e, ok := d.Fetched("album/02.LRC"); !ok || e.Kind != "lyrics" || e.Source != "lrclib" || e.Size != 1 {
		t.Fatalf("record lost: %+v %v", e, ok)
	}
	if err := d.WriteFetched("Album/02.lrc", []byte("bb"), "lyrics", "lrclib"); err != nil {
		t.Fatalf("could not replace own file: %v", err)
	}
	if err := d.WriteFetched("Album/01.lrc", []byte("x"), "lyrics", "lrclib"); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("still refuses the user's file: %v", err)
	}
	for _, bad := range []string{"../x.lrc", "/abs.lrc", "C:/x.lrc", "a//b.lrc", ""} {
		if err := d.WriteFetched(bad, []byte("x"), "lyrics", "lrclib"); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	if leftovers, _ := filepath.Glob(filepath.Join(root, "Album", "*.lwpart")); len(leftovers) != 0 {
		t.Fatalf("temporary files left: %v", leftovers)
	}
}

func TestManifestWithoutFetchedStillReadsAndOldReadersIgnoreTheField(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, ManifestName), []byte(`{"files":["MUSIC/a.m3u8"]}`), 0o644)
	d, err := Open(root)
	if err != nil || !d.Owns("MUSIC/a.m3u8") {
		t.Fatalf("old manifest: %v", err)
	}
	d.WriteFetched("MUSIC/x/01.lrc", []byte("l"), "lyrics", "lrclib")
	d.Flush()
	data, _ := os.ReadFile(filepath.Join(root, ManifestName))
	var old struct {
		Files []string `json:"files"`
	}
	if json.Unmarshal(data, &old) != nil || len(old.Files) != 1 {
		t.Fatalf("a reader that does not know the field must still read the manifest: %s", data)
	}
}

func TestRemoveFetchedOnlyTouchesRecordedFilesAndAnOlderManifestLoads(t *testing.T) {
	root := t.TempDir()
	// A manifest from before "fetched" existed still loads, and nothing is recorded.
	os.WriteFile(filepath.Join(root, ManifestName), []byte(`{"files":[],"music":[]}`), 0o644)
	d, err := Open(root)
	if err != nil || len(d.FetchedIn("MUSIC/A")) != 0 {
		t.Fatalf("old manifest: %v", err)
	}
	os.MkdirAll(filepath.Join(root, "MUSIC", "A"), 0o755)
	if err := d.WriteFetched("MUSIC/A/1.lrc", []byte("x"), "lyrics", "t"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "MUSIC", "A", "mine.lrc"), []byte("mine"), 0o644)
	if err := d.RemoveFetched("MUSIC/A/mine.lrc"); err == nil {
		t.Fatal("an unrecorded file must be refused")
	}
	if err := d.RemoveFetched("music/a/1.LRC"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "MUSIC", "A", "mine.lrc")); err != nil {
		t.Fatal("the user's file was touched")
	}
	if _, err := os.Stat(filepath.Join(root, "MUSIC", "A", "1.lrc")); err == nil {
		t.Fatal("recorded file not removed")
	}
}

func TestArchiveScrobblerLogIsNarrow(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, ScrobblerLog), []byte("#AUDIOSCROBBLER/1.1\n"), 0o644)
	os.WriteFile(filepath.Join(root, "other.log"), []byte("x"), 0o644)
	for _, bad := range []string{"other.log", ".scrobbler.log", "../x.log", ".scrobbler-2026-11-30.log.bak", ".scrobbler-26-1-1.log"} {
		if err := ArchiveScrobblerLog(root, bad); err == nil {
			t.Fatalf("accepted the archive name %q", bad)
		}
	}
	if err := ArchiveScrobblerLog(root, ".scrobbler-2026-11-30.log"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ScrobblerLog)); err == nil {
		t.Fatal("the log is still there")
	}
	os.WriteFile(filepath.Join(root, ScrobblerLog), []byte("again"), 0o644)
	if err := ArchiveScrobblerLog(root, ".scrobbler-2026-11-30.log"); err == nil {
		t.Fatal("replaced an existing archive")
	}
	if b, _ := os.ReadFile(filepath.Join(root, ScrobblerLog)); string(b) != "again" {
		t.Fatal("the new log was touched")
	}
	if err := ArchiveScrobblerLog(t.TempDir(), ".scrobbler-2026-11-30.log"); err == nil {
		t.Fatal("archived a log that does not exist")
	}
}
