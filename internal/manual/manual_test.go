package manual

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/device"
	"github.com/zanidnik-lgtm/listwright/internal/library"
)

func paths(p *Playlist) []string { return p.Paths() }

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestAddMoveRemoveKeepOrder(t *testing.T) {
	f := &File{}
	p, err := f.Create("Mix", "internal", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if n, _, err := p.Add(-1, []string{"a", "b", "c"}); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	p.Add(1, []string{"x", "y"}) // in the middle
	if got := paths(p); !eq(got, []string{"a", "x", "y", "b", "c"}) {
		t.Fatalf("insert: %v", got)
	}
	if err := p.Move(0, 3); err != nil {
		t.Fatal(err)
	}
	if got := paths(p); !eq(got, []string{"x", "y", "b", "a", "c"}) {
		t.Fatalf("move down: %v", got)
	}
	p.Move(4, 0)
	if got := paths(p); !eq(got, []string{"c", "x", "y", "b", "a"}) {
		t.Fatalf("move up: %v", got)
	}
	p.Remove(2)
	if got := paths(p); !eq(got, []string{"c", "x", "b", "a"}) {
		t.Fatalf("remove: %v", got)
	}
	if p.Move(0, 9) == nil || p.Remove(-1) == nil {
		t.Error("out of range accepted")
	}
}

func TestAddSkipsDuplicatesCaseInsensitively(t *testing.T) {
	p := &Playlist{}
	p.Add(-1, []string{"MUSIC/A.flac"})
	n, dup, err := p.Add(-1, []string{"music/a.flac", "MUSIC/b.flac"})
	if err != nil || n != 1 || dup != 1 || p.Count() != 2 {
		t.Fatalf("n=%d dup=%d err=%v count=%d", n, dup, err, p.Count())
	}
}

func TestCapIs999AndRefusesWholeAdd(t *testing.T) {
	p := &Playlist{}
	var many []string
	for i := 0; i < 995; i++ {
		many = append(many, fmt.Sprintf("t%d", i))
	}
	if _, _, err := p.Add(-1, many); err != nil {
		t.Fatal(err)
	}
	var album []string
	for i := 0; i < 6; i++ {
		album = append(album, fmt.Sprintf("album%d", i))
	}
	_, _, err := p.Add(-1, album)
	if !errors.Is(err, ErrFull) || p.Count() != 995 {
		t.Fatalf("add past 999: err=%v count=%d (nothing should change)", err, p.Count())
	}
	if n, _, err := p.Add(-1, album[:4]); err != nil || n != 4 || p.Count() != 999 {
		t.Fatalf("exactly 999: %d %v %d", n, err, p.Count())
	}
	if _, _, err := p.Add(-1, []string{"one more"}); !errors.Is(err, ErrFull) {
		t.Fatalf("1000th track accepted: %v", err)
	}
}

func TestUnresolvedLinesDoNotCountTowardCap(t *testing.T) {
	p := &Playlist{Entries: []Entry{{Raw: "gone.mp3"}, {Path: "a"}}}
	if p.Count() != 1 || p.Unresolved() != 1 || len(p.Paths()) != 1 {
		t.Fatalf("count=%d unresolved=%d", p.Count(), p.Unresolved())
	}
}

func TestNamesClashAcrossSmartAndManual(t *testing.T) {
	f := &File{}
	if _, err := f.Create("Road: trip?", "internal", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Create("Road_ trip_", "internal", "", nil); err == nil {
		t.Error("two playlists with the same file name were accepted") // SafeName turns : and ? into _
	}
	if _, err := f.Create("Jazz", "internal", "", []string{"JAZZ"}); err == nil {
		t.Error("a name taken by a smart playlist was accepted")
	}
	if _, err := f.Create("   ", "internal", "", nil); err == nil {
		t.Error("blank name accepted")
	}
}

func TestStoreRoundTripKeepsOrderAndStorage(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	f, _ := s.Load()
	p, _ := f.Create("Björk mix", "microsd", "", nil)
	p.Add(-1, []string{"MUSIC/b/2.flac", "MUSIC/b/1.flac"})
	p.Entries = append(p.Entries, Entry{Raw: "lost.mp3"})
	if err := s.Save(f); err != nil {
		t.Fatal(err)
	}
	g, err := s.Load()
	if err != nil || len(g.Playlists) != 1 {
		t.Fatal(g, err)
	}
	q := g.Playlists[0]
	if q.Name != "Björk mix" || q.Storage != "microsd" || !eq(q.Paths(), []string{"MUSIC/b/2.flac", "MUSIC/b/1.flac"}) || q.Unresolved() != 1 {
		t.Fatalf("round trip: %+v", q)
	}
	if g.Find(q.ID) == nil || !g.Delete(q.ID) || g.Delete(q.ID) {
		t.Error("find/delete")
	}
	if filepath.Base(s.Path()) != "manual.json" {
		t.Error(s.Path())
	}
}

func TestStorageKeySeparatesStorages(t *testing.T) {
	a := StorageKey(device.Storage{Kind: device.Internal, Label: "WALKMAN", Root: "E:\\"})
	b := StorageKey(device.Storage{Kind: device.MicroSD, Label: "SD", Root: "F:\\"})
	a2 := StorageKey(device.Storage{Kind: device.Internal, Label: "WALKMAN", Root: "G:\\"}) // other drive letter
	if a == b || a != a2 {
		t.Errorf("keys: %s %s %s", a, b, a2)
	}
	if StorageKey(device.Storage{Kind: device.Unknown, Label: "X", Root: "H:\\"}) != "vol:X" {
		t.Error("unknown storage with label")
	}
}

var lib = []library.Track{
	{Path: "MUSIC/Björk/Post/01 Army of Me.mp3"},
	{Path: "MUSIC/Sigur Rós/Takk/01 Hoppípolla.flac"},
	{Path: "MUSIC/Plain/a.mp3"},
	{Path: "Podcasts/ep1.mp3"},
}

func TestResolveRelativeRootSlashesAndForms(t *testing.T) {
	data := []byte("\xef\xbb\xbf#EXTM3U\r\n" +
		"#EXTINF:-1,x\r\n" +
		"Björk/Post/01 Army of Me.mp3\r\n" + // relative to MUSIC (playlist's folder)
		"/MUSIC/Sigur Rós/Takk/01 Hoppípolla.flac\r\n" + // from the drive root
		`\MUSIC\Plain\a.mp3` + "\r\n" + // backslashes from root
		`MUSIC\plain\A.MP3` + "\r\n" + // case differs
		`E:\Podcasts\ep1.mp3` + "\r\n" + // drive letter
		"../Podcasts/ep1.mp3\r\n" + // up one folder from MUSIC
		"Bjo\u0308rk/Post/01 Army of Me.mp3\r\n" + // decomposed ö
		"Missing/Song.mp3\r\n")
	r := Resolve("MUSIC/trip.m3u8", data, lib, "MUSIC")
	want := []string{lib[0].Path, lib[1].Path, lib[2].Path, lib[2].Path, lib[3].Path, lib[3].Path, lib[0].Path}
	if r.Resolved != 7 || r.Unresolved != 1 || len(r.Entries) != 8 {
		t.Fatalf("resolved=%d unresolved=%d entries=%+v", r.Resolved, r.Unresolved, r.Entries)
	}
	for i, w := range want {
		if r.Entries[i].Path != w {
			t.Errorf("entry %d = %q, want %q", i, r.Entries[i].Path, w)
		}
	}
	if r.Entries[7].Path != "" || r.Entries[7].Raw != "Missing/Song.mp3" {
		t.Errorf("unresolved line was dropped or altered: %+v", r.Entries[7])
	}
}

func TestResolveKeepsUnresolvedInPlaceAndCapsAt999(t *testing.T) {
	var sb []byte
	var tracks []library.Track
	for i := 0; i < 1002; i++ {
		tracks = append(tracks, library.Track{Path: fmt.Sprintf("MUSIC/t%d.mp3", i)})
		sb = append(sb, fmt.Sprintf("t%d.mp3\n", i)...)
	}
	sb = append(sb, "nope.mp3\n"...)
	r := Resolve("MUSIC/big.m3u", sb, tracks, "MUSIC")
	if r.Resolved != Max || r.Cut != 3 || r.Unresolved != 1 {
		t.Fatalf("resolved=%d cut=%d unresolved=%d", r.Resolved, r.Cut, r.Unresolved)
	}
}
