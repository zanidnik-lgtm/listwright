package ui

import (
	"context"
	"testing"

	"github.com/zanidnik-lgtm/listwright/internal/device"
)

type fakeHW struct{ r device.Reading }

func (f fakeHW) Read(context.Context) (device.Reading, error) { return f.r, nil }

func TestDeviceHardwareUsesTheInterfaceAndCaches(t *testing.T) {
	t.Setenv("LISTWRIGHT_CONFIG_DIR", t.TempDir())
	a := New()
	a.Hardware = fakeHW{device.Reading{WPD: []device.WPDDevice{{ID: `\?\usb#vid_054c&pid_0b0f#1`, Name: "WALKMAN", Firmware: "1.02", PowerPercent: 80}}}}
	st := a.DeviceHardware()
	if st.Mode != device.ModeMTP || st.BatteryPercent != 80 {
		t.Fatalf("%+v", st)
	}
	a.Hardware = nil // a second call within the cache window does not read again
	if again := a.DeviceHardware(); again.BatteryPercent != 80 {
		t.Fatalf("%+v", again)
	}
	b := New()
	b.Hardware = nil
	if st := b.DeviceHardware(); st.Mode != device.ModeUnknown || st.FirmwareText != "Firmware: unknown" {
		t.Fatalf("%+v", st)
	}
}
