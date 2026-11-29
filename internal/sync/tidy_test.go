package sync

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/drive"
)

// fetch records a lyrics or cover file as downloaded by Listwright (rel is under MUSIC/).
func (r *rig) fetch(rel, kind, body string) {
	r.t.Helper()
	d, err := drive.Open(r.player)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := d.WriteFetched("MUSIC/"+rel, []byte(body), kind, "test"); err != nil {
		r.t.Fatal(err)
	}
	if err := d.Flush(); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) fetchedPaths() map[string]bool {
	r.t.Helper()
	d, err := drive.Open(r.player)
	if err != nil {
		r.t.Fatal(err)
	}
	out := map[string]bool{}
	for _, dir := range []string{"MUSIC/A/One", "MUSIC/A/Two", "MUSIC/A", "MUSIC/B"} {
		for _, e := range d.FetchedIn(dir) {
			out[e.Path] = true
		}
	}
	return out
}

// two albums synced, with lyrics and covers fetched for both.
func tidyRig(t *testing.T) *rig {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "One", "1.mp3"), "one")
	put(t, filepath.Join(r.lib, "A", "One", "2.mp3"), "two")
	put(t, filepath.Join(r.lib, "A", "Two", "3.mp3"), "three")
	r.run(r.plan(Options{}))
	r.fetch("A/One/1.lrc", "lyrics", "[00:01]a")
	r.fetch("A/One/2.lrc", "lyrics", "[00:01]b")
	r.fetch("A/One/cover.jpg", "cover", "jpg")
	r.fetch("A/Two/3.lrc", "lyrics", "[00:01]c")
	r.fetch("A/Two/cover.jpg", "cover", "jpg")
	return r
}

func TestFetchedLyricsGoWithTheirTrackAndCoverStaysWhileAudioRemains(t *testing.T) {
	r := tidyRig(t)
	os.Remove(filepath.Join(r.lib, "A", "One", "1.mp3"))
	p := r.plan(Options{Remove: true})
	if p.Remove != 1 || p.RemoveLyrics != 1 || p.RemoveCovers != 0 || p.RemoveFolders != 0 {
		t.Fatalf("plan %+v", p)
	}
	res := r.run(p)
	if res.RemovedLyrics != 1 || res.RemovedCovers != 0 {
		t.Fatalf("result %+v", res)
	}
	if exists(r.onPlayer("A/One/1.lrc")) || !exists(r.onPlayer("A/One/2.lrc")) || !exists(r.onPlayer("A/One/cover.jpg")) {
		t.Fatal("wrong files left")
	}
	if got := r.fetchedPaths(); got["MUSIC/A/One/1.lrc"] || !got["MUSIC/A/One/2.lrc"] || !got["MUSIC/A/One/cover.jpg"] {
		t.Fatalf("manifest %v", got)
	}
}

func TestUsersOwnLrcAndCoverAreKept(t *testing.T) {
	// Own files the manifest does not know: an .lrc for a track and a cover.
	r2 := newRig(t)
	put(t, filepath.Join(r2.lib, "B", "Alb", "1.mp3"), "x")
	r2.run(r2.plan(Options{}))
	put(t, r2.onPlayer("B/Alb/1.lrc"), "mine")
	put(t, r2.onPlayer("B/Alb/cover.jpg"), "mine")
	os.RemoveAll(filepath.Join(r2.lib, "B"))
	p := r2.plan(Options{Remove: true})
	if p.Remove != 1 || p.RemoveLyrics != 0 || p.RemoveCovers != 0 || p.RemoveFolders != 0 {
		t.Fatalf("plan %+v", p)
	}
	r2.run(p)
	if !exists(r2.onPlayer("B/Alb/1.lrc")) || !exists(r2.onPlayer("B/Alb/cover.jpg")) || exists(r2.onPlayer("B/Alb/1.mp3")) {
		t.Fatal("user's files must stay, track must go")
	}
}

func TestCoverAndEmptyFoldersGoWhenTheAlbumHasNoAudioLeft(t *testing.T) {
	r := tidyRig(t)
	os.RemoveAll(filepath.Join(r.lib, "A", "Two"))
	p := r.plan(Options{Remove: true})
	if p.Remove != 1 || p.RemoveLyrics != 1 || p.RemoveCovers != 1 || p.RemoveFolders != 1 {
		t.Fatalf("plan %+v", p)
	}
	res := r.run(p)
	if res.RemovedLyrics != 1 || res.RemovedCovers != 1 || res.RemovedFolders != 1 || res.Failed != 0 {
		t.Fatalf("result %+v", res)
	}
	if exists(r.onPlayer("A/Two")) || !exists(r.onPlayer("A/One/1.mp3")) {
		t.Fatal("album Two should be gone, One untouched")
	}
	if got := r.fetchedPaths(); got["MUSIC/A/Two/cover.jpg"] || got["MUSIC/A/Two/3.lrc"] || len(got) != 3 {
		t.Fatalf("manifest %v", got)
	}
}

func TestEverythingGoneKeepsMusicButPrunesUpwards(t *testing.T) {
	r := tidyRig(t)
	os.RemoveAll(filepath.Join(r.lib, "A"))
	p := r.plan(Options{Remove: true})
	if p.Remove != 3 || p.RemoveLyrics != 3 || p.RemoveCovers != 2 || p.RemoveFolders != 3 { // One, Two, A
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if exists(r.onPlayer("A")) || !exists(filepath.Join(r.player, "MUSIC")) {
		t.Fatal("A must go, MUSIC must stay")
	}
	if got := r.fetchedPaths(); len(got) != 0 {
		t.Fatalf("manifest %v", got)
	}
}

func TestFolderWithAnUnknownFileIsKept(t *testing.T) {
	r := tidyRig(t)
	put(t, r.onPlayer("A/Two/notes.txt"), "keep me")
	os.RemoveAll(filepath.Join(r.lib, "A", "Two"))
	p := r.plan(Options{Remove: true})
	if p.RemoveCovers != 1 || p.RemoveFolders != 0 {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if !exists(r.onPlayer("A/Two/notes.txt")) || exists(r.onPlayer("A/Two/cover.jpg")) || exists(r.onPlayer("A/Two/3.mp3")) {
		t.Fatal("only the unknown file should remain")
	}
}

func TestAudioInASubfolderKeepsTheAlbumCover(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "Box", "1.mp3"), "x")
	put(t, filepath.Join(r.lib, "A", "Box", "CD2", "2.mp3"), "y")
	r.run(r.plan(Options{}))
	r.fetch("A/Box/cover.jpg", "cover", "jpg")
	os.Remove(filepath.Join(r.lib, "A", "Box", "1.mp3"))
	p := r.plan(Options{Remove: true})
	if p.RemoveCovers != 0 {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if !exists(r.onPlayer("A/Box/cover.jpg")) {
		t.Fatal("cover must stay while CD2 has audio")
	}
}

func TestNothingIsTidiedWhenRemovalIsOff(t *testing.T) {
	r := tidyRig(t)
	os.RemoveAll(filepath.Join(r.lib, "A", "Two"))
	p := r.plan(Options{})
	if p.RemoveLyrics+p.RemoveCovers+p.RemoveFolders != 0 {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if !exists(r.onPlayer("A/Two/cover.jpg")) || !exists(r.onPlayer("A/Two/3.lrc")) {
		t.Fatal("removal is off")
	}
}

func TestCancelMidRemovalKeepsTheManifestConsistent(t *testing.T) {
	r := tidyRig(t)
	os.RemoveAll(filepath.Join(r.lib, "A"))
	p := r.plan(Options{Remove: true})
	ctx, cancel := context.WithCancel(context.Background())
	_, err := p.Run(ctx, func(pr Progress) {
		if pr.Phase == "remove" && pr.FilesDone == 1 { // two tracks are going; stop before the second
			cancel()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	// The manifest must list exactly what is on disk.
	d, _ := drive.Open(r.player)
	for _, e := range d.MusicEntries() {
		if !exists(filepath.Join(r.player, filepath.FromSlash(e.Path))) {
			t.Errorf("manifest lists %s but it is gone", e.Path)
		}
	}
	for _, rel := range []string{"A/One/1.mp3", "A/One/2.mp3", "A/Two/3.mp3"} {
		listed := false
		for _, e := range d.MusicEntries() {
			listed = listed || e.Path == "MUSIC/"+rel
		}
		if listed != exists(r.onPlayer(rel)) {
			t.Errorf("%s: manifest says %v, disk says %v", rel, listed, exists(r.onPlayer(rel)))
		}
	}
	for _, rel := range []string{"A/One/1.lrc", "A/One/2.lrc", "A/One/cover.jpg", "A/Two/3.lrc", "A/Two/cover.jpg"} {
		_, listed := d.Fetched("MUSIC/" + rel)
		if listed != exists(r.onPlayer(rel)) {
			t.Errorf("%s: manifest says %v, disk says %v", rel, listed, exists(r.onPlayer(rel)))
		}
	}
	if !exists(filepath.Join(r.player, "MUSIC")) {
		t.Fatal("MUSIC must stay")
	}
}
