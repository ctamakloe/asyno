//go:build darwin && cgo

package hid

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include "hidt.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"time"
	"unsafe"
)

const maxEnumerated = 256

// System returns the macOS IOKit transport (hidt_darwin.c).
func System() Transport { return darwinTransport{} }

type darwinTransport struct{}

func codeErr(op string, rc C.int32_t) error {
	switch uint32(rc) {
	case 0:
		return nil
	case C.HIDT_ERR_TIMEOUT:
		return ErrTimeout
	case C.HIDT_ERR_REMOVED, 0xe00002c0: // kIOReturnNoDevice
		return fmt.Errorf("%s: %w", op, ErrRemoved)
	case C.HIDT_ERR_NOT_FOUND:
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	case 0xe00002e2, 0xe00002c1: // kIOReturnNotPermitted, kIOReturnNotPrivileged
		return fmt.Errorf("%s: %w", op, ErrNotPermitted)
	case 0xe00002c5: // kIOReturnExclusiveAccess
		return fmt.Errorf("%s: %w", op, ErrExclusive)
	}
	return fmt.Errorf("%s: IOReturn 0x%08x", op, uint32(rc))
}

func (darwinTransport) Enumerate(vendorID, productID uint16) ([]Info, error) {
	buf := make([]C.hidt_info, maxEnumerated)
	n := C.hidt_enumerate(C.uint16_t(vendorID), C.uint16_t(productID), &buf[0], C.int32_t(len(buf)))
	if n < 0 {
		return nil, codeErr("enumerate", n)
	}
	count := min(int(n), len(buf))
	out := make([]Info, 0, count)
	for _, c := range buf[:count] {
		out = append(out, Info{
			ID:           uint64(c.id),
			VendorID:     uint16(c.vendor_id),
			ProductID:    uint16(c.product_id),
			UsagePage:    uint16(c.usage_page),
			Usage:        uint16(c.usage),
			LocationID:   uint32(c.location_id),
			MaxInputLen:  int(c.max_input_len),
			MaxOutputLen: int(c.max_output_len),
			Product:      C.GoString(&c.product[0]),
			Serial:       C.GoString(&c.serial[0]),
		})
	}
	return out, nil
}

func (darwinTransport) Open(id uint64) (Conn, error) {
	var h *C.hidt_dev
	if err := codeErr("open", C.hidt_open(C.uint64_t(id), &h)); err != nil {
		return nil, err
	}
	return &darwinConn{h: h}, nil
}

type darwinConn struct {
	h         *C.hidt_dev
	closeOnce sync.Once
}

func (c *darwinConn) Write(reportID byte, data []byte) error {
	if len(data) == 0 {
		return errors.New("write: empty report")
	}
	return codeErr("write", C.hidt_write(c.h, C.uint8_t(reportID),
		(*C.uint8_t)(unsafe.Pointer(&data[0])), C.int32_t(len(data))))
}

func (c *darwinConn) Read(timeout time.Duration) ([]byte, error) {
	buf := make([]byte, 64) // hidt queues at most 64 bytes per report
	var n C.int32_t
	rc := C.hidt_read(c.h, (*C.uint8_t)(unsafe.Pointer(&buf[0])), C.int32_t(len(buf)), &n,
		C.int32_t(timeout.Milliseconds()))
	if err := codeErr("read", rc); err != nil {
		return nil, err
	}
	return buf[:n], nil
}

func (c *darwinConn) Close() error {
	c.closeOnce.Do(func() { C.hidt_close(c.h) })
	return nil
}
