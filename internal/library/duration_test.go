package library

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestDurationOfFlacAndM4A(t *testing.T) {
	dir := t.TempDir()

	// FLAC: 44100 Hz, 3 minutes 20 seconds of samples, behind a padding block.
	si := make([]byte, 34)
	rate, total := uint64(44100), uint64(44100*200)
	si[10], si[11], si[12] = byte(rate>>12), byte(rate>>4), byte(rate<<4)
	si[13] = byte(total >> 32 & 0x0f)
	binary.BigEndian.PutUint32(si[14:18], uint32(total))
	flac := []byte("fLaC")
	flac = append(flac, 0x01, 0, 0, 4, 0, 0, 0, 0) // PADDING, not last
	flac = append(flac, 0x80, 0, 0, 34)            // STREAMINFO, last
	flac = append(flac, si...)
	fp := filepath.Join(dir, "a.flac")
	os.WriteFile(fp, flac, 0o644)
	if got := Duration(fp); got != 200 {
		t.Fatalf("flac = %d", got)
	}

	// M4A: ftyp, then moov > mvhd (version 0, timescale 1000, 215.4 s).
	box := func(name string, payload []byte) []byte {
		b := make([]byte, 8)
		binary.BigEndian.PutUint32(b, uint32(8+len(payload)))
		copy(b[4:], name)
		return append(b, payload...)
	}
	mv := make([]byte, 100)
	binary.BigEndian.PutUint32(mv[12:], 1000)
	binary.BigEndian.PutUint32(mv[16:], 215400)
	m4a := append(box("ftyp", []byte("M4A \x00\x00\x00\x00")), box("moov", box("mvhd", mv))...)
	mp := filepath.Join(dir, "a.m4a")
	os.WriteFile(mp, m4a, 0o644)
	if got := Duration(mp); got != 215 {
		t.Fatalf("m4a = %d", got)
	}

	// Anything else, or a broken file, is unknown rather than wrong.
	os.WriteFile(filepath.Join(dir, "a.mp3"), []byte("ID3"), 0o644)
	os.WriteFile(filepath.Join(dir, "bad.flac"), []byte("fLaC"), 0o644)
	for _, n := range []string{"a.mp3", "bad.flac", "missing.flac"} {
		if got := Duration(filepath.Join(dir, n)); got != 0 {
			t.Fatalf("%s = %d", n, got)
		}
	}
}
