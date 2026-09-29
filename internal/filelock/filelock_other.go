//go:build !unix

package filelock

import "os"

// Asyno only talks to hardware on macOS; elsewhere locking is a no-op.
func tryLock(*os.File) (bool, error) { return true, nil }
func unlock(*os.File)                {}
