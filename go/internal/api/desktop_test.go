package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestDesktopManagement(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "admin-test")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", fmt.Sprintf("{\"soil-node-01\":\"%x\"}", sha256.Sum256([]byte("sensor-test"))))
	const remote = "192.0.2.21:55000"
	for _, tt := range []struct {
		name   string
		change func(*http.Request)
		status int
		mode   string
	}{
		{"same logon", nil, 204, ""},
		{"different logon", nil, 401, ""},
		{"remote", func(r *http.Request) { r.RemoteAddr = remote }, 401, ""},
		{"remote with admin key", func(r *http.Request) { r.RemoteAddr = remote; r.Header.Set("X-Api-Key", "admin-test") }, 204, ""},
		{"different origin", func(r *http.Request) { r.Header.Set("Origin", "https://example.org") }, 401, ""},
		{"missing origin", func(r *http.Request) { r.Header.Del("Origin") }, 401, ""},
		{"cross site", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, 403, ""},
		{"proxy", func(r *http.Request) { r.Header.Set("X-Forwarded-For", remote) }, 401, ""},
		{"unknown host", func(r *http.Request) { r.Host = "localhost:8443" }, 401, ""},
		{"http", func(r *http.Request) { r.TLS = nil }, 401, ""},
		{"missing marker", func(r *http.Request) { r.Header.Del("X-Tanokami-UI") }, 401, ""},
		{"explicit invalid key", func(r *http.Request) { r.Header.Set("X-Api-Key", "invalid") }, 401, ""},
		{"no elevation of device key", func(r *http.Request) { r.Header.Set("X-Api-Key", "sensor-test") }, 403, ""},
		{"readings require key", func(r *http.Request) { r.Method = "POST"; r.URL.Path = "/api/v1/readings" }, 401, ""},
		{"local mode", nil, 204, "windows"},
		{"remote mode", func(r *http.Request) { r.RemoteAddr = remote }, 204, "api-key"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("PATCH", "https://192.0.2.20:8443/api/v1/settings/farm", nil)
			r.RemoteAddr = "192.0.2.20:55000"
			r.Header.Set("X-Tanokami-UI", "1")
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			r.Header.Set("Origin", "https://192.0.2.20:8443")
			r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(192, 0, 2, 20), Port: 8443}))
			if tt.mode != "" {
				r.Method = "GET"
				r.URL.Path = "/api/v1/settings"
				r.Header.Del("Origin")
			}
			if tt.change != nil {
				tt.change(r)
			}
			check := func(client, server netip.AddrPort) bool {
				if client.String() != "192.0.2.20:55000" || server.String() != "192.0.2.20:8443" {
					t.Fatal("unexpected socket pair")
				}
				return tt.name != "different logon"
			}
			w := httptest.NewRecorder()
			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
			(&Server{}).authWithDesktop(next, check).ServeHTTP(w, r)
			if w.Code != tt.status || w.Header().Get("X-Tanokami-Management") != tt.mode {
				t.Fatalf("status %d, mode %q", w.Code, w.Header().Get("X-Tanokami-Management"))
			}
			if tt.mode != "" && w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("cached authentication mode")
			}
		})
	}
}
