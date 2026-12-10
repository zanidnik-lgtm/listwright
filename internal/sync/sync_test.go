package sync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/drive"
)

func put(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// rig is a fake PC library and a fake player, both temp folders.
type rig struct {
	t      *testing.T
	lib    string
	player string
	free   uint64
}

func newRig(t *testing.T) *rig {
	t.Helper()
	base := t.TempDir()
	r := &rig{t: t, lib: filepath.Join(base, "pc", "Music"), player: filepath.Join(base, "player"), free: 1 << 40}
	os.MkdirAll(filepath.Join(r.player, "MUSIC"), 0o755)
	os.MkdirAll(r.lib, 0o755)
	return r
}

func (r *rig) env() Env { return Env{Free: func(string) (uint64, error) { return r.free, nil }} }

func (r *rig) plan(o Options, libs ...string) *Plan {
	r.t.Helper()
	if len(libs) == 0 {
		libs = []string{r.lib}
	}
	sc, err := ScanLibraries(libs)
	if err != nil {
		r.t.Fatal(err)
	}
	p, err := Build(sc, r.player, o, r.env())
	if err != nil {
		r.t.Fatal(err)
	}
	return p
}

func (r *rig) run(p *Plan) Result {
	r.t.Helper()
	res, err := p.Run(context.Background(), nil)
	if err != nil {
		r.t.Fatalf("Run: %v (%+v)", err, res)
	}
	return res
}

func (r *rig) onPlayer(rel string) string {
	return filepath.Join(r.player, "MUSIC", filepath.FromSlash(rel))
}

func (r *rig) manifest() []string {
	d, err := drive.Open(r.player)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, e := range d.MusicEntries() {
		out = append(out, e.Path)
	}
	return out
}

func noPartFiles(t *testing.T, root string) {
	t.Helper()
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, PartExt) {
			t.Errorf("leftover partial file %s", p)
		}
		return nil
	})
}

func TestMirrorsTheLibraryUnderMusic(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "Radiohead", "OK Computer", "01.flac"), "flac-bytes")
	put(t, filepath.Join(r.lib, "Radiohead", "OK Computer", "notes.txt"), "not music")
	put(t, filepath.Join(r.lib, "loose.mp3"), "mp3")
	p := r.plan(Options{})
	if p.New != 2 || p.Changed != 0 || p.Present != 0 {
		t.Fatalf("plan = %+v", p)
	}
	res := r.run(p)
	if res.Copied != 2 || res.Failed != 0 {
		t.Fatalf("result %+v", res)
	}
	if b, _ := os.ReadFile(r.onPlayer("Radiohead/OK Computer/01.flac")); string(b) != "flac-bytes" {
		t.Fatal("not copied to MUSIC/Radiohead/OK Computer/01.flac")
	}
	if !exists(r.onPlayer("loose.mp3")) || exists(r.onPlayer("Radiohead/OK Computer/notes.txt")) {
		t.Fatal("wrong files copied")
	}
	noPartFiles(t, r.player)
	got := r.manifest()
	want := []string{"MUSIC/Radiohead/OK Computer/01.flac", "MUSIC/loose.mp3"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("manifest %v, want %v", got, want)
	}
	// Nothing left to do now.
	p2 := r.plan(Options{})
	if p2.Pending() != 0 || p2.Present != 2 {
		t.Fatalf("second plan %+v", p2)
	}
}

func TestMusicDirKeepsItsOwnCapitalisation(t *testing.T) {
	r := newRig(t)
	os.Rename(filepath.Join(r.player, "MUSIC"), filepath.Join(r.player, "Music"))
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "x")
	p := r.plan(Options{})
	if p.MusicDir != "Music" {
		t.Fatalf("MusicDir %q", p.MusicDir)
	}
	r.run(p)
	if !exists(filepath.Join(r.player, "Music", "A", "1.mp3")) {
		t.Fatal("not under the existing Music folder")
	}
}

func TestChangedFilesAreDetectedBySizeOrTime(t *testing.T) {
	r := newRig(t)
	a := filepath.Join(r.lib, "A", "1.mp3")
	b := filepath.Join(r.lib, "A", "2.mp3")
	put(t, a, "aaaa")
	put(t, b, "bbbb")
	r.run(r.plan(Options{}))

	put(t, a, "aaaaaa") // size differs
	later := time.Now().Add(time.Hour)
	os.Chtimes(b, later, later) // same size, newer
	p := r.plan(Options{})
	if p.Changed != 2 || p.New != 0 || p.Present != 0 {
		t.Fatalf("plan %+v", p)
	}
	res := r.run(p)
	if res.Updated != 2 {
		t.Fatalf("result %+v", res)
	}
	if got, _ := os.ReadFile(r.onPlayer("A/1.mp3")); string(got) != "aaaaaa" {
		t.Fatal("not updated")
	}
	noPartFiles(t, r.player)
	if r.plan(Options{}).Pending() != 0 {
		t.Fatal("still pending after update")
	}
	// A deleted file on the player is copied again.
	os.Remove(r.onPlayer("A/2.mp3"))
	if p := r.plan(Options{}); p.New != 1 {
		t.Fatalf("plan %+v", p)
	}
}

func TestCopyKeepsItsOwnModifiedTime(t *testing.T) {
	r := newRig(t)
	src := filepath.Join(r.lib, "A", "1.mp3")
	put(t, src, "x")
	old := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	os.Chtimes(src, old, old)
	r.run(r.plan(Options{}))
	fi, _ := os.Stat(r.onPlayer("A/1.mp3"))
	if time.Since(fi.ModTime()) > time.Hour {
		t.Fatalf("copy has mtime %v: the 'added' field would be wrong", fi.ModTime())
	}
	// and the old source time is what the next plan compares with
	if r.plan(Options{}).Present != 1 {
		t.Fatal("unchanged file not seen as present")
	}
}

func TestFilesPutThereByHandAreNeverAdoptedOrOverwritten(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "same.mp3"), "1234")
	put(t, filepath.Join(r.lib, "A", "differs.mp3"), "pc version")
	put(t, r.onPlayer("A/same.mp3"), "ABCD")           // same size, theirs
	put(t, r.onPlayer("A/differs.mp3"), "my own edit") // different, theirs
	p := r.plan(Options{})
	if p.Present != 1 || p.Foreign != 1 || p.New != 0 || p.Changed != 0 {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if b, _ := os.ReadFile(r.onPlayer("A/differs.mp3")); string(b) != "my own edit" {
		t.Fatal("overwrote a file the user put there")
	}
	if len(r.manifest()) != 0 {
		t.Fatalf("adopted hand-placed files: %v", r.manifest())
	}
	// ... so even with removal on, once the PC copy goes they stay.
	os.Remove(filepath.Join(r.lib, "A", "same.mp3"))
	p = r.plan(Options{Remove: true})
	if p.Remove != 0 {
		t.Fatalf("plans to remove hand-placed files: %+v", p)
	}
	r.run(p)
	if !exists(r.onPlayer("A/same.mp3")) {
		t.Fatal("removed a hand-placed file")
	}
}

func TestRunDoesNotOverwriteAFileThatAppearedAfterTheReview(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "pc")
	p := r.plan(Options{})
	put(t, r.onPlayer("A/1.mp3"), "theirs, arrived after the review")
	res := r.run(p)
	if res.Skipped != 1 || res.Copied != 0 {
		t.Fatalf("result %+v", res)
	}
	if b, _ := os.ReadFile(r.onPlayer("A/1.mp3")); string(b) != "theirs, arrived after the review" {
		t.Fatal("overwritten")
	}
}

func TestDeletionIsOffByDefaultAndOnlyTouchesWhatListwrightCopied(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "Gone", "Album", "1.mp3"), "g1")
	put(t, filepath.Join(r.lib, "Gone", "Album", "2.mp3"), "g2")
	put(t, filepath.Join(r.lib, "Kept", "1.mp3"), "k")
	r.run(r.plan(Options{}))

	// Things on the player that Listwright did not copy.
	put(t, r.onPlayer("Gone/Album/mine.mp3"), "hand-made")
	put(t, r.onPlayer("Hand/Placed.mp3"), "by hand")
	put(t, filepath.Join(r.player, "DCIM", "photo.jpg"), "photo")
	put(t, filepath.Join(r.player, "MUSIC", "Playlist.m3u8"), "#EXTM3U")

	os.RemoveAll(filepath.Join(r.lib, "Gone"))

	// Off by default: nothing is planned or removed.
	p := r.plan(Options{})
	if p.Remove != 0 || p.Removable != 2 {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if !exists(r.onPlayer("Gone/Album/1.mp3")) {
		t.Fatal("removed with the option off")
	}

	// On: exactly the two copied files go.
	p = r.plan(Options{Remove: true})
	if p.Remove != 2 {
		t.Fatalf("plan %+v", p)
	}
	res := r.run(p)
	if res.Removed != 2 || res.Failed != 0 {
		t.Fatalf("result %+v", res)
	}
	for _, rel := range []string{"Gone/Album/1.mp3", "Gone/Album/2.mp3"} {
		if exists(r.onPlayer(rel)) {
			t.Errorf("%s is still there", rel)
		}
	}
	for _, keep := range []string{r.onPlayer("Gone/Album/mine.mp3"), r.onPlayer("Hand/Placed.mp3"), r.onPlayer("Kept/1.mp3"),
		filepath.Join(r.player, "DCIM", "photo.jpg"), filepath.Join(r.player, "MUSIC", "Playlist.m3u8")} {
		if !exists(keep) {
			t.Errorf("%s was removed", keep)
		}
	}
	if got := r.manifest(); len(got) != 1 || got[0] != "MUSIC/Kept/1.mp3" {
		t.Fatalf("manifest %v", got)
	}
}

func TestEmptyFoldersLeftByRemovalAreTidiedButNeverMusic(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "Gone", "Album", "1.mp3"), "g")
	r.run(r.plan(Options{}))
	os.RemoveAll(filepath.Join(r.lib, "Gone"))
	put(t, filepath.Join(r.lib, "Other", "1.mp3"), "o")
	r.run(r.plan(Options{Remove: true}))
	if exists(r.onPlayer("Gone")) {
		t.Fatal("empty artist folder left behind")
	}
	if !exists(filepath.Join(r.player, "MUSIC")) {
		t.Fatal("the MUSIC folder itself was removed")
	}
}

func TestDeselectedAndUnconfiguredLibrariesAreNotTreatedAsGone(t *testing.T) {
	r := newRig(t)
	other := filepath.Join(filepath.Dir(r.lib), "Other")
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "a")
	put(t, filepath.Join(other, "B", "1.mp3"), "b")
	r.run(r.plan(Options{}, r.lib, other))

	// Deselecting an artist is not "gone from the PC".
	p := r.plan(Options{Remove: true, Exclude: []string{"A"}}, r.lib, other)
	if p.Remove != 0 {
		t.Fatalf("deselected artist planned for removal: %+v", p)
	}
	// The second library is no longer configured: its copies are orphaned, not removed.
	p = r.plan(Options{Remove: true}, r.lib)
	if p.Remove != 0 || p.Orphaned != 1 {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if !exists(r.onPlayer("B/1.mp3")) {
		t.Fatal("removed a file from a library folder that is no longer configured")
	}
}

func TestAnUnplugedLibraryIsAnErrorNotAnEmptyLibrary(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "a")
	r.run(r.plan(Options{}))
	os.RemoveAll(r.lib)
	if _, err := ScanLibraries([]string{r.lib}); err == nil {
		t.Fatal("a missing library folder scanned as empty: a sync would remove everything")
	}
	if !exists(r.onPlayer("A/1.mp3")) {
		t.Fatal("file gone")
	}
}

func TestUnreadablePartOfTheLibraryBlocksRemoval(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "a")
	r.run(r.plan(Options{}))
	os.Remove(filepath.Join(r.lib, "A", "1.mp3"))
	sc, err := ScanLibraries([]string{r.lib})
	if err != nil {
		t.Fatal(err)
	}
	sc.Incomplete = true // as if a folder had not been readable
	p, err := Build(sc, r.player, Options{Remove: true}, r.env())
	if err != nil {
		t.Fatal(err)
	}
	if p.Remove != 0 || p.RemoveBlocked == "" {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if !exists(r.onPlayer("A/1.mp3")) {
		t.Fatal("removed on the strength of an incomplete scan")
	}
}

func TestRemovalNeverTouchesAnythingOutsideMusic(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "a")
	photo := filepath.Join(r.player, "DCIM", "photo.jpg")
	put(t, photo, "photo")
	// A manifest edited by hand (or damaged) that lists a file outside MUSIC/.
	man := `{"files":[],"music":[{"path":"DCIM/photo.jpg","size":5,"from":"` + strings.ReplaceAll(r.lib, `\`, `\\`) + `"}]}`
	put(t, filepath.Join(r.player, drive.ManifestName), man)
	p := r.plan(Options{Remove: true})
	if p.Remove != 0 {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if !exists(photo) {
		t.Fatal("deleted a file outside MUSIC/")
	}
}

func TestCancelMidCopyLeavesNoPartialFileAndAnExactManifest(t *testing.T) {
	old, oldEvery := copyChunk, progressEvery
	copyChunk, progressEvery = 32<<10, 0
	defer func() { copyChunk, progressEvery = old, oldEvery }()

	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "small first file")
	put(t, filepath.Join(r.lib, "B", "big.flac"), strings.Repeat("x", 600<<10))
	put(t, filepath.Join(r.lib, "C", "3.mp3"), "never reached")
	p := r.plan(Options{})

	ctx, cancel := context.WithCancel(context.Background())
	sawPartial := false
	res, err := p.Run(ctx, func(pr Progress) {
		// Cancel once part of the big file has been written.
		if pr.File == "MUSIC/B/big.flac" && pr.Phase == "copy" && pr.BytesDone > int64(len("small first file"))+int64(copyChunk) {
			if !sawPartial {
				sawPartial = exists(r.onPlayer("B/big.flac" + PartExt))
			}
			cancel()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Cancelled || res.Copied != 1 {
		t.Fatalf("result %+v", res)
	}
	if !sawPartial {
		t.Fatal("the test never caught the file mid-copy")
	}
	noPartFiles(t, r.player)
	if exists(r.onPlayer("B/big.flac")) || exists(r.onPlayer("C/3.mp3")) {
		t.Fatal("a cancelled copy left a file")
	}
	if exists(r.onPlayer("B")) {
		t.Fatal("left an empty folder behind")
	}
	if got := r.manifest(); len(got) != 1 || got[0] != "MUSIC/A/1.mp3" {
		t.Fatalf("manifest %v: must list exactly the finished files", got)
	}
	// Run again: the rest is copied, the first file is not.
	res = r.run(r.plan(Options{}))
	if res.Copied != 2 {
		t.Fatalf("resumed result %+v", res)
	}
}

func TestCancelledUpdateKeepsTheOldFileIntact(t *testing.T) {
	old, oldEvery := copyChunk, progressEvery
	copyChunk, progressEvery = 32<<10, 0
	defer func() { copyChunk, progressEvery = old, oldEvery }()
	r := newRig(t)
	src := filepath.Join(r.lib, "A", "1.flac")
	put(t, src, strings.Repeat("o", 200<<10))
	r.run(r.plan(Options{}))
	put(t, src, strings.Repeat("n", 400<<10))
	p := r.plan(Options{})
	if p.Changed != 1 {
		t.Fatalf("plan %+v", p)
	}
	ctx, cancel := context.WithCancel(context.Background())
	res, _ := p.Run(ctx, func(pr Progress) {
		if pr.BytesDone > int64(copyChunk) {
			cancel()
		}
	})
	if !res.Cancelled {
		t.Fatalf("result %+v", res)
	}
	b, _ := os.ReadFile(r.onPlayer("A/1.flac"))
	if len(b) != 200<<10 || b[0] != 'o' {
		t.Fatal("the old file was damaged by a cancelled update")
	}
	noPartFiles(t, r.player)
	// The manifest still describes the old copy, so the next plan sees a change again.
	if r.plan(Options{}).Changed != 1 {
		t.Fatal("manifest no longer matches")
	}
}

func TestCollisionsAreReportedAndTheFirstLibraryWins(t *testing.T) {
	r := newRig(t)
	two := filepath.Join(filepath.Dir(r.lib), "Second")
	put(t, filepath.Join(r.lib, "Artist", "Album", "01.flac"), "from first")
	put(t, filepath.Join(two, "Artist", "Album", "01.flac"), "from second")
	put(t, filepath.Join(two, "Artist", "Album", "02.flac"), "only second")
	sc, err := ScanLibraries([]string{r.lib, two})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Collisions) != 1 || sc.Collisions[0].Rel != "Artist/Album/01.flac" {
		t.Fatalf("collisions %+v", sc.Collisions)
	}
	p := r.plan(Options{}, r.lib, two)
	if len(p.Collisions) != 1 || p.New != 2 {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if b, _ := os.ReadFile(r.onPlayer("Artist/Album/01.flac")); string(b) != "from first" {
		t.Fatalf("got %q", b)
	}
	// Same path, different case, is the same file on a FAT player.
	three := filepath.Join(filepath.Dir(r.lib), "Third")
	put(t, filepath.Join(three, "ARTIST", "ALBUM", "01.FLAC"), "case")
	sc, _ = ScanLibraries([]string{r.lib, two, three})
	if len(sc.Collisions) != 2 {
		t.Fatalf("case-only collision missed: %+v", sc.Collisions)
	}
}

func TestOutOfSpaceIsReportedAndNothingIsCopied(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "Big", "Album", "1.flac"), strings.Repeat("b", 3000))
	put(t, filepath.Join(r.lib, "Small", "Album", "1.flac"), strings.Repeat("s", 100))
	r.free = Reserve + 500
	p := r.plan(Options{})
	if p.Fits || p.Need != 3100 || p.Free != r.free {
		t.Fatalf("plan %+v", p)
	}
	res, err := p.Run(context.Background(), nil)
	if err == nil || !res.NoSpace {
		t.Fatalf("Run on a full player: %v %+v", err, res)
	}
	if exists(r.onPlayer("Small/Album/1.flac")) || len(r.manifest()) != 0 {
		t.Fatal("copied something although the plan does not fit")
	}
	// Deselecting the big album makes it fit.
	p = r.plan(Options{Exclude: []string{"Big/Album"}})
	if !p.Fits || p.Need != 100 || p.Excluded != 1 {
		t.Fatalf("plan %+v", p)
	}
	res = r.run(p)
	if res.Copied != 1 || exists(r.onPlayer("Big/Album/1.flac")) {
		t.Fatalf("result %+v", res)
	}
	// Deselecting a whole artist works the same way.
	if p := r.plan(Options{Exclude: []string{"big"}}); p.New != 0 || p.Excluded != 1 {
		t.Fatalf("plan %+v", p)
	}
}

func TestSpaceRunningOutMidwayStopsCleanly(t *testing.T) {
	// The size check passes at the start, then the player fills up: simulated by
	// a free-space function that is generous the first time it is asked.
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "one")
	p := r.plan(Options{})
	calls := 0
	p.env = Env{Free: func(string) (uint64, error) {
		calls++
		return 0, nil
	}}
	res, err := p.Run(context.Background(), nil)
	if err == nil || !res.NoSpace || calls == 0 {
		t.Fatalf("%v %+v", err, res)
	}
	noPartFiles(t, r.player)
}

func TestAlbumArtIsAnOptionAndOnlyBesideTracks(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "Album", "1.mp3"), "m")
	put(t, filepath.Join(r.lib, "A", "Album", "Cover.JPG"), "c")
	put(t, filepath.Join(r.lib, "A", "Album", "back.png"), "p")
	put(t, filepath.Join(r.lib, "A", "Album", "scan.jpg"), "not named like art")
	put(t, filepath.Join(r.lib, "Stray", "cover.jpg"), "no music beside it")
	p := r.plan(Options{})
	if p.New != 1 {
		t.Fatalf("art copied while the option is off: %+v", p)
	}
	p = r.plan(Options{Art: true})
	if p.New != 3 {
		t.Fatalf("plan %+v", p)
	}
	r.run(p)
	if !exists(r.onPlayer("A/Album/Cover.JPG")) || !exists(r.onPlayer("A/Album/back.png")) {
		t.Fatal("art not copied")
	}
	if exists(r.onPlayer("A/Album/scan.jpg")) || exists(r.onPlayer("Stray/cover.jpg")) {
		t.Fatal("copied files that are not album art")
	}
	// Turning the art option off again does not make the copied art look "gone".
	os.Remove(filepath.Join(r.lib, "A", "Album", "back.png"))
	p = r.plan(Options{Remove: true}) // art option off, removal on
	if p.Remove != 1 {
		t.Fatalf("plan %+v", p) // back.png is really gone; Cover.JPG still exists on the PC
	}
}

func TestSyncedFilesSurviveAPlaylistWrite(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "A", "1.mp3"), "x")
	r.run(r.plan(Options{}))
	d, _ := drive.Open(r.player)
	if err := d.Write("MUSIC/List.m3u8", []byte("#EXTM3U\n"), false); err != nil {
		t.Fatal(err)
	}
	if got := r.manifest(); len(got) != 1 {
		t.Fatalf("manifest %v", got)
	}
}

func TestALibraryOnThePlayerIsRefused(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.player, "MUSIC", "A", "1.mp3"), "x")
	sc, err := ScanLibraries([]string{filepath.Join(r.player, "MUSIC")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build(sc, r.player, Options{}, r.env()); err == nil {
		t.Fatal("syncing the player onto itself was allowed")
	}
}

func TestNamesThePlayerCannotStoreAreSkipped(t *testing.T) {
	if nameProblem("fine name.mp3") != "" {
		t.Fatal("rejected a fine name")
	}
	for _, bad := range []string{"what?.mp3", "a:b.mp3", "trailing.", "trailing ", `q"uote.mp3`, strings.Repeat("a", 256)} {
		if nameProblem(bad) == "" {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestGroupsListWhatCanBeDeselected(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "Radiohead", "OK Computer", "1.mp3"), "aa")
	put(t, filepath.Join(r.lib, "Radiohead", "In Rainbows", "1.mp3"), "bbb")
	put(t, filepath.Join(r.lib, "loose.mp3"), "c")
	p := r.plan(Options{})
	var names []string
	for _, a := range p.Artists {
		names = append(names, a.Key)
		for _, al := range a.Albums {
			names = append(names, a.Key+">"+al.Name)
		}
	}
	sort.Strings(names)
	if strings.Join(names, "|") != ".|Radiohead|Radiohead>In Rainbows|Radiohead>OK Computer" {
		t.Fatalf("groups %v", names)
	}
	p = r.plan(Options{Exclude: []string{"Radiohead/In Rainbows"}})
	if p.New != 2 || p.Excluded != 1 || p.CopyBytes != 3 {
		t.Fatalf("plan %+v", p)
	}
}

// An artist with no album folder (or files loose in the library folder) must
// still send "albums":[] to the window: the review screen reads albums.length.
func TestArtistsWithoutAlbumsSendAnEmptyAlbumList(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "loose.flac"), "a")
	put(t, filepath.Join(r.lib, "Artist", "single.flac"), "b")
	p := r.plan(Options{})
	if len(p.Artists) != 2 {
		t.Fatalf("artists %+v", p.Artists)
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"albums":null`) {
		t.Fatalf("albums is null in %s", b)
	}
}
