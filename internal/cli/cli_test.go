package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"acyno/internal/application"
	"acyno/internal/devices"
	"acyno/internal/devices/fake"
	"acyno/internal/server"
)

func button(id string) *fake.Device {
	return &fake.Device{IDValue: id, Name: "USB Single Button", VID: 0x5131, PID: 0x2019, Firmware: "v1"}
}

type result struct {
	code           int
	stdout, stderr string
}

// stores gives each fake driver one persistent store, as the real file store is shared
// between separate acyno invocations.
var stores = map[*fake.Driver]application.Store{}

func run(t *testing.T, drv *fake.Driver, args ...string) result {
	t.Helper()
	if stores[drv] == nil {
		stores[drv] = &application.MemoryStore{}
	}
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, Env{
		Stdout: &out, Stderr: &errb, Version: "test",
		NewService: func(*slog.Logger) *application.Service { return application.New(stores[drv], drv) },
	})
	return result{code, out.String(), errb.String()}
}

func TestBindOneDevice(t *testing.T) {
	b := button("ch552-01110000")
	r := run(t, &fake.Driver{Devices: []*fake.Device{b}}, "bind", "f13")
	if r.code != 0 || r.stdout != "✓ USB Single Button\n  Button → F13\n" || r.stderr != "" {
		t.Fatalf("%+v", r)
	}
	if len(b.Binds()) != 1 {
		t.Fatal("not bound")
	}
}

func TestBindShowsMacOSNotice(t *testing.T) {
	r := run(t, &fake.Driver{Devices: []*fake.Device{button("a")}}, "bind", "F14")
	if r.code != 0 || !strings.Contains(r.stdout, "Note: macOS uses F14 to lower display brightness.") {
		t.Fatalf("%+v", r)
	}
}

func TestBindErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		devs []*fake.Device
		args []string
		code int
		want []string
	}{
		"no device":   {nil, []string{"bind", "F13"}, 1, []string{"✗ No supported button is connected.", "Plug it in"}},
		"bad key":     {[]*fake.Device{button("a")}, []string{"bind", "F99"}, 1, []string{`✗ "F99" isn't a key`, "acyno keys"}},
		"missing key": {nil, []string{"bind"}, 2, []string{"acyno bind F13"}},
		"multiple":    {[]*fake.Device{button("a"), button("b")}, []string{"bind", "F13"}, 1, []string{"2 supported buttons", "--device <id>", "    a ", "    b "}},
		"unknown id":  {[]*fake.Device{button("a")}, []string{"bind", "F13", "--device", "zzz"}, 1, []string{`"zzz"`, "acyno devices"}},
		"bad flag":    {nil, []string{"bind", "F13", "--nope"}, 2, []string{"-nope"}},
		"unknown cmd": {nil, []string{"frobnicate"}, 2, []string{"Unknown command"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := run(t, &fake.Driver{Devices: tc.devs}, tc.args...)
			if r.code != tc.code {
				t.Errorf("exit %d, want %d; stderr=%q", r.code, tc.code, r.stderr)
			}
			for _, w := range tc.want {
				if !strings.Contains(r.stderr, w) {
					t.Errorf("stderr %q missing %q", r.stderr, w)
				}
			}
			if r.stdout != "" {
				t.Errorf("unexpected stdout %q", r.stdout)
			}
		})
	}
}

func TestDeviceFlagBeforeOrAfter(t *testing.T) {
	for _, args := range [][]string{
		{"bind", "-d", "b", "F13"}, {"bind", "F13", "--device", "b"}, {"bind", "--device=b", "F13"},
	} {
		a, b := button("a"), button("b")
		if r := run(t, &fake.Driver{Devices: []*fake.Device{a, b}}, args...); r.code != 0 {
			t.Fatalf("%v: %+v", args, r)
		}
		if len(a.Binds()) != 0 || len(b.Binds()) != 1 {
			t.Errorf("%v: wrong device bound", args)
		}
	}
}

func TestVerboseShowsCause(t *testing.T) {
	b := button("a")
	b.BindErr = fmt.Errorf("%w: cmd 0x09 got 00 00", devices.ErrVerification)
	quiet := run(t, &fake.Driver{Devices: []*fake.Device{b}}, "bind", "F13")
	loud := run(t, &fake.Driver{Devices: []*fake.Device{b}}, "bind", "F13", "-v")
	if quiet.code != 1 || strings.Contains(quiet.stderr, "0x09") {
		t.Errorf("quiet leaked protocol detail: %q", quiet.stderr)
	}
	if !strings.Contains(quiet.stderr, "didn't confirm the change") {
		t.Errorf("quiet: %q", quiet.stderr)
	}
	if !strings.Contains(loud.stderr, "cause: ") || !strings.Contains(loud.stderr, "0x09") {
		t.Errorf("verbose missing cause: %q", loud.stderr)
	}
}

func TestDevicesAndStatus(t *testing.T) {
	r := run(t, &fake.Driver{}, "devices")
	if r.code != 0 || r.stdout != "No supported buttons connected.\n" {
		t.Fatalf("%+v", r)
	}
	drv := &fake.Driver{Devices: []*fake.Device{button("ch552-01110000")}}
	r = run(t, drv, "devices")
	if r.code != 0 || !strings.Contains(r.stdout, "USB Single Button") || !strings.Contains(r.stdout, "5131:2019") {
		t.Fatalf("%+v", r)
	}
	r = run(t, drv, "status")
	for _, w := range []string{"ch552-01110000", "responding (v1)", "unknown (Acyno hasn't configured this button yet)"} {
		if !strings.Contains(r.stdout, w) {
			t.Errorf("status missing %q: %q", w, r.stdout)
		}
	}
	run(t, drv, "bind", "F16")
	if r = run(t, drv, "status"); !strings.Contains(r.stdout, "F16 (last set by Acyno, ") {
		t.Errorf("status after bind: %q", r.stdout)
	}
	if r = run(t, drv, "devices"); !strings.Contains(r.stdout, "last set to F16") {
		t.Errorf("devices after bind: %q", r.stdout)
	}
	if r = run(t, &fake.Driver{}, "status"); r.code != 1 {
		t.Errorf("status with no device should fail: %+v", r)
	}
}

func TestKeysAndHelp(t *testing.T) {
	r := run(t, &fake.Driver{}, "keys")
	if r.code != 0 || !strings.Contains(r.stdout, "Recommended  F13 F16 F17 F18 F19 F20") ||
		!strings.Contains(r.stdout, "F14  macOS uses F14") ||
		!strings.Contains(r.stdout, "Modifiers      Left Control, Left Shift, Left Option, Left Command, Right Control,") ||
		!strings.Contains(r.stdout, `acyno bind "Right Option"`) {
		t.Fatalf("%+v", r)
	}
	if r := run(t, &fake.Driver{}, "help"); r.code != 0 || !strings.Contains(r.stdout, "acyno bind <key>") {
		t.Fatalf("%+v", r)
	}
	if r := run(t, &fake.Driver{}); r.code != 2 {
		t.Fatalf("no args: %+v", r)
	}
}

func TestOpenServesOnLoopback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opened := make(chan string, 1)
	var listenAddr string
	stdout := &syncBuffer{}
	done := make(chan int)
	go func() {
		done <- Run(ctx, []string{"open", "--port", "0"}, Env{
			Stdout: stdout, Stderr: io.Discard,
			NewService: func(*slog.Logger) *application.Service {
				return application.New(nil, &fake.Driver{Devices: []*fake.Device{button("a")}})
			},
			OpenBrowser: func(url string) error { opened <- url; return nil },
			Listen: func(network, addr string) (net.Listener, error) {
				listenAddr = addr
				return net.Listen(network, addr)
			},
		})
	}()
	var url string
	select {
	case url = <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("browser never opened")
	}
	if !strings.HasPrefix(listenAddr, "127.0.0.1:") || !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Fatalf("not loopback: listen=%s url=%s", listenAddr, url)
	}
	req, _ := http.NewRequest("GET", url+"api/devices", nil)
	req.Header.Set(server.RequestHeader, "1") // as the workspace page sends
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET devices: %v %v", resp, err)
	}
	resp.Body.Close()
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestOpenStopsFromWorkspace(t *testing.T) {
	opened := make(chan string, 1)
	stdout := &syncBuffer{}
	done := make(chan int)
	go func() {
		done <- Run(context.Background(), []string{"open", "--port", "0"}, Env{
			Stdout: stdout, Stderr: io.Discard,
			NewService: func(*slog.Logger) *application.Service {
				return application.New(nil, &fake.Driver{})
			},
			OpenBrowser: func(url string) error { opened <- url; return nil },
			Listen:      net.Listen,
		})
	}()
	var url string
	select {
	case url = <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("browser never opened")
	}
	req, _ := http.NewRequest("POST", url+"api/shutdown", strings.NewReader("{}"))
	req.Header.Set(server.RequestHeader, "1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 202 {
		t.Fatalf("POST shutdown: %v %v", resp, err)
	}
	resp.Body.Close()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server kept running after Stop server")
	}
	stdout.mu <- struct{}{}
	out := stdout.buf.String()
	<-stdout.mu
	if !strings.Contains(out, "Stopped from the workspace.") {
		t.Errorf("stdout: %q", out)
	}
}

// syncBuffer is a goroutine-safe writer for the open test.
type syncBuffer struct {
	mu  chan struct{}
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	if b.mu == nil {
		b.mu = make(chan struct{}, 1)
	}
	b.mu <- struct{}{}
	defer func() { <-b.mu }()
	return b.buf.Write(p)
}
