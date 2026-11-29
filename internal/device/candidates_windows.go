//go:build windows

package device

import (
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

// Candidates returns every lettered drive that is fixed or removable.
func Candidates() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		switch windows.GetDriveType(windows.StringToUTF16Ptr(root)) {
		case windows.DRIVE_REMOVABLE, windows.DRIVE_FIXED:
			out = append(out, root)
		}
	}
	return out
}

func volumeLabel(root string) string {
	name := make([]uint16, 261)
	err := windows.GetVolumeInformation(windows.StringToUTF16Ptr(root), &name[0], uint32(len(name)), nil, nil, nil, nil, 0)
	if err != nil {
		return filepath.VolumeName(root)
	}
	return syscall.UTF16ToString(name)
}

func space(root string) (free, total uint64) {
	var avail, tot, totFree uint64
	if err := windows.GetDiskFreeSpaceEx(windows.StringToUTF16Ptr(root), &avail, &tot, &totFree); err != nil {
		return 0, 0
	}
	return avail, tot
}
