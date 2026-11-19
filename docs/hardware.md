# Hardware and platforms

## Supported hardware

| Device | USB ID | Notes |
|---|---|---|
| CH552-based single USB button (TabbycatPie/CustomKeyboard firmware protocol) | `5131:2019` | Tested with [this button from Amazon UK](https://www.amazon.co.uk/dp/B0FY3CHDKQ) (ASIN `B0FY3CHDKQ`) on macOS 26 / Apple M5 (arm64). Cannot report its current key; Asyno shows the key it last set. |

Other listings may ship the same hardware, but only the button above has been tested.
With a different one, plug it in and run `asyno devices`: it lists a button only if it
enumerates as `5131:2019`.

v1 binds **one physical button to one keyboard key or one modifier** (left or right
⌘ Command, ⌥ Option, ⌃ Control or ⇧ Shift on its own). No macros, key combinations or
multi-step shortcuts.

How Asyno talks to this button is documented in the [CH552 protocol notes](ch552-protocol.md).

## Platform support

| Platform | Status |
|---|---|
| macOS, Apple Silicon (arm64) | **Tested and supported**, with the real 5131:2019 button |
| macOS, Intel (x86_64) | **Build available, not yet verified on Intel hardware.** The release binary includes an x86_64 slice, but it has never been run. |
| Linux | **Not currently supported** |
| Windows | Not currently supported |

Linux is a plausible future platform. Everything above the HID transport (CLI,
workspace, application logic, the CH552 protocol) is portable Go. The hardware-specific
code is confined to `internal/hid` (macOS: IOKit/CoreFoundation via cgo), apart from
small OS switches for opening the browser and the permission hint; the cross-process
file lock already works on any Unix. A Linux transport would most likely use
`hidraw`, plus udev rules granting non-root access to the button, behind the same
`hid.Transport` interface. Nothing for Linux is implemented yet.
