package device

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeHW struct {
	r   Reading
	err error
}

func (f fakeHW) Read(ctx context.Context) (Reading, error) { return f.r, f.err }

func node(name, id string, hw ...string) USBNode {
	return USBNode{Name: name, InstanceID: id, HardwareIDs: hw}
}

func TestRevBecomesAVersion(t *testing.T) {
	for in, want := range map[string]string{"0102": "1.02", "0100": "1.00", "0210": "2.10", "zz": ""} {
		if got := revVersion(in); got != want {
			t.Errorf("revVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStorageModeShowsTheDerivedFirmwareAndNoBattery(t *testing.T) {
	r := Reading{USB: []USBNode{node("WALKMAN", `USB\VID_054C&PID_0B0F\123`, `USB\VID_054C&PID_0B0F&REV_0102`, `USB\VID_054C&PID_0B0F`)}}
	st := Assess(r, true)
	if st.Mode != ModeStorage || st.Firmware != "1.02" || st.FirmwareSource != "usb-rev" || !strings.Contains(st.FirmwareText, "Firmware (from USB REV): 1.02") {
		t.Fatalf("%+v", st)
	}
	if st.BatteryKnown || !strings.Contains(st.BatteryText, "not readable in USB storage mode") || !strings.Contains(st.BatteryText, "MTP") {
		t.Fatalf("%+v", st)
	}
	if st.Unverified == "" {
		t.Fatal("not labelled as unverified")
	}
}

func TestAnotherSonyDeviceIsNotTheFirmwareTag(t *testing.T) {
	pad := node("Wireless Controller", `USB\VID_054C&PID_09CC\x`, `USB\VID_054C&PID_09CC&REV_0100`)
	st := Assess(Reading{USB: []USBNode{pad}}, true)
	if st.Firmware != "" || st.FirmwareText != "Firmware: unknown" {
		t.Fatalf("a game controller became the player's firmware: %+v", st)
	}
	// Two unnamed Sony devices that disagree: not guessed.
	a := node("USB Composite Device", `USB\VID_054C&PID_0001\a`, `USB\VID_054C&PID_0001&REV_0100`)
	b := node("USB Composite Device", `USB\VID_054C&PID_0002\b`, `USB\VID_054C&PID_0002&REV_0200`)
	st = Assess(Reading{USB: []USBNode{a, b}}, true)
	if st.Firmware != "" || len(st.Notes) == 0 {
		t.Fatalf("%+v", st)
	}
	// A named player wins over a controller.
	st = Assess(Reading{USB: []USBNode{pad, node("WALKMAN", `USB\VID_054C&PID_0B0F\z`, `USB\VID_054C&PID_0B0F&REV_0102`)}}, true)
	if st.Firmware != "1.02" {
		t.Fatalf("%+v", st)
	}
}

func TestMTPModeGivesBatteryAndFirmware(t *testing.T) {
	r := Reading{WPD: []WPDDevice{
		{ID: `\?\usb#vid_046d&pid_c52b#x`, Name: "Mouse", PowerPercent: 10},
		{ID: `\?\usb#vid_054c&pid_0b0f#123`, Name: "WALKMAN", Firmware: "1.02", PowerPercent: 63, PowerSource: "battery"},
	}}
	st := Assess(r, false)
	if st.Mode != ModeMTP || !st.BatteryKnown || st.BatteryPercent != 63 || st.Firmware != "1.02" || st.FirmwareSource != "wpd" {
		t.Fatalf("%+v", st)
	}
	if !strings.Contains(st.BatteryText, "63%") {
		t.Fatalf("%q", st.BatteryText)
	}
	r.WPD[1].PowerPercent = -1
	if st = Assess(r, false); st.BatteryKnown || !strings.Contains(st.BatteryText, "did not report") {
		t.Fatalf("%+v", st)
	}
}

func TestNothingFoundAndFailuresAreUnknownNotErrors(t *testing.T) {
	st := Assess(Reading{}, false)
	if st.Mode != ModeUnknown || st.FirmwareText != "Firmware: unknown" || st.BatteryKnown {
		t.Fatalf("%+v", st)
	}
	st = ReadStatus(context.Background(), fakeHW{err: errors.New("boom")}, false, time.Second)
	if st.Mode != ModeUnknown || len(st.Notes) == 0 || !strings.Contains(st.Notes[0], "boom") {
		t.Fatalf("%+v", st)
	}
	st = ReadStatus(context.Background(), nil, false, time.Second)
	if st.Mode != ModeUnknown || st.FirmwareText != "Firmware: unknown" {
		t.Fatalf("%+v", st)
	}
}
