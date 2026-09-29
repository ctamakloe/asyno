package application

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"acyno/internal/devices"
	"acyno/internal/devices/fake"
)

func button(id string) *fake.Device {
	return &fake.Device{IDValue: id, Name: "USB Single Button", VID: 0x5131, PID: 0x2019, Firmware: "v1"}
}

func codeOf(t *testing.T, err error) Code {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("error %v (%T) is not *application.Error", err, err)
	}
	return e.Code
}

func TestDevices(t *testing.T) {
	drv := &fake.Driver{}
	svc := New(nil, drv)

	got, err := svc.Devices()
	if err != nil || len(got) != 0 || got == nil {
		t.Fatalf("no devices: got %#v, %v (want empty, non-nil)", got, err)
	}

	drv.Set(button("b"), button("a"))
	got, _ = svc.Devices()
	if len(got) != 2 || got[0].ID != "a" || got[0].USBID != "5131:2019" {
		t.Fatalf("got %+v", got)
	}
}

func TestBindSelection(t *testing.T) {
	a, b := button("a"), button("b")
	drv := &fake.Driver{}
	svc := New(nil, drv)

	if _, err := svc.Bind("", "F13"); codeOf(t, err) != CodeNoDevice {
		t.Error("zero devices should be CodeNoDevice")
	}

	drv.Set(a)
	res, err := svc.Bind("", "f13")
	if err != nil || res.Key.Name != "F13" || res.Device.ID != "a" || len(a.Binds()) != 1 {
		t.Fatalf("one device: res=%+v err=%v", res, err)
	}

	drv.Set(a, b)
	_, err = svc.Bind("", "F13")
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeMultipleDevices || len(e.Devices) != 2 {
		t.Fatalf("multiple devices: %v", err)
	}
	if len(a.Binds()) != 1 || len(b.Binds()) != 0 {
		t.Error("a device was programmed despite ambiguity")
	}

	if _, err := svc.Bind("b", "F16"); err != nil || b.Binds()[0].Name != "F16" {
		t.Fatalf("explicit id: %v", err)
	}
	if _, err := svc.Bind("nope", "F13"); codeOf(t, err) != CodeUnknownDevice {
		t.Error("unknown id")
	}
}

func TestBindInvalidKeyTouchesNothing(t *testing.T) {
	a := button("a")
	svc := New(nil, &fake.Driver{Devices: []*fake.Device{a}})
	for _, k := range []string{"", "F25", "0x68", "Ctrl+C"} {
		if _, err := svc.Bind("", k); codeOf(t, err) != CodeUnsupportedKey {
			t.Errorf("%q: want CodeUnsupportedKey", k)
		}
	}
	if len(a.Binds()) != 0 {
		t.Error("device programmed with invalid key")
	}
}

func TestDeviceErrorsTranslate(t *testing.T) {
	for want, cause := range map[Code]error{
		CodeWriteFailed:         devices.ErrWrite,
		CodeVerificationFailed:  devices.ErrVerification,
		CodeDisconnected:        devices.ErrDisconnected,
		CodePermission:          devices.ErrPermission,
		CodeBusy:                devices.ErrBusy,
		CodeOpenFailed:          devices.ErrOpen,
		CodeIncompatible:        devices.ErrIncompatible,
		CodeUnsupportedPlatform: devices.ErrUnsupportedPlatform,
		CodeInternal:            errors.New("mystery"),
	} {
		d := button("a")
		d.BindErr = fmt.Errorf("%w: detail", cause)
		_, err := New(nil, &fake.Driver{Devices: []*fake.Device{d}}).Bind("", "F13")
		if got := codeOf(t, err); got != want {
			t.Errorf("%v → %s, want %s", cause, got, want)
		}
		if !errors.Is(err, cause) {
			t.Errorf("%s: cause not preserved for --verbose", want)
		}
	}
}

func TestStatus(t *testing.T) {
	a := button("a")
	svc := New(nil, &fake.Driver{Devices: []*fake.Device{a}})
	st, err := svc.Status("")
	if err != nil || st.Firmware != "v1" || st.Key != nil || st.Device.CanReadKey {
		t.Fatalf("st=%+v err=%v", st, err)
	}

	a.CanRead = true
	svc.Bind("", "F18")
	if st, _ = svc.Status("a"); st.Key == nil || st.Key.Name != "F18" {
		t.Fatalf("readable key not reported: %+v", st)
	}

	a.ReadErr = devices.ErrIncompatible
	if _, err := svc.Status(""); codeOf(t, err) != CodeIncompatible {
		t.Error("status error not translated")
	}
}

func TestDiscoveryFailure(t *testing.T) {
	svc := New(nil, &fake.Driver{Err: devices.ErrUnsupportedPlatform})
	if _, err := svc.Devices(); codeOf(t, err) != CodeUnsupportedPlatform {
		t.Error("Devices")
	}
	if _, err := svc.Bind("", "F13"); codeOf(t, err) != CodeUnsupportedPlatform {
		t.Error("Bind")
	}
}

func TestKeysExposeNamesOnly(t *testing.T) {
	ks := New(nil).Keys()
	if len(ks) == 0 || ks[12].Name != "F13" || !ks[12].Recommended {
		t.Fatalf("unexpected keys: %+v", ks[:13])
	}
}

func TestLastSetPersistsAcrossServices(t *testing.T) {
	store := &FileStore{Path: t.TempDir() + "/Acyno/bindings.json"}
	drv := &fake.Driver{Devices: []*fake.Device{button("a"), button("b")}}
	at := time.Date(2026, 9, 29, 10, 42, 0, 0, time.UTC)

	cli := New(store, drv)
	cli.now = func() time.Time { return at }
	if devs, _ := cli.Devices(); devs[0].LastSet != nil {
		t.Fatal("new device should have no record")
	}
	res, err := cli.Bind("a", "f13")
	if err != nil || res.Warning != "" || res.Device.LastSet == nil || res.Device.LastSet.Key != "F13" {
		t.Fatalf("bind: %+v %v", res, err)
	}

	// A second process (e.g. the workspace) sees the record.
	workspace := New(&FileStore{Path: store.Path}, drv)
	devs, _ := workspace.Devices()
	if devs[0].LastSet == nil || devs[0].LastSet.Key != "F13" || !devs[0].LastSet.At.Equal(at) {
		t.Fatalf("a: %+v", devs[0].LastSet)
	}
	if devs[1].LastSet != nil {
		t.Fatal("record leaked to another device")
	}
	st, _ := workspace.Status("a")
	if st.Device.LastSet == nil || st.Key != nil {
		t.Fatalf("status must carry the record but no device-reported key: %+v", st)
	}
}

func TestFailedBindRecordsNothing(t *testing.T) {
	d := button("a")
	d.BindErr = devices.ErrVerification
	store := &MemoryStore{}
	New(store, &fake.Driver{Devices: []*fake.Device{d}}).Bind("", "F13")
	if rec, _ := store.Get("a"); rec != nil {
		t.Fatalf("recorded a failed bind: %+v", rec)
	}
}

type brokenStore struct{ MemoryStore }

func (*brokenStore) Put(string, LastSet) error { return errors.New("disk full") }

func TestUnsavableRecordStillBinds(t *testing.T) {
	d := button("a")
	res, err := New(&brokenStore{}, &fake.Driver{Devices: []*fake.Device{d}}).Bind("", "F13")
	if err != nil || len(d.Binds()) != 1 || !strings.Contains(res.Warning, "disk full") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestFileStoreToleratesCorruptFile(t *testing.T) {
	path := t.TempDir() + "/bindings.json"
	os.WriteFile(path, []byte("{not json"), 0o644)
	fs := &FileStore{Path: path}
	if _, err := fs.Get("a"); err == nil {
		t.Error("corrupt file should report an error on read")
	}
	if err := fs.Put("a", LastSet{Key: "F13"}); err != nil {
		t.Fatalf("put over corrupt file: %v", err)
	}
	if rec, err := fs.Get("a"); err != nil || rec.Key != "F13" {
		t.Fatalf("rec=%+v err=%v", rec, err)
	}
}

func TestFileStoreConcurrentWritersKeepAllRecords(t *testing.T) {
	path := t.TempDir() + "/bindings.json"
	// Separate instances share nothing in memory, like the CLI and workspace processes.
	a, b := &FileStore{Path: path}, &FileStore{Path: path}
	var wg sync.WaitGroup
	for i := 0; i < 25; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); a.Put(fmt.Sprintf("a-%d", i), LastSet{Key: "F13"}) }()
		go func() { defer wg.Done(); b.Put(fmt.Sprintf("b-%d", i), LastSet{Key: "F16"}) }()
	}
	wg.Wait()
	for i := 0; i < 25; i++ {
		for _, id := range []string{fmt.Sprintf("a-%d", i), fmt.Sprintf("b-%d", i)} {
			if rec, err := a.Get(id); err != nil || rec == nil {
				t.Fatalf("%s lost (err=%v)", id, err)
			}
		}
	}
}
