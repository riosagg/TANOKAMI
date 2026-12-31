package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProbeRequiresCommit(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	activated := make(chan struct{})
	handler := desktopGate(next, "fixture", "", activated)
	for _, input := range [][]byte{nil, {0}, {2}} {
		if activateDesktop(bytes.NewReader(input), activated) {
			t.Fatal("invalid activation accepted")
		}
	}
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"POST", "/api/v1/readings", 503}, {"POST", "/api/v1/health", 503},
		{"GET", "/api/v1/settings", 503}, {"GET", "/", 200}, {"GET", "/api/v1/health", 200},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want || (w.Code == 200 && w.Header().Get("X-Tanokami-Probe") != "fixture") {
			t.Fatal(tc, w.Code)
		}
	}
	w := httptest.NewRecorder()
	if !activateDesktop(bytes.NewReader([]byte{1}), activated) {
		t.Fatal("commit rejected")
	}
	handler.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/readings", nil))
	if w.Code != 200 || w.Header().Get("X-Tanokami-Probe") != "" {
		t.Fatal("receiver not activated")
	}
	w = httptest.NewRecorder()
	desktopGate(next, "", filepath.Join(t.TempDir(), "missing"), nil).ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/readings", nil))
	if w.Code != 503 {
		t.Fatal("missing update lock accepted a reading")
	}
}

func TestPersonalProbeRequiresCommit(t *testing.T) {
	root := t.TempDir()
	marker := filepath.Join(root, ".db-pending")
	if p, _, e := pendingUpdate(root); e != nil || p != "" {
		t.Fatal(p, e)
	}
	if err := os.WriteFile(marker, []byte("../invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := pendingUpdate(root); err == nil {
		t.Fatal("bad marker")
	}
	const expected = "receiver-backup.abc12345"
	if err := os.WriteFile(marker, []byte(expected), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, expected), 0700); err != nil {
		t.Fatal(err)
	}
	p, file, err := pendingUpdate(root)
	if err != nil || p != expected {
		t.Fatal(p, err)
	}
	active := make(chan struct{})
	go awaitApproval(file, p, active)
	select {
	case <-active:
		t.Fatal("early activation")
	case <-time.After(50 * time.Millisecond):
	}
	if err = os.Rename(marker, file); err != nil {
		t.Fatal(err)
	}
	select {
	case <-active:
	case <-time.After(3 * time.Second):
		t.Fatal("no activation")
	}
}
