package application

import (
	"errors"
	"runtime"

	"asyno/internal/devices"
)

// Code identifies a failure for programmatic handling (CLI exit paths, HTTP status).
type Code string

const (
	CodeNoDevice            Code = "no_device"
	CodeMultipleDevices     Code = "multiple_devices"
	CodeUnknownDevice       Code = "unknown_device"
	CodeUnsupportedKey      Code = "unsupported_key"
	CodeUnsupportedPlatform Code = "unsupported_platform"
	CodeDisconnected        Code = "disconnected"
	CodePermission          Code = "permission"
	CodeBusy                Code = "busy"
	CodeOpenFailed          Code = "open_failed"
	CodeWriteFailed         Code = "write_failed"
	CodeVerificationFailed  Code = "verification_failed"
	CodeIncompatible        Code = "incompatible"
	CodeInternal            Code = "internal"
)

// Error is a user-facing failure. Message says what happened, Hint what to do; both are
// interface-neutral so the CLI and workspace can show them as-is.
type Error struct {
	Code    Code
	Message string
	Hint    string
	Devices []DeviceInfo // the candidates, for CodeMultipleDevices
	Err     error        // underlying cause, for --verbose
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Err }

// fromDeviceError translates driver errors into user-facing ones.
func fromDeviceError(err error) *Error {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr
	}
	e := &Error{Err: err}
	switch {
	case errors.Is(err, devices.ErrUnsupportedPlatform):
		e.Code, e.Message = CodeUnsupportedPlatform, "Asyno can't talk to USB buttons on this platform."
		e.Hint = "Asyno currently supports macOS only."
	case errors.Is(err, devices.ErrDisconnected):
		e.Code, e.Message = CodeDisconnected, "The button was disconnected."
		e.Hint = "Reconnect it and try again."
	case errors.Is(err, devices.ErrPermission):
		e.Code, e.Message = CodePermission, "The operating system refused access to the button."
		e.Hint = permissionHint()
	case errors.Is(err, devices.ErrBusy):
		e.Code, e.Message = CodeBusy, "The button is busy: another program, or another Asyno command or workspace, is configuring it."
		e.Hint = "Wait a moment and try again. Close other button configurators if this keeps happening."
	case errors.Is(err, devices.ErrOpen):
		e.Code, e.Message = CodeOpenFailed, "Couldn't open the button."
		e.Hint = "Unplug it, plug it back in, and try again."
	case errors.Is(err, devices.ErrWrite):
		e.Code, e.Message = CodeWriteFailed, "The button didn't accept the change."
		e.Hint = "Unplug it, plug it back in, and try again. Its previous key may have been partly cleared."
	case errors.Is(err, devices.ErrVerification):
		e.Code, e.Message = CodeVerificationFailed, "The button didn't confirm the change, so it may be only partly configured."
		e.Hint = "Reconnect it and bind the key again."
	case errors.Is(err, devices.ErrIncompatible):
		e.Code, e.Message = CodeIncompatible, "The button didn't answer the configuration handshake. Nothing was written."
		e.Hint = "Its firmware may not be one Asyno supports yet."
	default:
		e.Code, e.Message = CodeInternal, "Something went wrong talking to the button."
		e.Hint = "Run again with --verbose for details."
	}
	return e
}

// permissionHint is the one platform-specific hint: where the user grants access.
func permissionHint() string {
	if runtime.GOOS == "darwin" {
		return "Check System Settings → Privacy & Security → Input Monitoring for the app running Asyno, then try again."
	}
	return "Check that your user account is allowed to access the device, then try again."
}
