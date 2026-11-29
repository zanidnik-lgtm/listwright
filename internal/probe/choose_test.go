package probe

import (
	"strings"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/library"
)

func played(ids ...string) []Result {
	var rs []Result
	for _, id := range ids {
		rs = append(rs, Result{ID: id, Appeared: true, Played: true})
	}
	return rs
}

func TestChoosePrefersLowestNumberInMusicFolder(t *testing.T) {
	rs := append(played("02", "08", "10"), Result{ID: "06", Appeared: true})
	c, err := Choose("MUSIC", rs)
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != "02" || !c.Style.BOM || c.Dir != "" {
		t.Fatalf("choice = %+v", c)
	}
	if len(c.Notes) != 1 || !strings.Contains(c.Notes[0], "Probe 06 appeared but did not play") {
		t.Fatalf("notes = %v", c.Notes)
	}
}

func TestChooseDirForRootAndSubfolderProbes(t *testing.T) {
	c, err := Choose("MUSIC", played("09"))
	if err != nil || c.Dir != "." {
		t.Fatalf("09: %+v, %v", c, err)
	}
	c, err = Choose("MUSIC", played("10"))
	if err != nil || c.Dir != "MUSIC/Playlists" {
		t.Fatalf("10: %+v, %v", c, err)
	}
}

func TestChooseErrors(t *testing.T) {
	if _, err := Choose("MUSIC", nil); err == nil {
		t.Fatal("chose with no results")
	}
	_, err := Choose("MUSIC", []Result{{ID: "01", Appeared: true}})
	if err == nil || !strings.Contains(err.Error(), "none played") {
		t.Fatalf("err = %v", err)
	}
}

func TestFilesCoverEveryVariantAndKey(t *testing.T) {
	picked := []library.Track{{Path: "MUSIC/a.flac", Title: "a"}}
	fs, err := Files("MUSIC", picked)
	if err != nil || len(fs) != len(Variants("MUSIC"))+1 {
		t.Fatalf("Files = %d, %v", len(fs), err)
	}
	if fs[len(fs)-1].Rel != KeyFile {
		t.Fatalf("last = %s", fs[len(fs)-1].Rel)
	}
	if fs[0].Rel != "MUSIC/LISTWRIGHT PROBE 01.m3u8" {
		t.Fatalf("first = %s", fs[0].Rel)
	}
}
