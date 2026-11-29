package library

import (
	"os"
	"path/filepath"
	"testing"
)

func sample() []Track {
	return []Track{
		{Path: "MUSIC/b/2.flac", Title: "Two", Artist: "Bjork", Album: "Debut", Year: 1993, TrackNo: 2},
		{Path: "MUSIC/b/1.flac", Title: "One", Artist: "Bjork", Album: "Debut", Year: 1993, TrackNo: 1},
		{Path: "MUSIC/a/x.mp3", Title: "X", Artist: "Guest", AlbumArtist: "Aphex", Album: "SAW", Year: 1992},
		{Path: "MUSIC/loose.mp3", Title: "Loose"},
	}
}

func TestGroupOrdersArtistsAlbumsAndTracks(t *testing.T) {
	g := Group(sample(), "")
	if len(g) != 3 || g[0].Name != "(unknown artist)" && g[0].Name != "Aphex" {
		t.Fatalf("artists = %+v", g)
	}
	var bj Artist
	for _, a := range g {
		if a.Name == "Bjork" {
			bj = a
		}
	}
	if bj.TrackCount != 2 || bj.Albums[0].Tracks[0].Title != "One" {
		t.Fatalf("Bjork = %+v", bj)
	}
	for _, a := range g {
		if a.Name == "Guest" {
			t.Fatal("album artist was ignored")
		}
	}
}

func TestGroupSearchRequiresEveryWord(t *testing.T) {
	g := Group(sample(), "bjork TWO")
	if len(g) != 1 || g[0].TrackCount != 1 || g[0].Albums[0].Tracks[0].Title != "Two" {
		t.Fatalf("search = %+v", g)
	}
	if len(Group(sample(), "nothing here")) != 0 {
		t.Fatal("matched nothing-here")
	}
}

func TestCountAudioSkipsHiddenAndNonAudio(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"MUSIC/a.flac", "MUSIC/b.txt", "MUSIC/._a.flac", ".Trashes/c.mp3", "MUSIC/sub/d.MP3"} {
		p := filepath.Join(root, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	if n := CountAudio(root); n != 2 {
		t.Fatalf("CountAudio = %d, want 2", n)
	}
}

func TestGroupSearchIgnoresAccents(t *testing.T) {
	ts := []Track{
		{Path: "MUSIC/b/1.flac", Title: "Hyperballad", Artist: "Björk", Album: "Post"},
		{Path: "MUSIC/s/1.flac", Title: "Svefn-g-englar", Artist: "Sigur Rós", Album: "Ágætis Byrjun"},
		{Path: "MUSIC/o/1.flac", Title: "Other", Artist: "Other", Album: "Other"},
	}
	for q, want := range map[string]string{"bjork": "Björk", "BJÖRK": "Björk", "agaetis": "Sigur Rós", "ros": "Sigur Rós", "sigur ros agaetis": "Sigur Rós"} {
		g := Group(ts, q)
		if len(g) != 1 || g[0].Name != want {
			t.Errorf("search %q = %+v, want only %s", q, g, want)
		}
	}
	if len(Group(ts, "bjorn")) != 0 {
		t.Error("bjorn matched something")
	}
}
