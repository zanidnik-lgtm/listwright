package ui

import (
	"context"
	"time"

	"github.com/zanidnik-lgtm/listwright/internal/device"
)

const hardwareTimeout = 20 * time.Second
const hardwareCache = 10 * time.Second

// DeviceHardware says what the system can tell about the connected player's
// firmware and battery. It never fails: when nothing can be read the status says
// "unknown". The read asks Windows (a hidden PowerShell, no prompts) and is cached
// for a few seconds, so the Device page can call it freely.
func (a *App) DeviceHardware() device.HardwareStatus {
	a.hwMu.Lock()
	defer a.hwMu.Unlock()
	if a.hwAt.IsZero() || time.Since(a.hwAt) > hardwareCache {
		a.kmu.Lock()
		have := len(a.roots) > 0
		a.kmu.Unlock()
		hw := a.Hardware
		a.hwLast = device.ReadStatus(context.Background(), hw, have, hardwareTimeout)
		a.hwAt = time.Now()
	}
	return a.hwLast
}
