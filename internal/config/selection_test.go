package config

import (
	"os"
	"reflect"
	"testing"
)

func TestNoSavedSelectionIsNotAnEmptyOne(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	sel, err := s.LoadSelection()
	if err != nil || sel != nil {
		t.Fatalf("first run: %v, %v", sel, err)
	}
	if err := s.SaveSelection(nil); err != nil {
		t.Fatal(err)
	}
	sel, err = s.LoadSelection()
	if err != nil || sel == nil || len(sel.Paths) != 0 {
		t.Fatalf("a saved empty selection must load as one: %v, %v", sel, err)
	}
}

func TestSelectionIsSavedAndLoaded(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	in := []string{"Radiohead/OK Computer/01.flac", `Radiohead\OK Computer\02.flac`, "radiohead/ok computer/01.FLAC", " ", "loose.mp3"}
	if err := s.SaveSelection(in); err != nil {
		t.Fatal(err)
	}
	sel, err := s.LoadSelection()
	if err != nil || sel == nil {
		t.Fatalf("load: %v, %v", sel, err)
	}
	want := []string{"Radiohead/OK Computer/01.flac", "Radiohead/OK Computer/02.flac", "loose.mp3"}
	if !reflect.DeepEqual(sel.Paths, want) {
		t.Fatalf("paths %v, want %v", sel.Paths, want)
	}
	// Settings are a different file and are not touched.
	if _, err := os.Stat(s.SettingsPath()); err == nil {
		t.Fatal("saving the selection wrote settings.json")
	}
}

func TestBrokenSelectionFileIsAnErrorNotAFirstRun(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	os.WriteFile(s.SelectionPath(), []byte("{nope"), 0o600)
	if sel, err := s.LoadSelection(); err == nil || sel != nil {
		t.Fatalf("a damaged file must not read as 'nothing saved' (that would re-seed over it): %v, %v", sel, err)
	}
}
