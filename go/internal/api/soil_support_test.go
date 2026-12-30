package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"tanokami/internal/store"
)

// Old rows, future intake, charts, CSV and AI must all agree on which
// registers are physical outputs. The value itself never determines support.
func TestSoilRegisterSupport(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	t.Setenv("TANOKAMI_ALLOW_BACKFILL", "1")
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "support.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	s := New(db, nil)
	const now int64 = 1577836800000
	s.Now = func() int64 { return now }
	h := s.Mux()
	request := func(method, path, body string) []byte {
		t.Helper()
		status, raw := doRequest(t, h, method, "/api/v1/"+path, body, nil)
		if status != 200 && status != 201 {
			t.Fatalf("%s: %d %.180s", path, status, raw)
		}
		return raw
	}
	packet := func(id string, salt int) {
		t.Helper()
		request("POST", "readings", fmt.Sprintf(`{"device_id":%q,"received_at":"2020-01-01T00:00:00Z","soil_moisture_pct":0,"soil_ph":6,"salt_est_raw":%d}`, id, salt))
	}
	const a = "soil-node-01"
	const b = "soil-node-02"
	packet(a, 0)     // Stored before the seven-output installation was registered.
	packet(a, 25000) // An out-of-range placeholder must not contaminate quality.
	packet(b, 0)
	for _, id := range []string{a, b} {
		for _, k := range []string{"moist", "temp", "ec", "ph", "n", "p", "k", "salt"} {
			if k == "salt" && id == a {
				continue
			}
			// Simulate the unversioned inventory of an existing beta 2 receiver.
			if _, err := db.QueryRows(ctx, "INSERT INTO sensor_parts(device_id,sensor_type,installed_at,updated_at) VALUES(?,?,?,?) RETURNING sensor_type", id, k, now, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = db.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	packet(a, 0)
	packet(b, 16)
	raw, err := db.QueryRows(ctx, "SELECT salt_est_raw FROM readings WHERE device_id=? ORDER BY id", a)
	if err != nil || len(raw) != 3 || raw[0]["salt_est_raw"] != 0.0 || raw[1]["salt_est_raw"] != 25000.0 || raw[2]["salt_est_raw"] != nil {
		t.Fatalf("storage: %v %v", raw, err)
	}
	for _, catalog := range []string{"", "&catalog=1"} {
		for _, device := range []string{"&device=node-01", "&device=node-02", ""} {
			var data struct{ Points []map[string]any }
			if err = json.Unmarshal(request("GET", "history?hours=1&interval=15"+catalog+device, ""), &data); err != nil {
				t.Fatal(err)
			}
			p := data.Points[len(data.Points)-1]
			want := any(8.0)
			if device == "&device=node-01" {
				want = nil
			}
			if p["salt_est_raw"] != want || p["soil_moisture_pct"] != 0.0 || p["quality"] == "out_of_range" {
				t.Fatalf("aggregate %s %s: %v", catalog, device, p)
			}
			if catalog != "" && want == nil && p["quality_flags"].(map[string]any)["salt"] != "missing" {
				t.Fatal("unsupported quality leaked")
			}
		}
		rows, err := csv.NewReader(bytes.NewReader(request("GET", "history.csv?hours=1"+catalog, ""))).ReadAll()
		if err != nil || len(rows) != 6 {
			t.Fatalf("csv: %v", err)
		}
		salt := -1
		for i, name := range rows[0] {
			if strings.HasPrefix(name, "salt_est_raw") {
				salt = i
			}
		}
		if salt < 0 {
			t.Fatal("CSV column lost")
		}
		for i, want := range []string{"", "", "0", "", "16"} {
			if rows[i+1][salt] != want || (catalog != "" && want == "" && rows[i+1][salt+1] != "missing") {
				t.Fatalf("CSV: %d %v", i, rows[i+1])
			}
		}
	}
	var series struct {
		Series map[string]struct {
			Count  int
			Values []any
		}
	}
	if err = json.Unmarshal(request("GET", "history?device=node-01&catalog=1&analysis_days=1&metric=salt&metric=moist", ""), &series); err != nil {
		t.Fatal(err)
	}
	if series.Series["salt"].Count != 0 || series.Series["moist"].Count != 3 {
		t.Fatal("AI count")
	}
	for _, v := range series.Series["salt"].Values {
		if v != nil {
			t.Fatal("phantom salinity")
		}
	}
	text, _, err := s.singleNodeContext(ctx, "node-01", []string{"moist", "salt"}, nil, nil, 1, now)
	if err != nil || strings.Contains(text, "塩分") || !strings.Contains(text, "土壌水分") {
		t.Fatalf("context: %v %s", err, text)
	}
	if _, _, err = s.singleNodeContext(ctx, "node-01", []string{"salt"}, nil, nil, 1, now); err == nil {
		t.Fatal("unsupported-only prompt")
	}
	chart := map[string]any{"hours": int64(1), "interval_minutes": int64(15), "end_ms": now, "units": map[string]any{"salt": ""}, "series": map[string]any{"salt": []any{nil, nil, nil, nil, 0.0}}}
	if _, status := s.chartContext(ctx, chart, "node-01", []string{"salt"}, &chartReport{}); status != 409 {
		t.Fatalf("stale chart: %d", status)
	}
	stats, err := db.RangeStats(ctx, a, now-1000, now+1)
	if err != nil || stats.Range["salt_est_raw"] != nil {
		t.Fatalf("range: %v", err)
	}
	latest, err := db.LatestReadings(ctx, nil)
	if err != nil || latest[a]["salt_est_raw"] != nil || latest[b]["salt_est_raw"] != 16.0 {
		t.Fatalf("latest: %v", err)
	}
	recent, err := db.RecentReadings(ctx, a, 10)
	if err != nil || len(recent) != 3 {
		t.Fatal(err)
	}
	for _, row := range recent {
		if row["salt_est_raw"] != nil {
			t.Fatal("unmasked reading")
		}
	}
}

func TestTimedSensorChanges(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	t.Setenv("TANOKAMI_ALLOW_BACKFILL", "1")
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "timed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	id := "soil-node-01"
	if _, err = db.EnsureDevice(ctx, id, "", 5); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"temp", "ec", "moist", "ph", "n", "p", "k", "salt"} {
		if _, err = db.AddSensorPart(ctx, id, key, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := db.RemoveSensorPart(ctx, id, "salt"); err != nil || !ok {
		t.Fatal(err)
	}
	// A deterministic time axis, also exercising delayed arrivals.
	const start int64 = 1577836800000
	if _, err = db.QueryRows(ctx, "UPDATE sensor_configs SET effective_at=CASE WHEN id<=7 THEN 0 WHEN id=8 THEN ? ELSE ? END RETURNING id", start+60000, start+180000); err != nil {
		t.Fatal(err)
	}
	s := New(db, nil)
	s.Now = func() int64 { return start + 300000 }
	h := s.Mux()
	get := func(path string) []byte {
		t.Helper()
		status, raw := doRequest(t, h, "GET", "/api/v1/"+path, "", nil)
		if status != 200 {
			t.Fatalf("%s: %d", path, status)
		}
		return raw
	}
	for i, minute := range []int{3, 1, 0, 2} {
		body := fmt.Sprintf(`{"device_id":"soil-node-01","timestamp":"2020-01-01T00:0%d:00Z","received_at":"2020-01-01T00:05:00Z","soil_moisture_pct":1,"salt_est_raw":%d}`, minute, []int{99, 0, 88, 12}[i])
		if code, _ := doRequest(t, h, "POST", "/api/v1/readings", body, nil); code != 200 {
			t.Fatal(code)
		}
	}
	rows, err := csv.NewReader(bytes.NewReader(get("history.csv?hours=1&device=node-01"))).ReadAll()
	if err != nil || len(rows) != 5 {
		t.Fatal(err)
	}
	for i, want := range []string{"", "0", "12", ""} {
		if rows[i+1][9] != want {
			t.Fatalf("CSV: %v", rows)
		}
	}
	var series struct {
		Series map[string]struct {
			Count  int
			Values []any
		}
	}
	if err = json.Unmarshal(get("history?catalog=1&analysis_days=1&device=node-01&metric=salt"), &series); err != nil {
		t.Fatal(err)
	}
	salt := series.Series["salt"]
	if salt.Count != 2 || salt.Values[23] != 6.0 {
		t.Fatal(salt)
	}
	stats, err := db.RangeStats(ctx, id, start, start+300000)
	if err != nil || stats.Range["salt_est_raw"].(map[string]any)["avg"] != 6.0 {
		t.Fatal(stats)
	}
	prompt, _, err := s.singleNodeContext(ctx, "node-01", []string{"salt", "moist"}, nil, nil, 1, s.now())
	if err != nil || !strings.Contains(prompt, "塩分") || strings.Contains(prompt, "塩分=12") {
		t.Fatalf("historical vs live: %v %s", err, prompt)
	}
	history := get("devices/node-01/sensor-history")
	if !bytes.Contains(history, []byte(`"removed":["salt"]`)) || bytes.Contains(history, []byte("model_config")) {
		t.Fatal(string(history))
	}
}

func TestSelectiveSoilOutputs(t *testing.T) {
	manual := []store.Row{{"sensor_type": "moist"}}
	if len(store.UnsupportedSoil(manual)) != 0 {
		t.Fatal("a partial inventory must not disable other sensors")
	}
	manual[0]["model_config"] = "r~moist~soil8~2~0~1~0@0123456789abcdef"
	blocked := store.UnsupportedSoil(manual)
	if len(blocked) != 7 || !blocked["soil_ph"] || blocked["soil_moisture_pct"] {
		t.Fatal(blocked)
	}
	manual[0]["model_config"] = "soil-kit,0@0123456789abcdef"
	if !store.UnsupportedSoil(manual)["salt_est_raw"] {
		t.Fatal("unselected model output")
	}
}
