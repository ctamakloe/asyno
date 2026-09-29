//go:build unix

package filelock

import (
	"errors"
	"os"
	"syscall"
)

// flock locks belong to the open file description, so two Acquire calls conflict even
// within one process, and the kernel drops the lock if the process exits.
func tryLock(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}

func unlock(f *os.File) { syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
