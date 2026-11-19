// Package server is the workspace's localhost HTTP API and static file host. It exposes
// the same operations as the CLI through application.Service; there is deliberately no
// endpoint that sends raw bytes to a device.
package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"

	"asyno/internal/application"
)

const maxBody = 1 << 10

// RequestHeader must accompany every /api request. A cross-site page can't add a custom
// header without a CORS preflight, which this server never approves, so this keeps
// other sites from triggering device conversations, even read-only status handshakes,
// through the user's browser.
const RequestHeader = "X-Asyno-Request"

// New returns the workspace handler. It must be served on a loopback address; it also
// rejects requests whose Host isn't loopback (DNS rebinding), and any /api request that
// isn't from the workspace page itself (see RequestHeader).
//
// stop, if non-nil, backs POST /api/shutdown. It should only ask the caller to shut the
// server down (the same path as Ctrl-C), not stop it itself: the handler still has to
// finish its response.
func New(svc *application.Service, assets fs.FS, log *slog.Logger, stop func()) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/devices", func(w http.ResponseWriter, r *http.Request) {
		devs, err := svc.Devices()
		if err != nil {
			writeError(w, log, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"devices": devs})
	})
	mux.HandleFunc("GET /api/keys", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"keys": svc.Keys()})
	})
	mux.HandleFunc("GET /api/devices/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		st, err := svc.Status(r.PathValue("id"))
		if err != nil {
			writeError(w, log, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	})
	mux.HandleFunc("POST /api/devices/{id}/binding", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Key string `json:"key"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, errorBody("bad_request", "The request body must be {\"key\": \"<name>\"}.", ""))
			return
		}
		res, err := svc.Bind(r.PathValue("id"), body.Key)
		if err != nil {
			writeError(w, log, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	if stop != nil {
		mux.HandleFunc("POST /api/shutdown", func(w http.ResponseWriter, r *http.Request) {
			log.Info("stop requested from the workspace")
			writeJSON(w, http.StatusAccepted, map[string]any{"stopping": true})
			stop()
		})
	}
	mux.Handle("GET /", http.FileServerFS(assets))
	return guard(mux)
}

func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		h.Set("Cache-Control", "no-store")

		if !isLoopbackHost(r.Host) {
			writeJSON(w, http.StatusForbidden, errorBody("forbidden", "Requests must be addressed to localhost.", ""))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Header.Get(RequestHeader) == "" {
				writeJSON(w, http.StatusForbidden, errorBody("forbidden", "API requests must come from the Asyno workspace.", ""))
				return
			}
			// Defence in depth for browsers that send these headers.
			if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
				writeJSON(w, http.StatusForbidden, errorBody("forbidden", "Cross-site requests are not allowed.", ""))
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || !isLoopbackHost(u.Host) {
					writeJSON(w, http.StatusForbidden, errorBody("forbidden", "Cross-site requests are not allowed.", ""))
					return
				}
			}
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
				writeJSON(w, http.StatusUnsupportedMediaType, errorBody("bad_request", "Content-Type must be application/json.", ""))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type apiError struct {
	Code    string                   `json:"code"`
	Message string                   `json:"message"`
	Hint    string                   `json:"hint,omitempty"`
	Devices []application.DeviceInfo `json:"devices,omitempty"`
}

func errorBody(code, msg, hint string) map[string]apiError {
	return map[string]apiError{"error": {Code: code, Message: msg, Hint: hint}}
}

var statusByCode = map[application.Code]int{
	application.CodeNoDevice:            http.StatusNotFound,
	application.CodeUnknownDevice:       http.StatusNotFound,
	application.CodeMultipleDevices:     http.StatusConflict,
	application.CodeUnsupportedKey:      http.StatusBadRequest,
	application.CodeUnsupportedPlatform: http.StatusNotImplemented,
	application.CodeDisconnected:        http.StatusConflict,
	application.CodeBusy:                http.StatusConflict,
	application.CodePermission:          http.StatusForbidden,
	application.CodeIncompatible:        http.StatusUnprocessableEntity,
	application.CodeOpenFailed:          http.StatusBadGateway,
	application.CodeWriteFailed:         http.StatusBadGateway,
	application.CodeVerificationFailed:  http.StatusBadGateway,
}

func writeError(w http.ResponseWriter, log *slog.Logger, err error) {
	var e *application.Error
	if !errors.As(err, &e) {
		log.Error("unexpected error", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody("internal", "Something went wrong.", ""))
		return
	}
	if e.Err != nil {
		log.Debug("request failed", "code", e.Code, "cause", e.Err)
	}
	status, ok := statusByCode[e.Code]
	if !ok {
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, map[string]apiError{"error": {
		Code: string(e.Code), Message: e.Message, Hint: e.Hint, Devices: e.Devices,
	}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
