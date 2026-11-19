// Package application is the one set of operations behind both the CLI and the
// workspace: list buttons, read their status, bind a key.
package application

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"asyno/internal/devices"
	"asyno/internal/keys"
)

type Service struct {
	drivers []devices.Driver
	store   Store
	now     func() time.Time
	mu      sync.Mutex // one device conversation at a time
}

// New returns a service over drivers, recording successful binds in store (nil keeps
// them in memory only).
func New(store Store, drivers ...devices.Driver) *Service {
	if store == nil {
		store = &MemoryStore{}
	}
	return &Service{drivers: drivers, store: store, now: time.Now}
}

type DeviceInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	USBID      string `json:"usbId"` // "5131:2019"
	CanReadKey bool   `json:"canReadKey"`
	// LastSet is Asyno's record of its last successful bind to this device ID, or nil.
	// It is not read from the device; present it as "last set by Asyno".
	LastSet *LastSet `json:"lastSet"`
}

type KeyInfo struct {
	Name        string `json:"name"`
	Group       string `json:"group"`
	Recommended bool   `json:"recommended"`
	Notice      string `json:"notice,omitempty"`
}

type Status struct {
	Device   DeviceInfo `json:"device"`
	Firmware string     `json:"firmware,omitempty"`
	Key      *KeyInfo   `json:"key"` // nil when the device can't report it
}

type BindResult struct {
	Device DeviceInfo `json:"device"`
	Key    KeyInfo    `json:"key"`
	// Warning is set when the bind succeeded but Asyno couldn't record it.
	Warning string `json:"warning,omitempty"`
}

func (s *Service) deviceInfo(d devices.Device) DeviceInfo {
	info := DeviceInfo{
		ID:         d.ID(),
		Name:       d.DisplayName(),
		USBID:      fmt.Sprintf("%04x:%04x", d.VendorID(), d.ProductID()),
		CanReadKey: d.Capabilities().ReadKey,
	}
	if rec, err := s.store.Get(d.ID()); err == nil {
		info.LastSet = rec // an unreadable record is shown as no record
	}
	return info
}

func keyInfo(k keys.Key) KeyInfo {
	return KeyInfo{Name: k.Name, Group: string(k.Group), Recommended: k.Recommended, Notice: k.Notice}
}

// Keys lists every key a button can be bound to, in display order.
func (s *Service) Keys() []KeyInfo {
	var out []KeyInfo
	for _, k := range keys.All() {
		out = append(out, keyInfo(k))
	}
	return out
}

// Devices lists connected supported buttons without talking to them.
func (s *Service) Devices() ([]DeviceInfo, error) {
	devs, err := devices.Discover(s.drivers)
	if err != nil {
		return nil, fromDeviceError(err)
	}
	out := []DeviceInfo{}
	for _, d := range devs {
		out = append(out, s.deviceInfo(d))
	}
	return out, nil
}

// resolve finds the device to act on. An empty id is allowed only when exactly one
// supported button is connected: Asyno never picks one of several on its own.
func (s *Service) resolve(id string) (devices.Device, error) {
	devs, err := devices.Discover(s.drivers)
	if err != nil {
		return nil, fromDeviceError(err)
	}
	if id != "" {
		for _, d := range devs {
			if d.ID() == id {
				return d, nil
			}
		}
		return nil, &Error{Code: CodeUnknownDevice,
			Message: fmt.Sprintf("No connected button has the ID %q.", id),
			Hint:    "Device IDs follow the USB port, so replugging into another port changes them. List the connected buttons to get the current ID."}
	}
	switch len(devs) {
	case 0:
		return nil, &Error{Code: CodeNoDevice, Message: "No supported button is connected.",
			Hint: "Plug it in. If it is already connected, try another USB port or cable."}
	case 1:
		return devs[0], nil
	}
	e := &Error{Code: CodeMultipleDevices,
		Message: fmt.Sprintf("%d supported buttons are connected.", len(devs)),
		Hint:    "Choose which one to use by its ID."}
	for _, d := range devs {
		e.Devices = append(e.Devices, s.deviceInfo(d))
	}
	return nil, e
}

// Status talks to the device (confirming it responds) and reports what it can.
func (s *Service) Status(deviceID string) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.resolve(deviceID)
	if err != nil {
		return Status{}, err
	}
	cfg, err := d.ReadConfiguration()
	if err != nil {
		return Status{}, fromDeviceError(err)
	}
	st := Status{Device: s.deviceInfo(d), Firmware: cfg.Firmware}
	if cfg.Key != nil {
		k := keyInfo(*cfg.Key)
		st.Key = &k
	}
	return st, nil
}

// Bind validates keyName, then permanently programs it into the device.
func (s *Service) Bind(deviceID, keyName string) (BindResult, error) {
	k, err := keys.Parse(keyName)
	if err != nil {
		if errors.Is(err, keys.ErrUnknownKey) {
			return BindResult{}, &Error{Code: CodeUnsupportedKey, Err: err,
				Message: fmt.Sprintf("%q isn't a key Asyno can bind.", keyName),
				Hint:    "Choose one of the supported keys, such as F13."}
		}
		return BindResult{}, fromDeviceError(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.resolve(deviceID)
	if err != nil {
		return BindResult{}, err
	}
	if err := d.BindKey(k); err != nil {
		return BindResult{}, fromDeviceError(err)
	}
	res := BindResult{Key: keyInfo(k)}
	if err := s.store.Put(d.ID(), LastSet{Key: k.Name, At: s.now()}); err != nil {
		res.Warning = "The button was bound, but Asyno couldn't save a record of it: " + err.Error()
	}
	res.Device = s.deviceInfo(d)
	return res, nil
}
