package sync

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/drive"
)

func TestSendToLanguageStudyCopiesIntoLearningAndRecordsIt(t *testing.T) {
	r := newRig(t)
	put(t, filepath.Join(r.lib, "Fr", "Alb", "01.mp3"), "aaaa")
	put(t, filepath.Join(r.lib, "Fr", "Alb", "02.mp3"), "bbbbbb")
	r.run(r.plan(Options{}))

	p, err := BuildStudy(r.player, []string{"MUSIC/Fr/Alb/01.mp3", "MUSIC/Fr/Alb/01.mp3", "MUSIC/nope.mp3", "../x.mp3", "LEARNING/old.mp3"}, r.env())
	if err != nil {
		t.Fatal(err)
	}
	if p.New != 1 || len(p.Skipped) != 3 || p.MusicDir != "LEARNING" {
		t.Fatalf("plan: new %d skipped %+v", p.New, p.Skipped)
	}
	res, err := p.Run(context.Background(), nil)
	if err != nil || res.Copied != 1 {
		t.Fatalf("run: %+v %v", res, err)
	}
	got, err := os.ReadFile(filepath.Join(r.player, "LEARNING", "Fr", "Alb", "01.mp3"))
	if err != nil || string(got) != "aaaa" {
		t.Fatalf("copy: %q %v", got, err)
	}
	if b, _ := os.ReadFile(r.onPlayer("Fr/Alb/01.mp3")); string(b) != "aaaa" {
		t.Fatal("the source changed")
	}
	d, _ := drive.Open(r.player)
	if _, ok := d.Music("LEARNING/Fr/Alb/01.mp3"); !ok {
		t.Fatal("the copy is not in the manifest")
	}
	// Planning again: nothing to do. A sync that removes things leaves LEARNING alone.
	if again, _ := BuildStudy(r.player, []string{"MUSIC/Fr/Alb/01.mp3"}, r.env()); again.Present != 1 || again.New != 0 {
		t.Fatalf("second study plan: %+v", again)
	}
	os.RemoveAll(r.lib) // the PC library "disappears"
	os.MkdirAll(r.lib, 0o755)
	put(t, filepath.Join(r.lib, "other.mp3"), "zz")
	sp := r.plan(Options{Remove: true})
	for _, it := range sp.Items {
		if it.Action == Remove && drive.InLearning(it.Dest) {
			t.Fatalf("a Language Study copy was planned for removal: %s", it.Dest)
		}
	}
	if sp.Orphaned != 0 {
		t.Fatalf("a Language Study copy counted as orphaned: %d", sp.Orphaned)
	}
}

func TestLanguageStudyNeverReplacesAForeignFile(t *testing.T) {
	r := newRig(t)
	put(t, r.onPlayer("A/x.mp3"), "new")
	own := filepath.Join(r.player, "LEARNING", "A", "x.mp3")
	put(t, own, "mine!!")
	p, err := BuildStudy(r.player, []string{"MUSIC/A/x.mp3"}, r.env())
	if err != nil || p.Foreign != 1 || p.New != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	p.Run(context.Background(), nil)
	if b, _ := os.ReadFile(own); string(b) != "mine!!" {
		t.Fatal("a file Listwright did not copy was replaced")
	}
}
