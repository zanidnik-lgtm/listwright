package sync

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/device"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
)

// Language Study: the A50 series has a Language Study feature that reads the
// LEARNING folder at the storage root. "Send to Language Study" copies chosen
// tracks (they are read from the same storage, and never changed) into
// LEARNING/, keeping the folders below MUSIC/. It uses the same plan, review,
// progress and manifest as Sync music: every copy is recorded in the manifest's
// music list, and only such files are ever replaced.

// StudyDir returns the real name of the LEARNING folder at root, or "LEARNING".
func StudyDir(root string) string {
	if ents, err := os.ReadDir(root); err == nil {
		for _, e := range ents {
			if e.IsDir() && strings.EqualFold(e.Name(), drive.LearningDir) {
				return e.Name()
			}
		}
	}
	return drive.LearningDir
}

// BuildStudy plans copying the tracks at rels (paths relative to root, forward
// slashes, files that are on the storage) into LEARNING/. It writes nothing.
func BuildStudy(root string, rels []string, env Env) (*Plan, error) {
	if env.Free == nil {
		env = DefaultEnv()
	}
	d, err := drive.Open(root)
	if err != nil {
		return nil, err
	}
	music := device.MusicDir(root)
	if music == "" {
		music = "MUSIC"
	}
	study := StudyDir(root)
	p := &Plan{Root: root, MusicDir: study, Libs: []string{root}, libs: []string{root}, env: env,
		Items: []Item{}, Artists: []Artist{}, Collisions: []Collision{}, Skipped: []Skip{}}
	var idb [8]byte
	rand.Read(idb[:])
	p.ID = hex.EncodeToString(idb[:])

	seen := map[string]bool{}
	sorted := append([]string(nil), rels...)
	sort.Strings(sorted)
	for _, rel := range sorted {
		rel = strings.TrimPrefix(filepath.ToSlash(rel), "/")
		if seen[lk(rel)] {
			continue
		}
		seen[lk(rel)] = true
		skip := func(why string) { p.Skipped = append(p.Skipped, Skip{Path: rel, Reason: why}) }
		if !safeStudyRel(rel) {
			skip("not a path inside the storage")
			continue
		}
		if drive.InLearning(rel) {
			skip("already in " + study)
			continue
		}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		fi, serr := os.Stat(abs)
		if serr != nil || !fi.Mode().IsRegular() {
			skip("the file is not on the storage")
			continue
		}
		under := rel
		if first, rest, ok := strings.Cut(rel, "/"); ok && strings.EqualFold(first, music) {
			under = rest
		}
		if nameProblem := strings.Join(nameProblems(under), ""); nameProblem != "" {
			skip(nameProblem)
			continue
		}
		dest := study + "/" + under
		it := Item{Dest: dest, Size: fi.Size(), Kind: Audio, src: Source{Lib: 0, Abs: abs, Rel: under, Size: fi.Size(), ModTime: fi.ModTime(), Kind: Audio}}
		full := filepath.Join(root, filepath.FromSlash(dest))
		entry, owned := d.Music(dest)
		dfi, derr := os.Stat(full)
		switch {
		case derr != nil:
			it.Action = New
		case !dfi.Mode().IsRegular():
			it.Action = Foreign
		case owned && sameSource(entry, it.src) && dfi.Size() == entry.OnPlayerSize():
			it.Action = Present
		case owned:
			it.Action = Changed
		case dfi.Size() == fi.Size():
			it.Action = Present // put there by hand: stays theirs
		default:
			it.Action = Foreign
		}
		switch it.Action {
		case Present:
			p.Present++
		case Foreign:
			p.Foreign++
		case New:
			p.New++
			p.CopyBytes += it.Size
		case Changed:
			p.Changed++
			p.CopyBytes += it.Size
		}
		p.Items = append(p.Items, it)
	}
	if len(p.Items) == 0 && len(rels) > 0 && len(p.Skipped) == len(seen) {
		return p, errors.New("none of the chosen tracks can be sent")
	}
	sort.SliceStable(p.Items, func(i, j int) bool { return lk(p.Items[i].Dest) < lk(p.Items[j].Dest) })
	free, err := env.Free(root)
	if err != nil {
		return nil, err
	}
	p.Free = free
	p.Need = uint64(p.CopyBytes)
	p.Fits = p.Need == 0 || free >= p.Need+Reserve
	return p, nil
}

func safeStudyRel(rel string) bool {
	if rel == "" || strings.ContainsAny(rel, `\:`+"\x00") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.TrimRight(seg, " .") == "" {
			return false
		}
	}
	return true
}

func nameProblems(rel string) []string {
	var out []string
	for _, seg := range strings.Split(path.Clean(rel), "/") {
		if p := nameProblem(seg); p != "" {
			return []string{fmt.Sprintf("%s: %s", seg, p)}
		}
	}
	return out
}
