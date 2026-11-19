package ch552

import (
	"bytes"
	"errors"
	"testing"

	"asyno/internal/devices"
	"asyno/internal/hid"
	"asyno/internal/hid/hidtest"
	"asyno/internal/keys"
)

// The four interfaces the real button exposes (captured from hardware).
var realInterfaces = []hid.Info{
	{ID: 0x100090943, VendorID: 0x5131, ProductID: 0x2019, UsagePage: 0x0001, Usage: 0x06, LocationID: 0x1110000, MaxInputLen: 8},
	{ID: 0x100090949, VendorID: 0x5131, ProductID: 0x2019, UsagePage: 0xff00, Usage: 0x01, LocationID: 0x1110000, MaxInputLen: 64, MaxOutputLen: 64},
	{ID: 0x10009094b, VendorID: 0x5131, ProductID: 0x2019, UsagePage: 0x000c, Usage: 0x01, LocationID: 0x1110000, MaxInputLen: 1},
	{ID: 0x100090947, VendorID: 0x5131, ProductID: 0x2019, UsagePage: 0x0001, Usage: 0x02, LocationID: 0x1110000, MaxInputLen: 4},
}

// ackAll behaves like the v1 firmware.
func ackAll(w hidtest.Write) ([][]byte, error) {
	cmd := w.Data[0]
	if cmd == cmdVersion {
		return [][]byte{{0x01}}, nil
	}
	return [][]byte{{0x55, 0x55, 0x55, cmd}}, nil
}

func onlyDevice(t *testing.T, tr *hidtest.Transport) devices.Device {
	t.Helper()
	devs, err := NewDriver(tr, nil, "").Discover()
	if err != nil || len(devs) != 1 {
		t.Fatalf("Discover = %d devices, %v; want 1", len(devs), err)
	}
	return devs[0]
}

func TestDiscoverUsesVendorInterfaceOnly(t *testing.T) {
	dev := onlyDevice(t, &hidtest.Transport{Interfaces: realInterfaces})
	if dev.ID() != "ch552-01110000" || dev.DisplayName() != "USB Single Button" {
		t.Errorf("got %s %q", dev.ID(), dev.DisplayName())
	}
	if dev.VendorID() != 0x5131 || dev.ProductID() != 0x2019 || dev.Capabilities().ReadKey {
		t.Errorf("unexpected identity/capabilities")
	}
}

func TestDiscoverTwoButtons(t *testing.T) {
	second := realInterfaces[1]
	second.ID, second.LocationID = 0x2000, 0x2220000
	devs, _ := NewDriver(&hidtest.Transport{Interfaces: append(realInterfaces, second)}, nil, "").Discover()
	if len(devs) != 2 || devs[0].ID() == devs[1].ID() {
		t.Fatalf("want 2 distinct devices, got %d", len(devs))
	}
}

// expectedBindFrames is the exact sequence docs/reference/ch552key.c sent when it programmed the real
// button (handshake, ten clears, key codes).
func expectedBindFrames(usage byte) [][]byte {
	frame := func(cmd byte, fill byte, n int) []byte {
		f := make([]byte, reportLen)
		f[0] = cmd
		for i := 1; i <= n; i++ {
			f[i] = fill
		}
		return f
	}
	out := [][]byte{frame(cmdAckTest, 0x05, 63), frame(cmdVersion, 0, 0)}
	for _, c := range []byte{0x03, 0x02, 0x08, 0x09, 0x04, 0x05, 0x06, 0x0a, 0x0b, 0x07} {
		out = append(out, frame(c, 0, 0))
	}
	return append(out, frame(cmdKeyCode, usage, 10))
}

func TestBindSendsReferenceSequence(t *testing.T) {
	tr := &hidtest.Transport{Interfaces: realInterfaces, Respond: ackAll}
	f13, _ := keys.Parse("F13")
	if err := onlyDevice(t, tr).BindKey(f13); err != nil {
		t.Fatal(err)
	}
	got, want := tr.Writes(), expectedBindFrames(0x68)
	if len(got) != len(want) {
		t.Fatalf("%d writes, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].ReportID != 0 || !bytes.Equal(got[i].Data, want[i]) {
			t.Errorf("write %d:\n got  % x\n want % x", i, got[i].Data, want[i])
		}
	}
	if tr.OpenCount() != 1 || tr.CloseCount() != 1 {
		t.Errorf("opens=%d closes=%d, want 1/1", tr.OpenCount(), tr.CloseCount())
	}
}

// A modifier goes in the modifier table with the key codes zeroed: the firmware ORs each
// pressed slot's modifier bitmask into the report's modifier byte, and key code 0 adds
// no key. Key codes are zeroed before the modifier is written, so a failure part-way
// can't leave the old key firing together with the new modifier.
func TestBindModifierSequence(t *testing.T) {
	tr := &hidtest.Transport{Interfaces: realInterfaces, Respond: ackAll}
	ropt, _ := keys.Parse("Right Option")
	if err := onlyDevice(t, tr).BindKey(ropt); err != nil {
		t.Fatal(err)
	}
	want := expectedBindFrames(0x00)
	mods := make([]byte, reportLen)
	mods[0] = cmdModifiers
	copy(mods[1:], bytes.Repeat([]byte{0x40}, 10))
	want = append(want, mods)
	got := tr.Writes()
	if len(got) != len(want) {
		t.Fatalf("%d writes, want %d", len(got), len(want))
	}
	for i := range want {
		if !bytes.Equal(got[i].Data, want[i]) {
			t.Errorf("write %d:\n got  % x\n want % x", i, got[i].Data, want[i])
		}
	}
}

func TestReadConfigurationHandshakesOnly(t *testing.T) {
	tr := &hidtest.Transport{Interfaces: realInterfaces, Respond: ackAll}
	cfg, err := onlyDevice(t, tr).ReadConfiguration()
	if err != nil || cfg.Firmware != "v1" || cfg.Key != nil {
		t.Fatalf("cfg=%+v err=%v", cfg, err)
	}
	for _, w := range tr.Writes() {
		if c := w.Data[0]; c != cmdAckTest && c != cmdVersion {
			t.Errorf("status wrote config command 0x%02x", c)
		}
	}
}

func TestBindRefusesIncompatibleFirmware(t *testing.T) {
	tr := &hidtest.Transport{Interfaces: realInterfaces, Respond: func(hidtest.Write) ([][]byte, error) {
		return [][]byte{{0xde, 0xad}}, nil
	}}
	f13, _ := keys.Parse("F13")
	err := onlyDevice(t, tr).BindKey(f13)
	if !errors.Is(err, devices.ErrIncompatible) {
		t.Fatalf("err = %v, want ErrIncompatible", err)
	}
	if n := len(tr.Writes()); n != 1 {
		t.Errorf("%d writes after failed handshake, want only the ACK test", n)
	}
}

func TestBindSilentDeviceIsIncompatible(t *testing.T) {
	tr := &hidtest.Transport{Interfaces: realInterfaces} // never replies
	f13, _ := keys.Parse("F13")
	if err := onlyDevice(t, tr).BindKey(f13); !errors.Is(err, devices.ErrIncompatible) {
		t.Fatalf("err = %v, want ErrIncompatible", err)
	}
}

func TestBindMissingAckIsVerificationFailure(t *testing.T) {
	tr := &hidtest.Transport{Interfaces: realInterfaces, Respond: func(w hidtest.Write) ([][]byte, error) {
		if w.Data[0] == cmdMedia {
			return nil, nil // silently drop this one
		}
		return ackAll(w)
	}}
	f13, _ := keys.Parse("F13")
	err := onlyDevice(t, tr).BindKey(f13)
	if !errors.Is(err, devices.ErrVerification) {
		t.Fatalf("err = %v, want ErrVerification", err)
	}
	for _, w := range tr.Writes() {
		if w.Data[0] == cmdKeyCode {
			t.Error("key codes written after a failed step")
		}
	}
}

func TestBindWrongAckIsVerificationFailure(t *testing.T) {
	tr := &hidtest.Transport{Interfaces: realInterfaces, Respond: func(w hidtest.Write) ([][]byte, error) {
		if w.Data[0] == cmdKeyCode {
			return [][]byte{{0x55, 0x55, 0x55, 0x02}}, nil // ACK for the wrong command
		}
		return ackAll(w)
	}}
	f13, _ := keys.Parse("F13")
	if err := onlyDevice(t, tr).BindKey(f13); !errors.Is(err, devices.ErrVerification) {
		t.Fatalf("err = %v, want ErrVerification", err)
	}
}

func TestBindWriteErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		writeErr error
		want     error
	}{
		"io error":  {errors.New("IOReturn 0xe00002bc"), devices.ErrWrite},
		"unplugged": {hid.ErrRemoved, devices.ErrDisconnected},
	} {
		t.Run(name, func(t *testing.T) {
			tr := &hidtest.Transport{Interfaces: realInterfaces, Respond: func(w hidtest.Write) ([][]byte, error) {
				if w.Data[0] == cmdMouse {
					return nil, tc.writeErr
				}
				return ackAll(w)
			}}
			f13, _ := keys.Parse("F13")
			if err := onlyDevice(t, tr).BindKey(f13); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestOpenErrors(t *testing.T) {
	for name, tc := range map[string]struct{ openErr, want error }{
		"permission": {hid.ErrNotPermitted, devices.ErrPermission},
		"busy":       {hid.ErrExclusive, devices.ErrBusy},
		"gone":       {hid.ErrNotFound, devices.ErrDisconnected},
		"other":      {errors.New("IOReturn 0xe00002bc"), devices.ErrOpen},
	} {
		t.Run(name, func(t *testing.T) {
			tr := &hidtest.Transport{Interfaces: realInterfaces, OpenErr: tc.openErr}
			if _, err := onlyDevice(t, tr).ReadConfiguration(); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestUnsupportedPlatform(t *testing.T) {
	tr := &hidtest.Transport{EnumerateErr: hid.ErrUnsupportedPlatform}
	if _, err := NewDriver(tr, nil, "").Discover(); !errors.Is(err, devices.ErrUnsupportedPlatform) {
		t.Fatalf("err = %v", err)
	}
}

func TestStaleReplyIsSettledBeforeFirstCommand(t *testing.T) {
	// A reply left by an aborted session must be collected, not mistaken for an ACK.
	tr := &hidtest.Transport{Interfaces: realInterfaces, Pending: [][]byte{{0x55, 0x55, 0x55, 0x0c}},
		Respond: func(w hidtest.Write) ([][]byte, error) {
			if w.Data[0] == cmdAckTest {
				return nil, nil // firmware silent: the stale ACK must not count
			}
			return ackAll(w)
		}}
	if _, err := onlyDevice(t, tr).ReadConfiguration(); !errors.Is(err, devices.ErrIncompatible) {
		t.Fatalf("err = %v: stale reply was accepted as the handshake ACK", err)
	}
}

func TestVersionQueryOutcomes(t *testing.T) {
	for name, tc := range map[string]struct {
		reply    func() ([][]byte, error)
		wantFW   string
		wantErr  error
		bindable bool
	}{
		"v1":         {func() ([][]byte, error) { return [][]byte{{0x01}}, nil }, "v1", nil, true},
		"old: quiet": {func() ([][]byte, error) { return nil, nil }, "v0", nil, true},
		"old: other": {func() ([][]byte, error) { return [][]byte{{0x00}}, nil }, "v0", nil, true},
		"write fail": {func() ([][]byte, error) { return nil, errors.New("IOReturn 0xe00002bc") }, "", devices.ErrWrite, false},
		"unplugged":  {func() ([][]byte, error) { return nil, hid.ErrRemoved }, "", devices.ErrDisconnected, false},
	} {
		t.Run(name, func(t *testing.T) {
			tr := &hidtest.Transport{Interfaces: realInterfaces, Respond: func(w hidtest.Write) ([][]byte, error) {
				if w.Data[0] == cmdVersion {
					return tc.reply()
				}
				return ackAll(w)
			}}
			cfg, err := onlyDevice(t, tr).ReadConfiguration()
			if cfg.Firmware != tc.wantFW || !errors.Is(err, tc.wantErr) || (tc.wantErr == nil && err != nil) {
				t.Fatalf("status: fw=%q err=%v; want %q, %v", cfg.Firmware, err, tc.wantFW, tc.wantErr)
			}

			tr2 := &hidtest.Transport{Interfaces: realInterfaces, Respond: tr.Respond}
			f13, _ := keys.Parse("F13")
			err = onlyDevice(t, tr2).BindKey(f13)
			if tc.bindable != (err == nil) {
				t.Fatalf("bind err = %v, bindable = %v", err, tc.bindable)
			}
			if !tc.bindable {
				for _, w := range tr2.Writes() {
					if c := w.Data[0]; c != cmdAckTest && c != cmdVersion {
						t.Errorf("configuration frame 0x%02x sent after a failed version query", c)
					}
				}
			}
		})
	}
}
