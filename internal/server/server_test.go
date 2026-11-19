package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"asyno/internal/application"
	"asyno/internal/devices"
	"asyno/internal/devices/fake"
)

func button(id string) *fake.Device {
	return &fake.Device{IDValue: id, Name: "USB Single Button", VID: 0x5131, PID: 0x2019, Firmware: "v1"}
}

func newServer(drv *fake.Driver) http.Handler {
	assets := fstest.MapFS{"index.html": {Data: []byte("<h1>Asyno</h1>")}}
	return New(application.New(nil, drv), assets, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
}

func do(h http.Handler, method, path, body string, header map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	req := httptest.NewRequest(method, "http://127.0.0.1:7676"+path, strings.NewReader(body))
	req.Header.Set(RequestHeader, "1") // as app.js sends; tests remove it to probe the guard
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func errCode(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func TestDevicesEndpoint(t *testing.T) {
	drv := &fake.Driver{}
	h := newServer(drv)
	rec, body := do(h, "GET", "/api/devices", "", nil)
	if rec.Code != 200 || fmt.Sprint(body["devices"]) != "[]" {
		t.Fatalf("%d %v", rec.Code, body)
	}
	drv.Set(button("ch552-01110000"))
	_, body = do(h, "GET", "/api/devices", "", nil)
	d := body["devices"].([]any)[0].(map[string]any)
	if d["id"] != "ch552-01110000" || d["usbId"] != "5131:2019" || d["name"] != "USB Single Button" {
		t.Fatalf("%v", d)
	}
}

func TestBindEndpoint(t *testing.T) {
	b := button("a")
	h := newServer(&fake.Driver{Devices: []*fake.Device{b}})
	rec, body := do(h, "POST", "/api/devices/a/binding", `{"key":"F13"}`, nil)
	if rec.Code != 200 || body["key"].(map[string]any)["name"] != "F13" || len(b.Binds()) != 1 {
		t.Fatalf("%d %v", rec.Code, body)
	}
}

func TestBindEndpointErrors(t *testing.T) {
	verifyFail := button("v")
	verifyFail.BindErr = fmt.Errorf("%w: x", devices.ErrVerification)
	writeFail := button("w")
	writeFail.BindErr = fmt.Errorf("%w: x", devices.ErrWrite)
	h := newServer(&fake.Driver{Devices: []*fake.Device{button("a"), verifyFail, writeFail}})

	for name, tc := range map[string]struct {
		path, body string
		status     int
		code       string
	}{
		"bad key":        {"/api/devices/a/binding", `{"key":"F99"}`, 400, "unsupported_key"},
		"raw bytes":      {"/api/devices/a/binding", `{"key":"F13","report":"01 68"}`, 400, "bad_request"},
		"not json":       {"/api/devices/a/binding", `key=F13`, 400, "bad_request"},
		"unknown device": {"/api/devices/zzz/binding", `{"key":"F13"}`, 404, "unknown_device"},
		"verification":   {"/api/devices/v/binding", `{"key":"F13"}`, 502, "verification_failed"},
		"write":          {"/api/devices/w/binding", `{"key":"F13"}`, 502, "write_failed"},
		"no such route":  {"/api/devices/a/report", `{"data":"00"}`, 405, ""},
	} {
		t.Run(name, func(t *testing.T) {
			rec, body := do(h, "POST", tc.path, tc.body, nil)
			if rec.Code != tc.status || errCode(body) != tc.code {
				t.Fatalf("got %d %q, want %d %q (%s)", rec.Code, errCode(body), tc.status, tc.code, rec.Body)
			}
		})
	}
}

func TestStatusEndpoint(t *testing.T) {
	h := newServer(&fake.Driver{Devices: []*fake.Device{button("a")}})
	rec, body := do(h, "GET", "/api/devices/a/status", "", nil)
	if rec.Code != 200 || body["firmware"] != "v1" || body["key"] != nil {
		t.Fatalf("%d %v", rec.Code, body)
	}
	rec, body = do(newServer(&fake.Driver{}), "GET", "/api/devices/a/status", "", nil)
	if rec.Code != 404 || errCode(body) != "unknown_device" {
		t.Fatalf("%d %v", rec.Code, body)
	}
}

func TestKeysEndpoint(t *testing.T) {
	_, body := do(newServer(&fake.Driver{}), "GET", "/api/keys", "", nil)
	keys := body["keys"].([]any)
	f13 := keys[12].(map[string]any)
	if f13["name"] != "F13" || f13["recommended"] != true {
		t.Fatalf("%v", f13)
	}
	if _, leaked := f13["usage"]; leaked {
		t.Error("HID usage exposed over HTTP")
	}
}

func TestLoopbackAndCSRFGuards(t *testing.T) {
	b := button("a")
	h := newServer(&fake.Driver{Devices: []*fake.Device{b}})

	// DNS rebinding: attacker domain resolving to 127.0.0.1.
	req := httptest.NewRequest("GET", "http://evil.example:7676/api/devices", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("foreign Host: %d", rec.Code)
	}

	rec, _ = do(h, "POST", "/api/devices/a/binding", `{"key":"F13"}`, map[string]string{"Origin": "https://evil.example"})
	if rec.Code != 403 {
		t.Errorf("cross-site Origin: %d", rec.Code)
	}
	rec, _ = do(h, "POST", "/api/devices/a/binding", `{"key":"F13"}`, map[string]string{"Content-Type": "text/plain"})
	if rec.Code != 415 {
		t.Errorf("simple (no-preflight) content type: %d", rec.Code)
	}
	if len(b.Binds()) != 0 {
		t.Fatal("guarded request reached the device")
	}

	rec, _ = do(h, "POST", "/api/devices/a/binding", `{"key":"F13"}`, map[string]string{"Origin": "http://localhost:7676"})
	if rec.Code != 200 {
		t.Errorf("same-origin POST rejected: %d", rec.Code)
	}
}

func TestServesEmbeddedAssets(t *testing.T) {
	rec, _ := do(newServer(&fake.Driver{}), "GET", "/", "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Asyno") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Error("missing CSP")
	}
}

func TestDevicesCarryLastSetRecord(t *testing.T) {
	h := newServer(&fake.Driver{Devices: []*fake.Device{button("a")}})
	_, body := do(h, "GET", "/api/devices", "", nil)
	if d := body["devices"].([]any)[0].(map[string]any); d["lastSet"] != nil {
		t.Fatalf("new device has a record: %v", d["lastSet"])
	}
	_, res := do(h, "POST", "/api/devices/a/binding", `{"key":"F16"}`, nil)
	if rec := res["device"].(map[string]any)["lastSet"].(map[string]any); rec["key"] != "F16" {
		t.Fatalf("bind response: %v", res)
	}
	_, body = do(h, "GET", "/api/devices", "", nil)
	rec := body["devices"].([]any)[0].(map[string]any)["lastSet"].(map[string]any)
	if rec["key"] != "F16" || rec["at"] == "" {
		t.Fatalf("record not listed: %v", rec)
	}
}

func TestCrossSiteCannotReachDevices(t *testing.T) {
	d := button("a")
	d.ReadErr = nil
	h := newServer(&fake.Driver{Devices: []*fake.Device{d}})
	for name, hdr := range map[string]map[string]string{
		// <img src> / fetch(no-cors) from another site: no custom header possible.
		"no header":        {RequestHeader: ""},
		"cross-site fetch": {"Sec-Fetch-Site": "cross-site"},
		"same-site fetch":  {"Sec-Fetch-Site": "same-site"},
		"foreign origin":   {"Origin": "https://evil.example"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, path := range []string{"/api/devices", "/api/devices/a/status", "/api/keys"} {
				if rec, _ := do(h, "GET", path, "", hdr); rec.Code != 403 {
					t.Errorf("GET %s: %d, want 403", path, rec.Code)
				}
			}
		})
	}
	if rec, _ := do(h, "GET", "/api/devices/a/status", "", map[string]string{"Sec-Fetch-Site": "same-origin"}); rec.Code != 200 {
		t.Errorf("workspace's own request rejected: %d", rec.Code)
	}
	if rec, _ := do(h, "GET", "/", "", map[string]string{RequestHeader: ""}); rec.Code != 200 {
		t.Errorf("page itself should load without the API header: %d", rec.Code)
	}
}

func TestShutdownEndpoint(t *testing.T) {
	stops := 0
	assets := fstest.MapFS{"index.html": {Data: []byte("<h1>Asyno</h1>")}}
	h := New(application.New(nil, &fake.Driver{}), assets, slog.New(slog.NewTextHandler(io.Discard, nil)),
		func() { stops++ })

	// Same protection as the other state-changing endpoints.
	for name, header := range map[string]map[string]string{
		"no workspace header": {RequestHeader: ""},
		"cross-site Origin":   {"Origin": "https://evil.example"},
		"cross-site fetch":    {"Sec-Fetch-Site": "cross-site"},
		"simple content type": {"Content-Type": "text/plain"},
	} {
		if rec, _ := do(h, "POST", "/api/shutdown", `{}`, header); rec.Code/100 != 4 {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec, _ := do(h, "GET", "/api/shutdown", "", nil); rec.Code/100 == 2 {
		t.Errorf("GET: %d", rec.Code)
	}
	if stops != 0 {
		t.Fatalf("rejected requests stopped the server %d times", stops)
	}

	rec, body := do(h, "POST", "/api/shutdown", `{}`, map[string]string{"Origin": "http://127.0.0.1:7676"})
	if rec.Code != 202 || body["stopping"] != true || stops != 1 {
		t.Fatalf("shutdown: %d %v stops=%d", rec.Code, body, stops)
	}

	// Without a stop function (not served by `asyno open`) there is no shutdown endpoint.
	if rec, _ := do(newServer(&fake.Driver{}), "POST", "/api/shutdown", `{}`, nil); rec.Code == 202 {
		t.Error("shutdown accepted without a stop function")
	}
}
