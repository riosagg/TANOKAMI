package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

func TestManagementPassword(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", randomHex(32))
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	device := randomHex(32)
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", fmt.Sprintf("{\"soil-01\":\"%x\"}", sha256.Sum256([]byte(device))))
	var record []byte
	accept, broken := false, false
	store := newPasswordStore(nil, os.ErrNotExist, func(data []byte) error {
		if broken {
			return os.ErrPermission
		}
		record = bytes.Clone(data)
		return nil
	})
	owner := func(netip.AddrPort, netip.AddrPort) bool { return true }
	s := &Server{management: &desktopControls{passwords: store, owner: owner, paused: func() bool { return false }, confirm: func(string) bool { return accept }}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/{action}", s.handlePassword)
	mux.HandleFunc("POST /api/v1/management/{action}", s.handleManagement)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(desktopGrant{}) != nil && r.RemoteAddr == "192.0.2.21:5000" {
			t.Error("desktop privilege on remote client")
		}
		w.WriteHeader(204)
	})
	h := s.authWithDesktop(mux, owner)
	first, second := randomHex(18), randomHex(18)
	call := func(status int, path string, local bool, cookie *http.Cookie, password, current string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(passwordInput{Password: password, Current: current})
		method := "POST"
		if path == "settings" || path == "data.js" {
			method = "GET"
		}
		r := httptest.NewRequest(method, "https://192.0.2.20:8443/api/v1/"+path, bytes.NewReader(body))
		r.RemoteAddr = "192.0.2.21:5000"
		if local {
			r.RemoteAddr = "192.0.2.20:5000"
		}
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(192, 0, 2, 20), Port: 8443}))
		r.Header.Set("X-Tanokami-UI", "1")
		r.Header.Set("Origin", "https://192.0.2.20:8443")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if len(headers) > 0 {
			r.Header.Set(headers[0], headers[1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), first) || strings.Contains(w.Body.String(), second) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s unexpected status or unsafe response %d", path, w.Code)
		}
		return w
	}
	if call(204, "data.js", true, nil, "", "").Header().Get("X-Tanokami-Password") != "unset" {
		t.Fatal("missing onboarding")
	}
	call(403, "management/setup", false, nil, first, "")
	call(422, "management/setup", true, nil, "short", "")
	call(400, "management/setup", true, nil, strings.Repeat("a", 5000), "")
	call(200, "management/setup", true, nil, first, "")
	if record != nil {
		t.Fatal("canceled setup wrote a record")
	}
	accept = true
	call(200, "management/setup", true, nil, first, "")
	if len(record) != 49 || bytes.Contains(record, []byte(first)) {
		t.Fatal("invalid record")
	}
	call(409, "management/setup", true, nil, second, "")
	call(403, "auth/login", false, nil, first, "", "Origin", "https://example.invalid")
	call(403, "auth/login", false, nil, first, "", "X-Api-Key", device)
	call(403, "auth/login", false, nil, first, "", "X-Forwarded-For", "192.0.2.20")
	call(401, "auth/login", false, nil, second, "")
	login := func(value string) *http.Cookie {
		c := call(200, "auth/login", false, nil, value, "").Result().Cookies()[0]
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.MaxAge != 28800 || c.Domain != "" {
			t.Fatal("cookie protection")
		}
		return c
	}
	a, b := login(first), login(first)
	if call(204, "settings", false, a, "", "").Header().Get("X-Tanokami-Management") != "session" {
		t.Fatal("missing session")
	}
	call(204, "devices", false, a, "", "")
	call(401, "devices", false, a, "", "", "X-Api-Key", "wrong")
	call(403, "devices", false, a, "", "", "X-Api-Key", device)
	call(401, "devices", false, a, "", "", "X-Tanokami-UI", "0")
	call(403, "management/reset", false, a, second, "")
	call(401, "readings", false, a, "", "")
	call(401, "ota/poll", false, a, "", "")
	call(401, "usb/status", false, a, "", "")
	call(401, "auth/change", false, nil, second, first)
	call(401, "auth/change", false, a, second, second)
	broken = true
	call(500, "auth/change", false, a, second, first)
	broken = false
	call(200, "auth/change", false, a, second, first)
	call(401, "devices", false, a, "", "")
	call(401, "devices", false, b, "", "")
	call(401, "auth/login", false, nil, first, "")
	c := login(second)
	call(200, "auth/logout", false, c, "", "")
	call(401, "devices", false, c, "", "")
	d := login(second)
	call(200, "management/reset", true, nil, first, "")
	call(401, "devices", false, d, "", "")
	call(401, "auth/login", false, nil, second, "")
	e := login(first)
	store.sessions[sha256.Sum256([]byte(e.Value))] = time.Now().Add(-time.Minute)
	call(401, "devices", false, e, "", "")
	for range 4 {
		call(401, "auth/login", false, nil, second, "")
	}
	call(429, "auth/login", false, nil, second, "")
	call(204, "readings", false, nil, "", "", "X-Api-Key", device)
	call(204, "devices", false, nil, "", "", "X-Api-Key", os.Getenv("TANOKAMI_ADMIN_KEY"))
}
