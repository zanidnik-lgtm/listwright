package artembed

import (
	"bytes"
	"encoding/binary"
)

const (
	flacStreamInfo = 0
	flacPadding    = 1
	flacPicture    = 6
	flacMaxBlock   = 1<<24 - 1
)

type flacBlock struct {
	typ  byte
	body []byte
}

type flacFile struct {
	prefix     []byte // an ID3v2 tag in front of "fLaC", if any
	blocks     []flacBlock
	audioStart int
}

func parseFLAC(data []byte) (*flacFile, error) {
	f := &flacFile{}
	off := 0
	if bytes.HasPrefix(data, []byte("ID3")) {
		n, err := id3TotalLen(data)
		if err != nil {
			return nil, err
		}
		f.prefix = data[:n]
		off = n
	}
	if len(data)-off < 4 || string(data[off:off+4]) != "fLaC" {
		return nil, malformed("not a FLAC stream")
	}
	off += 4
	for {
		if len(data)-off < 4 {
			return nil, malformed("truncated FLAC block header")
		}
		h := data[off]
		last := h&0x80 != 0
		typ := h & 0x7F
		n := int(data[off+1])<<16 | int(data[off+2])<<8 | int(data[off+3])
		off += 4
		if typ == 127 {
			return nil, malformed("invalid FLAC block type")
		}
		if len(data)-off < n {
			return nil, malformed("truncated FLAC block")
		}
		if len(f.blocks) == 0 && (typ != flacStreamInfo || n != 34) {
			return nil, malformed("FLAC does not start with STREAMINFO")
		}
		f.blocks = append(f.blocks, flacBlock{typ, data[off : off+n]})
		off += n
		if last {
			break
		}
	}
	f.audioStart = off
	return f, nil
}

// parseFLACPicture decodes a METADATA_BLOCK_PICTURE body.
func parseFLACPicture(b []byte) (picture, bool) {
	u32 := func(i int) (int, bool) {
		if i < 0 || i+4 > len(b) {
			return 0, false
		}
		v := binary.BigEndian.Uint32(b[i:])
		if uint64(v) > uint64(len(b)) {
			return 0, false
		}
		return int(v), true
	}
	typ, ok := u32(0)
	if !ok {
		return picture{}, false
	}
	ml, ok := u32(4)
	if !ok {
		return picture{}, false
	}
	i := 8 + ml
	dl, ok := u32(i)
	if !ok {
		return picture{}, false
	}
	i += 4 + dl + 16 // description, width, height, depth, colours
	n, ok := u32(i)
	if !ok {
		return picture{}, false
	}
	i += 4
	if i+n > len(b) {
		return picture{}, false
	}
	return picture{typ: byte(typ), data: b[i : i+n]}, typ >= 0 && typ <= 255
}

func flacPictures(data []byte) ([]picture, error) {
	f, err := parseFLAC(data)
	if err != nil {
		return nil, err
	}
	var out []picture
	for _, bl := range f.blocks {
		if bl.typ != flacPicture {
			continue
		}
		if p, ok := parseFLACPicture(bl.body); ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func flacPictureBody(jpeg []byte, a ArtInfo) []byte {
	const mime = "image/jpeg"
	var b bytes.Buffer
	w := func(v int) {
		var t [4]byte
		binary.BigEndian.PutUint32(t[:], uint32(v))
		b.Write(t[:])
	}
	w(3)
	w(len(mime))
	b.WriteString(mime)
	w(0) // description
	w(a.Width)
	w(a.Height)
	w(24)
	w(0)
	w(len(jpeg))
	b.Write(jpeg)
	return b.Bytes()
}

func flacAudioHash(data []byte) ([32]byte, error) {
	f, err := parseFLAC(data)
	if err != nil {
		return [32]byte{}, err
	}
	return sum(data[f.audioStart:]), nil
}

// flacFingerprint covers everything except pictures and padding.
func flacFingerprint(data []byte) ([32]byte, error) {
	f, err := parseFLAC(data)
	if err != nil {
		return [32]byte{}, err
	}
	var buf bytes.Buffer
	buf.Write(f.prefix)
	for _, bl := range f.blocks {
		if bl.typ == flacPicture {
			if _, ok := parseFLACPicture(bl.body); ok {
				continue
			}
		}
		if bl.typ == flacPadding {
			continue
		}
		buf.WriteByte(bl.typ)
		buf.Write(bl.body)
	}
	return sum(buf.Bytes()), nil
}

func embedFLAC(data, jpeg []byte, a ArtInfo) ([]byte, int, error) {
	f, err := parseFLAC(data)
	if err != nil {
		return nil, 0, err
	}
	if len(jpeg)+64 > flacMaxBlock {
		return nil, 0, malformed("picture too large for a FLAC block")
	}
	oldTotal := 0
	for _, bl := range f.blocks {
		oldTotal += 4 + len(bl.body)
	}
	var blocks []flacBlock
	kept := 0
	for _, bl := range f.blocks {
		if bl.typ == flacPicture {
			if p, ok := parseFLACPicture(bl.body); ok {
				if p.isGoodFront() {
					return nil, 0, ErrAlreadyHasArt
				}
				if p.isBad() {
					continue
				}
				kept++
			}
		}
		blocks = append(blocks, bl)
	}
	nb := flacBlock{flacPicture, flacPictureBody(jpeg, a)}
	at := -1
	for i, bl := range blocks {
		if bl.typ == flacPicture {
			at = i
			break
		}
	}
	if at < 0 {
		for i, bl := range blocks {
			if bl.typ == flacPadding {
				at = i
				break
			}
		}
	}
	if at < 0 {
		at = len(blocks)
	}
	blocks = append(blocks[:at], append([]flacBlock{nb}, blocks[at:]...)...)

	newTotal := 0
	for _, bl := range blocks {
		newTotal += 4 + len(bl.body)
	}
	if d := newTotal - oldTotal; d != 0 {
		for i, bl := range blocks {
			if bl.typ != flacPadding {
				continue
			}
			t := 4 + len(bl.body) // space the padding block occupies
			if r := t - d; r >= 4 {
				blocks[i] = flacBlock{flacPadding, make([]byte, r-4)}
			} else {
				blocks = append(blocks[:i], blocks[i+1:]...)
			}
			break
		}
	}
	var out bytes.Buffer
	out.Grow(len(data) + len(jpeg) + 128)
	out.Write(f.prefix)
	out.WriteString("fLaC")
	for i, bl := range blocks {
		if len(bl.body) > flacMaxBlock {
			return nil, 0, malformed("FLAC block too large")
		}
		h := bl.typ
		if i == len(blocks)-1 {
			h |= 0x80
		}
		n := len(bl.body)
		out.Write([]byte{h, byte(n >> 16), byte(n >> 8), byte(n)})
		out.Write(bl.body)
	}
	out.Write(data[f.audioStart:])
	return out.Bytes(), kept + 1, nil
}
