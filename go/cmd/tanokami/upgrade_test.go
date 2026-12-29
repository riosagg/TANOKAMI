package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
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
