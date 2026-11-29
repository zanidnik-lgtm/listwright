package device

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIdentify(t *testing.T) {
	cases := []struct {
		label string
		names []string
		body  string
		name  string
		known bool
	}{
		{"WALKMAN", nil, BodyA55, "", false},
		{"NW-A55", nil, BodyA55, "NW-A55", true},
		{"nw-a56", nil, BodyA55, "NW-A56", true},
		{"NW-ZX300", nil, BodyZX, "NW-ZX300", true},
		{"NW-WM1A", nil, BodyZX, "NW-WM1A", true},
		{"WALKMAN", []string{"MUSIC", "model NW-A57 firmware 1.0"}, BodyA55, "NW-A57", true},
		{"SDCARD", []string{"NWZ-A17.txt"}, BodyA55, "NW-A17", true},
		{"", []string{"MUSIC", "Android"}, BodyA55, "", false},
		{"SDCARD", nil, BodyA55, "", false},
	}
	for _, c := range cases {
		m := Identify(c.label, c.names)
		if m.Body != c.body || m.Name != c.name || m.Known != c.known {
			t.Errorf("Identify(%q,%v) = %+v, want body %s name %q known %v", c.label, c.names, m, c.body, c.name, c.known)
		}
	}
}

func TestIdentifyRootReadsSmallFilesOnly(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "MUSIC"), 0o755)
	os.WriteFile(filepath.Join(root, "device.txt"), []byte("Sony NW-ZX507 player"), 0o644)
	m := identifyRoot(root, "WALKMAN")
	if m.Body != BodyZX || m.Name != "NW-ZX507" {
		t.Errorf("small file: %+v", m)
	}
	big := t.TempDir()
	huge := make([]byte, maxIdentFile+10)
	copy(huge, "NW-ZX300")
	os.WriteFile(filepath.Join(big, "notes.txt"), huge, 0o644)
	if m := identifyRoot(big, "WALKMAN"); m.Known {
		t.Errorf("an oversized file was read: %+v", m)
	}
	if m := identifyRoot(filepath.Join(root, "nope"), ""); m.Known || m.Body != BodyA55 {
		t.Errorf("missing root: %+v", m)
	}
}
