// Package keys is Asyno's canonical keyboard-key model, shared by the CLI and the
// workspace. Users deal in names like "F13"; USB HID usage codes stay inside this package
// and the device drivers.
package keys

import (
	"errors"
	"fmt"
	"strings"
)

type Group string

const (
	GroupFunction   Group = "Function keys"
	GroupEditing    Group = "Editing"
	GroupNavigation Group = "Navigation"
	GroupModifiers  Group = "Modifiers"
	GroupLetters    Group = "Letters"
	GroupDigits     Group = "Digits"
)

// Key is a single keyboard key a button can be bound to.
type Key struct {
	Name        string // canonical name, e.g. "F13"
	Group       Group
	Recommended bool   // a good dedicated shortcut key on macOS
	Notice      string // macOS behaviour worth knowing before binding, or ""
	usage       byte   // USB HID Keyboard/Keypad page usage (HID Usage Tables §10)
}

// HIDUsage is the key's USB HID keyboard usage code. For device drivers only.
func (k Key) HIDUsage() byte { return k.usage }

// ModifierBit reports whether k is a modifier (usages 0xE0–0xE7) and, if so, its bit in
// the keyboard report's modifier byte. HID orders both the same way: Left Control is
// 0xE0 and bit 0, through Right Command at 0xE7 and bit 7. For device drivers only.
func (k Key) ModifierBit() (byte, bool) {
	if k.usage < 0xe0 || k.usage > 0xe7 {
		return 0, false
	}
	return 1 << (k.usage - 0xe0), true
}

func (k Key) String() string { return k.Name }

// ErrUnknownKey is returned by Parse for names outside the supported set.
var ErrUnknownKey = errors.New("unsupported key")

var (
	all    []Key
	byName = map[string]Key{}
)

// Notices describe what macOS itself does with a key. F14 was observed dimming an
// external display during hardware testing; F21–F24 have no macOS virtual key code.
const (
	noticeTyping = "Also types normally, so it will interfere with typing if used as a shortcut."
	noticeF11    = "macOS uses F11 for Show Desktop by default."
	noticeF14    = "macOS uses F14 to lower display brightness."
	noticeF15    = "macOS uses F15 to raise display brightness."
	noticeF21up  = "macOS has no key code for F21–F24, so most apps won't see this key."
	noticeMod    = "Acts like holding the real key, so anything you press while the button is down becomes a shortcut."
)

func add(name string, g Group, usage byte, recommended bool, notice string, aliases ...string) {
	k := Key{Name: name, Group: g, Recommended: recommended, Notice: notice, usage: usage}
	all = append(all, k)
	for _, n := range append([]string{name}, aliases...) {
		byName[strings.ToLower(n)] = k
	}
}

func init() {
	for n := 1; n <= 24; n++ {
		name := fmt.Sprintf("F%d", n)
		var usage byte
		if n <= 12 {
			usage = byte(0x3a + n - 1)
		} else {
			usage = byte(0x68 + n - 13)
		}
		recommended := n == 13 || (n >= 16 && n <= 20)
		notice := map[int]string{11: noticeF11, 14: noticeF14, 15: noticeF15}[n]
		if n >= 21 {
			notice = noticeF21up
		}
		add(name, GroupFunction, usage, recommended, notice)
	}

	add("Escape", GroupEditing, 0x29, false, "", "Esc")
	add("Enter", GroupEditing, 0x28, false, noticeTyping, "Return")
	add("Tab", GroupEditing, 0x2b, false, noticeTyping)
	add("Space", GroupEditing, 0x2c, false, noticeTyping, "Spacebar")
	add("Backspace", GroupEditing, 0x2a, false, noticeTyping)
	add("Delete", GroupEditing, 0x4c, false, "", "Del", "Forward Delete")
	add("Insert", GroupEditing, 0x49, false, "", "Ins")

	add("Up", GroupNavigation, 0x52, false, "", "Up Arrow", "UpArrow")
	add("Down", GroupNavigation, 0x51, false, "", "Down Arrow", "DownArrow")
	add("Left", GroupNavigation, 0x50, false, "", "Left Arrow", "LeftArrow")
	add("Right", GroupNavigation, 0x4f, false, "", "Right Arrow", "RightArrow")
	add("Home", GroupNavigation, 0x4a, false, "")
	add("End", GroupNavigation, 0x4d, false, "")
	add("Page Up", GroupNavigation, 0x4b, false, "", "PageUp", "PgUp")
	add("Page Down", GroupNavigation, 0x4e, false, "", "PageDown", "PgDn")

	// Modifiers in HID usage order. Each takes "Left X", "LeftX" and, for the left key
	// only, plain "X" ("cmd", "option"), matching what a bare modifier means on a Mac.
	// Dictation apps often want a specific side (Right Option), so both are offered.
	mods := []struct {
		name  string
		alias []string
	}{
		{"Control", []string{"Ctrl"}}, {"Shift", nil},
		{"Option", []string{"Opt", "Alt"}}, {"Command", []string{"Cmd"}},
	}
	for side, sideName := range []string{"Left", "Right"} {
		for i, m := range mods {
			var aliases []string
			for _, n := range append([]string{m.name}, m.alias...) {
				aliases = append(aliases, sideName+n, sideName+" "+n)
				if sideName == "Left" {
					aliases = append(aliases, n)
				}
			}
			add(sideName+" "+m.name, GroupModifiers, byte(0xe0+4*side+i), false, noticeMod, aliases...)
		}
	}

	for i := 0; i < 26; i++ {
		add(string(rune('A'+i)), GroupLetters, byte(0x04+i), false, noticeTyping)
	}
	// HID orders digits 1–9 then 0.
	for i := 1; i <= 9; i++ {
		add(fmt.Sprint(i), GroupDigits, byte(0x1e+i-1), false, noticeTyping)
	}
	add("0", GroupDigits, 0x27, false, noticeTyping)
}

// All returns every supported key in display order.
func All() []Key { return append([]Key(nil), all...) }

// Parse resolves a user-supplied key name, case-insensitively, including common aliases
// ("esc", "return", "pgup").
func Parse(name string) (Key, error) {
	k, ok := byName[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return Key{}, fmt.Errorf("%w: %q", ErrUnknownKey, name)
	}
	return k, nil
}
