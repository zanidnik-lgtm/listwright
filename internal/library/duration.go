package library

import (
	"encoding/binary"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// Duration returns a track's length in whole seconds, or 0 when it cannot be
// told cheaply. The tag reader does not give lengths, so this reads the two
// headers that state one outright: FLAC's STREAMINFO and an MP4/M4A "mvhd".
// MP3 and the rest report 0, which only makes a lyrics lookup more careful.
func Duration(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	switch strings.ToLower(filepath.Ext(path)) {
	case ".flac":
		return flacSeconds(f)
	case ".m4a", ".mp4", ".alac":
		return mp4Seconds(f)
	}
	return 0
}

func flacSeconds(r io.Reader) int {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil || string(head[:]) != "fLaC" {
		return 0
	}
	for {
		var bh [4]byte
		if _, err := io.ReadFull(r, bh[:]); err != nil {
			return 0
		}
		last := bh[0]&0x80 != 0
		typ := bh[0] & 0x7f
		n := int64(bh[1])<<16 | int64(bh[2])<<8 | int64(bh[3])
		if typ == 0 && n >= 18 { // STREAMINFO
			buf := make([]byte, n)
			if _, err := io.ReadFull(r, buf); err != nil {
				return 0
			}
			rate := uint64(buf[10])<<12 | uint64(buf[11])<<4 | uint64(buf[12])>>4
			total := uint64(buf[13]&0x0f)<<32 | uint64(binary.BigEndian.Uint32(buf[14:18]))
			if rate == 0 {
				return 0
			}
			return int(math.Round(float64(total) / float64(rate)))
		}
		if last {
			return 0
		}
		if _, err := io.CopyN(io.Discard, r, n); err != nil {
			return 0
		}
	}
}

func mp4Seconds(f *os.File) int {
	// Walk the top-level boxes to "moov", then its children to "mvhd".
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return 0
	}
	moov, ok := findBox(f, 0, end, "moov")
	if !ok {
		return 0
	}
	mvhd, ok := findBox(f, moov[0], moov[0]+moov[1], "mvhd")
	if !ok {
		return 0
	}
	buf := make([]byte, 32)
	n, _ := f.ReadAt(buf, mvhd[0])
	buf = buf[:n]
	if len(buf) < 20 {
		return 0
	}
	var scale, dur uint64
	if buf[0] == 1 && len(buf) >= 32 {
		scale = uint64(binary.BigEndian.Uint32(buf[20:24]))
		dur = binary.BigEndian.Uint64(buf[24:32])
	} else {
		scale = uint64(binary.BigEndian.Uint32(buf[12:16]))
		dur = uint64(binary.BigEndian.Uint32(buf[16:20]))
	}
	if scale == 0 {
		return 0
	}
	return int(math.Round(float64(dur) / float64(scale)))
}

// findBox returns [payload start, payload size] of the first box named name
// between from and to.
func findBox(f *os.File, from, to int64, name string) ([2]int64, bool) {
	for from+8 <= to {
		var h [8]byte
		if _, err := f.ReadAt(h[:], from); err != nil {
			return [2]int64{}, false
		}
		size := int64(binary.BigEndian.Uint32(h[:4]))
		hdr := int64(8)
		if size == 1 {
			var ext [8]byte
			if _, err := f.ReadAt(ext[:], from+8); err != nil {
				return [2]int64{}, false
			}
			size = int64(binary.BigEndian.Uint64(ext[:]))
			hdr = 16
		} else if size == 0 {
			size = to - from
		}
		if size < hdr {
			return [2]int64{}, false
		}
		if string(h[4:8]) == name {
			return [2]int64{from + hdr, size - hdr}, true
		}
		from += size
	}
	return [2]int64{}, false
}
