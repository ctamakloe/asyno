//go:build !unix

package filelock

import "os"

// Locking uses flock, so it exists on Unix only (macOS today, Linux later). Asyno has no
// hardware transport elsewhere, so there is nothing to protect.
func tryLock(*os.File) (bool, error) { return true, nil }
func unlock(*os.File)                {}
