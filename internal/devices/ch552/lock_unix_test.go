//go:build unix

package ch552

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"asyno/internal/devices"
	"asyno/internal/filelock"
	"asyno/internal/hid/hidtest"
	"asyno/internal/keys"
)

func TestSessionLockExcludesOtherProcesses(t *testing.T) {
	dir := t.TempDir()
	tr := &hidtest.Transport{Interfaces: realInterfaces, Respond: ackAll}
	devs, _ := NewDriver(tr, nil, dir).Discover()
	dev := devs[0].(*Device)
	dev.lockTimeout = 100 * time.Millisecond

	// Another asyno process holds this button's lock.
	release, err := filelock.Acquire(filepath.Join(dir, dev.ID()+".lock"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	f13, _ := keys.Parse("F13")
	if err := dev.BindKey(f13); !errors.Is(err, devices.ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy", err)
	}
	if tr.OpenCount() != 0 || len(tr.Writes()) != 0 {
		t.Fatal("device touched while another process held the lock")
	}
	release()
	if err := dev.BindKey(f13); err != nil {
		t.Fatalf("after release: %v", err)
	}
}
