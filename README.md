# Asyno

*Pronounced "ah-SIGH-no".*

Asyno makes cheap programmable USB buttons easy to configure from macOS. Pick a key,
bind it, done: the binding is stored in the button itself, so nothing needs to keep
running afterwards.

```text
$ asyno bind F13
✓ USB Single Button
  Button → F13
```

A typical use is a push-to-talk dictation button: bind **F13** and set it as the
shortcut in your dictation app.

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

## Install

Asyno is a single self-contained executable. It uses only frameworks that ship with
macOS (IOKit, CoreFoundation, Security): no hidapi, libusb, Node or other runtime.

**From a release tarball**

```sh
tar -xzf asyno-<version>-darwin-universal.tar.gz
sudo install -m 0755 asyno /usr/local/bin/asyno
```

**From source** (needs Go 1.24+ and Xcode Command Line Tools)

```sh
go build -o asyno ./cmd/asyno
```

**Homebrew** is planned; see [Distribution](#distribution).

## Usage

```text
asyno devices              List connected supported buttons
asyno status               Show a button's status
asyno bind <key>           Permanently bind a key to the button
asyno keys                 List the keys a button can be bound to
asyno open                 Open the Asyno workspace in your browser
asyno version              Print the version

-d, --device <id>          Which button to use when more than one is connected
-v, --verbose              Show protocol traces and underlying errors
    --port <n>             Workspace port for 'open' (default 7676)
    --no-browser           With 'open', don't launch a browser
```

Key names are case-insensitive: `F13`, `escape`, `Page Up`, `pgup`, `A`, `7`,
`"Right Option"`. Quote names with spaces, or use the joined forms (`RightOption`,
`RightCmd`, `LeftCtrl`). `Alt` means Option. `Cmd`, `Option`, `Ctrl` and `Shift` on
their own mean the left key.

### Choosing a key

**Recommended: F13, F16–F20.** Nothing in macOS uses them, and they never type
anything, so they make ideal global shortcut keys.

Keys with side effects (Asyno warns when you bind them):

| Key | What macOS does with it |
|---|---|
| F11 | Show Desktop |
| F14 / F15 | Lower / raise display brightness |
| F21–F24 | Nothing: macOS has no key code for them, so most apps can't see them |
| Letters, digits, Space, Enter, Tab, Backspace | Type as usual |
| Modifiers (Left/Right Command, Option, Control, Shift) | Held while the button is held, like the real key, so anything typed meanwhile becomes a shortcut |

Modifiers suit hold-to-talk apps that ask for a modifier such as Right Option or Right
Command. Pick the side the app asks for: many apps can tell left from right.

### More than one button

Asyno never picks a button for you when several are connected:

```text
$ asyno bind F13
✗ 2 supported buttons are connected.
  Choose which one to use by its ID. For example: asyno <command> --device <id>
    ch552-01110000   USB Single Button (5131:2019)
    ch552-03110000   USB Single Button (5131:2019)
```

These buttons have no serial number, so the ID is derived from the **USB port**.
Plugging a button into a different port changes its ID; `asyno devices` shows the
current ones.

### Workspace

`asyno open` serves a small page on `http://127.0.0.1:7676/` and opens your browser.
It shows the connected button, notices when it is unplugged or reconnected, and binds
keys through the same service as the CLI.

The server keeps running until you stop it: closing the tab doesn't stop it, so you can
reopen the URL at any time. Stop it with Ctrl-C in the terminal, or with **Stop server**
at the top of the page, which asks for confirmation and then shuts down the same way.

**Key assignment.** The 5131:2019 firmware can't report its key, so the page shows the
newest of two things, each labelled for what it is:

- **Last set by Asyno**, with the date: Asyno records every successful bind in
  `~/Library/Application Support/Asyno/bindings.json`, shared by the CLI and the
  workspace. It's keyed by device ID, so a button in a different port shows
  **Unknown** until it's bound there, and another tool or computer may have changed the
  button since.
- **Detected key**: **Check key** waits for one press of the button (10 s, or
  **Cancel**) and shows what the browser received. It listens only during a check,
  because a browser can't tell the button apart from your keyboard.

If another app uses the button's key as a global shortcut (a dictation app on F13, for
example), that app consumes the press and the browser never sees it. Check key then
reports **No key detected**: temporarily disable that app's shortcut and check again. If
the page loses focus during a check, the check cancels, so a later keyboard press is
never mistaken for the button. A button bound to a modifier is detected when that modifier
is pressed and released on its own. Key presses with ⌘, ⌃, ⌥ or ⇧ held are ignored: the
button sends a plain key or a modifier, never both (binding clears the other), and such
presses are usually another app acting on it, like a dictation app pasting its
transcript with ⌘V. Asyno deliberately doesn't work around this with macOS
Input Monitoring ("receive keystrokes from any application"); it never asks for that
permission.

The server listens on loopback only and rejects requests addressed to any other host
name (DNS rebinding). Every `/api` request must carry an `X-Asyno-Request` header, which
other websites can't add without a CORS preflight the server never approves, so no page
you visit can make your browser talk to the button, not even a read-only status check.
Requests marked cross-site (`Sec-Fetch-Site`) or from a non-loopback `Origin` are refused
too. It exposes only these operations:

| Endpoint | Purpose |
|---|---|
| `GET /api/devices` | List connected supported buttons (does not talk to them) |
| `GET /api/keys` | Supported keys, groups, recommendations, notices |
| `GET /api/devices/{id}/status` | Handshake with the button; firmware version, key if readable |
| `POST /api/devices/{id}/binding` `{"key":"F13"}` | Bind a key |
| `POST /api/shutdown` `{}` | Stop the workspace server (only when started by `asyno open`) |

There is intentionally no endpoint for sending raw HID data.

## Troubleshooting

| Message | What to do |
|---|---|
| No supported button is connected | Plug it in; try another port or cable. |
| The button didn't answer the configuration handshake | Its firmware may not speak the supported protocol. Nothing was written. If it previously worked, unplug and replug it. |
| The button didn't confirm the change | Replug and bind again. |
| The operating system refused access | On macOS, check System Settings → Privacy & Security → Input Monitoring for your terminal. Asyno normally needs no permission, because it only opens the button's configuration interface. |

Run any command with `--verbose` to see the protocol trace and underlying error.

**Button stopped working entirely?** The 5131:2019 firmware can hang (including
sending keys) if a configuration reply is left uncollected. Unplugging and replugging
always recovers it. Asyno guards against causing this; see
[docs/ch552-protocol.md](docs/ch552-protocol.md).

## Architecture

```text
 CLI (internal/cli) ─────┐
                         ├─► application.Service ─► devices.Driver / Device ─► hid.Transport
 Workspace (web/ +       │     (internal/          (internal/devices,          (internal/hid:
  internal/server) ──────┘      application)         ch552 = 5131:2019)          IOKit via cgo)
```

| Package | Knows about |
|---|---|
| `internal/hid` | Listing, opening, reading and writing HID interfaces. ~300 lines of C (`hidt_darwin.c`) over IOKit and CoreFoundation, no device knowledge. |
| `internal/devices` | The generic `Driver` / `Device` interfaces and driver errors. |
| `internal/devices/ch552` | Everything about 5131:2019: interface selection, frames, command order, ACKs. |
| `internal/keys` | Canonical key names → USB HID usages (modifiers are 0xE0–0xE7), macOS notices. |
| `internal/application` | Device selection rules, validation, user-facing errors. Used by both interfaces. |
| `internal/cli`, `internal/server`, `web/` | Presentation only. The workspace is plain HTML/CSS/JS embedded with `go:embed`; no build step. |

Adding hardware means adding a driver package and registering it in `cmd/asyno/main.go`.

## Development

```sh
go test ./...            # full suite; no hardware needed (fake transport and devices)
go test -race ./...
go vet ./...
```

The golden test in `internal/devices/ch552` checks the exact byte sequence the
known-good reference tool (`ch552key.c`) sent to the real button.

Hardware tests (button plugged in):

```sh
go test -tags hardware -run Hardware -v ./internal/devices/ch552/                    # handshake only
ASYNO_HW_BIND=F13 go test -tags hardware -run Hardware -v ./internal/devices/ch552/  # also binds F13
```

Manual check: `asyno status`, `asyno bind F13`, press the button in an app, then
`asyno open` and bind from the page; unplug and replug while the page is open.

## Distribution

```sh
scripts/build-release.sh 0.1.0
```

builds `dist/asyno`, a universal (arm64 + x86_64) binary, and a tarball with its
SHA-256. Both architectures are built on one Mac: cgo cross-compiles through
`clang -arch`, so no Intel machine or runner is needed.

**Signing.** The linker signs only the arm64 slice, so the script signs the universal
binary explicitly (ad-hoc by default; set `CODESIGN_IDENTITY` for a Developer ID with
the hardened runtime). Files downloaded with a browser are quarantined and need a
Developer ID signature plus notarization (`xcrun notarytool submit` on the zipped
binary; a bare executable can't be stapled). Homebrew formulas that build from source,
or install a tarball fetched by `brew`, are not quarantined.

**Homebrew plan.** A tap with a source-building formula needs no signing account:

```ruby
class Asyno < Formula
  desc "Configure programmable USB buttons"
  url "<source tarball URL>"
  sha256 "<sha256>"
  depends_on "go" => :build
  depends_on :macos

  def install
    system "go", "build", *std_go_args(ldflags: "-s -w -X main.version=#{version}"), "./cmd/asyno"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/asyno version")
  end
end
```

Prebuilt bottles, or the release tarball above, can follow once hosting and signing are
settled.

**Support status:** the arm64 slice is tested with real hardware. The x86_64 slice is
built and signed but has never been run on an Intel Mac, so Intel is "build available,
not yet verified" (see [Platform support](#platform-support)) until someone does.
