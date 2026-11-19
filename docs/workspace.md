# Workspace

`asyno open` serves a small page on `http://127.0.0.1:7676/` and opens your browser.
It shows the connected button, notices when it is unplugged or reconnected, and binds
keys through the same service as the CLI.

The server keeps running until you stop it: closing the tab doesn't stop it, so you can
reopen the URL at any time. Stop it with Ctrl-C in the terminal, or with **Stop server**
at the top of the page, which asks for confirmation and then shuts down the same way.

## Key assignment

The 5131:2019 firmware can't report its key, so the page shows the newest of two things,
each labelled for what it is:

- **Last set by Asyno**, with the date: Asyno records every successful bind in
  `~/Library/Application Support/Asyno/bindings.json`, shared by the CLI and the
  workspace. It's keyed by device ID, so a button in a different port shows
  **Unknown** until it's bound there, and another tool or computer may have changed the
  button since.
- **Detected key**: **Check key** waits for one press of the button (10 s, or
  **Cancel**) and shows what the browser received. It listens only during a check,
  because a browser can't tell the button apart from your keyboard.

## Check key and other apps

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

## Security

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
