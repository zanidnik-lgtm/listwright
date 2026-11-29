package sync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/artembed"
	"github.com/zanidnik-lgtm/listwright/internal/drive"
)

// embedFailed says the embedding step failed (the copy itself may be fine).
type embedFailed struct{ err error }

func (e *embedFailed) Error() string { return e.err.Error() }

// PartExt ends the temporary name a file has while it is being copied. It is
// not an audio extension, so a leftover is never scanned as a track.
const PartExt = ".lwpart"

// copyChunk is how much is copied between checks for cancel (and progress).
var copyChunk = 1 << 20

// flushEvery is how many recorded changes the manifest waits for before it is
// written. A pulled cable loses at most this many records, and a file that was
// copied but not recorded is only ever treated as the user's own.
const flushEvery = 100

// progressEvery is the least time between two progress reports within a file.
var progressEvery = 100 * time.Millisecond

// Progress is reported while Run works.
type Progress struct {
	Phase      string `json:"phase"` // "copy" or "remove"
	File       string `json:"file"`
	FilesDone  int    `json:"filesDone"`
	FilesTotal int    `json:"filesTotal"`
	BytesDone  int64  `json:"bytesDone"`
	BytesTotal int64  `json:"bytesTotal"`
}

// Result is what Run did.
type Result struct {
	Copied  int `json:"copied"`
	Updated int `json:"updated"`
	Removed int `json:"removed"`
	// Also removed with the tracks: fetched lyrics and covers, and empty folders.
	RemovedLyrics  int `json:"removedLyrics"`
	RemovedCovers  int `json:"removedCovers"`
	RemovedFolders int `json:"removedFolders"`
	Skipped        int `json:"skipped"` // changed on the player since the review: left alone
	// Cover art embedded in the copies (see embed.go), and the tracks that stayed
	// plain copies with the reason.
	Embedded       int         `json:"embedded"`
	EmbedNotes     []EmbedNote `json:"embedNotes"`
	EmbedNotesMore int         `json:"embedNotesMore"`
	Failed         int         `json:"failed"`
	Bytes          int64       `json:"bytes"`
	Cancelled      bool        `json:"cancelled"`
	NoSpace        bool        `json:"noSpace"`
	Errors         []string    `json:"errors"`
}

func isNoSpace(err error) bool {
	var no syscall.Errno
	if errors.As(err, &no) {
		if no == syscall.ENOSPC {
			return true
		}
		return runtime.GOOS == "windows" && (no == 112 || no == 39) // ERROR_DISK_FULL, ERROR_HANDLE_DISK_FULL
	}
	return false
}

// destOK reports whether dest is a plain path inside the MUSIC folder.
func destOK(music, dest string) bool {
	if !strings.HasPrefix(lk(dest), lk(music)+"/") {
		return false
	}
	for _, seg := range strings.Split(dest, "/") {
		if seg == "" || strings.TrimRight(seg, " .") == "" || strings.ContainsAny(seg, `\:`) {
			return false
		}
	}
	return true
}

// Run does the plan: it copies and replaces files, then (if the plan asks for it)
// removes files Listwright copied earlier. Cancelling ctx stops it within one
// chunk; the file being copied is deleted, nothing half-written is left, and the
// manifest lists exactly the files that were completed. report may be nil.
func (p *Plan) Run(ctx context.Context, report func(Progress)) (res Result, err error) {
	res.Errors = []string{}
	res.EmbedNotes = []EmbedNote{}
	d, err := drive.Open(p.Root)
	if err != nil {
		return res, err
	}
	dirty := 0
	flush := func() {
		if dirty == 0 {
			return
		}
		if ferr := d.Flush(); ferr != nil {
			if err == nil {
				err = fmt.Errorf("could not save the record of what was copied: %w", ferr)
			}
			return
		}
		dirty = 0
	}
	defer flush()
	fail := func(msg string) {
		res.Failed++
		if len(res.Errors) < 50 {
			res.Errors = append(res.Errors, msg)
		}
	}

	var todo, removals []Item
	var total, room int64
	for _, it := range p.Items {
		switch {
		case it.Action == Remove && p.Options.Remove && p.RemoveBlocked == "":
			removals = append(removals, it)
		case (it.Action == New || it.Action == Changed) && !it.Skip:
			todo = append(todo, it)
			total += it.Size
			room += it.embedEst
		}
	}
	if total > 0 {
		free, ferr := p.env.Free(p.Root)
		if ferr != nil {
			return res, ferr
		}
		if free < uint64(total+room)+Reserve {
			res.NoSpace = true
			return res, fmt.Errorf("%w: needs %d bytes, %d free", ErrNoSpace, total+room, free)
		}
	}

	var done int64
	last := time.Time{}
	emit := func(phase, file string, n, count int, force bool) {
		if report == nil || (!force && time.Since(last) < progressEvery) {
			return
		}
		last = time.Now()
		report(Progress{Phase: phase, File: file, FilesDone: n, FilesTotal: count, BytesDone: done, BytesTotal: total})
	}

	for i, it := range todo {
		if ctx.Err() != nil {
			res.Cancelled = true
			break
		}
		emit("copy", it.Dest, i, len(todo), true)
		if !destOK(p.MusicDir, it.Dest) {
			fail(it.Dest + ": not a path inside " + p.MusicDir)
			continue
		}
		full := filepath.Join(p.Root, filepath.FromSlash(it.Dest))
		_, owned := d.Music(it.Dest)
		_, serr := os.Stat(full)
		if (it.Action == New && serr == nil && !owned) || (it.Action == Changed && !owned) {
			res.Skipped++ // the player changed since the review: never overwrite what is not ours
			done += it.Size
			continue
		}
		before := done
		onBytes := func(n int64) {
			done += n
			emit("copy", it.Dest, i, len(todo), false)
		}
		note := func(why string) {
			if len(res.EmbedNotes) < maxNotes {
				res.EmbedNotes = append(res.EmbedNotes, EmbedNote{Path: it.Dest, Reason: why})
			} else {
				res.EmbedNotesMore++
			}
		}
		var jpeg []byte
		if p.Options.Embed && it.Kind == Audio && it.cover != "" {
			if need, why := wantsArt(it.src.Abs); why != "" {
				note(why)
			} else if need {
				var jerr error
				if jpeg, jerr = coverJPEG(it.cover); jerr != nil {
					note("the cover could not be used: " + jerr.Error())
					jpeg = nil
				}
			}
		} else if p.Options.Embed && it.Kind == Audio && artembed.ContainerOf(it.src.Abs) == "" && p.hasCover[dirKey(it.src.Rel)] {
			note("format " + strings.ToLower(filepath.Ext(it.src.Abs)) + " cannot carry embedded art here: copied as it is")
		}
		cerr := copyFile(ctx, it.src.Abs, full, it.Size, p.Root, jpeg, onBytes)
		var embedded int64
		if jpeg != nil {
			if ee := (*embedFailed)(nil); errors.As(cerr, &ee) { // fall back to the plain copy
				note("copied without art: " + ee.err.Error())
				done = before
				cerr = copyFile(ctx, it.src.Abs, full, it.Size, p.Root, nil, onBytes)
			} else if cerr == nil {
				embedded = 1
			}
		}
		switch {
		case cerr == nil:
		case errors.Is(cerr, context.Canceled):
			res.Cancelled = true
		case isNoSpace(cerr):
			res.NoSpace = true
			fail(it.Dest + ": the player is full")
		default:
			fail(it.Dest + ": " + cerr.Error())
		}
		if cerr != nil {
			done = before + it.Size
			if res.Cancelled || res.NoSpace {
				break
			}
			continue
		}
		var copySize int64
		if embedded == 1 {
			if fi, serr := os.Stat(full); serr == nil {
				copySize = fi.Size()
			}
			res.Embedded++
		}
		if rerr := d.RecordMusic(drive.MusicEntry{Path: it.Dest, Size: it.Size, MTime: it.src.ModTime.UnixNano(), CopySize: copySize, Kind: string(it.Kind), From: p.libs[it.src.Lib]}); rerr != nil {
			fail(it.Dest + ": " + rerr.Error())
			continue
		}
		dirty++
		res.Bytes += it.Size
		if it.Action == New {
			res.Copied++
		} else {
			res.Updated++
		}
		if dirty >= flushEvery {
			flush()
		}
	}
	flush() // the manifest is correct before any removal starts

	if !res.Cancelled && !res.NoSpace {
		musicFull := filepath.Join(p.Root, filepath.FromSlash(p.MusicDir))
		var tracks []string  // audio files removed, for the covers and the empty folders
		var touched []string // folders that lost a file
		dropFetched := func(rel string) bool {
			if rerr := d.RemoveFetched(rel); rerr != nil {
				fail(rel + ": " + rerr.Error())
				return false
			}
			dirty++
			touched = append(touched, path.Dir(rel))
			return true
		}
		for i, it := range removals {
			if ctx.Err() != nil {
				res.Cancelled = true
				break
			}
			emit("remove", it.Dest, i, len(removals), true)
			if !destOK(p.MusicDir, it.Dest) {
				fail(it.Dest + ": not a path inside " + p.MusicDir)
				continue
			}
			if rerr := d.RemoveMusic(it.Dest); rerr != nil { // refuses anything Listwright did not copy
				fail(it.Dest + ": " + rerr.Error())
				continue
			}
			dirty++
			res.Removed++
			touched = append(touched, path.Dir(it.Dest))
			if it.Kind == Audio {
				tracks = append(tracks, it.Dest)
				if l, ok := lyricsFor(d, p.MusicDir, it.Dest); ok && dropFetched(l) {
					res.RemovedLyrics++
				}
			}
			if dirty >= flushEvery {
				flush()
			}
		}
		// A cover goes only when its album folder holds no audio any more (checked
		// on the drive now, not at the review).
		seen := map[string]bool{}
		for _, t := range tracks {
			dir := path.Dir(t)
			if seen[lk(dir)] {
				continue
			}
			seen[lk(dir)] = true
			for _, c := range coversFor(d, p.Root, p.MusicDir, dir, nil) {
				if dropFetched(c) {
					res.RemovedCovers++
				}
			}
		}
		flush()
		for _, dir := range touched {
			res.RemovedFolders += pruneEmpty(filepath.Join(p.Root, filepath.FromSlash(dir)), musicFull)
		}
	}
	emit("done", "", len(todo), len(todo), true)
	return res, err
}

// pruneEmpty removes dir and its parents while they are empty, never
// reaching musicFull itself.
func pruneEmpty(dir, musicFull string) (n int) {
	for lk(filepath.Clean(dir)) != lk(filepath.Clean(musicFull)) && inside(musicFull, dir) {
		if os.Remove(dir) != nil { // not empty, or in use: stop
			return n
		}
		n++
		dir = filepath.Dir(dir)
	}
	return n
}

// copyFile writes src to a temporary name beside dst, checks the size, and renames
// it into place. With embed set, the copy is made by artembed.Embed instead
// (the source is only read), and a failure of that step comes back as
// *embedFailed so the caller can fall back to a plain copy. On any failure or cancel the temporary file (and any folder this
// call made) is removed, so no partial file is left behind.
func copyFile(ctx context.Context, src, dst string, size int64, root string, embed []byte, onBytes func(int64)) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	// Remember which folders do not exist yet, to take them away again on failure.
	var made []string
	for dir := filepath.Dir(dst); ; dir = filepath.Dir(dir) {
		if _, serr := os.Stat(dir); serr == nil || lk(filepath.Clean(dir)) == lk(filepath.Clean(root)) {
			break
		}
		made = append(made, dir)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + PartExt
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		for _, dir := range made {
			os.Remove(dir)
		}
		return err
	}
	defer func() {
		if err != nil {
			out.Close()
			os.Remove(tmp)
			for _, dir := range made { // deepest first
				if os.Remove(dir) != nil {
					break
				}
			}
		}
	}()

	if embed != nil {
		out.Close()
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if eerr := artembed.Embed(src, tmp, embed); eerr != nil {
			return &embedFailed{eerr}
		}
		fi, serr := os.Stat(tmp)
		if serr != nil {
			return serr
		}
		if fi.Size() < size { // adding a picture never makes a file smaller
			return &embedFailed{fmt.Errorf("the result is %d bytes, smaller than the original %d", fi.Size(), size)}
		}
		onBytes(size)
		return os.Rename(tmp, dst)
	}
	buf := make([]byte, copyChunk)
	var n int64
	for {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		r, rerr := in.Read(buf)
		if r > 0 {
			if _, werr := out.Write(buf[:r]); werr != nil {
				return werr
			}
			n += int64(r)
			onBytes(int64(r))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if n != size {
		return fmt.Errorf("the file changed while it was being copied (%d bytes read, %d expected)", n, size)
	}
	if err := out.Close(); err != nil {
		return err
	}
	fi, serr := os.Stat(tmp)
	if serr != nil {
		return serr
	}
	if fi.Size() != size {
		return fmt.Errorf("the copy is %d bytes, expected %d", fi.Size(), size)
	}
	// The copy keeps its own modification time: "added" in a smart playlist means
	// when the file reached the player.
	return os.Rename(tmp, dst)
}
