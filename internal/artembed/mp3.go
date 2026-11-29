package artembed

import (
	"bytes"
	"encoding/binary"
)

const id3DefaultPad = 512

func syncsafeDecode(b []byte) (int, bool) {
	v := 0
	for _, c := range b {
		if c&0x80 != 0 {
			return 0, false
		}
		v = v<<7 | int(c)
	}
	return v, true
}

func syncsafeEncode(v int) []byte {
	return []byte{byte(v >> 21 & 0x7F), byte(v >> 14 & 0x7F), byte(v >> 7 & 0x7F), byte(v & 0x7F)}
}

func deunsync(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		out = append(out, b[i])
		if b[i] == 0xFF && i+1 < len(b) && b[i+1] == 0 {
			i++
		}
	}
	return out
}

func unsync(b []byte) []byte {
	out := make([]byte, 0, len(b)+len(b)/16+1)
	for i := 0; i < len(b); i++ {
		out = append(out, b[i])
		if b[i] == 0xFF && (i+1 == len(b) || b[i+1] == 0 || b[i+1] >= 0xE0) {
			out = append(out, 0)
		}
	}
	return out
}

// id3TotalLen returns the length of the ID3v2 tag at the start of data
// (header + body + footer).
func id3TotalLen(data []byte) (int, error) {
	if len(data) < 10 || string(data[:3]) != "ID3" {
		return 0, malformed("no ID3v2 header")
	}
	size, ok := syncsafeDecode(data[6:10])
	if !ok {
		return 0, malformed("bad ID3v2 size")
	}
	total := 10 + size
	if data[3] == 4 && data[5]&0x10 != 0 {
		total += 10
	}
	if total > len(data) {
		return 0, malformed("truncated ID3v2 tag")
	}
	return total, nil
}

type id3Frame struct {
	id      string
	flags   uint16
	raw     []byte // the whole frame, header included
	payload []byte
}

type id3Tag struct {
	ver, flags byte
	size       int  // body size field of the original tag (capacity for frames + padding)
	total      int  // bytes from file start to the first audio byte
	deunsynced bool // body was de-unsynchronised (v2.2 / v2.3 whole-tag unsync)
	frames     []id3Frame
	tail       bool // unparsable bytes after the last good frame
}

func validFrameID(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return len(s) > 0
}

// parseID3 returns (nil, nil) when data does not start with an ID3v2 tag.
func parseID3(data []byte) (*id3Tag, error) {
	if !bytes.HasPrefix(data, []byte("ID3")) {
		return nil, nil
	}
	total, err := id3TotalLen(data)
	if err != nil {
		return nil, err
	}
	t := &id3Tag{ver: data[3], flags: data[5], total: total}
	if t.ver < 2 || t.ver > 4 {
		return nil, malformed("unsupported ID3v2 version 2.%d", t.ver)
	}
	size, _ := syncsafeDecode(data[6:10])
	t.size = size
	body := data[10 : 10+size]
	switch t.ver {
	case 2:
		if t.flags&0x40 != 0 {
			return nil, malformed("compressed ID3v2.2 tag")
		}
		if t.flags&0x80 != 0 {
			body, t.deunsynced = deunsync(body), true
		}
	case 3:
		if t.flags&0x80 != 0 {
			body, t.deunsynced = deunsync(body), true
		}
	}
	pos := 0
	if t.ver >= 3 && t.flags&0x40 != 0 {
		if len(body) < 4 {
			return nil, malformed("truncated ID3 extended header")
		}
		if t.ver == 3 {
			pos = 4 + int(binary.BigEndian.Uint32(body))
		} else {
			n, ok := syncsafeDecode(body[:4])
			if !ok {
				return nil, malformed("bad ID3 extended header")
			}
			pos = n
		}
		if pos < 4 || pos > len(body) {
			return nil, malformed("bad ID3 extended header size")
		}
	}
	hdr := 10
	if t.ver == 2 {
		hdr = 6
	}
	for pos < len(body) {
		if body[pos] == 0 { // padding
			for _, c := range body[pos:] {
				if c != 0 {
					t.tail = true
					break
				}
			}
			break
		}
		if len(body)-pos < hdr {
			t.tail = true
			break
		}
		var id string
		var n int
		var fl uint16
		switch t.ver {
		case 2:
			id = string(body[pos : pos+3])
			n = int(body[pos+3])<<16 | int(body[pos+4])<<8 | int(body[pos+5])
		case 3:
			id = string(body[pos : pos+4])
			n = int(binary.BigEndian.Uint32(body[pos+4:]))
			fl = binary.BigEndian.Uint16(body[pos+8:])
		default:
			id = string(body[pos : pos+4])
			v, ok := syncsafeDecode(body[pos+4 : pos+8])
			if !ok {
				t.tail = true
			}
			n = v
			fl = binary.BigEndian.Uint16(body[pos+8:])
		}
		if t.tail || !validFrameID(id) || n < 0 || n > len(body)-pos-hdr {
			t.tail = true
			break
		}
		end := pos + hdr + n
		t.frames = append(t.frames, id3Frame{id: id, flags: fl, raw: body[pos:end], payload: body[pos+hdr : end]})
		pos = end
	}
	return t, nil
}

func isPicID(id string) bool { return id == "APIC" || id == "PIC" }

// skipText returns the index just past the NUL-terminated text starting at i.
func skipText(p []byte, i int, enc byte) (int, bool) {
	if enc == 1 || enc == 2 {
		for j := i; j+1 < len(p); j += 2 {
			if p[j] == 0 && p[j+1] == 0 {
				return j + 2, true
			}
		}
		return 0, false
	}
	k := bytes.IndexByte(p[i:], 0)
	if k < 0 {
		return 0, false
	}
	return i + k + 1, true
}

func parsePicPayload(p []byte, v2 bool) (picture, bool) {
	if len(p) < 2 {
		return picture{}, false
	}
	enc := p[0]
	i := 1
	if v2 {
		i += 3 // image format, e.g. "JPG"
	} else {
		j := bytes.IndexByte(p[i:], 0)
		if j < 0 {
			return picture{}, false
		}
		i += j + 1
	}
	if i >= len(p) {
		return picture{}, false
	}
	typ := p[i]
	i++
	j, ok := skipText(p, i, enc)
	if !ok {
		return picture{}, false
	}
	return picture{typ: typ, data: p[j:]}, true
}

func (t *id3Tag) picture(f id3Frame) (picture, bool) {
	p := f.payload
	switch t.ver {
	case 3:
		if f.flags&0x00C0 != 0 { // compressed or encrypted
			return picture{}, false
		}
		if f.flags&0x0020 != 0 {
			if len(p) < 1 {
				return picture{}, false
			}
			p = p[1:]
		}
	case 4:
		if f.flags&0x000C != 0 {
			return picture{}, false
		}
		if f.flags&0x0040 != 0 {
			if len(p) < 1 {
				return picture{}, false
			}
			p = p[1:]
		}
		if f.flags&0x0001 != 0 {
			if len(p) < 4 {
				return picture{}, false
			}
			p = p[4:]
		}
		if f.flags&0x0002 != 0 || t.flags&0x80 != 0 {
			p = deunsync(p)
		}
	}
	return parsePicPayload(p, t.ver == 2)
}

func mp3Pictures(data []byte) ([]picture, error) {
	t, err := parseID3(data)
	if err != nil || t == nil {
		return nil, err
	}
	var out []picture
	for _, f := range t.frames {
		if isPicID(f.id) {
			if p, ok := t.picture(f); ok {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

func mp3AudioHash(data []byte) ([32]byte, error) {
	t, err := parseID3(data)
	if err != nil {
		return [32]byte{}, err
	}
	if t == nil {
		return sum(data), nil
	}
	return sum(data[t.total:]), nil
}

// mp3Fingerprint covers every frame except pictures.
func mp3Fingerprint(data []byte) ([32]byte, error) {
	t, err := parseID3(data)
	if err != nil {
		return [32]byte{}, err
	}
	var buf bytes.Buffer
	if t != nil {
		for _, f := range t.frames {
			if isPicID(f.id) {
				if _, ok := t.picture(f); ok {
					continue
				}
			}
			buf.Write(f.raw)
		}
	}
	return sum(buf.Bytes()), nil
}

// id3PicFrame builds the new front-cover frame for tag version ver.
func id3PicFrame(ver byte, tagUnsync bool, jpeg []byte) []byte {
	var p bytes.Buffer
	var flags uint16
	switch ver {
	case 2:
		p.WriteByte(0)
		p.WriteString("JPG")
	default:
		p.WriteByte(0)
		p.WriteString("image/jpeg")
		p.WriteByte(0)
	}
	p.WriteByte(3) // front cover
	p.WriteByte(0) // empty description
	p.Write(jpeg)
	payload := p.Bytes()
	if ver == 4 && tagUnsync {
		payload = unsync(payload)
		flags = 0x0002
	}
	var f bytes.Buffer
	switch ver {
	case 2:
		n := len(payload)
		f.WriteString("PIC")
		f.Write([]byte{byte(n >> 16), byte(n >> 8), byte(n)})
	case 3:
		f.WriteString("APIC")
		var t [4]byte
		binary.BigEndian.PutUint32(t[:], uint32(len(payload)))
		f.Write(t[:])
		f.Write([]byte{0, 0})
	default:
		f.WriteString("APIC")
		f.Write(syncsafeEncode(len(payload)))
		f.Write([]byte{byte(flags >> 8), byte(flags)})
	}
	f.Write(payload)
	return f.Bytes()
}

func embedMP3(data, jpeg []byte) ([]byte, int, error) {
	t, err := parseID3(data)
	if err != nil {
		return nil, 0, err
	}
	if t == nil {
		frame := id3PicFrame(3, false, jpeg)
		out, err := assembleID3(3, 0, len(frame)+id3DefaultPad, [][]byte{frame}, data)
		return out, 1, err
	}
	if t.tail {
		return nil, 0, ErrUnsupportedLayout
	}
	tagUnsync := t.ver == 4 && t.flags&0x80 != 0
	newFrame := id3PicFrame(t.ver, tagUnsync, jpeg)
	var frames [][]byte
	first, kept := -1, 0
	for _, f := range t.frames {
		if isPicID(f.id) {
			if p, ok := t.picture(f); ok {
				if first < 0 {
					first = len(frames)
				}
				if p.isGoodFront() {
					return nil, 0, ErrAlreadyHasArt
				}
				if p.isBad() {
					continue
				}
				kept++
			}
		}
		frames = append(frames, f.raw)
	}
	if first < 0 {
		first = len(frames)
	}
	frames = append(frames[:first], append([][]byte{newFrame}, frames[first:]...)...)
	used := 0
	for _, f := range frames {
		used += len(f)
	}
	size := used + id3DefaultPad
	if !t.deunsynced && used <= t.size {
		size = t.size // keep the audio where it is; padding absorbs the change
	}
	flags := t.flags &^ 0x50 // no extended header, no footer
	if t.ver < 4 {
		flags &^= 0x80 // body is written without unsynchronisation
	}
	out, err := assembleID3(t.ver, flags, size, frames, data[t.total:])
	return out, kept + 1, err
}

func assembleID3(ver, flags byte, size int, frames [][]byte, audio []byte) ([]byte, error) {
	used := 0
	for _, f := range frames {
		used += len(f)
	}
	if size < used {
		size = used
	}
	if size >= 1<<28 {
		return nil, malformed("ID3 tag too large")
	}
	var out bytes.Buffer
	out.Grow(10 + size + len(audio))
	out.WriteString("ID3")
	out.Write([]byte{ver, 0, flags})
	out.Write(syncsafeEncode(size))
	for _, f := range frames {
		out.Write(f)
	}
	out.Write(make([]byte, size-used))
	out.Write(audio)
	return out.Bytes(), nil
}
