package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/m3u"
	"github.com/zanidnik-lgtm/listwright/internal/rules"
)

func TestMissingFileIsEmpty(t *testing.T) {
	f, err := Store{Dir: t.TempDir()}.Load()
	if err != nil || f.Playlists == nil || len(f.Playlists) != 0 {
		t.Fatalf("Load = %+v, %v", f, err)
	}
}

func TestSaveLoadRoundTripAndCLIReadsIt(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "Listwright")}
	f := &rules.File{Playlists: []rules.Rule{{
		Name: "Jazz", Match: "any", Sort: "year", Limit: 50,
		Conds: []rules.Cond{{Field: "genre", Op: "is", Value: "Jazz"}},
	}}}
	if err := s.Save(f); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || len(got.Playlists) != 1 || got.Playlists[0].Limit != 50 || got.Playlists[0].Match != "any" {
		t.Fatalf("Load = %+v, %v", got, err)
	}
	// The command-line tool loads the same file with rules.Load.
	if _, err := rules.Load(s.RulesPath()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.RulesPath() + ".tmp"); err == nil {
		t.Fatal("temp file left behind")
	}
}

func TestSaveRejectsBadAndDuplicateRules(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	bad := &rules.File{Playlists: []rules.Rule{{Name: "x", Conds: []rules.Cond{{Field: "year", Op: "contains", Value: "1"}}}}}
	if s.Save(bad) == nil {
		t.Fatal("saved an invalid rule")
	}
	dup := &rules.File{Playlists: []rules.Rule{{Name: "A:B"}, {Name: "a_b"}}}
	if s.Save(dup) == nil {
		t.Fatal("saved two playlists with one file name")
	}
	if _, err := os.Stat(s.RulesPath()); err == nil {
		t.Fatal("a failed save wrote a file")
	}
}

func TestSetStyleKeepsRules(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	s.Save(&rules.File{Playlists: []rules.Rule{{Name: "A"}}})
	st := m3u.Style{Ext: ".m3u", BOM: true}
	if err := s.SetStyle(st, "MUSIC/Playlists"); err != nil {
		t.Fatal(err)
	}
	f, _ := s.Load()
	if f.Style == nil || *f.Style != st || f.Dir != "MUSIC/Playlists" || len(f.Playlists) != 1 {
		t.Fatalf("after SetStyle: %+v", f)
	}
}
