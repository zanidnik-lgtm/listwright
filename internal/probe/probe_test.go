package probe

import (
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/library"
)

func TestPickPrefersHardCases(t *testing.T) {
	ts := []library.Track{
		{Path: "MUSIC/a.mp3"},
		{Path: "MUSIC/x/y/z/deep.flac"},
		{Path: "MUSIC/Sigur Rós/1.flac"},
		{Path: "MUSIC/b.mp3"},
	}
	got := Pick(ts, 3)
	if len(got) != 3 || got[0].Path != "MUSIC/Sigur Rós/1.flac" || got[1].Path != "MUSIC/x/y/z/deep.flac" || got[2].Path != "MUSIC/a.mp3" {
		t.Errorf("Pick = %v", got)
	}
}

func TestVariantNamesUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, v := range Variants("MUSIC") {
		n := v.Dir + "/" + FileName(v)
		if seen[n] {
			t.Errorf("duplicate probe %s", n)
		}
		seen[n] = true
	}
}
