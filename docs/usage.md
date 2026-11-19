# Using Asyno

Pick a key, bind it, done: the binding is stored in the button itself, so nothing needs
to keep running afterwards.

```text
$ asyno bind F13
✓ USB Single Button
  Button → F13
```

A typical use is a push-to-talk dictation button: bind **F13** and set it as the
shortcut in your dictation app.

## Commands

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

## Choosing a key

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

## More than one button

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

## Workspace

`asyno open` starts a browser workspace that does the same things as the commands
above. See [Workspace](workspace.md).
