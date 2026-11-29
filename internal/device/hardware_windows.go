//go:build windows

package device

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"unicode/utf16"
)

// SystemHardware reads USB and WPD facts through a small PowerShell bridge:
// `powershell -NoProfile -NonInteractive`, a hidden window, no stdin, killed when
// the context ends. The script only reads: Win32_PnPEntity for the Sony USB
// nodes, and WPD (COM, compiled inline) for the firmware version and power level
// of portable devices whose ID carries Sony's vendor ID.
//
// UNVERIFIED on a real NW-A55. The WPD interop declarations (interface IDs and
// vtable order) are written from the Windows SDK headers and have only been run
// with no player connected, where they find no device and answer nothing.
func SystemHardware() Hardware { return psHardware{} }

type psHardware struct{}

func (psHardware) Read(ctx context.Context) (Reading, error) {
	var r Reading
	enc := utf16.Encode([]rune(bridgeScript))
	buf := make([]byte, 0, len(enc)*2)
	for _, u := range enc {
		buf = append(buf, byte(u), byte(u>>8))
	}
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-NoLogo", "-STA", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", base64.StdEncoding.EncodeToString(buf))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return r, errors.New("timed out")
		}
		return r, err
	}
	text := strings.TrimSpace(out.String())
	if i := strings.Index(text, "{"); i > 0 {
		text = text[i:]
	}
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		return r, errors.New("unreadable answer from the system")
	}
	return r, nil
}

const bridgeScript = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$out = [ordered]@{ usb = @(); wpd = @(); errors = @() }
try {
  $nodes = @(Get-CimInstance -ClassName Win32_PnPEntity -Filter "PNPDeviceID LIKE 'USB\\VID_054C%'")
  foreach ($n in $nodes) {
    $out.usb += [ordered]@{ name = [string]$n.Name; instanceId = [string]$n.PNPDeviceID; class = [string]$n.PNPClass; hardwareIds = @($n.HardwareID | ForEach-Object { [string]$_ }) }
  }
} catch { $out.errors += ('USB: ' + $_.Exception.Message) }
try {
  Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;
namespace LwWpd {
  [StructLayout(LayoutKind.Sequential, Pack = 4)] public struct PropertyKey { public Guid fmtid; public uint pid; }
  [ComImport, Guid("0AF10CEC-2ECD-4B92-9581-34F6AE0637F3")] public class ManagerClass { }
  [ComImport, Guid("728A21C5-3D9E-48D7-9810-864848F0F404")] public class DeviceClass { }
  [ComImport, Guid("0C15D503-D017-47CE-9016-7B3F978721CC")] public class ValuesClass { }
  [ComImport, Guid("DE2D022D-2480-43BE-97F0-D1FA2CF98F4F")] public class KeysClass { }
  [ComImport, InterfaceType(ComInterfaceType.InterfaceIsIUnknown), Guid("A1567595-4C2F-4574-A6FA-ECEF917B9A40")]
  public interface IManager {
    [PreserveSig] int GetDevices([In, Out, MarshalAs(UnmanagedType.LPArray, ArraySubType = UnmanagedType.LPWStr)] string[] ids, [In, Out] ref uint count);
    [PreserveSig] int RefreshDeviceList();
    [PreserveSig] int GetDeviceFriendlyName([MarshalAs(UnmanagedType.LPWStr)] string id, [In, Out, MarshalAs(UnmanagedType.LPWStr)] StringBuilder name, [In, Out] ref uint len);
  }
  [ComImport, InterfaceType(ComInterfaceType.InterfaceIsIUnknown), Guid("6848F6F2-3155-4F86-B6F5-263EEEAB3143")]
  public interface IValues {
    [PreserveSig] int GetCount(ref uint n);
    [PreserveSig] int GetAt(uint i, IntPtr key, IntPtr value);
    [PreserveSig] int SetValue(ref PropertyKey key, IntPtr value);
    [PreserveSig] int GetValue(ref PropertyKey key, IntPtr value);
    [PreserveSig] int SetStringValue(ref PropertyKey key, [MarshalAs(UnmanagedType.LPWStr)] string value);
    [PreserveSig] int GetStringValue(ref PropertyKey key, [MarshalAs(UnmanagedType.LPWStr)] out string value);
    [PreserveSig] int SetUnsignedIntegerValue(ref PropertyKey key, uint value);
    [PreserveSig] int GetUnsignedIntegerValue(ref PropertyKey key, out uint value);
  }
  [ComImport, InterfaceType(ComInterfaceType.InterfaceIsIUnknown), Guid("DADA2357-E0AD-492E-98DB-DD61C53BA353")]
  public interface IKeys {
    [PreserveSig] int GetCount(ref uint n);
    [PreserveSig] int GetAt(uint i, IntPtr key);
    [PreserveSig] int Add(ref PropertyKey key);
  }
  [ComImport, InterfaceType(ComInterfaceType.InterfaceIsIUnknown), Guid("7F6D695C-03DF-4439-A809-35BDE9A5E3D2")]
  public interface IProperties {
    [PreserveSig] int GetSupportedProperties([MarshalAs(UnmanagedType.LPWStr)] string objectId, out IKeys keys);
    [PreserveSig] int GetPropertyAttributes([MarshalAs(UnmanagedType.LPWStr)] string objectId, ref PropertyKey key, out IValues attrs);
    [PreserveSig] int GetValues([MarshalAs(UnmanagedType.LPWStr)] string objectId, IKeys keys, out IValues values);
  }
  [ComImport, InterfaceType(ComInterfaceType.InterfaceIsIUnknown), Guid("6A96ED84-7C73-4480-9938-BF5AF477D426")]
  public interface IContent {
    [PreserveSig] int EnumObjects(uint flags, [MarshalAs(UnmanagedType.LPWStr)] string parent, IntPtr filter, out IntPtr e);
    [PreserveSig] int Properties(out IProperties props);
  }
  [ComImport, InterfaceType(ComInterfaceType.InterfaceIsIUnknown), Guid("625E2DF8-6392-4CF0-9AD1-3CFA5F17775C")]
  public interface IDevice {
    [PreserveSig] int Open([MarshalAs(UnmanagedType.LPWStr)] string id, IValues clientInfo);
    [PreserveSig] int SendCommand(uint flags, IValues p, out IValues r);
    [PreserveSig] int Content(out IContent content);
    [PreserveSig] int Capabilities(IntPtr caps);
    [PreserveSig] int Cancel();
    [PreserveSig] int Close();
  }
  public class Info { public string Id; public string Name; public string Firmware; public int Power = -1; public string Source; }
  public static class Reader {
    static PropertyKey K(uint pid) { PropertyKey k; k.fmtid = new Guid("26D4979A-E643-4626-9E2B-736DC0C92FDC"); k.pid = pid; return k; }
    public static List<Info> Read() {
      var list = new List<Info>();
      var mgr = (IManager)new ManagerClass();
      mgr.RefreshDeviceList();
      uint n = 0;
      mgr.GetDevices(null, ref n);
      if (n == 0) return list;
      var ids = new string[n];
      mgr.GetDevices(ids, ref n);
      for (int i = 0; i < n; i++) {
        string id = ids[i];
        if (id == null || id.IndexOf("vid_054c", StringComparison.OrdinalIgnoreCase) < 0) continue;
        var info = new Info { Id = id, Name = "" };
        uint len = 0;
        mgr.GetDeviceFriendlyName(id, null, ref len);
        if (len > 0) { var sb = new StringBuilder((int)len); mgr.GetDeviceFriendlyName(id, sb, ref len); info.Name = sb.ToString(); }
        try {
          var client = (IValues)new ValuesClass();
          var nameKey = new PropertyKey(); nameKey.fmtid = new Guid("204D9F0C-2292-4080-9F42-40664E70F859"); nameKey.pid = 2;
          client.SetStringValue(ref nameKey, "Listwright");
          var accKey = new PropertyKey(); accKey.fmtid = new Guid("204D9F0C-2292-4080-9F42-40664E70F859"); accKey.pid = 9;
          client.SetUnsignedIntegerValue(ref accKey, 0x80000000);
          var dev = (IDevice)new DeviceClass();
          if (dev.Open(id, client) == 0) {
            IContent content; dev.Content(out content);
            IProperties props; content.Properties(out props);
            var keys = (IKeys)new KeysClass();
            var kf = K(3); var kp = K(4); var ks = K(5);
            keys.Add(ref kf); keys.Add(ref kp); keys.Add(ref ks);
            IValues vals;
            if (props.GetValues("DEVICE", keys, out vals) >= 0 && vals != null) {
              string fw; if (vals.GetStringValue(ref kf, out fw) == 0) info.Firmware = fw;
              uint p; if (vals.GetUnsignedIntegerValue(ref kp, out p) == 0) info.Power = (int)p;
              uint s; if (vals.GetUnsignedIntegerValue(ref ks, out s) == 0) info.Source = (s == 0 ? "battery" : s == 1 ? "external" : "");
            }
            dev.Close();
          }
        } catch (Exception) { }
        list.Add(info);
      }
      return list;
    }
  }
}
'@
  foreach ($d in [LwWpd.Reader]::Read()) {
    $out.wpd += [ordered]@{ id = [string]$d.Id; name = [string]$d.Name; firmware = [string]$d.Firmware; powerPercent = [int]$d.Power; powerSource = [string]$d.Source }
  }
} catch { $out.errors += ('Portable devices: ' + $_.Exception.Message) }
$out | ConvertTo-Json -Compress -Depth 5
`
