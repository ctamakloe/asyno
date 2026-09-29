// Package hidtest provides a scripted in-memory hid.Transport for driver tests.
package hidtest

import (
	"sync"
	"time"

	"acyno/internal/hid"
)

// Write is one output report a driver sent.
type Write struct {
	ReportID byte
	Data     []byte
}

// Transport serves a fixed set of interfaces. Every opened Conn records writes and
// queues whatever Respond returns for each one.
type Transport struct {
	Interfaces   []hid.Info
	EnumerateErr error
	OpenErr      error
	// Pending is queued on every new Conn, like a reply left over from an earlier session.
	Pending [][]byte
	// Respond is called for each write. It returns the input reports to queue in reply
	// (none = the device stays silent) or an error to fail the write with.
	Respond func(w Write) ([][]byte, error)

	mu     sync.Mutex
	writes []Write
	opens  int
	closes int
}

func (t *Transport) Enumerate(vendorID, productID uint16) ([]hid.Info, error) {
	if t.EnumerateErr != nil {
		return nil, t.EnumerateErr
	}
	var out []hid.Info
	for _, in := range t.Interfaces {
		if (vendorID == 0 || in.VendorID == vendorID) && (productID == 0 || in.ProductID == productID) {
			out = append(out, in)
		}
	}
	return out, nil
}

func (t *Transport) Open(id uint64) (hid.Conn, error) {
	if t.OpenErr != nil {
		return nil, t.OpenErr
	}
	for _, in := range t.Interfaces {
		if in.ID == id {
			t.mu.Lock()
			t.opens++
			t.mu.Unlock()
			return &conn{t: t, queue: append([][]byte(nil), t.Pending...)}, nil
		}
	}
	return nil, hid.ErrNotFound
}

// Writes returns every report written so far, across all connections.
func (t *Transport) Writes() []Write {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Write(nil), t.writes...)
}

// OpenCount and CloseCount let tests check connections are not leaked.
func (t *Transport) OpenCount() int  { t.mu.Lock(); defer t.mu.Unlock(); return t.opens }
func (t *Transport) CloseCount() int { t.mu.Lock(); defer t.mu.Unlock(); return t.closes }

type conn struct {
	t     *Transport
	queue [][]byte
}

func (c *conn) Write(reportID byte, data []byte) error {
	w := Write{ReportID: reportID, Data: append([]byte(nil), data...)}
	c.t.mu.Lock()
	c.t.writes = append(c.t.writes, w)
	c.t.mu.Unlock()
	if c.t.Respond == nil {
		return nil
	}
	replies, err := c.t.Respond(w)
	if err != nil {
		return err
	}
	c.queue = append(c.queue, replies...)
	return nil
}

func (c *conn) Read(time.Duration) ([]byte, error) {
	if len(c.queue) == 0 {
		return nil, hid.ErrTimeout
	}
	r := c.queue[0]
	c.queue = c.queue[1:]
	return r, nil
}

func (c *conn) Close() error {
	c.t.mu.Lock()
	c.t.closes++
	c.t.mu.Unlock()
	return nil
}
