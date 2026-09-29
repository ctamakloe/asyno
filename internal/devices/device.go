// Package devices defines the programmable-button abstraction. Each supported kind of
// hardware is a Driver in a subpackage (ch552 is the first); nothing above this package
// knows about USB IDs or report formats.
package devices

import (
	"errors"

	"asyno/internal/keys"
)

// Capabilities describe optional device features.
type Capabilities struct {
	// ReadKey is true when the device can report the key it is currently bound to.
	ReadKey bool
}

// Configuration is what a device can tell us about itself.
type Configuration struct {
	Key      *keys.Key // nil when the device can't report it
	Firmware string    // "" when unknown
}

// Device is one connected programmable button.
type Device interface {
	// ID is stable for as long as the device stays in the same USB port.
	ID() string
	DisplayName() string
	VendorID() uint16
	ProductID() uint16
	Capabilities() Capabilities
	// ReadConfiguration talks to the device, so it also confirms the device responds.
	ReadConfiguration() (Configuration, error)
	// BindKey permanently programs the button to send k, and returns only once the
	// device has confirmed every step it is able to confirm.
	BindKey(k keys.Key) error
}

// Driver finds the connected devices of one supported kind.
type Driver interface {
	Name() string
	// Discover lists connected devices without talking to them.
	Discover() ([]Device, error)
}

// Errors drivers return, wrapped with detail. The application layer turns these into
// user-facing messages.
var (
	ErrUnsupportedPlatform = errors.New("platform not supported")
	ErrDisconnected        = errors.New("device disconnected")
	ErrPermission          = errors.New("permission denied by the operating system")
	ErrBusy                = errors.New("device in use by another program")
	ErrOpen                = errors.New("unable to open device")
	ErrWrite               = errors.New("write failed")
	ErrVerification        = errors.New("device did not confirm the change")
	ErrIncompatible        = errors.New("device did not answer the configuration handshake")
)
