//go:build !darwin || !cgo

package hid

// System returns a transport that reports ErrUnsupportedPlatform. Asyno's only native
// transport today is macOS IOKit (hid_darwin.go), which needs cgo.
func System() Transport { return unsupported{} }

type unsupported struct{}

func (unsupported) Enumerate(uint16, uint16) ([]Info, error) { return nil, ErrUnsupportedPlatform }
func (unsupported) Open(uint64) (Conn, error)                { return nil, ErrUnsupportedPlatform }
