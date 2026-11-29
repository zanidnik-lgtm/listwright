package artembed

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/dhowden/tag"
)

func sum(b []byte) [32]byte { return sha256.Sum256(b) }

func sameFile(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 == nil && err2 == nil {
		if aa == bb || (runtime.GOOS == "windows" && strings.EqualFold(aa, bb)) {
			return true
		}
	}
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}

// Embed writes a copy of src to dst with jpeg added as the front cover. src is
// only read. jpeg must be a baseline JPEG (see PrepareJPEG). Existing
// progressive / interlaced pictures (and front covers the player cannot show)
// are replaced; other pictures are kept; if a good front cover already exists
// the result is ErrAlreadyHasArt. All other tags and the audio payload are
// carried over byte for byte. Unusual layouts yield ErrUnsupportedLayout and
// nothing is written. After writing, dst is read back and verified (picture,
// audio-payload hash, other metadata, and that github.com/dhowden/tag still
// reads it); on any failure dst is removed and an error returned.
func Embed(src, dst string, jpeg []byte) (err error) {
	if sameFile(src, dst) {
		return errors.New("artembed: dst must differ from src")
	}
	ai := InspectImage(jpeg)
	if ai.Format != "jpeg" || ai.Progressive || ai.Width <= 0 || ai.Height <= 0 {
		return errors.New("artembed: Embed needs a baseline JPEG")
	}
	c := ContainerOf(src)
	if c == "" {
		return ErrUnsupported
	}
	data, err := readFile(src)
	if err != nil {
		return err
	}
	written := false
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("artembed: internal error: %v", r)
		}
		if err != nil && written {
			os.Remove(dst)
		}
	}()

	var out []byte
	var wantPics int
	switch c {
	case FLAC:
		out, wantPics, err = embedFLAC(data, jpeg, ai)
	case MP3:
		out, wantPics, err = embedMP3(data, jpeg)
	case M4A:
		out, wantPics, err = embedM4A(data, jpeg)
	}
	if err != nil {
		return err
	}
	written = true
	if err = os.WriteFile(dst, out, 0o644); err != nil {
		return err
	}
	back, err := os.ReadFile(dst)
	if err != nil {
		return err
	}
	return verify(c, data, back, jpeg, wantPics)
}

type tagSnap struct {
	ok                   bool
	title, artist, album string
	pic                  *tag.Picture
}

func readTags(b []byte) tagSnap {
	m, err := tag.ReadFrom(bytes.NewReader(b))
	if err != nil || m == nil {
		return tagSnap{}
	}
	return tagSnap{ok: true, title: m.Title(), artist: m.Artist(), album: m.Album(), pic: m.Picture()}
}

func verify(c Container, src, dst, jpeg []byte, wantPics int) error {
	fail := func(f string, a ...any) error {
		return fmt.Errorf("artembed: verification failed: %s", fmt.Sprintf(f, a...))
	}
	pics, err := readPictures(c, dst)
	if err != nil {
		return fail("output unreadable: %v", err)
	}
	if len(pics) != wantPics {
		return fail("expected %d pictures, found %d", wantPics, len(pics))
	}
	found := false
	for _, p := range pics {
		if p.typ == 3 && bytes.Equal(p.data, jpeg) {
			found = true
		}
	}
	if !found {
		return fail("front cover not present or altered")
	}
	info, err := inspectBytes(c, dst)
	if err != nil {
		return fail("inspect: %v", err)
	}
	if info.Art.Format != "jpeg" || info.Art.Progressive || info.Art.Bytes != len(jpeg) || NeedsArt(info) {
		return fail("inspect reports an unusable cover: %+v", info.Art)
	}

	var audio, meta func([]byte) ([32]byte, error)
	switch c {
	case FLAC:
		audio, meta = flacAudioHash, flacFingerprint
	case MP3:
		audio, meta = mp3AudioHash, mp3Fingerprint
	case M4A:
		audio, meta = m4aAudioHash, m4aFingerprint
	}
	a1, err1 := audio(src)
	a2, err2 := audio(dst)
	if err1 != nil || err2 != nil || a1 != a2 {
		return fail("audio payload differs")
	}
	m1, err1 := meta(src)
	m2, err2 := meta(dst)
	if err1 != nil || err2 != nil || m1 != m2 {
		return fail("other metadata differs")
	}
	if c == M4A {
		if err := verifyChunks(src, dst); err != nil {
			return fail("%v", err)
		}
	}

	st, dt := readTags(src), readTags(dst)
	if st.ok && !dt.ok {
		return fail("tag reader can no longer read the file")
	}
	if dt.ok {
		if st.ok && (st.title != dt.title || st.artist != dt.artist || st.album != dt.album) {
			return fail("title/artist/album changed")
		}
		if c == FLAC && bytes.HasPrefix(dst, []byte("ID3")) {
			return nil // the tag reader reads the leading ID3 tag, not the FLAC blocks
		}
		if dt.pic == nil {
			return fail("tag reader sees no picture")
		}
		if wantPics == 1 && !bytes.Equal(dt.pic.Data, jpeg) {
			return fail("tag reader returns a different picture")
		}
	}
	return nil
}

// verifyChunks checks every stco / co64 entry still points at the same bytes.
func verifyChunks(src, dst []byte) error {
	so, err1 := m4aChunkOffsets(src)
	do, err2 := m4aChunkOffsets(dst)
	if err1 != nil || err2 != nil || len(so) != len(do) {
		return errors.New("chunk tables differ")
	}
	for i := range so {
		s, d := so[i], do[i]
		if s < 0 || d < 0 || s >= int64(len(src)) {
			continue // not a real offset in the source; nothing to compare
		}
		n := int64(64)
		if s+n > int64(len(src)) {
			n = int64(len(src)) - s
		}
		if d+n > int64(len(dst)) || !bytes.Equal(src[s:s+n], dst[d:d+n]) {
			return fmt.Errorf("chunk offset %d no longer points at the same data", i)
		}
	}
	return nil
}
