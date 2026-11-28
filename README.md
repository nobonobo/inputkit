# inputkit

A unified, remappable input engine over keyboard, gamepad,
wheel and raw HID devices, built on native HID (Windows
first) and WebHID. The game/engine side consumes logical
actions only; how a device talks is hidden behind the
transport and decode layers.

## Layout

- `.` (root package `inputkit`) — the engine:
  `New(Definition)` returns an Engine that aggregates
  the attached sources, resolves a JSON-able Mapping
  on `Update`, and serves the app's `Values`. Values
  are Bool, Float, or Axis (split into +/- channels);
  bindings carry per-source shaping: deadzone and
  saturation for analog sources, gamma plus attack /
  release ramps for bool sources feeding floats.
  Devices can be detached again (`DetachDevice`): a
  detached name reads as zero and can be re-attached
  under the same name, which is how hot-plugged
  devices come and go without breaking mappings.
- `hid` — transport layer with a WebHID-shaped API:
  live `Device` objects from `Devices()` (granted and
  connected) and `RequestDevice()` (the grant flow), or
  via the two-step picker form `Candidates()` plus
  `Device.Register()`, 
  event-driven input reports with report IDs split out
  of the data, output / feature reports, and
  `Collections()` as the single layout story. Hot-plug
  is tracked: `Device.Connected` / `OnDisconnect`, and
  `Watch` polls the granted set for appearances and
  disappearances; a disconnected device reads as zero,
  never as its last report. Backends
  for Windows (hid.dll) and WASM (WebHID), pure Go
  (no cgo).
- `keyboard` — event-route keyboard aggregation: keys are
  HID usage IDs; a Tracker is fed by a platform source
  (Windows: the `rawinput` port below; WASM: DOM key
  listeners) or by an engine event adapter.
- `mouse` — event-route mouse aggregation: absolute
  position, consume-on-read relative deltas and wheel,
  button states (Windows: the `rawinput` port, wheel
  included; WASM: DOM listeners).
- `rawinput` — the Windows Raw Input port: the host
  forwards its window's messages to a Port, which
  decodes them into the keyboard and mouse trackers and
  reports HID device arrivals and removals.
  `RunMessageWindow` serves windowless hosts with a
  message-only window on its own thread. Registration
  omits RIDEV_INPUTSINK, so input arrives only while
  the host's window is in the foreground — no global
  sampling anywhere.
- `gamepad` — game controllers via XInput (Windows)
  and the Gamepad API (web): standard-mapping state
  plus two-motor rumble.
- `devices` — the `Device` interface for per-device
  support implementations (one subpackage per device
  or family).
- `devices/diysteering` — the DIY Steering
  Controller (2e8a:000a): decoder-backed axes, and
  rumble as two HID PID constant force effects
  against the device's TinyGo firmware.
- `utils` — shared helpers: the hat-to-four-buttons
  distribution for device implementations.
- `cmd/hidprobe` — smoke tool: lists granted devices,
  runs the grant flow with `-request`, and with `-open`
  prints a device's collections and input reports.

Layers still to come: report decoding (descriptor → axes /
buttons), logical sources and remappable bindings, and the
engine adapters.

## Status

Both `hid` backends (Windows and WebHID) are working
skeletons behind the WebHID-shaped API. On Windows the
grant set is the package's in-memory identity registry
(the app persists `RegisteredIdentities()` and restores
them with `RegisterIdentity`); on the web the browser
holds the grants. Layouts come from hid.dll's preparsed
caps on Windows and from `device.collections` on the
web — neither platform hands out raw descriptor bytes,
so there is no raw-descriptor API at all. Linux (hidraw)
is a possible future addition.

Verified on Windows with a real device (registration,
open, streaming input reports, close, layout extraction).
The WebHID backend is build- and unit-tested (under
Node, without WebHID present) but not yet exercised
against a real browser and device.

Note: Windows refuses read/write opens for mice and
keyboards (the OS claims them); `Device.Open` surfaces
that error.

## Build / test

```
go build ./...
go test ./...
go run ./cmd/hidprobe -vid 0x2e8a -pid 0x000a -request -open
```
