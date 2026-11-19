# 5131:2019 (CH552) protocol notes

## Provenance

| Source | Pinned at |
|---|---|
| Firmware and vendor configurator source | [TabbycatPie/CustomKeyboard](https://github.com/TabbycatPie/CustomKeyboard) commit `7ad821102fe3f35d77b810277e23e6dddd434197` (2026-07-25): `CustomKeyboard/usar/main.c`, `USB/usb.c`, `KeyBoardSetter/KeyboardSetter/Utils/customkeyboard.cpp` |
| Reference tool | [`docs/reference/ch552key.c`](reference/ch552key.c), SHA-256 `968e4a99b52413adee4efad59447033bdd770740ab2a2a5fcbd7aca1d9bea623`. It programmed the real button before Asyno existed. |
| Hardware | [A button bought on Amazon UK](https://www.amazon.co.uk/dp/B0FY3CHDKQ) (ASIN `B0FY3CHDKQ`) that enumerates as `5131:2019`, reports no manufacturer or product string, and answers the version query with `01` ("v1"). |

The firmware actually flashed on the button can't be identified beyond that version
reply; there is no build ID. What was verified against the device is the behaviour
this document relies on: the vendor interface layout, 64-byte frames, `55 55 55 <cmd>`
ACKs for every command Asyno sends, the `01` version reply, persistence across
replugging, and plain keys being held while pressed. Asyno's driver
(`internal/devices/ch552`) reproduces the reference tool's frames, order and timeouts
byte for byte; `TestBindSendsReferenceSequence` enforces it.

## Interfaces

The button enumerates as four HID interfaces sharing VID `0x5131`, PID `0x2019`:

| Usage page / usage | Purpose |
|---|---|
| `0x0001 / 0x06` | Keyboard (what the button types) |
| `0xFF00 / 0x01` | **Vendor configuration channel**: 64-byte in/out, EP 0x02 OUT / 0x82 IN |
| `0x000C / 0x01` | Consumer (media keys) |
| `0x0001 / 0x02` | Mouse |

Asyno opens only the vendor interface, which needs no Input Monitoring permission.

## Frames

Host → device: 64-byte output report, report ID 0, `[cmd, data…]`, zero-padded.
Device → host: 64-byte input report; ACK is `55 55 55 <cmd>`.

| Cmd | Payload | Stored at (DataFlash) |
|---|---|---|
| `0x01` | 10 × HID keyboard usage, one per key slot | 0–9 |
| `0x02` | 10 × modifier bitmask | 10–19 |
| `0x03` | macro flags hi, lo | 20–21 |
| `0x04` | 11 × macro split index | 22–32 |
| `0x05` / `0x06` | macro modifier codes / indexes | 33–52 |
| `0x07` | 34 × macro key codes | 53–86 |
| `0x08` / `0x09` | mouse / media codes | 87–106 |
| `0x0a` / `0x0b` | macro delays / indexes | 107–126 |
| `0x0c` | ACK test (Asyno pads with `0x05` like the vendor tool) | none |
| `0x0d` | version query; reply byte 0 = `0x01` on new firmware | none |

Each table is written to flash as soon as its frame arrives. There is no read-back
command, so the bound key can't be reported.

## Bind sequence

1. `0x0c` handshake. Anything but the ACK aborts before any write.
2. `0x0d` version query.
3. Clear, in this order: `03 02 08 09 04 05 06 0a 0b 07`.
4. `0x01` with the key's usage in all 10 slots (a single button is wired to one
   unknown slot; unwired slots never fire).

A modifier (HID usages `0xE0`–`0xE7`) can't go in the key-code table. The firmware
builds byte 0 of the keyboard report by OR-ing the `0x02` bitmask of every pressed slot
(`main.c`, `sp_key_code`), using the standard modifier bits (`01` Left Control, `02`
Left Shift, `04` Left Option, `08` Left Command, `10`–`80` the right-hand ones). Key
code `0` adds no key to the report. So a modifier binding replaces step 4 with:

4. `0x01` with `00` in all 10 slots, so the old key can't fire alongside the new
   modifier even if the next write fails.
5. `0x02` with the modifier's bit in all 10 slots.

The firmware sends the modifier for as long as the button is held and a release report
when it isn't, like a plain key. Verified on 2026-11-19: Right Option and Right Command
binds were acknowledged at every step, and each press reached the browser as that
modifier alone. `TestBindModifierSequence` pins the frames.

Plain keys (not macros) are held for as long as the button is held, which
hold-to-talk apps need. Macro mode taps instead.

## The firmware hang

`HIDsendMessage` waits, with no timeout, until the host collects each reply
(`HID_Busy`). The EP2 OUT interrupt handler does
`UEP2_CTRL = UEP2_CTRL & ~MASK_UEP_R_RES | UEP_T_RES_NAK`, which also turns a
queued-but-uncollected reply (`T_RES = ACK`) into NAK. So if a command arrives while
a reply is still queued, that reply is never sent, `HID_Busy` never becomes 1, and the
main loop (including key scanning) hangs until the button is power-cycled.

Observed on 2026-09-29: Asyno's first transport called `IOHIDDeviceSetReport` from
arbitrary threads while another thread's run loop delivered input. Back-to-back binds
intermittently got `kIOReturnError (0xe00002bc)` on a write the device had probably
accepted, and the next session hung the button (2 failures in 10 runs). The reference
tool, which writes and receives on one thread, passed 30/30.

Mitigations in Asyno:

- `hidt_write` performs `IOHIDDeviceSetReport` on the device's run-loop thread, as
  the reference tool effectively does. After this change: 0 failures in 40
  back-to-back binds, and recovery after 5 `kill -9`s mid-bind.
- Each session starts, and every failed session ends, by collecting any queued reply
  for 100 ms (two 50 ms polling intervals). This is defensive: in testing, killed
  sessions never actually left a reply behind.
- Every conversation holds a per-device advisory lock
  (`~/Library/Caches/Asyno/locks/<device-id>.lock`), so the CLI and a running
  workspace can never interleave commands to one button. A process that can't get it
  within 3 s reports Busy without opening the device. Verified with three simultaneous
  `asyno bind` processes plus a `status`: all succeeded, button unaffected.
