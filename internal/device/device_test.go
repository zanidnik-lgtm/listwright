package device

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/drive"
)

func put(t *testing.T, root, rel, data string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fakePlayer(t *testing.T) string {
	root := t.TempDir()
	put(t, root, "MUSIC/A/one.flac", "x")
	put(t, root, "MUSIC/A/two.mp3", "x")
	put(t, root, "MUSIC/readme.txt", "x")
	put(t, root, "MUSIC/Mine.m3u", "#EXTM3U\nA/one.flac\nA/two.mp3\n")
	d, _ := drive.Open(root)
	if err := d.Write("MUSIC/Smart.m3u8", []byte("A/one.flac\r\n"), false); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestDetectKeepsOnlyDrivesWithMusic(t *testing.T) {
	player := fakePlayer(t)
	empty := t.TempDir()
	got := Detect([]string{empty, player, player, filepath.Join(empty, "nope")})
	if len(got) != 1 || got[0].Root != player {
		t.Fatalf("Detect = %+v", got)
	}
	s := got[0]
	if s.MusicDir != "MUSIC" || s.Tracks != 2 {
		t.Fatalf("music %q tracks %d", s.MusicDir, s.Tracks)
	}
	if s.TotalBytes == 0 || s.FreeBytes == 0 || s.FreeBytes > s.TotalBytes {
		t.Fatalf("space free=%d total=%d", s.FreeBytes, s.TotalBytes)
	}
}

func TestPlaylistsSeparateOwnFromForeign(t *testing.T) {
	s := Inspect(fakePlayer(t))
	if len(s.Playlists) != 2 {
		t.Fatalf("playlists = %+v", s.Playlists)
	}
	byName := map[string]Playlist{}
	for _, p := range s.Playlists {
		byName[p.Name] = p
	}
	if byName["Mine.m3u"].Owned || byName["Mine.m3u"].Tracks != 2 {
		t.Fatalf("Mine = %+v", byName["Mine.m3u"])
	}
	if !byName["Smart.m3u8"].Owned || byName["Smart.m3u8"].Rel != "MUSIC/Smart.m3u8" {
		t.Fatalf("Smart = %+v", byName["Smart.m3u8"])
	}
}

func TestClassifyUsesLabels(t *testing.T) {
	ss := []Storage{{Label: "WALKMAN"}, {Label: "SD-CARD"}}
	Classify(ss)
	if ss[0].Kind != Internal || ss[1].Kind != MicroSD {
		t.Fatalf("kinds = %s, %s", ss[0].Kind, ss[1].Kind)
	}
	one := []Storage{{Label: "SD-CARD"}}
	Classify(one)
	if one[0].Kind != Unknown {
		t.Fatalf("lone drive of unknown label classed %s", one[0].Kind)
	}
}

func TestMusicDirAnyCase(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "Music"), 0o755)
	if MusicDir(root) != "Music" {
		t.Fatalf("MusicDir = %q", MusicDir(root))
	}
}
