package device

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Firmware version and battery level are not files on the drive. Over USB mass
// storage the only hint is the USB device descriptor's bcdDevice (the REV in the
// PnP hardware ID, USB\VID_054C&PID_xxxx&REV_xxxx); in MTP mode Windows Portable
// Devices (WPD) can report the device's firmware version and power level. Both
// are read through a Hardware, so tests use fakes and other systems answer
// "unknown".
//
// UNVERIFIED: nothing here has been run against a real NW-A55. That the REV
// matches Sony's firmware number, and that the A55 answers WPD_DEVICE_POWER_LEVEL
// and WPD_DEVICE_FIRMWARE_VERSION, are assumptions from the Windows APIs and
// from reports; the window labels them as derived.

// SonyVID is Sony's USB vendor ID. It also matches Sony's other USB devices
// (game controllers, headsets), so a match alone does not identify a player.
const SonyVID = "054C"

// USBNode is one Sony USB device node as Windows lists it.
type USBNode struct {
	Name        string   `json:"name"`
	InstanceID  string   `json:"instanceId"`
	Class       string   `json:"class"`
	HardwareIDs []string `json:"hardwareIds"`
}

// WPDDevice is one portable device (MTP) with what WPD said about it.
type WPDDevice struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Firmware     string `json:"firmware"`     // WPD_DEVICE_FIRMWARE_VERSION, "" if not reported
	PowerPercent int    `json:"powerPercent"` // WPD_DEVICE_POWER_LEVEL, -1 if not reported
	PowerSource  string `json:"powerSource"`  // "battery", "external", "" if not reported
}

// Reading is the raw answer of the system.
type Reading struct {
	USB    []USBNode   `json:"usb"`
	WPD    []WPDDevice `json:"wpd"`
	Errors []string    `json:"errors"`
}

// Hardware reads the raw USB and WPD facts. Implementations must not prompt and
// must return within ctx.
type Hardware interface {
	Read(ctx context.Context) (Reading, error)
}

// Modes of a connected player.
const (
	ModeStorage = "storage" // USB mass storage: the drive letters
	ModeMTP     = "mtp"
	ModeUnknown = "unknown"
)

// HardwareStatus is what the Device page shows about the connected player.
type HardwareStatus struct {
	Mode           string   `json:"mode"`
	Firmware       string   `json:"firmware"`       // "" when unknown
	FirmwareSource string   `json:"firmwareSource"` // "usb-rev", "wpd" or ""
	FirmwareText   string   `json:"firmwareText"`   // the line to show
	BatteryKnown   bool     `json:"batteryKnown"`
	BatteryPercent int      `json:"batteryPercent"`
	BatteryText    string   `json:"batteryText"`
	Notes          []string `json:"notes"`
	Unverified     string   `json:"unverified"`
}

const unverifiedNote = "Derived from the system's USB and portable-device data and not yet checked against a real NW-A55."

var revRe = regexp.MustCompile(`(?i)\bREV_([0-9A-F]{4})\b`)
var vidRe = regexp.MustCompile(`(?i)VID_054C`)
var pidRe = regexp.MustCompile(`(?i)PID_([0-9A-F]{4})`)

var playerName = regexp.MustCompile(`(?i)walkman|\bNW-?[A-Z]{1,2}\d`)
var notPlayer = regexp.MustCompile(`(?i)controller|wireless|headset|headphone|dualshock|dualsense|camera|xperia|playstation`)

// revVersion turns the four hex digits of a REV (the bcdDevice, 0x0102) into
// "1.02".
func revVersion(hex4 string) string {
	v, err := strconv.ParseUint(hex4, 16, 16)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x.%02x", v>>8, v&0xff)
}

// Assess decides which devices in r are the player and builds the status. It is
// pure, so tests give it fakes. haveStorage says a drive that looks like the
// player is mounted (so a lone Sony USB device is probably it).
func Assess(r Reading, haveStorage bool) HardwareStatus {
	st := HardwareStatus{Mode: ModeUnknown, BatteryPercent: -1, Notes: []string{}, Unverified: unverifiedNote}
	for _, e := range r.Errors {
		st.Notes = append(st.Notes, e)
	}

	// MTP first: only then can the battery be read.
	var wpd *WPDDevice
	for i := range r.WPD {
		d := &r.WPD[i]
		if vidRe.MatchString(d.ID) || playerName.MatchString(d.Name) {
			if !notPlayer.MatchString(d.Name) {
				wpd = d
				break
			}
		}
	}

	// The USB node: tie the REV to the player, not to the first Sony device.
	type cand struct {
		node USBNode
		pid  string
		rev  string
	}
	var named, others []cand
	for _, n := range r.USB {
		for _, id := range append([]string{n.InstanceID}, n.HardwareIDs...) {
			if !vidRe.MatchString(id) {
				continue
			}
			c := cand{node: n}
			if m := pidRe.FindStringSubmatch(id); m != nil {
				c.pid = strings.ToUpper(m[1])
			}
			if m := revRe.FindStringSubmatch(id); m != nil {
				c.rev = strings.ToUpper(m[1])
			}
			if c.rev == "" {
				continue
			}
			if playerName.MatchString(n.Name) && !notPlayer.MatchString(n.Name) {
				named = append(named, c)
			} else if !notPlayer.MatchString(n.Name) {
				others = append(others, c)
			}
			break
		}
	}
	var usb *cand
	switch {
	case len(named) > 0:
		usb = &named[0]
	case haveStorage || wpd != nil:
		// No node carries the player's name. Accept a Sony device only when all the
		// candidates agree on one product (PID) and revision.
		pids := map[string]bool{}
		for _, c := range others {
			pids[c.pid+"/"+c.rev] = true
		}
		if len(pids) == 1 {
			usb = &others[0]
		} else if len(pids) > 1 {
			st.Notes = append(st.Notes, "Several Sony USB devices are connected, so the firmware tag can't be tied to the player.")
		}
	}

	switch {
	case wpd != nil:
		st.Mode = ModeMTP
		if wpd.Firmware != "" {
			st.Firmware, st.FirmwareSource = wpd.Firmware, "wpd"
			st.FirmwareText = "Firmware (from the player, MTP): " + wpd.Firmware
		}
		if wpd.PowerPercent >= 0 && wpd.PowerPercent <= 100 {
			st.BatteryKnown, st.BatteryPercent = true, wpd.PowerPercent
			st.BatteryText = fmt.Sprintf("Battery: %d%%", wpd.PowerPercent)
			if wpd.PowerSource != "" {
				st.BatteryText += " (" + wpd.PowerSource + ")"
			}
		} else {
			st.BatteryText = "Battery: the player did not report a level over MTP."
		}
	case usb != nil || haveStorage:
		st.Mode = ModeStorage
		st.BatteryText = "Battery: not readable in USB storage mode. Switch the player's USB connection to MTP to see it."
	default:
		st.BatteryText = "Battery: unknown (no player found over USB)."
	}
	if st.Firmware == "" && usb != nil {
		if v := revVersion(usb.rev); v != "" {
			st.Firmware, st.FirmwareSource = v, "usb-rev"
			st.FirmwareText = "Firmware (from USB REV): " + v + " (derived, not verified)"
		}
	}
	if st.FirmwareText == "" {
		st.FirmwareText = "Firmware: unknown"
	}
	return st
}

// ReadStatus reads the system through hw (SystemHardware() in the app) within
// timeout and assesses it. A failure is not an error for the caller: the status
// says "unknown" and carries the reason.
func ReadStatus(ctx context.Context, hw Hardware, haveStorage bool, timeout time.Duration) HardwareStatus {
	if hw == nil {
		return Assess(Reading{Errors: []string{"This system can't be asked about the player's firmware or battery."}}, haveStorage)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	r, err := hw.Read(ctx)
	if err != nil {
		r.Errors = append(r.Errors, "Could not read the player's USB details: "+err.Error())
	}
	return Assess(r, haveStorage)
}
