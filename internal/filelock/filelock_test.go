//go:build unix

// Locking is implemented only on Unix (filelock_other.go is a deliberate no-op), so
// exclusion is only tested there.

package filelock

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestExclusiveUntilReleased(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "x.lock")
	release, err := Acquire(path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(path, 100*time.Millisecond); !errors.Is(err, ErrTimeout) {
		t.Fatalf("second holder: err = %v, want ErrTimeout", err)
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		release()
	}()
	release2, err := Acquire(path, 2*time.Second)
	if err != nil {
		t.Fatalf("waiter should get the lock after release: %v", err)
	}
	release2()
}
