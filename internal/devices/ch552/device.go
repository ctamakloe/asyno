// Package ch552 drives cheap CH552-based USB buttons that enumerate as VID 0x5131 /
// PID 0x2019 and run the TabbycatPie/CustomKeyboard firmware protocol.
package ch552

import (
	"errors"
	"fmt"
	"io"
	"log/slog"

	"asyno/internal/devices"
	"asyno/internal/hid"
	"asyno/internal/keys"
)

const (
	VendorID  = 0x5131
	ProductID = 0x2019

	// The configuration channel is a vendor-defined HID interface. Opening it (rather
	// than the keyboard interface) needs no Input Monitoring permission.
	vendorUsagePage = 0xFF00

	defaultName = "USB Single Button"
)

type Driver struct {
	transport hid.Transport
	log       *slog.Logger
}

// NewDriver returns a driver using transport; log receives protocol traces at Debug
// level and may be nil.
func NewDriver(transport hid.Transport, log *slog.Logger) *Driver {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Driver{transport: transport, log: log.With("driver", "ch552")}
}

func (d *Driver) Name() string { return "ch552" }

func (d *Driver) Discover() ([]devices.Device, error) {
	infos, err := d.transport.Enumerate(VendorID, ProductID)
	if err != nil {
		if errors.Is(err, hid.ErrUnsupportedPlatform) {
			return nil, devices.ErrUnsupportedPlatform
		}
		return nil, err
	}
	var out []devices.Device
	for _, in := range infos {
		if in.UsagePage == vendorUsagePage {
			out = append(out, &Device{info: in, transport: d.transport, log: d.log})
		}
	}
	return out, nil
}

type Device struct {
	info      hid.Info
	transport hid.Transport
	log       *slog.Logger
}

// ID is derived from the USB port path so it survives replugging into the same port;
// the firmware reports no serial number.
func (d *Device) ID() string {
	if d.info.LocationID != 0 {
		return fmt.Sprintf("ch552-%08x", d.info.LocationID)
	}
	return fmt.Sprintf("ch552-r%x", d.info.ID)
}

func (d *Device) DisplayName() string {
	if d.info.Product != "" {
		return d.info.Product
	}
	return defaultName
}

func (d *Device) VendorID() uint16  { return d.info.VendorID }
func (d *Device) ProductID() uint16 { return d.info.ProductID }

func (d *Device) Capabilities() devices.Capabilities {
	return devices.Capabilities{ReadKey: false} // the firmware has no read-back command
}

// withSession opens the configuration channel for fn. It settles before fn, and again
// if fn fails, so no reply is left queued in the firmware (see session.settle).
func (d *Device) withSession(fn func(*session) error) error {
	conn, err := d.transport.Open(d.info.ID)
	if err != nil {
		switch {
		case errors.Is(err, hid.ErrNotPermitted):
			return fmt.Errorf("%w: %v", devices.ErrPermission, err)
		case errors.Is(err, hid.ErrExclusive):
			return fmt.Errorf("%w: %v", devices.ErrBusy, err)
		case errors.Is(err, hid.ErrNotFound), errors.Is(err, hid.ErrRemoved):
			return fmt.Errorf("%w: %v", devices.ErrDisconnected, err)
		}
		return fmt.Errorf("%w: %v", devices.ErrOpen, err)
	}
	defer conn.Close()
	s := &session{conn: conn, log: d.log.With("device", d.ID())}
	s.settle()
	if err := fn(s); err != nil {
		s.settle()
		return err
	}
	return nil
}

// ReadConfiguration runs the handshake. The bound key can't be read back.
func (d *Device) ReadConfiguration() (devices.Configuration, error) {
	var cfg devices.Configuration
	err := d.withSession(func(s *session) error {
		fw, err := s.handshake()
		cfg.Firmware = fw
		return err
	})
	if err != nil {
		return devices.Configuration{}, err
	}
	return cfg, nil
}

// BindKey handshakes first, so nothing is written to firmware that doesn't speak this
// protocol, then clears the other tables and writes k to every key slot. Every write
// must be acknowledged.
func (d *Device) BindKey(k keys.Key) error {
	return d.withSession(func(s *session) error {
		if _, err := s.handshake(); err != nil {
			return err
		}
		return s.bind(k.HIDUsage())
	})
}
