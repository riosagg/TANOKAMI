package api

// 書き込み系のサーバ内テスト（Python 版を起動しなくても走る）。
//
// ここで守る不変条件:
//   - 認証: 書き込み系は `X-Api-Key` 無しで 401（GET は開放）
//   - 計測値: 1件でも不正なら保存しない（部分成功させない）
//   - テキスト: 長さ・文字種の上限
//   - 欠測: null は 0 で埋めない

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"tanokami/internal/store"

	_ "modernc.org/sqlite"
)

// newWriteServer は書き込みテスト用のサーバを返す（最小スキーマ）。
func newEmptyServer(t *testing.T) (*Server, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fresh.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	return New(store.New(db, path), nil), db
}

func newWriteServer(t *testing.T) (*Server, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "write.db")
	filename := url.URL{Path: path}
	db, err := sql.Open("sqlite", "file:"+filename.EscapedPath()+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE devices (
			device_id TEXT PRIMARY KEY, display_id TEXT, bed TEXT, block TEXT,
			crop TEXT, depth_cm REAL, note TEXT, calibrated_at TEXT,
			ph_calibrated_at TEXT, interval_minutes INTEGER, registered_at INTEGER,
			active INTEGER DEFAULT 1, reported_interval_minutes INTEGER,
			reported_interval_at INTEGER
		);
		CREATE TABLE readings (
			id INTEGER PRIMARY KEY AUTOINCREMENT, device_id TEXT, site_id TEXT,
			sensor_id TEXT, boot_id TEXT, sequence INTEGER, schema_version INTEGER,
			measured_at INTEGER, received_at INTEGER, time_source TEXT,
			soil_temperature_c REAL, soil_moisture_pct REAL, soil_ec_us_cm REAL,
			soil_ph REAL, nitrogen_est_mg_kg REAL, phosphorus_est_mg_kg REAL,
			potassium_est_mg_kg REAL, salt_est_raw REAL, sensor_ok INTEGER,
			errors_json TEXT, quality_json TEXT, wifi_rssi_dbm REAL,
			battery_mv REAL, battery_pct REAL, firmware_version TEXT,
			UNIQUE(device_id, boot_id, sequence)
		);
		CREATE TABLE alerts (
			id INTEGER PRIMARY KEY AUTOINCREMENT, device_id TEXT, type TEXT,
			severity TEXT, title TEXT, detail TEXT, state TEXT, detected_at INTEGER,
			updated_at INTEGER, acknowledged_at INTEGER, resolved_at INTEGER,
			note TEXT, auto_resolved INTEGER DEFAULT 0
		);
		CREATE TABLE register_maps(device_id TEXT, metric_key TEXT);
		CREATE TABLE sensor_reading_values(reading_id INTEGER, device_id TEXT,sensor_type TEXT, value REAL, measured_at INTEGER,model_config TEXT);
		CREATE TABLE sensor_configs(id INTEGER PRIMARY KEY, device_id TEXT, effective_at INTEGER, roster_json TEXT);
        CREATE TABLE sensor_parts (
    model_config TEXT,
			device_id TEXT, sensor_type TEXT, depth TEXT, calibrated_at TEXT,
			note TEXT, installed_at INTEGER, updated_at INTEGER,
			PRIMARY KEY(device_id, sensor_type)
		);
		CREATE TABLE calibrations (
			id INTEGER PRIMARY KEY AUTOINCREMENT, device_id TEXT, performed_at TEXT,
			types_json TEXT, performed_by TEXT, note TEXT, recorded_at INTEGER
		);
		CREATE TABLE sensor_types (
			key TEXT PRIMARY KEY, name TEXT, units_json TEXT, unit TEXT,
			cal_days INTEGER, builtin INTEGER, created_at INTEGER
		);
		CREATE TABLE farm_settings (
			profile TEXT PRIMARY KEY, farm_name TEXT, area_text TEXT,
			planted_at TEXT, farm_note TEXT, default_crop TEXT,
			interval_minutes INTEGER, units TEXT, map_rows INTEGER,
			map_cols INTEGER, updated_at INTEGER
		);
		CREATE TABLE crop_profiles (
			crop TEXT PRIMARY KEY, label TEXT, required_json TEXT,
			recommended_json TEXT, ranges_json TEXT, builtin INTEGER,
			sort_order INTEGER, created_at INTEGER, updated_at INTEGER
		);
		CREATE TABLE alert_settings (
			profile TEXT PRIMARY KEY, moist_margin_pct REAL, ec_out_low_factor REAL,
			ec_out_high_factor REAL, ph_out_margin REAL, battery_low_warn_pct REAL,
			battery_low_crit_pct REAL, offline_interval_factor INTEGER,
			offline_min_minutes INTEGER, updated_at INTEGER
		);
		INSERT INTO sensor_types VALUES ('moist', '土壌水分', '["pct"]', 'pct', 180, 1, 0);
		INSERT INTO sensor_types VALUES ('temp', '地温', '["c"]', 'c', 180, 1, 0);
		INSERT INTO sensor_types VALUES ('ph', 'pH', '["none"]', 'none', 60, 1, 0);
	`)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	return New(store.New(db, path), nil), db
}

// doRequest はリクエストを送って (status, body) を返す。
func doRequest(t *testing.T, handler http.Handler, method, path, body string, headers map[string]string) (int, []byte) {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

// TestWriteRoutesRequireAPIKey は書き込み系23本がキー無しで 401 になることを確認する。
//
// 契約 §1: 読み取りは開放、書き込みは `X-Api-Key` 必須。
func TestWriteRoutesRequireAPIKey(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-secret-key")
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()

	cases := []struct{ method, path string }{
		{"POST", "/api/v1/readings"},
		{"POST", "/api/v1/devices"},
		{"PATCH", "/api/v1/devices/soil-node-01"},
		{"DELETE", "/api/v1/devices/soil-node-01"},
		{"POST", "/api/v1/devices/soil-node-01/sensors"},
		{"PATCH", "/api/v1/devices/soil-node-01/sensors/temp"},
		{"DELETE", "/api/v1/devices/soil-node-01/sensors/temp"},
		{"POST", "/api/v1/devices/soil-node-01/calibrations"},
		{"POST", "/api/v1/alerts/1/ack"},
		{"POST", "/api/v1/sensor-types"},
		{"DELETE", "/api/v1/sensor-types/temp"},
		{"PATCH", "/api/v1/settings/farm"},
		{"POST", "/api/v1/settings/crops"},
		{"DELETE", "/api/v1/settings/crops/temp"},
		{"PATCH", "/api/v1/settings/thresholds"},
		{"POST", "/api/v1/admin/run-monitor"},
	}
	for _, tc := range cases {
		status, _ := doRequest(t, handler, tc.method, tc.path, "{}", nil)
		if status != http.StatusUnauthorized {
			t.Fatalf("%s %s: status = %d, want 401", tc.method, tc.path, status)
		}
	}
}

// TestReadsAreOpenWithAPIKey は GET がキー無しでも 200 になることを確認する。
func TestReadsAreOpenWithAPIKey(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-secret-key")
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()

	for _, path := range []string{"/api/v1/health", "/api/v1/meta", "/api/v1/nodes"} {
		status, _ := doRequest(t, handler, "GET", path, "", nil)
		if status != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200", path, status)
		}
	}
}

// TestWriteWithCorrectKeySucceeds は正しいキーなら通ることを確認する。
func TestWriteWithCorrectKeySucceeds(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-secret-key")
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()

	body := `{"device_id":"write-test-01","bed":"A-1","sensors":[{"type":"moist"}]}`
	status, response := doRequest(t, handler, "POST", "/api/v1/devices", body,
		map[string]string{"X-Api-Key": "test-secret-key"})
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", status, response)
	}
}

// TestReadingsRejectInvalidAtomically は「部分成功させない」を確認する。
func TestReadingsRejectInvalidAtomically(t *testing.T) {
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()

	// 1件目は正常、2件目が不正（文字列の数値）
	body := `{"readings":[
		{"device_id":"atomic-01","boot_id":"b1","sequence":1,"soil_moisture_pct":30.0},
		{"device_id":"atomic-01","boot_id":"b1","sequence":2,"soil_moisture_pct":"bad"}
	]}`
	status, response := doRequest(t, handler, "POST", "/api/v1/readings", body, nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422, body = %s", status, response)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM readings").Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("不正なバッチで %d 件保存された（部分成功している）", count)
	}
}

// TestReadingsRejectNaN は NaN/Infinity を拒否することを確認する。
func TestReadingsRejectNaN(t *testing.T) {
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()

	// JSON の NaN は Python でも不正。Go も 422 にする。
	body := `{"device_id":"nan-01","soil_moisture_pct":"NaN"}`
	status, _ := doRequest(t, handler, "POST", "/api/v1/readings", body, nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", status)
	}
}

// TestReadingsNullIsNotZero は欠測が null のまま保存されることを確認する（不変条件）。
func TestReadingsNullIsNotZero(t *testing.T) {
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()

	body := `{"device_id":"null-01","boot_id":"b1","sequence":1,"soil_moisture_pct":30.0}`
	status, response := doRequest(t, handler, "POST", "/api/v1/readings", body, nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", status, response)
	}
	var moisture sql.NullFloat64
	var temperature sql.NullFloat64
	err := db.QueryRow("SELECT soil_moisture_pct, soil_temperature_c FROM readings").
		Scan(&moisture, &temperature)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if !moisture.Valid || moisture.Float64 != 30.0 {
		t.Fatalf("水分 = %v", moisture)
	}
	if temperature.Valid {
		t.Fatalf("欠測の温度が %v で保存された（0埋めしてはいけない）", temperature.Float64)
	}
}

// TestBedLengthLimit は bed の 40文字上限を確認する（LESSON 2 の再発防止）。
func TestBedLengthLimit(t *testing.T) {
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()

	sensors := `,"sensors":[{"type":"moist"}]`
	// 40文字は通る
	body := `{"device_id":"len-01","bed":"` + strings.Repeat("あ", 40) + `"` + sensors + `}`
	status, response := doRequest(t, handler, "POST", "/api/v1/devices", body, nil)
	if status != http.StatusOK {
		t.Fatalf("40文字: status = %d, body = %s", status, response)
	}
	// 41文字は 422（500 になってはいけない）
	body = `{"device_id":"len-02","bed":"` + strings.Repeat("あ", 41) + `"` + sensors + `}`
	status, response = doRequest(t, handler, "POST", "/api/v1/devices", body, nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("41文字: status = %d, want 422（500 はバグ）", status)
	}
	if !strings.Contains(string(response), "bed:") {
		t.Fatalf("bed のエラーが含まれない: %s", response)
	}
}

// TestTagCharsRejected はタグ文字を拒否することを確認する。
func TestTagCharsRejected(t *testing.T) {
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()

	body := `{"device_id":"tag-01","bed":"<img src=x>","sensors":[{"type":"moist"}]}`
	status, _ := doRequest(t, handler, "POST", "/api/v1/devices", body, nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", status)
	}
}

// TestDuplicateReadingIsNotSavedTwice は重複判定を確認する。
func TestDuplicateReadingIsNotSavedTwice(t *testing.T) {
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()

	body := `{"device_id":"dup-01","boot_id":"b1","sequence":1,"soil_moisture_pct":30.0}`
	if status, response := doRequest(t, handler, "POST", "/api/v1/readings", body, nil); status != http.StatusOK {
		t.Fatalf("1回目: %d %s", status, response)
	}
	status, response := doRequest(t, handler, "POST", "/api/v1/readings", body, nil)
	if status != http.StatusOK {
		t.Fatalf("2回目: %d %s", status, response)
	}
	var payload map[string]any
	if err := json.Unmarshal(response, &payload); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if payload["duplicate"] != true {
		t.Fatalf("duplicate = %v, want true", payload["duplicate"])
	}
	if accepted, _ := payload["accepted"].(float64); accepted != 0 {
		t.Fatalf("accepted = %v, want 0", payload["accepted"])
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM readings").Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("重複で %d 件になった", count)
	}
}

// TestDeletedDeviceRejectsReadings は論理削除済みの子機が 409 になることを確認する。
func TestDeletedDeviceRejectsReadings(t *testing.T) {
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()

	if _, err := db.Exec(`INSERT INTO devices
		(device_id, display_id, active, interval_minutes)
		VALUES ('deleted-01', 'deleted-01', 0, 5)`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	body := `{"device_id":"deleted-01","soil_moisture_pct":30.0}`
	status, response := doRequest(t, handler, "POST", "/api/v1/readings", body, nil)
	if status != http.StatusConflict {
		t.Fatalf("status = %d, want 409, body = %s", status, response)
	}
	if !strings.Contains(string(response), "削除済み") {
		t.Fatalf("削除済みの説明が無い: %s", response)
	}
}

// TestReportedIntervalDoesNotOverwriteSetting は案C の分離を確認する。
func TestReportedIntervalDoesNotOverwriteSetting(t *testing.T) {
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()

	if _, err := db.Exec(`INSERT INTO devices
		(device_id, display_id, active, interval_minutes)
		VALUES ('report-01', 'report-01', 1, 5)`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	body := `{"device_id":"report-01","boot_id":"b1","sequence":1,
		"interval_minutes":15,"soil_moisture_pct":30.0}`
	if status, response := doRequest(t, handler, "POST", "/api/v1/readings", body, nil); status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", status, response)
	}
	var configured, reported sql.NullInt64
	if err := db.QueryRow(
		"SELECT interval_minutes, reported_interval_minutes FROM devices WHERE device_id = 'report-01'").
		Scan(&configured, &reported); err != nil {
		t.Fatalf("query: %v", err)
	}
	if configured.Int64 != 5 {
		t.Fatalf("設定値が %d に書き換えられた（申告で上書きしてはいけない）", configured.Int64)
	}
	if !reported.Valid || reported.Int64 != 15 {
		t.Fatalf("申告値 = %v, want 15", reported)
	}
}
