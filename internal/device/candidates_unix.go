//go:build !windows

package device

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"syscall"
)

// Candidates returns the mount points where removable drives appear:
// /Volumes on macOS, /media/$USER and /run/media/$USER on Linux.
func Candidates() []string {
	var bases []string
	if runtime.GOOS == "darwin" {
		bases = []string{"/Volumes"}
	} else {
		name := os.Getenv("USER")
		if u, err := user.Current(); err == nil && u.Username != "" {
			name = u.Username
		}
		bases = []string{filepath.Join("/media", name), filepath.Join("/run/media", name)}
	}
	var out []string
	for _, b := range bases {
		out = append(out, subdirs(b)...)
	}
	return out
}

func subdirs(base string) []string {
	ents, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		p := filepath.Join(base, e.Name())
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

func volumeLabel(root string) string { return filepath.Base(root) }

func space(root string) (free, total uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(root, &st); err != nil {
		return 0, 0
	}
	bs := uint64(st.Bsize)
	return uint64(st.Bavail) * bs, uint64(st.Blocks) * bs
}
