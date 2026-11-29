//go:build !windows

package device

// SystemHardware is nil off Windows: the firmware tag and the battery show
// "unknown" there.
func SystemHardware() Hardware { return nil }
