package plan

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/library"
	"github.com/zanidnik-lgtm/listwright/internal/rules"
)

var now = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func lib(n int, genre string) []library.Track {
	var ts []library.Track
	for i := 0; i < n; i++ {
		ts = append(ts, library.Track{
			Path: fmt.Sprintf("MUSIC/%s/t%04d.flac", genre, i), Title: fmt.Sprintf("T%d", i),
			Artist: "A", Album: "B", Genre: genre, TrackNo: i, Year: 1960, Format: "flac",
		})
	}
	return ts
}

func drv(t *testing.T) string {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "MUSIC"), 0o755)
	return root
}

func rule(name, genre string) rules.Rule {
	return rules.Rule{Name: name, Conds: []rules.Cond{{Field: "genre", Op: "is", Value: genre}}}
}

func statuses(p *Plan) map[string]Status {
	m := map[string]Status{}
	for _, it := range p.Items {
		m[it.Name] = it.Status
	}
	return m
}

func TestNewThenUnchangedThenUpdated(t *testing.T) {
	root := drv(t)
	tracks := append(lib(5, "Jazz"), lib(3, "Rock")...)
	f := &rules.File{Playlists: []rules.Rule{rule("Jazz", "Jazz")}}

	p, err := Build(root, f, tracks, now)
	if err != nil {
		t.Fatal(err)
	}
	if st := statuses(p)["Jazz"]; st != New || p.Pending() != 1 {
		t.Fatalf("first plan: %v pending %d", st, p.Pending())
	}
	if _, err := os.Stat(filepath.Join(root, "MUSIC", "Jazz.m3u8")); err == nil {
		t.Fatal("Build wrote to the drive")
	}
	res, err := p.Write()
	if err != nil || len(res.Written) != 1 || res.Written[0] != "MUSIC/Jazz.m3u8" {
		t.Fatalf("Write = %+v, %v", res, err)
	}

	p2, _ := Build(root, f, tracks, now)
	if st := statuses(p2)["Jazz"]; st != Unchanged || p2.Pending() != 0 {
		t.Fatalf("second plan: %v", st)
	}

	f.Playlists[0] = rules.Rule{Name: "Jazz", Conds: []rules.Cond{{Field: "genre", Op: "is", Value: "Jazz"}}, Limit: 2}
	p3, _ := Build(root, f, tracks, now)
	if st := statuses(p3)["Jazz"]; st != Updated {
		t.Fatalf("after editing the rule: %v", st)
	}
	if _, err := p3.Write(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(root, "MUSIC", "Jazz.m3u8"))
	if got := countLines(string(data)); got != 2*2+1 { // header + (EXTINF + path) x 2
		t.Fatalf("file has %d lines:\n%s", got, data)
	}
}

func countLines(s string) int {
	n := 0
	for _, c := range s {
		if c == '\n' {
			n++
		}
	}
	return n
}

func TestForeignPlaylistIsBlockedAndNeverOverwritten(t *testing.T) {
	root := drv(t)
	foreign := filepath.Join(root, "MUSIC", "Jazz.m3u8")
	os.WriteFile(foreign, []byte("mine\n"), 0o644)
	os.WriteFile(filepath.Join(root, "MUSIC", "Dinner.m3u"), []byte("a.mp3\n"), 0o644)
	f := &rules.File{Playlists: []rules.Rule{rule("Jazz", "Jazz"), rule("Rock", "Rock")}}

	p, err := Build(root, f, append(lib(4, "Jazz"), lib(2, "Rock")...), now)
	if err != nil {
		t.Fatal(err)
	}
	st := statuses(p)
	if st["Jazz"] != Blocked || st["Rock"] != New {
		t.Fatalf("statuses = %v", st)
	}
	if len(p.Foreign) != 2 {
		t.Fatalf("foreign = %+v", p.Foreign)
	}
	res, err := p.Write()
	if err != nil || len(res.Written) != 1 || res.Written[0] != "MUSIC/Rock.m3u8" {
		t.Fatalf("Write = %+v, %v", res, err)
	}
	if b, _ := os.ReadFile(foreign); string(b) != "mine\n" {
		t.Fatalf("foreign playlist changed: %q", b)
	}
}

func TestWriteCannotOverwriteFileThatAppearedAfterReview(t *testing.T) {
	root := drv(t)
	p, _ := Build(root, &rules.File{Playlists: []rules.Rule{rule("Jazz", "Jazz")}}, lib(3, "Jazz"), now)
	late := filepath.Join(root, "MUSIC", "Jazz.m3u8")
	os.WriteFile(late, []byte("late\n"), 0o644)
	if _, err := p.Write(); err == nil {
		t.Fatal("Write replaced a file Listwright does not own")
	}
	if b, _ := os.ReadFile(late); string(b) != "late\n" {
		t.Fatalf("file changed: %q", b)
	}
}

func TestCutAtMaxEmptyAndClash(t *testing.T) {
	root := drv(t)
	f := &rules.File{Playlists: []rules.Rule{
		rule("Big", "Jazz"), rule("None", "Polka"), rule("big", "Jazz"),
	}}
	p, err := Build(root, f, lib(MaxTracks+51, "Jazz"), now)
	if err != nil {
		t.Fatal(err)
	}
	big := p.Items[0]
	if !big.Cut || big.Tracks != MaxTracks || big.Matched != MaxTracks+51 {
		t.Fatalf("big = %+v", big)
	}
	st := statuses(p)
	if st["None"] != Empty || st["big"] != Clash {
		t.Fatalf("statuses = %v", st)
	}
	if p.Pending() != 1 {
		t.Fatalf("pending = %d", p.Pending())
	}
}

func TestStyleAndDirFollowTheFile(t *testing.T) {
	root := drv(t)
	f := &rules.File{Dir: ".", Playlists: []rules.Rule{rule("Jazz", "Jazz")}}
	p, err := Build(root, f, lib(2, "Jazz"), now)
	if err != nil {
		t.Fatal(err)
	}
	if p.Items[0].Rel != "Jazz.m3u8" {
		t.Fatalf("rel = %q", p.Items[0].Rel)
	}
	f.Dir = "MUSIC/Playlists"
	p, _ = Build(root, f, lib(2, "Jazz"), now)
	if p.Items[0].Rel != "MUSIC/Playlists/Jazz.m3u8" {
		t.Fatalf("rel = %q", p.Items[0].Rel)
	}
}

func TestPreviewRule(t *testing.T) {
	tracks := lib(1200, "Jazz")
	pv, err := PreviewRule(rules.Rule{Conds: []rules.Cond{{Field: "genre", Op: "is", Value: "jazz"}}}, tracks, now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if pv.Total != 1200 || pv.Kept != 1200 || !pv.Over || len(pv.Sample) != 10 {
		t.Fatalf("preview = %d/%d over=%v sample=%d", pv.Total, pv.Kept, pv.Over, len(pv.Sample))
	}
	r := rules.Rule{Limit: 100, Conds: []rules.Cond{{Field: "genre", Op: "is", Value: "jazz"}}}
	pv, _ = PreviewRule(r, tracks, now, 10)
	if pv.Total != 1200 || pv.Kept != 100 || pv.Over {
		t.Fatalf("limited preview = %+v", pv)
	}
	if _, err := PreviewRule(rules.Rule{Conds: []rules.Cond{{Field: "year", Op: "gte", Value: ""}}}, tracks, now, 10); err == nil {
		t.Fatal("accepted a year with no number")
	}
}

func TestFixedListsKeepOrderAndReportMissing(t *testing.T) {
	root := drv(t)
	tracks := lib(4, "Jazz")
	fx := []Fixed{{Name: "Mine", Paths: []string{tracks[2].Path, tracks[0].Path, "MUSIC/gone.flac", tracks[3].Path}}}
	p, err := BuildAll(root, &rules.File{}, fx, tracks, now)
	if err != nil {
		t.Fatal(err)
	}
	it := p.Items[0]
	if it.Kind != "manual" || it.Status != New || it.Tracks != 3 || it.Missing != 1 {
		t.Fatalf("item = %+v", it)
	}
	if _, err := p.Write(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(root, "MUSIC", "Mine.m3u8"))
	got := string(data)
	i2, i0, i3 := strings.Index(got, "t0002"), strings.Index(got, "t0000"), strings.Index(got, "t0003")
	if !(i2 >= 0 && i2 < i0 && i0 < i3) {
		t.Fatalf("order not kept:\n%s", got)
	}
}

func TestFixedAndSmartShareFileNames(t *testing.T) {
	root := drv(t)
	tracks := lib(2, "Jazz")
	p, _ := BuildAll(root, &rules.File{Playlists: []rules.Rule{rule("Same", "Jazz")}}, []Fixed{{Name: "same", Paths: []string{tracks[0].Path}}}, tracks, now)
	if p.Items[0].Status != New || p.Items[1].Status != Clash {
		t.Fatalf("statuses: %v / %v", p.Items[0].Status, p.Items[1].Status)
	}
}

func TestImportedCopyNeverOverwritesTheOriginal(t *testing.T) {
	root := drv(t)
	tracks := lib(3, "Jazz")
	orig := []byte("#EXTM3U\r\nJazz/t0001.flac\r\n")
	origPath := filepath.Join(root, "MUSIC", "Evening.m3u8")
	os.WriteFile(origPath, orig, 0o644)
	// An import that kept the original's name would be blocked, not written over it:
	p, _ := BuildAll(root, &rules.File{}, []Fixed{{Name: "Evening", Kind: "manual", Paths: []string{tracks[1].Path}}}, tracks, now)
	if p.Items[0].Status != Blocked {
		t.Fatalf("same name: %v", p.Items[0].Status)
	}
	// The copy has its own name, so it is written beside the original.
	p, _ = BuildAll(root, &rules.File{}, []Fixed{{Name: "Evening (copy)", Paths: []string{tracks[1].Path, tracks[2].Path}}}, tracks, now)
	if _, err := p.Write(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(origPath)
	if string(after) != string(orig) {
		t.Fatalf("the original changed:\n%s", after)
	}
	if _, err := os.Stat(filepath.Join(root, "MUSIC", "Evening (copy).m3u8")); err != nil {
		t.Fatal("copy not written")
	}
}
