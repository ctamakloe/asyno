# Troubleshooting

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
[The firmware hang](ch552-protocol.md#the-firmware-hang) in the protocol notes.

**Check key says "No key detected"?** Another app is probably using the button's key as
a global shortcut. See [Check key and other apps](workspace.md#check-key-and-other-apps).
