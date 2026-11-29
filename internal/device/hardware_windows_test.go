//go:build windows

package device

import (
	"context"
	"testing"
	"time"
)

// Runs the real PowerShell bridge once. With no player attached it must come
// back cleanly (no hang, no console window, no panic) and say "unknown".
func TestSystemBridgeIsGracefulWithoutAPlayer(t *testing.T) {
	if testing.Short() {
		t.Skip("starts powershell")
	}
	start := time.Now()
	st := ReadStatus(context.Background(), SystemHardware(), false, 40*time.Second)
	t.Logf("took %v: %+v", time.Since(start), st)
	if st.FirmwareText == "" || st.BatteryText == "" || st.Unverified == "" {
		t.Fatalf("incomplete status: %+v", st)
	}
	for _, n := range st.Notes {
		t.Logf("note: %s", n)
	}
}
