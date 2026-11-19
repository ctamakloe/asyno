# Development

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
| `internal/devices/ch552` | Everything about 5131:2019: interface selection, frames, command order, ACKs. See the [CH552 protocol notes](ch552-protocol.md). |
| `internal/keys` | Canonical key names → USB HID usages (modifiers are 0xE0–0xE7), macOS notices. |
| `internal/application` | Device selection rules, validation, user-facing errors. Used by both interfaces. |
| `internal/cli`, `internal/server`, `web/` | Presentation only. The workspace is plain HTML/CSS/JS embedded with `go:embed`; no build step. |

Adding hardware means adding a driver package and registering it in `cmd/asyno/main.go`.

## Tests

```sh
go test ./...            # full suite; no hardware needed (fake transport and devices)
go test -race ./...
go vet ./...
```

The golden test in `internal/devices/ch552` checks the exact byte sequence the
known-good reference tool ([`ch552key.c`](reference/ch552key.c)) sent to the real button.

Hardware tests (button plugged in):

```sh
go test -tags hardware -run Hardware -v ./internal/devices/ch552/                    # handshake only
ASYNO_HW_BIND=F13 go test -tags hardware -run Hardware -v ./internal/devices/ch552/  # also binds F13
```

Manual check: `asyno status`, `asyno bind F13`, press the button in an app, then
`asyno open` and bind from the page; unplug and replug while the page is open.

To build Asyno itself, see [Building and distribution](building.md).
