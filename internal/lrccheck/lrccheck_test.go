package lrccheck

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func kinds(ps []Problem) []string {
	var k []string
	for _, p := range ps {
		k = append(k, p.Kind)
	}
	return k
}

func TestCheckBytes(t *testing.T) {
	bom := "\xEF\xBB\xBF"
	tests := []struct {
		name      string
		in        string
		wantKinds []string
		wantLines []int
	}{
		{"valid synced", "[ar:A]\n[ti:T]\n[offset:+500]\n[00:01.00]one\n[00:02.50]two\n[01:03.123]three\n[01:04:50]four\n", nil, nil},
		{"plain text", "just words\nmore words\n[Chorus]\nla la\n", nil, nil},
		{"utf8 bom ok", bom + "[00:01.00]hi\n", nil, nil},
		{"enhanced word tags", "[00:01.00]<00:01.00>a <00:01.50>b\n", nil, nil},
		{"one-digit minutes valid", "[1:02.00]x\n", nil, nil},
		{"bad seconds", "[00:75.00]x\n", []string{"timestamp"}, []int{1}},
		{"one-digit seconds", "[1:2]x\n", []string{"timestamp"}, []int{1}},
		{"unknown key", "[ab:cd]x\n", []string{"timestamp"}, []int{1}},
		{"missing bracket", "[00:01.00]ok\n[00:02.00 oops\n", []string{"timestamp"}, []int{2}},
		{"bad offset", "[offset:abc]\n[00:01.00]x\n", []string{"timestamp"}, []int{1}},
		{"negative offset", "[offset:-250]\n[00:01.00]x\n", nil, nil},
		{"multi-tag line ignored for order", "[00:10.00]a\n[00:02.00][00:20.00]chorus\n[00:11.00]b\n", nil, nil},
		{"out of order", "[00:10.00]a\n[00:05.00]b\n[00:06.00]c\n", []string{"order"}, []int{2}},
		{"fraction compare", "[00:10.5]a\n[00:10.50]b\n[00:10.499]c\n", []string{"order"}, []int{3}},
		{"crlf", "[00:01.00]a\r\n[00:00.50]b\r\n", []string{"order"}, []int{2}},
		{"lone cr", "[00:01.00]a\r[00:02.00]b\r[bad:x]c", []string{"timestamp"}, []int{3}},
		{"empty", "", []string{"empty"}, []int{0}},
		{"whitespace only", " \r\n\n", []string{"empty"}, []int{0}},
		{"bom only", bom, []string{"empty"}, []int{0}},
		{"utf16le bom", "\xFF\xFE[\x000\x00", []string{"encoding"}, []int{0}},
		{"utf16be bom", "\xFE\xFF\x00[", []string{"encoding"}, []int{0}},
		{"utf32 bom", "\xFF\xFE\x00\x00[\x00\x00\x00", []string{"encoding"}, []int{0}},
		{"latin1", "[00:01.00]ok\n[00:02.00]caf\xE9\n", []string{"encoding"}, []int{2}},
		{"windows-1253 greek", "[00:01.00]\xC1\xE2\xE3\xE4\n", []string{"encoding"}, []int{1}},
		{"valid greek", "[00:01.00]Καλημέρα\n", nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckBytes([]byte(tc.in))
			if !reflect.DeepEqual(kinds(got), tc.wantKinds) {
				t.Fatalf("kinds = %v, want %v (%+v)", kinds(got), tc.wantKinds, got)
			}
			for i, p := range got {
				if p.Line != tc.wantLines[i] {
					t.Errorf("problem %d line = %d, want %d", i, p.Line, tc.wantLines[i])
				}
				if p.Message == "" || p.Hint == "" {
					t.Errorf("problem %d lacks message/hint: %+v", i, p)
				}
				if len([]rune(p.Text)) > 80 {
					t.Errorf("excerpt too long: %d", len([]rune(p.Text)))
				}
			}
		})
	}
}

func TestCaps(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 15; i++ {
		b.WriteString("[1:2]x\n")
	}
	got := CheckBytes([]byte(b.String()))
	if len(got) != 11 || got[10].Line != 0 || !strings.HasPrefix(got[10].Message, "5 more") {
		t.Fatalf("timestamp cap wrong: %d %+v", len(got), got[len(got)-1])
	}
	b.Reset()
	b.WriteString("[10:00.00]top\n")
	for i := 0; i < 6; i++ {
		b.WriteString("[00:01.00]x\n[00:00.50]y\n") // each y goes backwards; x goes forward again? no: x(1.00)<y(0.5) prev
	}
	got = CheckBytes([]byte(b.String()))
	n := 0
	for _, p := range got {
		if p.Kind == "order" {
			n++
		}
	}
	if n != 4 || !strings.Contains(got[len(got)-1].Message, "more") {
		t.Fatalf("order cap wrong: %d %+v", n, got)
	}
}

func TestLongExcerpt(t *testing.T) {
	got := CheckBytes([]byte("[00:99.00]" + strings.Repeat("λ", 200)))
	if len(got) != 1 || len([]rune(got[0].Text)) != 80 {
		t.Fatalf("%+v", got)
	}
}

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanTree(t *testing.T) {
	root := t.TempDir()
	good := "[00:01.00]hi\n"
	write(t, root, "A/one.mp3", "x")
	write(t, root, "A/one.lrc", good)
	write(t, root, "A/TWO.FLAC", "x")
	write(t, root, "A/two.lrc", good)             // case differs: not an orphan
	write(t, root, "A/three.lrc", good)           // orphan
	write(t, root, "A/four.lrc", "[00:99.00]x\n") // bad + orphan
	write(t, root, "A/five.txt", "x")
	write(t, root, "A/five.lrc", good)           // orphan: txt is not audio
	write(t, root, "A/._one.lrc", "junk")        // skipped
	write(t, root, "A/.hidden.lrc", "junk")      // skipped
	write(t, root, ".git/x.lrc", "junk")         // hidden dir skipped
	write(t, root, "$RECYCLE.BIN/x.lrc", "junk") // system dir skipped
	write(t, root, "B/sub/six.m4a", "x")
	write(t, root, "B/six.lrc", good)             // other folder: orphan
	write(t, root, "B/sub/six.lrc", "\xFF\xFEab") // utf16 bad, not orphan
	write(t, root, "B/sub/seven.LRC", "")         // empty + orphan, upper ext

	rep, err := ScanTree(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Files != 8 {
		t.Errorf("Files = %d, want 8", rep.Files)
	}
	wantOrph := []string{"A/five.lrc", "A/four.lrc", "A/three.lrc", "B/six.lrc", "B/sub/seven.LRC"}
	if !reflect.DeepEqual(rep.Orphans, wantOrph) {
		t.Errorf("orphans = %v, want %v", rep.Orphans, wantOrph)
	}
	var bad []string
	for _, f := range rep.Bad {
		bad = append(bad, f.Path)
	}
	wantBad := []string{"A/four.lrc", "B/sub/seven.LRC", "B/sub/six.lrc"}
	if !reflect.DeepEqual(bad, wantBad) {
		t.Errorf("bad = %v, want %v", bad, wantBad)
	}
	if len(rep.Unreadable) != 0 {
		t.Errorf("unreadable = %v", rep.Unreadable)
	}
}

func TestScanTreeCancelAndMissingRoot(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.lrc", "x")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ScanTree(ctx, root); err == nil {
		t.Error("want error on cancelled context")
	}
	if _, err := ScanTree(context.Background(), filepath.Join(root, "nope")); err == nil {
		t.Error("want error on missing root")
	}
}

func TestCheckFileMissing(t *testing.T) {
	if _, err := CheckFile(filepath.Join(t.TempDir(), "x.lrc")); err == nil {
		t.Error("want error")
	}
}
