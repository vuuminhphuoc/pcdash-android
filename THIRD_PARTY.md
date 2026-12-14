# Third-party software

PCDash itself is MIT licensed (see `LICENSE`). It builds on:

| Component | Used for | License |
|---|---|---|
| [tailscale.com `tsnet`](https://github.com/tailscale/tailscale) and the Go modules it pulls in (29 modules in `libpcnet.so`, see `pcnet/go.mod`, grouped below) | Embedded userspace Tailscale node in both Android apps (`pcnet/`, built into `libpcnet.so`) | BSD-3-Clause, MIT and Apache-2.0 (each module keeps its own license) |
| [TailSocks](https://github.com/bropines/tailsocks) | `pcnet/netmon_android.go` is adapted from its Android network-interface getter. Full notice in `pcnet/THIRD_PARTY_NOTICES.md` | BSD-3-Clause |
| [fyne.io/systray](https://github.com/fyne-io/systray) | Notification-area icon of PCDash Remote for Windows (`winremote/`) | Apache-2.0 |
| [wlynxg/anet](https://github.com/wlynxg/anet) | Network interface listing on Android | BSD-3-Clause |
| Go standard library | Runtime of `libpcnet.so` | BSD-3-Clause |
| [LibreHardwareMonitorLib](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor) 0.9.6 (optional) | CPU package temperature through `agent/CpuTempHelper.cs`. Downloaded by `agent/download_lhm.ps1` with the SHA-256 pinned in `agent/cputemp-files.psd1`; not stored in this repository. The Windows release zip ships the unmodified DLL in `build\`; its source is at the link | MPL-2.0 |
| [DiskInfoToolkit](https://github.com/Blacktempel/DiskInfoToolkit) 1.1.2, [RAMSPDToolkit-NDD](https://github.com/Blacktempel/RAMSPDToolkit) 1.4.2, [BlackSharp.Core](https://github.com/Blacktempel/BlackSharp) 1.0.7 (optional) | Libraries LibreHardwareMonitorLib 0.9.6 loads; shipped unmodified next to the CPU temperature helper, pinned the same way | MPL-2.0 |
| [HidSharp](https://software.seekye.com/hidsharp) 2.6.4 (optional) | Library LibreHardwareMonitorLib 0.9.6 loads; shipped unmodified next to the helper | Apache-2.0 |
| System.Memory 4.6.3, System.Buffers 4.6.1, System.Numerics.Vectors 4.6.1, System.Runtime.CompilerServices.Unsafe 6.1.2, System.Threading.AccessControl 10.0.3, System.Security.AccessControl 6.0.0, System.Security.Principal.Windows 5.0.0 ([.NET](https://github.com/dotnet)) (optional) | .NET Framework back-ports the libraries above need; shipped unmodified next to the helper | MIT |
| [ZXing core](https://github.com/zxing/zxing) 3.5.3 | Decodes the setup QR code in the host app (`QrDecoder`). Downloaded by `scripts/download-zxing.ps1` with a pinned SHA-256 and compiled into the host APK; not stored in this repository | Apache-2.0 |

## Go modules inside `libpcnet.so`

Checked against the LICENSE file of each module when this file was written. All are permissive; none is GPL or LGPL.

- **BSD-style:** tailscale.com, filippo.io/edwards25519, github.com/creachadair/msync, github.com/go-json-experiment/json, github.com/hdevalence/ed25519consensus, github.com/huin/goupnp, github.com/tailscale/peercred, github.com/wlynxg/anet, go4.org/netipx, golang.org/x/{crypto,exp,net,oauth2,sync,sys,term,text,time}
- **MIT:** github.com/fxamacker/cbor/v2, github.com/gaissmai/bart, github.com/mdlayher/socket, github.com/tailscale/wireguard-go, github.com/x448/float16
- **Apache-2.0:** github.com/golang/groupcache, github.com/google/btree, github.com/klauspost/compress, github.com/pires/go-proxyproto, go4.org/mem, gvisor.dev/gvisor

## If you distribute built files

This repository ships source only, so the MIT `LICENSE` plus this file are enough. A built APK also contains
the code above (and ZXing in the host app). When you hand out APKs, include `LICENSE`, this file and
`pcnet/THIRD_PARTY_NOTICES.md`, and keep the license text of the Apache-2.0 components available (ZXing and
the Apache-2.0 modules listed above). The CPU temperature helper DLLs are never part of an APK. The
Windows agent zip (`scripts/package-release.ps1`) includes them unmodified for the optional CPU temperature
helper; under MPL-2.0 the source of the MPL-2.0 ones stays available from the repositories linked above
(https://www.mozilla.org/MPL/2.0/ for the license text).

The helper needs the [PawnIO](https://pawnio.eu) driver, which the user installs separately; PCDash does not
ship or redistribute it.

Tailscale is a trademark of Tailscale Inc. PCDash is an independent project and is not affiliated with
or endorsed by Tailscale.

Android platform tools (SDK, NDK, `aapt2`, `d8`, `apksigner`) are required to build but are not
redistributed here.
