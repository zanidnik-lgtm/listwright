// Package artembed inspects and embeds cover art in FLAC, MP3 and M4A files.
//
// Why it exists: the Sony NW-A55 ignores folder.jpg / cover.jpg and shows only
// art embedded in the audio file itself. It is also reported (by users; this is
// NOT documented by Sony and has not been verified by this project against a
// real device) to display only baseline JPEG or non-interlaced PNG, and not
// progressive JPEG. Listwright therefore embeds a baseline JPEG into the COPY it
// puts on the player, never into the PC original.
//
// The package is a leaf: standard library only (tests additionally use
// github.com/dhowden/tag to read results back). Everything is done in memory on
// whole files, which is fine for music tracks. Source files are only ever read.
//
// What is supported:
//
//	FLAC  METADATA_BLOCK_PICTURE (type 6); an ID3v2 tag in front of "fLaC" is
//	      carried over untouched.
//	MP3   ID3v2.2 PIC, ID3v2.3 / v2.4 APIC (unsynchronisation, extended header,
//	      footer, frame data-length indicators). ID3v1 and everything after the
//	      tag is audio payload and is never touched.
//	M4A   moov/udta/meta/ilst/covr/data (flags 13 = JPEG, 14 = PNG).
//
// Anything else (ogg, opus, wav, dsf, wma, aac, ape, ...) is unsupported:
// ContainerOf returns "" and callers are expected to skip and list such files.
package artembed

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Container identifies a supported audio container.
type Container string

const (
	FLAC Container = "flac"
	MP3  Container = "mp3"
	M4A  Container = "m4a"
)

// Exported errors.
var (
	// ErrUnsupported: the file's container is not FLAC, MP3 or M4A.
	ErrUnsupported = errors.New("artembed: unsupported container")
	// ErrUnsupportedLayout: the container is supported but this particular
	// file's structure (fragmented MP4, no moov, compressed ID3 tag, ...) cannot
	// be rewritten safely. Nothing is written.
	ErrUnsupportedLayout = errors.New("artembed: unsupported file layout")
	// ErrAlreadyHasArt: the file already has a good (baseline JPEG or
	// non-interlaced PNG) front cover; the caller should not have called Embed.
	ErrAlreadyHasArt = errors.New("artembed: file already has a usable front cover")
	// ErrMalformed: the file is truncated or structurally invalid.
	ErrMalformed = errors.New("artembed: malformed file")
)

func malformed(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrMalformed, fmt.Sprintf(format, a...))
}

// maxFileSize bounds what is read into memory.
const maxFileSize = 2 << 30

// ContainerOf classifies a path by its extension. It returns "" for every
// format that cannot be handled.
func ContainerOf(path string) Container {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".flac":
		return FLAC
	case ".mp3":
		return MP3
	case ".m4a", ".mp4", ".m4b":
		return M4A
	}
	return ""
}

// ArtInfo describes one embedded image.
type ArtInfo struct {
	Present     bool
	Format      string // "jpeg", "png" or "other"
	Progressive bool   // JPEG with a progressive SOF marker, or PNG with interlace=1
	Width       int
	Height      int
	Bytes       int
}

// Info is what Inspect reports about a file.
type Info struct {
	Container Container
	// Art is the best front cover: the first good front cover, else the first
	// front cover, else the first picture of any type. Zero value when the
	// file has no picture.
	Art      ArtInfo
	Pictures int
}

// picture is one embedded picture as found in a container. typ is the
// ID3/FLAC picture type (3 = front cover); M4A has no types, so all are 3.
type picture struct {
	typ  byte
	data []byte
}

func isGood(a ArtInfo) bool {
	return a.Present && (a.Format == "jpeg" || a.Format == "png") && !a.Progressive
}

// isBad reports whether an existing picture must be replaced: progressive /
// interlaced images, and front covers in a format the player cannot show.
func (p picture) isBad() bool {
	a := InspectImage(p.data)
	if a.Progressive {
		return true
	}
	return p.typ == 3 && !isGood(a)
}

func (p picture) isGoodFront() bool {
	return p.typ == 3 && isGood(InspectImage(p.data))
}

func readFile(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, fmt.Errorf("artembed: %s is a directory", path)
	}
	if st.Size() > maxFileSize {
		return nil, fmt.Errorf("artembed: %s is too large (%d bytes)", path, st.Size())
	}
	return os.ReadFile(path)
}

func readPictures(c Container, data []byte) ([]picture, error) {
	switch c {
	case FLAC:
		return flacPictures(data)
	case MP3:
		return mp3Pictures(data)
	case M4A:
		return m4aPictures(data)
	}
	return nil, ErrUnsupported
}

func summarize(c Container, pics []picture) Info {
	info := Info{Container: c, Pictures: len(pics)}
	var firstFront, first *picture
	for i := range pics {
		p := &pics[i]
		if first == nil {
			first = p
		}
		if p.typ == 3 {
			if firstFront == nil {
				firstFront = p
			}
			if p.isGoodFront() {
				info.Art = InspectImage(p.data)
				return info
			}
		}
	}
	switch {
	case firstFront != nil:
		info.Art = InspectImage(firstFront.data)
	case first != nil:
		info.Art = InspectImage(first.data)
	}
	return info
}

// Inspect reads the embedded pictures of a FLAC, MP3 or M4A file. It never
// panics on damaged input; it returns an error instead. A damaged ID3 frame
// area is treated leniently (pictures found before the damage are reported).
func Inspect(path string) (Info, error) {
	c := ContainerOf(path)
	if c == "" {
		return Info{}, ErrUnsupported
	}
	data, err := readHead(path, c)
	if err != nil {
		return Info{}, err
	}
	return inspectBytes(c, data)
}

func inspectBytes(c Container, data []byte) (info Info, err error) {
	defer func() {
		if r := recover(); r != nil {
			info, err = Info{}, malformed("internal error: %v", r)
		}
	}()
	pics, err := readPictures(c, data)
	if err != nil {
		return Info{}, err
	}
	return summarize(c, pics), nil
}

// NeedsArt reports whether the file should get an embedded cover: it has no
// picture, or its picture is one the player is reported not to show (a
// progressive JPEG, an interlaced PNG, or a format other than JPEG / PNG).
func NeedsArt(i Info) bool {
	if !i.Art.Present {
		return true
	}
	return i.Art.Progressive || (i.Art.Format != "jpeg" && i.Art.Format != "png")
}

// Overhead returns an upper bound of how many bytes Embed can add to a file
// for a JPEG of jpegLen bytes: the picture itself (counted twice, to cover
// worst-case ID3 unsynchronisation of a v2.4 tag), frame / atom headers, a
// freshly created tag and its padding, plus a safety margin.
func Overhead(jpegLen int) int64 {
	if jpegLen < 0 {
		jpegLen = 0
	}
	return int64(jpegLen)*2 + 4096
}

// readHead reads just the part of the file that holds the pictures. FLAC and MP3
// keep their tags at the front, so checking a big library does not read every
// audio byte; M4A keeps them in moov, which can be at the end, so it is read
// whole. Anything unexpected falls back to reading the whole file.
func readHead(path string, c Container) ([]byte, error) {
	if c == M4A {
		return readFile(path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() || st.Size() > maxFileSize {
		return readFile(path)
	}
	size := st.Size()
	hdr := make([]byte, 10)
	n, _ := f.ReadAt(hdr, 0)
	pos := int64(0)
	if n == 10 && string(hdr[:3]) == "ID3" {
		pos = 10 + (int64(hdr[6]&0x7f)<<21 | int64(hdr[7]&0x7f)<<14 | int64(hdr[8]&0x7f)<<7 | int64(hdr[9]&0x7f))
		if hdr[5]&0x10 != 0 {
			pos += 10
		}
	}
	end := pos
	if c == FLAC {
		var magic [4]byte
		if m, _ := f.ReadAt(magic[:], pos); m != 4 || string(magic[:]) != "fLaC" {
			return readFile(path)
		}
		end = pos + 4
		for {
			var bh [4]byte
			if m, _ := f.ReadAt(bh[:], end); m != 4 {
				return readFile(path)
			}
			end += 4 + (int64(bh[1])<<16 | int64(bh[2])<<8 | int64(bh[3]))
			if bh[0]&0x80 != 0 {
				break
			}
			if end > size {
				return readFile(path)
			}
		}
	}
	if end > size || end <= 0 {
		return readFile(path)
	}
	buf := make([]byte, end)
	if m, _ := f.ReadAt(buf, 0); int64(m) != end {
		return readFile(path)
	}
	return buf, nil
}
