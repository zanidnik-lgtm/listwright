// Package lrccheck finds problems in .lrc lyric files that would make them
// useless on the player. It is read-only: nothing is ever modified.
package lrccheck

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/zanidnik-lgtm/listwright/internal/library"
)

// Problem kinds.
const (
	KindEncoding  = "encoding"
	KindTimestamp = "timestamp"
	KindOrder     = "order"
	KindEmpty     = "empty"
)

const (
	maxTimestampProblems = 10
	maxOrderProblems     = 3
	maxExcerpt           = 80
)

// Problem is one thing wrong with a lyric file.
type Problem struct {
	Kind    string `json:"kind"`
	Line    int    `json:"line"` // 1-based; 0 = whole file
	Text    string `json:"text"`
	Message string `json:"message"`
	Hint    string `json:"hint"`
}

// FileProblems groups the problems of one file.
type FileProblems struct {
	Path     string // relative to root, forward slashes
	Problems []Problem
}

// Report is the result of ScanTree.
type Report struct {
	Files      int // .lrc files read
	Bad        []FileProblems
	Orphans    []string // .lrc files with no same-name track beside them
	Unreadable []string
}

const (
	hintEncoding  = "Re-save the file as UTF-8 (in Notepad: Save As, Encoding: UTF-8)"
	hintTimestamp = "Use [mm:ss.xx], e.g. [01:23.45]"
	hintOrder     = "Lines must go forward in time; check the marked line"
	hintEmpty     = "Delete the file or add the lyrics"
)

var (
	timeRe   = regexp.MustCompile(`^\d{1,3}:[0-5]\d(?:[.:]\d{1,3})?$`)
	offsetRe = regexp.MustCompile(`^[+-]?\d+$`)
	keyRe    = regexp.MustCompile(`^[A-Za-z0-9]{1,8}$`)
	// a '[' that is not closed but plainly meant to be a tag
	openRe = regexp.MustCompile(`^\[\s*\d|^\[[A-Za-z0-9]{1,8}:`)
)

var idTags = map[string]bool{
	"ar": true, "ti": true, "al": true, "au": true, "by": true,
	"length": true, "offset": true, "re": true, "ve": true, "la": true,
}

// CheckFile reads path and checks it. The error is a read error only.
func CheckFile(path string) ([]Problem, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return CheckBytes(data), nil
}

func excerpt(s string) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, "?"))
	if utf8.RuneCountInString(s) <= maxExcerpt {
		return s
	}
	r := []rune(s)
	return string(r[:maxExcerpt-3]) + "..."
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.Split(s, "\n")
}

// timeMs converts a validated "mm:ss[.xx]" body to milliseconds.
func timeMs(c string) int {
	min, rest, _ := strings.Cut(c, ":")
	sec, frac := rest, ""
	if len(rest) > 2 {
		sec, frac = rest[:2], rest[3:]
	}
	m, _ := strconv.Atoi(min)
	s, _ := strconv.Atoi(sec)
	ms := 0
	if frac != "" {
		f, _ := strconv.Atoi(frac)
		switch len(frac) {
		case 1:
			ms = f * 100
		case 2:
			ms = f * 10
		default:
			ms = f
		}
	}
	return (m*60+s)*1000 + ms
}

// CheckBytes checks the content of one .lrc file.
func CheckBytes(data []byte) []Problem {
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE, 0x00, 0x00}), bytes.HasPrefix(data, []byte{0x00, 0x00, 0xFE, 0xFF}):
		return []Problem{{Kind: KindEncoding, Message: "The file is saved as UTF-32, which the player cannot read", Hint: hintEncoding}}
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}), bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return []Problem{{Kind: KindEncoding, Message: "The file is saved as UTF-16, which the player cannot read", Hint: hintEncoding}}
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		line := 1
		for i := 0; i < len(data); {
			r, n := utf8.DecodeRune(data[i:])
			if r == utf8.RuneError && n == 1 {
				break
			}
			if r == '\n' {
				line++
			}
			i += n
		}
		return []Problem{{Kind: KindEncoding, Line: line,
			Message: "The file is not valid UTF-8 (probably Latin-1 or Windows-1253); accented or Greek letters will show as garbage",
			Hint:    hintEncoding}}
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return []Problem{{Kind: KindEmpty, Message: "The file has no content", Hint: hintEmpty}}
	}

	var out []Problem
	badTS, badOrder := 0, 0
	prev, havePrev := 0, false
	addTS := func(n int, text, msg string) {
		badTS++
		if badTS <= maxTimestampProblems {
			out = append(out, Problem{Kind: KindTimestamp, Line: n, Text: excerpt(text), Message: msg, Hint: hintTimestamp})
		}
	}

	for i, raw := range splitLines(string(data)) {
		n := i + 1
		line := strings.TrimLeft(raw, " \t")
		var times []int // leading time tags
		leadingOther := false
		rest := line
		for strings.HasPrefix(rest, "[") {
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				if openRe.MatchString(rest) {
					addTS(n, raw, "A time tag is missing its closing ]")
				}
				break
			}
			c := strings.TrimSpace(rest[1:end])
			key, val, hasColon := strings.Cut(c, ":")
			lk := strings.ToLower(strings.TrimSpace(key))
			switch {
			case hasColon && idTags[lk]:
				leadingOther = true
				if lk == "offset" && !offsetRe.MatchString(strings.TrimSpace(val)) {
					addTS(n, raw, "The [offset:] tag must be a number of milliseconds, like [offset:+500]")
				}
			case timeRe.MatchString(c):
				times = append(times, timeMs(c))
			case len(c) > 0 && c[0] >= '0' && c[0] <= '9', hasColon && keyRe.MatchString(key):
				addTS(n, raw, fmt.Sprintf("[%s] is not a valid time tag or known tag", excerpt(c)))
				leadingOther = true
			default:
				// section marker such as [Chorus]: plain text
				rest = ""
				continue
			}
			rest = rest[end+1:]
		}
		if len(times) == 1 && !leadingOther {
			t := times[0]
			if havePrev && t < prev {
				badOrder++
				if badOrder <= maxOrderProblems {
					out = append(out, Problem{Kind: KindOrder, Line: n, Text: excerpt(raw),
						Message: "This line is earlier than the line before it", Hint: hintOrder})
				}
			}
			prev, havePrev = t, true
		}
	}
	if badTS > maxTimestampProblems {
		out = append(out, Problem{Kind: KindTimestamp, Message: fmt.Sprintf("%d more malformed timestamps", badTS-maxTimestampProblems), Hint: hintTimestamp})
	}
	if badOrder > maxOrderProblems {
		out = append(out, Problem{Kind: KindOrder, Message: fmt.Sprintf("%d more out-of-order lines", badOrder-maxOrderProblems), Hint: hintOrder})
	}
	return out
}

// ScanTree checks every .lrc file under root and finds the ones without a
// same-name track. Output is sorted by path.
func ScanTree(ctx context.Context, root string) (Report, error) {
	var rep Report
	var lrcs []string // relative, forward slashes
	audio := map[string]bool{}

	key := func(rel string) string {
		ext := filepath.Ext(rel)
		return strings.ToLower(strings.TrimSuffix(rel, ext))
	}

	if _, err := os.Stat(root); err != nil {
		return rep, err
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if err != nil {
			if p == root {
				return err
			}
			rep.Unreadable = append(rep.Unreadable, rel)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && library.SkipDir(name) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch {
		case ext == ".lrc":
			lrcs = append(lrcs, rel)
		case library.AudioExt[ext]:
			audio[key(rel)] = true
		}
		return nil
	})
	if err != nil {
		return rep, err
	}

	sort.Strings(lrcs)
	for _, rel := range lrcs {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		if !audio[key(rel)] {
			rep.Orphans = append(rep.Orphans, rel)
		}
		probs, rerr := CheckFile(filepath.Join(root, filepath.FromSlash(rel)))
		if rerr != nil {
			rep.Unreadable = append(rep.Unreadable, rel)
			continue
		}
		rep.Files++
		if len(probs) > 0 {
			rep.Bad = append(rep.Bad, FileProblems{Path: rel, Problems: probs})
		}
	}
	sort.Strings(rep.Unreadable)
	return rep, nil
}
