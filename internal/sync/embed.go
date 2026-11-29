package sync

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/zanidnik-lgtm/listwright/internal/artembed"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
)

// Cover art on the A55 (user-reported, not from Sony): the player ignores
// cover.jpg and folder.jpg and shows only art EMBEDDED in the audio file, and
// only baseline JPEG or non-interlaced PNG. So when a track is copied, and its
// own art is missing or progressive, Listwright embeds a baseline JPEG made from
// the album's cover file into the COPY. The PC file is only read. A file that
// Listwright did not copy is never opened for writing.

// MaxCoverSide is the longest side of an embedded cover.
const MaxCoverSide = 600

// EmbedNote says why a track was left as a plain copy, or that it needs a
// format the embedder cannot write.
type EmbedNote struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

const maxNotes = 50

func dirKey(rel string) string {
	d := path.Dir(rel)
	if d == "." {
		d = ""
	}
	return lk(d)
}

// coverRank orders the cover file names: the first one a folder has is used.
var coverRank = []string{"cover.jpg", "cover.jpeg", "folder.jpg", "folder.jpeg", "cover.png", "folder.png"}

// coversByDir picks, for each folder, the cover file among the PC files.
func coversByDir(files []Source) map[string]Source {
	out := map[string]Source{}
	best := map[string]int{}
	for _, s := range files {
		if s.Kind != Art {
			continue
		}
		rank := -1
		for i, n := range coverRank {
			if strings.EqualFold(path.Base(s.Rel), n) {
				rank = i
			}
		}
		if rank < 0 {
			continue
		}
		k := dirKey(s.Rel)
		if r, ok := best[k]; !ok || rank < r {
			best[k], out[k] = rank, s
		}
	}
	return out
}

// embedEstimate is an upper bound of what embedding one cover adds to a track:
// the re-encoded JPEG is at most a bit bigger than a progressive original.
func embedEstimate(coverSize int64) int64 {
	return artembed.Overhead(int(coverSize + coverSize/4))
}

// coverJPEG reads the cover file and makes the baseline JPEG to embed.
func coverJPEG(coverPath string) ([]byte, error) {
	data, err := os.ReadFile(coverPath)
	if err != nil {
		return nil, err
	}
	out, _, err := artembed.PrepareJPEG(data, MaxCoverSide)
	return out, err
}

// wantsArt says whether the track at file needs art: no embedded picture, or a
// progressive one. A format the embedder cannot write is reported by reason.
func wantsArt(file string) (need bool, reason string) {
	if artembed.ContainerOf(file) == "" {
		return false, "format " + strings.ToLower(filepath.Ext(file)) + " cannot carry embedded art here: left as it is"
	}
	info, err := artembed.Inspect(file)
	if err != nil {
		return false, "could not read its tags: " + err.Error()
	}
	return artembed.NeedsArt(info), ""
}

// EmbedCopies embeds covers into tracks Listwright already copied: it is for the
// cover that "fetch missing cover art" downloaded onto the player after a sync.
// It touches only audio files listed in the manifest's music list, in the folders
// dirs (relative to the root, forward slashes), whose folder holds a cover that
// Listwright itself fetched. Each file is rewritten through a temporary name,
// verified, and renamed over the copy.
func EmbedCopies(ctx context.Context, root string, dirs []string) (embedded int, notes []EmbedNote, err error) {
	d, err := drive.Open(root)
	if err != nil {
		return 0, nil, err
	}
	want := map[string]bool{}
	for _, dir := range dirs {
		want[lk(strings.Trim(dir, "/"))] = true
	}
	note := func(p, why string) {
		if len(notes) < maxNotes {
			notes = append(notes, EmbedNote{Path: p, Reason: why})
		}
	}
	jpegs := map[string][]byte{}
	dirty := false
	for _, e := range d.MusicEntries() {
		if ctx.Err() != nil {
			break
		}
		if e.Kind != string(Audio) || !want[lk(path.Dir(e.Path))] {
			continue
		}
		dir := path.Dir(e.Path)
		cover := ""
		for _, f := range d.FetchedIn(dir) {
			if f.Kind == "cover" {
				cover = f.Path
			}
		}
		if cover == "" {
			continue
		}
		full := filepath.Join(root, filepath.FromSlash(e.Path))
		if fi, serr := os.Stat(full); serr != nil || fi.Size() != e.OnPlayerSize() {
			note(e.Path, "the file changed on the player since Listwright copied it: left alone")
			continue
		}
		need, why := wantsArt(full)
		if why != "" {
			note(e.Path, why)
			continue
		}
		if !need {
			continue
		}
		j, ok := jpegs[lk(dir)]
		if !ok {
			j, err = coverJPEG(filepath.Join(root, filepath.FromSlash(cover)))
			if err != nil {
				note(e.Path, "the fetched cover could not be used: "+err.Error())
				j = nil
			}
			jpegs[lk(dir)] = j
		}
		if j == nil {
			continue
		}
		tmp := full + PartExt
		if eerr := artembed.Embed(full, tmp, j); eerr != nil {
			os.Remove(tmp)
			note(e.Path, "left without embedded art: "+eerr.Error())
			continue
		}
		if rerr := os.Rename(tmp, full); rerr != nil {
			os.Remove(tmp)
			note(e.Path, "left without embedded art: "+rerr.Error())
			continue
		}
		if fi, serr := os.Stat(full); serr == nil {
			e.CopySize = fi.Size()
			if rerr := d.RecordMusic(e); rerr == nil {
				dirty = true
			}
		}
		embedded++
	}
	if dirty {
		if ferr := d.Flush(); ferr != nil {
			return embedded, notes, errors.New("could not save the record of what was changed: " + ferr.Error())
		}
	}
	return embedded, notes, ctx.Err()
}
