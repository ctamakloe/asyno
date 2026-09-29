package devices

import (
	"fmt"
	"sort"
)

// Discover asks every driver for its connected devices, sorted by ID. Devices are not
// opened, so this is cheap enough to poll.
func Discover(drivers []Driver) ([]Device, error) {
	var out []Device
	for _, d := range drivers {
		found, err := d.Discover()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.Name(), err)
		}
		out = append(out, found...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out, nil
}
