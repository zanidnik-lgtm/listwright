package sync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/drive"
)

func (r *rig) scanLib() *Scan {
	r.t.Helper()
	sc, err := ScanLibraries([]string{r.lib})
	if err != nil {
		r.t.Fatal(err)
	}
	return sc
}

func inc(paths ...string) Options { return Options{Selective: true, Include: paths} }

func TestUntickedTracksAreNeverCopied(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "One", "1.mp3"), "1")
	put(t, filepath.Join(r.lib, "A", "One", "2.mp3"), "2")
	put(t, filepath.Join(r.lib, "B", "Two", "1.mp3"), "3")
	p := r.plan(inc("a/one/1.MP3")) // matched without case
	if p.New != 1 || p.Selected != 1 || p.Unselected != 2 {
		t.Fatalf("plan new=%d selected=%d unselected=%d", p.New, p.Selected, p.Unselected)
	}
	r.run(p)
	if !exists(r.onPlayer("A/One/1.mp3")) || exists(r.onPlayer("A/One/2.mp3")) || exists(r.onPlayer("B/Two/1.mp3")) {
		t.Fatal("only the ticked track may be copied")
	}
}

func TestAnEmptySelectionCopiesNothing(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "1")
	if p := r.plan(inc()); p.Pending() != 0 || p.Unselected != 1 {
		t.Fatalf("plan %+v", p)
	}
}

func TestANewPCTrackStartsUnticked(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "1")
	sel := []string{"A/1.mp3"}
	r.run(r.plan(inc(sel...)))
	put(t, filepath.Join(r.lib, "A", "2.mp3"), "2") // appears on the PC later
	p := r.plan(inc(sel...))
	if p.New != 0 || p.Unselected != 1 || p.Pending() != 0 {
		t.Fatalf("a new PC track must not be sent until ticked: %+v", p)
	}
}

func TestFirstRunSelectionIsWhatIsAlreadyOnThePlayer(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "1")
	put(t, filepath.Join(r.lib, "A", "2.mp3"), "2")
	put(t, filepath.Join(r.lib, "B", "3.mp3"), "3")
	r.run(r.plan(Options{}, r.lib)) // everything is on the player
	put(t, filepath.Join(r.lib, "C", "4.mp3"), "4")
	os.Remove(r.onPlayer("A/2.mp3")) // and one is not any more
	seed := SeedSelection(r.scanLib(), r.player)
	if strings.Join(seed, "|") != "A/1.mp3|B/3.mp3" {
		t.Fatalf("seed %v", seed)
	}
	// With that selection the first plan changes nothing on the player.
	p := r.plan(inc(seed...))
	if p.New != 0 || p.Changed != 0 || p.Remove != 0 {
		t.Fatalf("first run must not change the player: %+v", p)
	}
}

func TestADeselectedTrackOnThePlayerIsRemovedOnlyWithTheRemoveOption(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "1")
	put(t, filepath.Join(r.lib, "A", "2.mp3"), "2")
	r.run(r.plan(Options{}))
	// A file somebody put there by hand, with no PC original at all.
	put(t, r.onPlayer("Hand/x.mp3"), "hand")

	p := r.plan(inc("A/1.mp3"))
	if p.Remove != 0 || p.Removable != 1 {
		t.Fatalf("without the option nothing is removed: %+v", p)
	}
	r.run(p)
	if !exists(r.onPlayer("A/2.mp3")) {
		t.Fatal("removed without the option")
	}

	o := inc("A/1.mp3")
	o.Remove = true
	p = r.plan(o)
	if p.Remove != 1 {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if exists(r.onPlayer("A/2.mp3")) {
		t.Fatal("the deselected copy should be gone")
	}
	if !exists(r.onPlayer("A/1.mp3")) || !exists(r.onPlayer("Hand/x.mp3")) {
		t.Fatal("ticked tracks and files Listwright did not write must stay")
	}
}

func TestADeselectedHandPlacedTrackIsNeverRemoved(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "1")
	put(t, r.onPlayer("A/1.mp3"), "1") // same size, put there by hand: never adopted
	o := inc()
	o.Remove = true
	p := r.plan(o)
	if p.Remove != 0 {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if !exists(r.onPlayer("A/1.mp3")) {
		t.Fatal("a file Listwright did not write was removed")
	}
}

func TestACoverStaysWhileATickedTrackSharesItsFolder(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "1")
	put(t, filepath.Join(r.lib, "A", "2.mp3"), "2")
	put(t, filepath.Join(r.lib, "A", "cover.jpg"), "jpg")
	put(t, filepath.Join(r.lib, "B", "3.mp3"), "3")
	put(t, filepath.Join(r.lib, "B", "cover.jpg"), "jpg")
	o := Options{Art: true}
	r.run(r.plan(o))
	o = inc("A/1.mp3")
	o.Art, o.Remove = true, true
	r.run(r.plan(o))
	if !exists(r.onPlayer("A/cover.jpg")) {
		t.Fatal("cover removed while a ticked track is in its folder")
	}
	if exists(r.onPlayer("B/cover.jpg")) || exists(r.onPlayer("B/3.mp3")) {
		t.Fatal("an album with nothing ticked should go, cover included")
	}
}

func TestTheOldExcludeOptionStillWorksOnTopOfTheSelection(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "1")
	put(t, filepath.Join(r.lib, "B", "2.mp3"), "2")
	o := inc("A/1.mp3", "B/2.mp3")
	o.Exclude = []string{"B"}
	p := r.plan(o)
	if p.New != 1 || p.Excluded != 1 {
		t.Fatalf("plan %+v", p)
	}
}

// --- Delete from player ---

func deleteRig(t *testing.T) *rig {
	r := newRig(t)
	put(t, r.onPlayer("Sony/Preloaded/1.mp3"), "sony")         // foreign audio
	put(t, r.onPlayer("Sony/Preloaded/notes.txt"), "text")     // not audio
	put(t, r.onPlayer("Sony/Preloaded/cover.jpg"), "jpg")      // not audio
	put(t, filepath.Join(r.player, "Podcasts", "ep.mp3"), "p") // audio outside MUSIC
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "1")
	r.run(r.plan(Options{}))
	return r
}

func TestUserDeleteRemovesAForeignAudioFile(t *testing.T) {
	r := deleteRig(t)
	res, err := DeleteFromPlayer(r.player, []string{"MUSIC/Sony/Preloaded/1.mp3", "Podcasts/ep.mp3"})
	if err != nil || len(res.Deleted) != 2 || len(res.Failed) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if exists(r.onPlayer("Sony/Preloaded/1.mp3")) || exists(filepath.Join(r.player, "Podcasts", "ep.mp3")) {
		t.Fatal("files still there")
	}
	if res.Bytes != int64(len("sony")+len("p")) {
		t.Fatalf("bytes %d", res.Bytes)
	}
}

func TestUserDeleteRefusesNonAudioAndPathsOutsideTheStorage(t *testing.T) {
	r := deleteRig(t)
	outside := filepath.Join(filepath.Dir(r.player), "outside.mp3")
	put(t, outside, "x")
	bad := []string{
		"MUSIC/Sony/Preloaded/notes.txt",
		"MUSIC/Sony/Preloaded/cover.jpg",
		".listwright.json",
		"../outside.mp3",
		"MUSIC/../../outside.mp3",
		"/outside.mp3",
		filepath.ToSlash(outside),
		"C:/x.mp3",
	}
	res, _ := DeleteFromPlayer(r.player, bad)
	if len(res.Deleted) != 0 || len(res.Failed) != len(bad) {
		t.Fatalf("%+v", res)
	}
	for _, p := range []string{outside, r.onPlayer("Sony/Preloaded/notes.txt"), r.onPlayer("Sony/Preloaded/cover.jpg"), r.onPlayer("Sony/Preloaded/1.mp3")} {
		if !exists(p) {
			t.Fatalf("%s was deleted", p)
		}
	}
}

func TestUserDeletePrunesEmptyFoldersButNeverTheMusicFolder(t *testing.T) {
	r := newRig(t)
	put(t, r.onPlayer("X/Y/1.mp3"), "1")
	put(t, r.onPlayer("X/Z/keep.txt"), "k")
	put(t, r.onPlayer("X/Z/2.mp3"), "2")
	res, err := DeleteFromPlayer(r.player, []string{"MUSIC/X/Y/1.mp3", "MUSIC/X/Z/2.mp3"})
	if err != nil || res.RemovedFolders != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if exists(r.onPlayer("X/Y")) || !exists(r.onPlayer("X/Z/keep.txt")) {
		t.Fatal("only the emptied folder may go")
	}
	// Emptying everything: the music folder and the storage root stay.
	os.Remove(r.onPlayer("X/Z/keep.txt"))
	put(t, r.onPlayer("Only/1.mp3"), "1")
	res, _ = DeleteFromPlayer(r.player, []string{"MUSIC/Only/1.mp3"})
	if !exists(filepath.Join(r.player, "MUSIC")) || !exists(r.player) {
		t.Fatal("the music folder or the root was removed")
	}
	if exists(r.onPlayer("Only")) {
		t.Fatal("the emptied folder should be gone")
	}
	// A track straight in the music folder: nothing above it is touched.
	put(t, r.onPlayer("loose.mp3"), "1")
	DeleteFromPlayer(r.player, []string{"MUSIC/loose.mp3"})
	if !exists(filepath.Join(r.player, "MUSIC")) {
		t.Fatal("the music folder was removed")
	}
}

func TestUserDeleteForgetsWhatListwrightCopiedAndFlagsPlaylists(t *testing.T) {
	r := deleteRig(t)
	put(t, filepath.Join(r.player, "MUSIC", "mix.m3u8"), "#EXTM3U\nA/1.mp3\n")
	put(t, filepath.Join(r.player, "other.m3u"), "MUSIC\\Sony\\Preloaded\\1.mp3\n")
	put(t, filepath.Join(r.player, "clean.m3u"), "MUSIC/Sony/else.mp3\n")
	res, err := DeleteFromPlayer(r.player, []string{"MUSIC/A/1.mp3", "MUSIC/Sony/Preloaded/1.mp3"})
	if err != nil || res.Forgotten != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	d, _ := drive.Open(r.player)
	if _, ok := d.Music("MUSIC/A/1.mp3"); ok {
		t.Fatal("the record of the deleted copy is still in the manifest")
	}
	if len(res.Playlists) != 2 {
		t.Fatalf("playlists flagged: %v", res.Playlists)
	}
	if b, _ := os.ReadFile(filepath.Join(r.player, "other.m3u")); !strings.Contains(string(b), "1.mp3") {
		t.Fatal("a playlist was edited")
	}
	// The next sync, with the track still ticked, would send it again: that is
	// why the Library page unticks it in the selection (tested in app/ui).
	if p := r.plan(inc("A/1.mp3")); p.New != 1 {
		t.Fatalf("plan %+v", p)
	}
	if p := r.plan(inc()); p.New != 0 {
		t.Fatalf("plan %+v", p)
	}
}

func TestSyncStillRefusesToDeleteForeignFiles(t *testing.T) {
	r := deleteRig(t)
	d, err := drive.Open(r.player)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveMusic("MUSIC/Sony/Preloaded/1.mp3"); err == nil {
		t.Fatal("RemoveMusic deleted a foreign file")
	}
	o := Options{Remove: true}
	r.run(r.plan(o))
	o = inc()
	o.Remove = true
	r.run(r.plan(o)) // unticks everything: only Listwright's own copy may go
	if !exists(r.onPlayer("Sony/Preloaded/1.mp3")) || !exists(filepath.Join(r.player, "Podcasts", "ep.mp3")) {
		t.Fatal("a sync removed a file Listwright did not write")
	}
	if exists(r.onPlayer("A/1.mp3")) {
		t.Fatal("Listwright's own deselected copy should be removed")
	}
}
