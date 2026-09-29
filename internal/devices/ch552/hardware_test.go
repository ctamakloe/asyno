//go:build hardware

package ch552

// Manual hardware tests, excluded from the normal suite. With the button plugged in:
//
//	go test -tags hardware -run Hardware -v ./internal/devices/ch552/
//
// The probe test writes nothing. The bind test runs only when ASYNO_HW_BIND names a
// key, and permanently programs it:
//
//	ASYNO_HW_BIND=F13 go test -tags hardware -run Hardware -v ./internal/devices/ch552/

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"asyno/internal/hid"
	"asyno/internal/keys"
)

func hardwareDevice(t *testing.T) *Device {
	t.Helper()
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cache, _ := os.UserCacheDir() // same locks as the asyno binary, so a running workspace can't interleave
	devs, err := NewDriver(hid.System(), log, filepath.Join(cache, "Asyno", "locks")).Discover()
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 {
		t.Fatalf("found %d buttons; connect exactly one", len(devs))
	}
	return devs[0].(*Device)
}

func TestHardwareProbe(t *testing.T) {
	d := hardwareDevice(t)
	cfg, err := d.ReadConfiguration()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s %s firmware=%s", d.ID(), d.DisplayName(), cfg.Firmware)
}

func TestHardwareBind(t *testing.T) {
	name := os.Getenv("ASYNO_HW_BIND")
	if name == "" {
		t.Skip("set ASYNO_HW_BIND=<key> to program the button")
	}
	k, err := keys.Parse(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := hardwareDevice(t).BindKey(k); err != nil {
		t.Fatal(err)
	}
	t.Logf("bound %s; press the button to confirm", k)
}
