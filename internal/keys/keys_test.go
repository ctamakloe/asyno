package keys

import (
	"errors"
	"strconv"
	"testing"
)

func TestHIDUsages(t *testing.T) {
	// Values from the USB HID Usage Tables; F13 = 0x68 was verified on hardware.
	want := map[string]byte{
		"F1": 0x3a, "F12": 0x45, "F13": 0x68, "F14": 0x69, "F24": 0x73,
		"A": 0x04, "Z": 0x1d, "1": 0x1e, "9": 0x26, "0": 0x27,
		"Enter": 0x28, "Escape": 0x29, "Backspace": 0x2a, "Tab": 0x2b, "Space": 0x2c,
		"Insert": 0x49, "Home": 0x4a, "Page Up": 0x4b, "Delete": 0x4c, "End": 0x4d,
		"Page Down": 0x4e, "Right": 0x4f, "Left": 0x50, "Down": 0x51, "Up": 0x52,
	}
	for name, usage := range want {
		k, err := Parse(name)
		if err != nil {
			t.Fatalf("Parse(%q): %v", name, err)
		}
		if k.HIDUsage() != usage {
			t.Errorf("%s: usage 0x%02x, want 0x%02x", name, k.HIDUsage(), usage)
		}
	}
}

func TestParseAliasesAndCase(t *testing.T) {
	for in, want := range map[string]string{
		"f13": "F13", " F13 ": "F13", "esc": "Escape", "RETURN": "Enter",
		"pgup": "Page Up", "page down": "Page Down", "a": "A", "del": "Delete",
	} {
		k, err := Parse(in)
		if err != nil || k.Name != want {
			t.Errorf("Parse(%q) = %q, %v; want %q", in, k.Name, err, want)
		}
	}
}

func TestParseRejectsUnknown(t *testing.T) {
	for _, in := range []string{"", "F0", "F25", "0x68", "Ctrl+C", "Hyper", "volume up"} {
		if _, err := Parse(in); !errors.Is(err, ErrUnknownKey) {
			t.Errorf("Parse(%q) err = %v, want ErrUnknownKey", in, err)
		}
	}
}

func TestAllUniqueAndComplete(t *testing.T) {
	names, usages := map[string]bool{}, map[byte]string{}
	for _, k := range All() {
		if names[k.Name] {
			t.Errorf("duplicate name %s", k.Name)
		}
		names[k.Name] = true
		if prev, dup := usages[k.usage]; dup {
			t.Errorf("%s and %s share usage 0x%02x", prev, k.Name, k.usage)
		}
		usages[k.usage] = k.Name
	}
	for i := 1; i <= 24; i++ {
		if !names["F"+strconv.Itoa(i)] {
			t.Errorf("F%d missing", i)
		}
	}
}

func TestMacOSNotices(t *testing.T) {
	for _, n := range []string{"F14", "F15", "F21", "F24"} {
		if k, _ := Parse(n); k.Notice == "" || k.Recommended {
			t.Errorf("%s should carry a notice and not be recommended", n)
		}
	}
	if k, _ := Parse("F13"); !k.Recommended || k.Notice != "" {
		t.Error("F13 should be recommended with no notice")
	}
}

func TestModifiers(t *testing.T) {
	// HID usages 0xE0–0xE7 and their bits in the keyboard report's modifier byte.
	want := map[string]struct{ usage, bit byte }{
		"Left Control": {0xe0, 0x01}, "Left Shift": {0xe1, 0x02},
		"Left Option": {0xe2, 0x04}, "Left Command": {0xe3, 0x08},
		"Right Control": {0xe4, 0x10}, "Right Shift": {0xe5, 0x20},
		"Right Option": {0xe6, 0x40}, "Right Command": {0xe7, 0x80},
	}
	for name, w := range want {
		k, err := Parse(name)
		if err != nil {
			t.Fatalf("Parse(%q): %v", name, err)
		}
		bit, ok := k.ModifierBit()
		if k.Group != GroupModifiers || k.HIDUsage() != w.usage || !ok || bit != w.bit {
			t.Errorf("%s: group %q usage 0x%02x bit 0x%02x/%v, want 0x%02x 0x%02x",
				name, k.Group, k.HIDUsage(), bit, ok, w.usage, w.bit)
		}
		if k.Notice == "" || k.Recommended {
			t.Errorf("%s should carry a notice and not be recommended", name)
		}
	}
	for _, n := range []string{"F13", "A", "Space"} {
		k, _ := Parse(n)
		if _, ok := k.ModifierBit(); ok {
			t.Errorf("%s reported as a modifier", n)
		}
	}
}

func TestModifierAliases(t *testing.T) {
	for in, want := range map[string]string{
		"cmd": "Left Command", "Command": "Left Command", "right cmd": "Right Command",
		"RightCmd": "Right Command", "rightcommand": "Right Command",
		"option": "Left Option", "opt": "Left Option", "alt": "Left Option",
		"right option": "Right Option", "RightOption": "Right Option", "right alt": "Right Option",
		"ctrl": "Left Control", "right ctrl": "Right Control", "shift": "Left Shift",
		"RightShift": "Right Shift", "leftopt": "Left Option",
	} {
		k, err := Parse(in)
		if err != nil || k.Name != want {
			t.Errorf("Parse(%q) = %q, %v; want %q", in, k.Name, err, want)
		}
	}
}
