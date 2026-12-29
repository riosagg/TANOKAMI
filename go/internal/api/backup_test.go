package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"tanokami/internal/store"
	"testing"
)

func TestDashboardBackup(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-admin")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", "")
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	dir := t.TempDir()
	ctx := context.Background()
	path := filepath.Join(dir, "fixture.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err = st.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO devices(device_id,display_id,registered_at) VALUES ('node-01','A',123);
 INSERT INTO readings(device_id,measured_at,received_at,soil_moisture_pct,soil_ph,quality_json,boot_id,sequence)
 VALUES('node-01',123,124,0,NULL,'{"ph":"reference_only","n":"ec_derived_reference_only"}','startup',9223372036854775806);
 INSERT INTO sensor_reading_values(reading_id,device_id,sensor_type,measured_at,value) VALUES(1,'node-01','lux',123,0);
 INSERT INTO alerts(device_id,type,severity,title,detected_at,updated_at) VALUES('node-01','water','low','sample',1,1);
 INSERT INTO alert_events(alert_id,at,state) VALUES(1,1,'resolved');
 UPDATE farm_settings SET farm_name='テーブルヤシ';`)
	s := New(st, nil)
	defer s.backups.clear()
	h := s.authWithDesktop(s.RequestScope(s.Mux()), func(_, _ netip.AddrPort) bool { return true })
	post := func(action, id, token, key string, data []byte, status int) []byte {
		t.Helper()
		r := httptest.NewRequest("POST", "https://127.0.0.1:8443/api/v1/backups/"+action, bytes.NewReader(data))
		r.RemoteAddr = "127.0.0.1:55000"
		r.Header.Set("X-Tanokami-UI", "1")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Origin", "https://127.0.0.1:8443")
		if key != "" {
			r.Header.Set("X-Api-Key", key)
		}
		r.Header.Set("X-Tanokami-Backup", id)
		r.Header.Set("X-Tanokami-Confirm", token)
		r = r.WithContext(context.WithValue(ctx, http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8443}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s status=%d %s", action, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	get := func(data []byte, key string) string {
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		return m[key].(string)
	}
	for _, a := range []string{"list", "create", "download", "preview", "restore"} {
		post(a, "", "", "test-admin", nil, 403)
	}
	for _, method := range []string{"GET", "POST"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "https://127.0.0.1:8443/api/v1/backups/list", nil)
		h.ServeHTTP(w, r)
		if w.Code < 400 {
			t.Fatalf("unverified %s accepted", method)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "backups")); !os.IsNotExist(err) {
		t.Fatal("unauthorized request touched backup directory")
	}
	post("download", "../fixture.db", "", "", nil, 404)
	id := get(post("create", "", "", "", nil, 201), "id")
	saved := post("download", id, "", "", nil, 200)
	if !bytes.Contains(post("list", "", "", "", nil, 200), []byte(id)) {
		t.Fatal("missing backup")
	}
	exec("UPDATE farm_settings SET farm_name='新しい名前';INSERT INTO readings(device_id,measured_at,received_at) VALUES ('node-01',555,556)")
	check := func(name string, count int) {
		t.Helper()
		current, err := st.BackupInfo(ctx)
		if err != nil || current.Farm != name || current.Readings != count {
			t.Fatal(current, err)
		}
	}
	post("preview", "", "", "", saved[:len(saved)-4], 422)
	tok := get(post("preview", id, "", "", nil, 200), "token")
	post("restore", "", "wrong", "", nil, 409)
	post("cancel", "", tok, "", nil, 204)
	post("restore", "", tok, "", nil, 409)
	check("新しい名前", 2)
	tok = get(post("preview", "", "", "", saved, 200), "token")
	s.backups.pending.digest[0] ^= 1
	post("restore", "", tok, "", nil, 422)
	check("新しい名前", 2)
	tok = get(post("preview", "", "", "", saved, 200), "token")
	s.usb.op.Lock()
	post("restore", "", tok, "", nil, 409)
	s.usb.op.Unlock()
	// Force a constraint failure after DELETE has run. The original must survive.
	exec("CREATE TRIGGER abort_test BEFORE INSERT ON readings BEGIN SELECT RAISE(ABORT, 'fixture'); END")
	post("restore", "", tok, "", nil, 422)
	check("新しい名前", 2)
	exec("DROP TRIGGER abort_test")
	tok = get(post("preview", "", "", "", saved, 200), "token")
	var res struct {
		Safety savedBackup `json:"safety"`
	}
	if err = json.Unmarshal(post("restore", "", tok, "", nil, 200), &res); err != nil {
		t.Fatal(err)
	}
	post("restore", "", tok, "", nil, 409)
	check("テーブルヤシ", 1)
	var n int
	err = db.QueryRow(`SELECT COUNT(*) FROM readings WHERE soil_moisture_pct=0 AND soil_ph IS NULL AND sequence=9223372036854775806 AND quality_json='{"ph":"reference_only","n":"ec_derived_reference_only"}' AND (SELECT count(*) FROM sensor_reading_values)=1 AND (SELECT count(*) FROM alert_events)=1`).Scan(&n)
	if err != nil || n != 1 {
		t.Fatal("measurement round trip", err)
	}
	if !res.Safety.Safety {
		t.Fatal("missing rollback backup")
	}
	tok = get(post("preview", res.Safety.ID, "", "", nil, 200), "token")
	post("restore", "", tok, "", nil, 200)
	check("新しい名前", 2)
	files, err := os.ReadDir(filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if filepath.Ext(f.Name()) != ".tanokami" {
			t.Error("left temporary file", f.Name())
		}
	}
}
