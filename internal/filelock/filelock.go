// Package filelock provides advisory locks shared between Acyno processes (the CLI and
// a running workspace), so they never talk to one button at the same time or overwrite
// each other's records.
package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// ErrTimeout means another holder kept the lock for the whole wait.
var ErrTimeout = errors.New("lock held by another Acyno process")

const retryEvery = 20 * time.Millisecond

// Acquire takes an exclusive lock on path, creating it if needed, waiting up to
// timeout. The lock is released by calling release, or by the OS if the process dies.
func Acquire(path string, timeout time.Duration) (release func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		ok, err := tryLock(f)
		if err != nil {
			f.Close()
			return nil, err
		}
		if ok {
			return func() { unlock(f); f.Close() }, nil
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, ErrTimeout
		}
		time.Sleep(retryEvery)
	}
}
