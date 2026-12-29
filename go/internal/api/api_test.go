package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tanokami/internal/config"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"

	_ "modernc.org/sqlite"
)

// newTestServer は最小スキーマの DB を持つ Server を返す。
func newTestServer(t *testing.T) (*Server, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE devices (device_id TEXT PRIMARY KEY);
		CREATE TABLE readings (id INTEGER PRIMARY KEY AUTOINCREMENT, device_id TEXT);
		CREATE TABLE alerts (id INTEGER PRIMARY KEY AUTOINCREMENT, state TEXT);
		INSERT INTO devices VALUES ('soil-node-01'), ('soil-node-02');
		INSERT INTO readings (device_id) VALUES ('soil-node-01');
		INSERT INTO alerts (state) VALUES ('unconfirmed'), ('resolved');
	`)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	st := store.New(db, path)
	fixed := time.Date(2026, 11, 28, 11, 30, 26, 0, timeutil.Location()).UnixMilli()
	server := New(st, nil)
	server.Now = func() int64 { return fixed }
	return server, db
}

// TestHealthShape は /health の応答が Python 版と同じ形であることを確認する。
func TestHealthShape(t *testing.T) {
	server, db := newTestServer(t)
	defer db.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()
	server.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON として読めない: %v / %s", err, rec.Body.String())
	}
	// Python 版と同じ7キー
	want := []string{"ok", "db", "devices", "readings", "alerts_open", "server_time", "version"}
	for _, key := range want {
		if _, ok := body[key]; !ok {
			t.Fatalf("キー %q が無い: %v", key, body)
		}
	}
	if len(body) != len(want) {
		t.Fatalf("キー数 = %d, want %d（余計なキーがある）: %v", len(body), len(want), body)
	}

	if body["ok"] != true {
		t.Fatalf("ok = %v", body["ok"])
	}
	if body["version"] != config.AppVersion {
		t.Fatalf("version = %v, want %s", body["version"], config.AppVersion)
	}
	// 件数は DB の実データに一致する
	if got := body["devices"].(float64); got != 2 {
		t.Fatalf("devices = %v, want 2", got)
	}
	if got := body["readings"].(float64); got != 1 {
		t.Fatalf("readings = %v, want 1", got)
	}
	// resolved は open に数えない
	if got := body["alerts_open"].(float64); got != 1 {
		t.Fatalf("alerts_open = %v, want 1", got)
	}
	// server_time は +09:00 付き ISO
	st, ok := body["server_time"].(string)
	if !ok || !strings.HasSuffix(st, "+09:00") {
		t.Fatalf("server_time = %v, want ...+09:00", body["server_time"])
	}
	if st != "2026-11-28T11:30:26+09:00" {
		t.Fatalf("server_time = %q, want 2026-11-28T11:30:26+09:00", st)
	}
}

// TestHealthAlias は /health（プレフィックス無し）も同じ応答を返すことを確認する。
func TestHealthAlias(t *testing.T) {
	server, db := newTestServer(t)
	defer db.Close()

	for _, path := range []string{"/health", "/api/v1/health"} {
		for _, peer := range []string{"127.0.0.1:8111", "[::1]:8111", "192.0.2.1:8111"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.RemoteAddr = peer
			rec := httptest.NewRecorder()
			server.Routes().ServeHTTP(rec, req)
			var data healthPayload
			if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &data) != nil {
				t.Fatalf("%s: status = %d", path, rec.Code)
			}
			want := server.Store.Path()
			if peer == "192.0.2.1:8111" {
				want = ""
			}
			if data.DB != want {
				t.Fatalf("unexpected path disclosure policy: %s %s", path, peer)
			}
		}
	}
}

func TestBrowserDataPolicy(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "browser.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InitSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	server := New(db, nil)
	for _, path := range []string{"/api/v1/health", "/api/v1/data.js", "/api/v1/settings"} {
		rec := httptest.NewRecorder()
		server.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		h := rec.Header()
		if rec.Code != 200 || h.Get("Cross-Origin-Resource-Policy") != "same-origin" ||
			h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("unexpected browser policy on %s (%d): %v", path, rec.Code, h)
		}
	}
}

// TestAPIRoot は /api/v1 の応答が Python 版と同じであることを確認する。
func TestAPIRoot(t *testing.T) {
	server, db := newTestServer(t)
	defer db.Close()

	for _, path := range []string{"/api/v1", "/api/v1/"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		server.Routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d", path, rec.Code)
		}
		var body apiRootPayload
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: JSON として読めない: %v", path, err)
		}
		if body.Name != "TANOKAMI 農業IoT API" {
			t.Fatalf("%s: name = %q", path, body.Name)
		}
		if len(body.Endpoints) != len(apiEndpoints) {
			t.Fatalf("%s: endpoints = %d, want %d", path, len(body.Endpoints), len(apiEndpoints))
		}
	}
}

// TestHealthFailureWhenDBClosed は DB が使えないときに 503 を返すことを確認する。
func TestHealthFailureWhenDBClosed(t *testing.T) {
	server, db := newTestServer(t)
	db.Close() // わざと閉じる

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()
	server.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	// 例外を握りつぶして 200 を返さないこと（契約 §9）
	if !strings.Contains(rec.Body.String(), "detail") {
		t.Fatalf("エラー本文に detail が無い: %s", rec.Body.String())
	}
}

// TestUnknownPathIs404 は未定義の API パスが 404 になることを確認する。
func TestUnknownPathIs404(t *testing.T) {
	server, db := newTestServer(t)
	defer db.Close()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/nosuch", nil)
	rec := httptest.NewRecorder()
	server.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

var _ = context.Background
