package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
)

func TestManagementControls(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "prior-fixture")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", fmt.Sprintf("{\"soil-01\":\"%x\"}", sha256.Sum256([]byte("device-fixture"))))
	owner, paused, accept, broken := true, false, false, false
	copies, rotations, prompts := 0, 0, 0
	m := &desktopControls{
		owner:     func(netip.AddrPort, netip.AddrPort) bool { return owner },
		paused:    func() bool { return paused },
		confirm:   func(string) bool { prompts++; return accept },
		setPaused: func(p bool) error { paused = p; return nil },
		copyKey:   func() error { copies++; return nil },
		rotate: func() (string, error) {
			if broken {
				return "", os.ErrPermission
			}
			rotations++
			return "new-fixture", nil
		},
	}
	s := &Server{management: m}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/management/{action}", s.handleManagement)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	h := s.authWithDesktop(mux, func(netip.AddrPort, netip.AddrPort) bool { return owner && !paused })
	call := func(action, key string, remote bool, status int) *httptest.ResponseRecorder {
		t.Helper()
		path, method := "/api/v1/management/"+action, "POST"
		if action == "settings" {
			path, method = "/api/v1/settings", "GET"
		}
		if action == "write" || action == "readings" {
			path = "/api/v1/" + action
		}
		r := httptest.NewRequest(method, "https://192.0.2.20:8443"+path, nil)
		r.RemoteAddr = "192.0.2.20:55000"
		if remote {
			r.RemoteAddr = "192.0.2.21:55000"
		}
		r.Header.Set("Origin", "https://192.0.2.20:8443")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("X-Tanokami-UI", "1")
		if key != "" {
			r.Header.Set("X-Api-Key", key)
		}
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(192, 0, 2, 20), Port: 8443}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "fixture") {
			t.Fatalf("%s: unexpected status or unsafe response %d", action, w.Code)
		}
		return w
	}
	if call("settings", "", false, 204).Header().Get("X-Tanokami-Controls") != "active" {
		t.Fatal("missing controls")
	}
	if call("settings", "", true, 204).Header().Get("X-Tanokami-Controls") != "" {
		t.Fatal("remote controls")
	}
	for _, a := range []string{"rotate", "disable", "enable", "copy"} {
		call(a, "prior-fixture", true, 403)
		call(a, "prior-fixture", false, 403)
		call(a, "device-fixture", false, 403)
		call(a, "", true, 403)
		owner = false
		call(a, "", false, 403)
		owner = true
	}
	if prompts != 0 {
		t.Fatal("prompted untrusted client")
	}
	call("rotate", "", false, 200)
	if rotations != 0 {
		t.Fatal("cancel rotated")
	}
	accept = true
	call("copy", "", false, 200)
	broken = true
	call("rotate", "", false, 500)
	call("write", "prior-fixture", true, 204)
	broken = false
	call("rotate", "", false, 200)
	call("write", "prior-fixture", true, 401)
	call("write", "new-fixture", true, 204)
	call("readings", "device-fixture", true, 204)
	call("disable", "", false, 200)
	if call("settings", "", false, 204).Header().Get("X-Tanokami-Controls") != "paused" {
		t.Fatal("not paused")
	}
	call("write", "", false, 401)
	call("copy", "", false, 403)
	call("rotate", "", false, 403)
	call("enable", "", true, 403)
	call("enable", "", false, 200)
	call("write", "", false, 204)
	if paused || copies != 1 || rotations != 1 {
		t.Fatal("action count")
	}
}
