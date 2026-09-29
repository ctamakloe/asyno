// Package fake provides in-memory devices for testing the application, CLI and server
// without hardware.
package fake

import (
	"sync"

	"acyno/internal/devices"
	"acyno/internal/keys"
)

type Device struct {
	IDValue  string
	Name     string
	VID, PID uint16
	CanRead  bool   // report the bound key from ReadConfiguration
	Firmware string // reported by ReadConfiguration
	BindErr  error  // returned by BindKey, which then stores nothing
	ReadErr  error  // returned by ReadConfiguration

	mu    sync.Mutex
	bound *keys.Key
	binds []keys.Key
}

func (d *Device) ID() string          { return d.IDValue }
func (d *Device) DisplayName() string { return d.Name }
func (d *Device) VendorID() uint16    { return d.VID }
func (d *Device) ProductID() uint16   { return d.PID }
func (d *Device) Capabilities() devices.Capabilities {
	return devices.Capabilities{ReadKey: d.CanRead}
}

func (d *Device) ReadConfiguration() (devices.Configuration, error) {
	if d.ReadErr != nil {
		return devices.Configuration{}, d.ReadErr
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg := devices.Configuration{Firmware: d.Firmware}
	if d.CanRead {
		cfg.Key = d.bound
	}
	return cfg, nil
}

func (d *Device) BindKey(k keys.Key) error {
	if d.BindErr != nil {
		return d.BindErr
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bound = &k
	d.binds = append(d.binds, k)
	return nil
}

// Binds returns every key successfully bound, in order.
func (d *Device) Binds() []keys.Key {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]keys.Key(nil), d.binds...)
}

// Driver discovers a mutable set of fake devices; tests can plug and unplug by
// changing Devices.
type Driver struct {
	mu      sync.Mutex
	Devices []*Device
	Err     error
}

func (d *Driver) Name() string { return "fake" }

func (d *Driver) Discover() ([]devices.Device, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.Err != nil {
		return nil, d.Err
	}
	out := make([]devices.Device, len(d.Devices))
	for i, dev := range d.Devices {
		out[i] = dev
	}
	return out, nil
}

// Set replaces the connected devices (simulating plug/unplug).
func (d *Driver) Set(devs ...*Device) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Devices = devs
}
