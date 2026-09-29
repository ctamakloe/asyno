// Package hid is Asyno's USB HID transport: list HID interfaces, open one, and exchange
// raw reports with it. It knows nothing about any device's protocol; that lives in the
// device drivers under internal/devices.
package hid

import (
	"errors"
	"time"
)

// Info describes one HID interface. A composite USB device (keyboard + vendor channel,
// say) shows up as several interfaces sharing a vendor/product ID.
type Info struct {
	ID           uint64 // OS handle while plugged in (IORegistry entry ID on macOS)
	VendorID     uint16
	ProductID    uint16
	UsagePage    uint16
	Usage        uint16
	LocationID   uint32 // physical USB port path; unchanged by replugging into the same port
	MaxInputLen  int
	MaxOutputLen int
	Product      string
	Serial       string
}

// Transport finds and opens HID interfaces.
type Transport interface {
	// Enumerate lists interfaces matching vendorID/productID (0 = any) without opening them.
	Enumerate(vendorID, productID uint16) ([]Info, error)
	Open(id uint64) (Conn, error)
}

// Conn is an open HID interface. Input reports are queued from the moment it is opened,
// so a reply that arrives before Read is called is not lost.
type Conn interface {
	Write(reportID byte, data []byte) error
	// Read returns the next queued input report, waiting up to timeout (0 = don't wait).
	Read(timeout time.Duration) ([]byte, error)
	Close() error
}

var (
	ErrTimeout             = errors.New("hid: read timed out")
	ErrRemoved             = errors.New("hid: device disconnected")
	ErrNotFound            = errors.New("hid: device not found")
	ErrNotPermitted        = errors.New("hid: access not permitted by the OS")
	ErrExclusive           = errors.New("hid: device is in use by another process")
	ErrUnsupportedPlatform = errors.New("hid: this platform is not supported")
)
