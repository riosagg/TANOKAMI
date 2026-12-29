package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testMachine = "receiver.fixture.ts.net"
const testHost = testMachine + ":10443"

type fakeServe struct {
	machine string
	config  string
	running context.Context
	err     error
}

func (f *fakeServe) read(ctx context.Context, out any, args ...string) error {
	if f.err != nil {
		return f.err
	}
	switch strings.Join(args, " ") {
	case "status --json":
		return json.Unmarshal([]byte(fmt.Sprintf(`{"BackendState":"Running","Self":{"DNSName":"%s."},"CertDomains":["%s"]}`, f.machine, f.machine)), out)
	case "serve status --json":
		return json.Unmarshal([]byte(f.config), out)
	}
	return os.ErrInvalid
}
func (f *fakeServe) start(ctx context.Context, target string) (<-chan struct{}, error) {
	if !strings.HasPrefix(target, "http://127.0.0.1:") {
		return nil, os.ErrInvalid
	}
	f.running = ctx
	f.config = fmt.Sprintf(`{"Foreground":{"qa":{"TCP":{"10443":{"HTTPS":true}},"Web":{"%s":{"Handlers":{"/":{"Proxy":"%s"}}}}}}}`, testHost, target)
	return ctx.Done(), nil
}
func TestRemoteLifecycle(t *testing.T) {
	ctx := context.Background()
	f := &fakeServe{machine: testMachine, config: "{}", err: os.ErrNotExist}
	p := newPasswordStore(nil, os.ErrNotExist, func([]byte) error { return nil })
	a := &remoteAccess{cli: f, marker: filepath.Join(t.TempDir(), "tailscale-serve.host"), passwords: p, next: http.NotFoundHandler()}
	defer a.stop()
	check := func(want string) {
		t.Helper()
		if v := a.status(ctx); v.State != want || (want != "connected" && v.QR != "") {
			t.Fatalf("got %s, want %s", v.State, want)
		}
	}
	check("password")
	if err := p.replace(randomHex(24)); err != nil {
		t.Fatal(err)
	}
	check("missing")
	f.err = nil
	f.machine = "not a machine.ts.net"
	check("https")
	f.machine = testMachine
	f.config = `{"Foreground":{"other":{"TCP":{"10443":{"HTTPS":true}}}}}`
	check("conflict")
	if _, err := a.set(ctx, true); err == nil || f.running != nil {
		t.Fatal("conflicting service replaced")
	}
	f.config = `{"TCP":{"443":{"HTTPS":true}}}`
	check("off")
	v, err := a.set(ctx, true)
	if err != nil || !v.Enabled || v.URL != "https://"+testHost+"/" {
		t.Fatal("enable", err)
	}
	image, err := base64.StdEncoding.DecodeString(v.QR)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(image)); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("TANOKAMI_QR_TEST_DIR"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "qa-remote.png"), image, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check("connected")
	c, err := os.ReadFile(a.marker)
	if err != nil || string(c) != testMachine {
		t.Fatal("invalid persistence")
	}
	// The listener does not trust a direct connection, even from this PC.
	client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{}}
	res, err := client.Get(a.active.target + "/api/v1/data.js")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatal("untrusted local request accepted")
	}
	f.machine = "elsewhere.fixture.ts.net"
	check("changed")
	if f.running.Err() == nil {
		t.Fatal("route still running")
	}
	f.machine = testMachine
	f.config = "{}"
	check("connected")
	if _, err = a.set(ctx, false); err != nil || f.running.Err() == nil {
		t.Fatal("failed to stop")
	}
	if _, err := os.Stat(a.marker); !os.IsNotExist(err) {
		t.Fatal("marker remained")
	}
}

func TestRemoteIsolation(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", randomHex(32))
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", "")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	p := newPasswordStore(nil, os.ErrNotExist, func([]byte) error { return nil })
	pw := randomHex(24)
	if err := p.replace(pw); err != nil {
		t.Fatal(err)
	}
	s := &Server{management: &desktopControls{passwords: p, owner: func(netip.AddrPort, netip.AddrPort) bool { t.Fatal("windows check reached"); return false }}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/{action}", s.handlePassword)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(desktopGrant{}) != nil {
			t.Error("remote desktop grant")
		}
		w.WriteHeader(204)
	})
	local := s.authWithDesktop(mux, s.management.owner)
	handler := remoteHandler(local, p, testHost)
	var cookie *http.Cookie
	call := func(h http.Handler, status int, method, path string, extra ...string) *httptest.ResponseRecorder {
		t.Helper()
		b, _ := json.Marshal(passwordInput{Password: pw})
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		req.RemoteAddr = "127.0.0.1:27000"
		req.Host = testHost
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-For", "100.64.0.42")
		req.Header.Set("X-Forwarded-Host", testHost)
		req.Header.Set("X-Tanokami-UI", "1")
		req.Header.Set("Origin", "https://"+testHost)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if len(extra) == 2 {
			req.Header.Set(extra[0], extra[1])
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status || strings.Contains(w.Body.String(), pw) {
			t.Fatalf("%s response %d want %d", path, w.Code, status)
		}
		return w
	}
	if !strings.Contains(call(handler, 200, "GET", "/").Body.String(), "data-remote-login") {
		t.Fatal("login screen missing")
	}
	call(handler, 401, "GET", "/api/v1/data.js")
	call(handler, 401, "GET", "/health")
	call(handler, 403, "GET", "/", "Tailscale-Funnel-Request", "?1")
	call(handler, 403, "GET", "/", "X-Forwarded-Host", "other.fixture.ts.net")
	call(handler, 403, "GET", "/", "X-Forwarded-Proto", "http")
	call(handler, 403, "GET", "/", "X-Forwarded-For", "192.0.2.2")
	call(handler, 403, "POST", "/api/v1/auth/login", "Origin", "https://other.fixture.ts.net")
	call(local, 403, "POST", "/api/v1/auth/login")
	cookie = call(handler, 200, "POST", "/api/v1/auth/login").Result().Cookies()[0]
	if call(handler, 204, "GET", "/api/v1/settings").Header().Get("X-Tanokami-Management") != "session" {
		t.Fatal("not authenticated")
	}
	call(handler, 204, "GET", "/api/v1/data.js")
	call(handler, 401, "GET", "/api/v1/data.js", "X-Forwarded-For", "100.64.0.43")
	call(handler, 204, "PATCH", "/api/v1/settings/farm")
	call(handler, 403, "POST", "/api/v1/management/remote-on")
	call(handler, 403, "POST", "/api/v1/usb/status")
	call(handler, 403, "POST", "/api/v1/readings")
	call(handler, 403, "POST", "/api/v1/backups/restore")
	call(handler, 403, "GET", "/", "X-Api-Key", os.Getenv("TANOKAMI_ADMIN_KEY"))
	call(local, 401, "POST", "/api/v1/devices")
	call(remoteHandler(local, p, testHost), 401, "GET", "/api/v1/data.js")
	call(handler, 200, "POST", "/api/v1/auth/logout")
	call(handler, 401, "GET", "/api/v1/data.js")
}
