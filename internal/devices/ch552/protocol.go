package ch552

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"asyno/internal/devices"
	"asyno/internal/hid"
	"asyno/internal/keys"
)

// Protocol of the CH552 macro-key firmware from github.com/TabbycatPie/CustomKeyboard
// (usar/main.c), as driven by the known-good reference tool ch552key.c. Frame contents,
// command order and timeouts are copied from that tool; change them only after
// re-testing on hardware.
//
//	host → device: 64-byte output report, report ID 0: [cmd, data...]
//	device → host: 64-byte input report; ACK = 55 55 55 <cmd>
//
// The firmware writes each command's table to DataFlash immediately, so a binding
// survives unplugging. It has no command to read the tables back.
const (
	reportLen = 64
	keySlots  = 10 // GPIO key slots scanned by the firmware; a single button uses one

	cmdKeyCode       = 0x01 // 10 bytes: HID keyboard usage per slot
	cmdModifiers     = 0x02 // 10 bytes: modifier bitmask per slot
	cmdMacroFlags    = 0x03 // 2 bytes: hi, lo bitmask of macro slots
	cmdMacroSplit    = 0x04 // 11 bytes
	cmdMacroMods     = 0x05 // 10 bytes
	cmdMacroModIdx   = 0x06 // 10 bytes
	cmdMacroKeys     = 0x07 // 34 bytes
	cmdMouse         = 0x08 // 10 bytes
	cmdMedia         = 0x09 // 10 bytes
	cmdMacroDelay    = 0x0a // 10 bytes
	cmdMacroDelayIdx = 0x0b // 10 bytes
	cmdAckTest       = 0x0c
	cmdVersion       = 0x0d

	ackTimeout     = time.Second
	versionTimeout = 500 * time.Millisecond
	// settleTime covers two polls of the 50 ms interrupt IN endpoint (bInterval 0x32).
	settleTime = 100 * time.Millisecond
)

// clearSequence empties every table that could fire alongside or instead of a plain
// key. It runs before the key codes are written, so a failure part-way leaves no stray
// mapping behind. Plain keys (unlike macros) are held for as long as the button is,
// which hold-to-talk apps need.
var clearSequence = []struct {
	cmd byte
	n   int
}{
	{cmdMacroFlags, 2}, {cmdModifiers, 10}, {cmdMouse, 10},
	{cmdMedia, 10}, {cmdMacroSplit, 11}, {cmdMacroMods, 10},
	{cmdMacroModIdx, 10}, {cmdMacroDelay, 10}, {cmdMacroDelayIdx, 10},
	{cmdMacroKeys, 34},
}

var ack = []byte{0x55, 0x55, 0x55}

type session struct {
	conn hid.Conn
	log  *slog.Logger
}

// transact writes one frame and waits for the next input report, discarding anything
// already queued so a stale report can't be mistaken for this command's reply.
func (s *session) transact(frame []byte, timeout time.Duration) ([]byte, error) {
	for {
		if _, err := s.conn.Read(0); err != nil {
			break
		}
	}
	s.log.Debug("tx", "frame", fmt.Sprintf("% x", trimZeros(frame)))
	if err := s.conn.Write(0, frame); err != nil {
		if errors.Is(err, hid.ErrRemoved) {
			return nil, fmt.Errorf("%w: %v", devices.ErrDisconnected, err)
		}
		return nil, fmt.Errorf("%w: cmd 0x%02x: %v", devices.ErrWrite, frame[0], err)
	}
	r, err := s.conn.Read(timeout)
	if err != nil {
		s.log.Debug("rx", "err", err)
		if errors.Is(err, hid.ErrRemoved) {
			return nil, fmt.Errorf("%w: %v", devices.ErrDisconnected, err)
		}
		return nil, err
	}
	s.log.Debug("rx", "report", fmt.Sprintf("% x", trimZeros(r)))
	return r, nil
}

// settle collects any reply the firmware still has queued. The firmware waits, with no
// timeout, until each reply is collected, and a new command arriving first cancels the
// queued reply (usb.c DeviceInterrupt sets T_RES to NAK on OUT). Its main loop then
// hangs, including key scanning, until the button is power-cycled. A session aborted
// after the device accepted a command, e.g. on a host-side write error, leaves exactly
// that state, so every session starts and ends failures by settling.
func (s *session) settle() {
	for {
		r, err := s.conn.Read(settleTime)
		if err != nil {
			return
		}
		s.log.Debug("discarded stale reply", "report", fmt.Sprintf("% x", trimZeros(r)))
	}
}

func isAck(r []byte, cmd byte) bool {
	return len(r) >= 4 && bytes.Equal(r[:3], ack) && r[3] == cmd
}

// handshake is the reference tool's probe(): an ACK test (frame padded with 0x05, as
// the vendor's configurator does) then a version query. Nothing is written to flash.
func (s *session) handshake() (firmware string, err error) {
	frame := bytes.Repeat([]byte{0x05}, reportLen)
	frame[0] = cmdAckTest
	r, err := s.transact(frame, ackTimeout)
	if err != nil {
		if errors.Is(err, devices.ErrDisconnected) || errors.Is(err, devices.ErrWrite) {
			return "", err
		}
		return "", fmt.Errorf("%w: %v", devices.ErrIncompatible, err)
	}
	if !isAck(r, cmdAckTest) {
		return "", fmt.Errorf("%w: unexpected reply % x", devices.ErrIncompatible, head(r))
	}

	// Older firmware doesn't answer the version query, so silence (or any reply but 01)
	// means v0, as in the vendor's configurator. A failed write or a disconnect is still
	// an error: carrying on would write configuration to a device in an unknown state.
	frame = make([]byte, reportLen)
	frame[0] = cmdVersion
	r, err = s.transact(frame, versionTimeout)
	switch {
	case err == nil && len(r) > 0 && r[0] == 0x01:
		return "v1", nil
	case err == nil, errors.Is(err, hid.ErrTimeout):
		return "v0", nil
	}
	return "", err
}

// send writes one table and requires its ACK.
func (s *session) send(cmd byte, data []byte) error {
	frame := make([]byte, reportLen) // always the full 64 bytes, as the reference does
	frame[0] = cmd
	copy(frame[1:], data)
	r, err := s.transact(frame, ackTimeout)
	if err != nil {
		if errors.Is(err, hid.ErrTimeout) {
			return fmt.Errorf("%w: no acknowledgement for cmd 0x%02x", devices.ErrVerification, cmd)
		}
		return err
	}
	if !isAck(r, cmd) {
		return fmt.Errorf("%w: cmd 0x%02x got % x", devices.ErrVerification, cmd, head(r))
	}
	return nil
}

// bind programs a plain key exactly as the reference tool does. A modifier (k has a
// ModifierBit) can't go in the key-code table; the firmware ORs each pressed slot's
// modifier bitmask into the report's modifier byte instead (main.c, sp_key_code), and
// holds it like a plain key. So for a modifier the key codes are written as zero, which
// adds no key to the report, and the modifier table is written last.
func (s *session) bind(k keys.Key) error {
	zeros := make([]byte, 34)
	for _, c := range clearSequence {
		if err := s.send(c.cmd, zeros[:c.n]); err != nil {
			return err
		}
	}
	bit, isMod := k.ModifierBit()
	if !isMod {
		return s.send(cmdKeyCode, bytes.Repeat([]byte{k.HIDUsage()}, keySlots))
	}
	if err := s.send(cmdKeyCode, zeros[:keySlots]); err != nil {
		return err
	}
	return s.send(cmdModifiers, bytes.Repeat([]byte{bit}, keySlots))
}

func head(r []byte) []byte { return r[:min(8, len(r))] }

func trimZeros(b []byte) []byte {
	n := len(b)
	for n > 1 && b[n-1] == 0 {
		n--
	}
	return b[:n]
}
