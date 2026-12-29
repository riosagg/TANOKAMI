package api

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOTACatalog(t *testing.T) {
	if !bundledFirmware {
		if len(otaCatalog()) != 0 || len(radioChild) != 0 || len(radioGateway) != 0 {
			t.Fatal("source build contains firmware")
		}
		return
	}
	if !json.Valid(radioChild) || !json.Valid(radioGateway) {
		t.Fatal("missing or invalid radio images")
	}
	if len(otaCatalog()) != 6 {
		t.Fatal("missing or invalid signed release")
	}
	block, _ := pem.Decode(otaPublic)
	key, _ := x509.ParsePKIXPublicKey(block.Bytes)
	pub := key.(*ecdsa.PublicKey)
	release := *otaCatalog()["C3-usb"]
	if !verifyOTA(pub, "common", "C3-usb-4", &release) {
		t.Fatal("signed C3")
	}
	release.App = bytes.Clone(release.App)
	release.App[900] ^= 1
	if verifyOTA(pub, "common", "C3-usb-4", &release) {
		t.Fatal("changed image accepted")
	}
	release = *otaCatalog()["C3-usb"]
	release.Signatures = map[string]string{"C3-usb-8": release.Signatures["C3-usb-4"]}
	if verifyOTA(pub, "common", "C3-usb-8", &release) {
		t.Fatal("wrong profile accepted")
	}
}
func TestOTAQueue(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-admin")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", fmt.Sprintf("{\"soil-node-01\":\"%x\",\"soil-node-02\":\"%x\"}", sha256.Sum256([]byte("node")), sha256.Sum256([]byte("other"))))
	s := New(nil, nil)
	var now int64 = 1234000
	s.Now = func() int64 { return now }
	h := s.Routes()
	call := func(action, key, body, device, version, state string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "https://localhost/api/v1/ota/"+action, strings.NewReader(body))
		r.Header.Set("X-Api-Key", key)
		r.Header.Set("X-Tanokami-Device", device)
		r.Header.Set("X-Tanokami-Family", "legacy")
		r.Header.Set("X-Tanokami-Profile", "C3-usb-4")
		r.Header.Set("X-Tanokami-Version", version)
		r.Header.Set("X-Tanokami-State", state)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d expected %d", action, w.Code, status)
		}
		return w
	}
	const id = "soil-node-01"
	const both = "{\"devices\":[\"soil-node-01\",\"soil-node-02\"]}"
	const one = "{\"devices\":[\"soil-node-01\"]}"
	const old = "0.5.6"
	admin := func(action, body string, want int) *httptest.ResponseRecorder {
		return call(action, "test-admin", body, "", "", "", want)
	}
	poll := func(version, state string, want int) *httptest.ResponseRecorder {
		return call("poll", "node", "", id, version, state, want)
	}
	expect := func(state string) {
		t.Helper()
		var got struct{ Nodes []otaNode }
		if json.Unmarshal(admin("status", "{}", 200).Body.Bytes(), &got) != nil || len(got.Nodes) < 1 || got.Nodes[0].State != state {
			t.Fatalf("expected %s", state)
		}
	}
	call("status", "", "{}", "", "", "", 401)
	call("start", "node", one, "", "", "", 403)
	call("poll", "other", "", id, old, "ready", 403)
	call("poll", "test-admin", "", id, old, "ready", 403)
	r := httptest.NewRequest("POST", "http://localhost/api/v1/ota/status", nil)
	r.Header.Set("X-Api-Key", "test-admin")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("insecure transport")
	}
	poll("0.8.2", "ready", 422)
	if !bundledFirmware {
		poll(old, "ready", 503)
		return
	}
	poll(old, "waiting", 204)
	admin("start", one, 409)
	poll(old, "ready", 204)
	admin("start", both, 409)
	expect("ready")
	call("poll", "other", "", "soil-node-02", old, "ready", 204)
	admin("start", both, 200)
	expect("queued")
	admin("cancel", both, 200)
	poll(old, "ready", 204)
	admin("start", one, 200)
	poll(old, "waiting", 204)
	expect("queued")
	img := poll(old, "ready", 200)
	if !bytes.Equal(img.Body.Bytes(), otaCatalog()["C3-legacy"].App) || img.Header().Get("X-Tanokami-Signature") == "" {
		t.Fatal("wrong image")
	}
	expect("installing")
	admin("cancel", one, 409)
	poll(old, "failed", 204)
	expect("failed")
	admin("start", one, 200)
	poll(old, "ready", 200)
	poll(old, "ready", 204)
	expect("rollback")
	admin("start", one, 200)
	now += 901000
	poll(old, "ready", 204)
	expect("timeout")
	admin("start", one, 200)
	poll(old, "ready", 200)
	poll(legacyTarget, "ready", 204)
	expect("current")
	admin("start", one, 409)
	poll("0.5.99", "ready", 204)
	admin("start", one, 409)
	now += 181000
	expect("offline")
}
