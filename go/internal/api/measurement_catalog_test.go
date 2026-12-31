package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tanokami/internal/store"
)

func TestMeasurementCatalogFlow(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	s := New(db, nil)
	t.Setenv("TANOKAMI_ALLOW_BACKFILL", "1")
	const now int64 = 1577836800000
	s.Now = func() int64 { return now }
	h := s.Mux()
	request := func(method, path, body string) []byte {
		t.Helper()
		status, raw := doRequest(t, h, method, "/api/v1/"+path, body, nil)
		if status != 200 && status != 201 {
			t.Fatalf("%s: %d %.250s", path, status, raw)
		}
		return raw
	}
	fields, err := s.measurementCatalog(ctx)
	if err != nil || len(fields) != 59 {
		t.Fatalf("catalog %d: %v", len(fields), err)
	}
	request("POST", "sensor-types", `{"key":"count","name":"=収量,試験","unit":"kg","units":["kg"],"cal_days":0}`)
	request("POST", "readings", `{"device_id":"soil-node-01","received_at":"2020-01-01T00:00:00Z","soil_moisture_pct":120,"soil_ph":6,"nitrogen_est_mg_kg":11,"salt_est_raw":0,"sensor_values":{"count":-3.5,"illuminance":0,"air-temp":null}}`)
	request("POST", "readings", `{"device_id":"soil-node-01","received_at":"2020-01-01T00:00:00Z","sensor_values":{"count":null,"illuminance":8}}`)
	// A posted value must keep its definition even if no part is installed.
	if status, _ := doRequest(t, h, "DELETE", "/api/v1/sensor-types/count", "", nil); status != 409 {
		t.Fatalf("deleted measurement with history: %d", status)
	}
	path := "history?hours=1&interval=15&device=soil-node-01"
	if bytes.Contains(request("GET", path, ""), []byte("sensor:")) {
		t.Fatal("legacy format changed")
	}
	raw := request("GET", path+"&catalog=1&chart=1", "")
	var result struct {
		Measurements []struct{ ID, Key, Name, Unit string }
		Points       []map[string]any
	}
	if err := json.Unmarshal(raw, &result); err != nil || len(result.Measurements) != 60 || len(result.Points) != 5 {
		t.Fatalf("history %v %.300s", err, raw)
	}
	last := result.Points[4]
	flags := last["quality_flags"].(map[string]any)
	if last["count"] != 2.0 || last["sensor:count"] != -3.5 || last["sensor:illuminance"] != 4.0 || last["sensor:air-temp"] != nil || last["quality"] != "out_of_range" || flags["count"] != "unverified" || flags["ph"] != "reference_only" || flags["n"] != "ec_derived_reference_only" || flags["salt"] != "ec_derived_reference_only" || flags["air-temp"] != "missing" {
		t.Fatalf("last count=%v quality=%v moisture=%v count channel=%v ph=%v N=%v", last["count"], last["quality"], flags["moist"], last["sensor:count"], flags["ph"], flags["n"])
	}
	if p := result.Points[0]; p["sensor:count"] != nil || p["quality"] != "missing" {
		t.Fatal("missing overwritten")
	}
	raw = request("GET", "history.csv?hours=1&catalog=1", "")
	records, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))).ReadAll()
	if err != nil || len(records) != 3 || len(records[0]) != 123 {
		t.Fatalf("csv: %v %d", err, len(records))
	}
	seen := false
	for i, k := range records[0] {
		if k == "sensor:count =収量,試験 [kg]" {
			seen = true
			if records[1][i] != "-3.5" || records[1][i+1] != "unverified" || records[2][i] != "" || records[2][i+1] != "missing" {
				t.Fatal("quality/zero")
			}
		}
	}
	if !seen || records[1][2] != "out_of_range" || records[2][2] != "unverified" {
		t.Fatal("export")
	}
	raw = request("GET", "history?device=soil-node-01&catalog=1&analysis_days=7&metric=illuminance", "")
	if !bytes.Contains(raw, []byte(`"illuminance"`)) || bytes.Contains(raw, []byte(`"temp"`)) {
		t.Fatalf("selection %.200s", raw)
	}
	values := []any{nil, nil, nil, nil, -3.5}
	chart := map[string]any{"hours": int64(1), "interval_minutes": int64(15), "end_ms": now, "units": map[string]any{"count": "kg"}, "series": map[string]any{"count": values}}
	report := chartReport{english: true}
	block, status := s.chartContext(ctx, chart, "node-01", []string{"count"}, &report)
	if status != 200 || !strings.Contains(block, "収量") || !strings.Contains(block, "-3.5") || strings.Contains(block, "土壌水分") || strings.Contains(block, "照度") {
		t.Fatalf("chart: %d %s", status, block)
	}
	values[4] = 0.0
	if _, status = s.chartContext(ctx, chart, "node-01", []string{"count"}, &report); status != 409 {
		t.Fatalf("altered series accepted %d", status)
	}

	// Exercise every built-in ID through intake, history, CSV and the consultation series.
	fields, err = s.measurementCatalog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	extra := map[string]any{}
	packet := map[string]any{"device_id": "soil-node-02", "received_at": "2020-01-01T00:00:00Z", "sensor_values": extra}
	for i, m := range fields {
		if strings.HasPrefix(m.Key, "sensor:") {
			extra[m.Short] = i
		} else {
			packet[m.Key] = i
		}
	}
	body, err := json.Marshal(packet)
	if err != nil {
		t.Fatal(err)
	}
	request("POST", "readings", string(body))
	raw = request("GET", "history?device=node-02&catalog=1&hours=1&interval=15", "")
	if err = json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	var analysis struct {
		Series map[string]struct {
			Values []any
			Count  int
		}
	}
	raw = request("GET", "history?device=node-02&catalog=1&analysis_days=1", "")
	if err = json.Unmarshal(raw, &analysis); err != nil {
		t.Fatal(err)
	}
	raw = request("GET", "history.csv?device=node-02&catalog=1", "")
	records, err = csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil || len(records) != 2 {
		t.Fatalf("CSV %v", err)
	}
	for i, m := range fields {
		series := analysis.Series[m.Short]
		if result.Points[4][m.Key] != float64(i) || series.Count != 1 || series.Values[23] != float64(i) || records[1][3+2*i] != formatInt(int64(i)) {
			t.Errorf("channel mismatch %s %s", m.Short, m.Key)
		}
	}

	// A timestamped channel is selectable without exposing the other channels.
	if _, err := db.AddSensorPart(ctx, "soil-node-02", "count", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	// New installations must not claim the old values. Send a fresh packet.
	request("POST", "readings", `{"device_id":"soil-node-02","soil_moisture_pct":37,"sensor_values":{"count":-1.5,"illuminance":91}}`)
	var current struct {
		Nodes []struct {
			ID       string            `json:"device_id"`
			Measured string            `json:"measured_at"`
			Crop     string            `json:"crop_label"`
			Times    map[string]string `json:"sensor_times"`
		}
	}
	if err = json.Unmarshal(request("GET", "nodes?catalog=1", ""), &current); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, node := range current.Nodes {
		if node.ID != "soil-node-02" {
			continue
		}
		if node.Times["count"] == "" || len(node.Measured) < 19 {
			t.Fatal("no channel time")
		}
		found = true
		stamps := map[string]any{"count": node.Times["count"]}
		sample := map[string]any{"time": node.Measured[11:19], "crop": node.Crop, "values": map[string]any{"count": -1.5}, "sensor_times": stamps}
		text, _, err := s.singleNodeContext(ctx, "node-02", []string{"count"}, nil, sample, 1, now)
		if err != nil || !strings.Contains(text, "-1.5kg") || strings.Contains(text, "照度") || strings.Contains(text, "土壌水分") {
			t.Fatalf("channel scope: %v %s", err, text)
		}
		stamps["count"] = "older"
		if _, _, err = s.singleNodeContext(ctx, "node-02", []string{"count"}, nil, sample, 1, now); err == nil {
			t.Fatal("accepted outdated timestamp")
		}
	}
	if !found {
		t.Fatal("node missing")
	}
	for _, suffix := range []string{"metric=unknown", "metric=count&metric=count"} {
		if status, _ := doRequest(t, h, "GET", "/api/v1/history?device=node-02&catalog=1&analysis_days=7&"+suffix, "", nil); status != 422 {
			t.Errorf("%s: %d", suffix, status)
		}
	}
}

func TestDetachedCustomTypeKeepsBufferedReadings(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	t.Setenv("TANOKAMI_ALLOW_BACKFILL", "1")
	db, err := store.Open(filepath.Join(t.TempDir(), "buffered.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.InitSchema(t.Context()); err != nil {
		t.Fatal(err)
	}
	s := New(db, nil)
	s.Now = func() int64 { return time.Now().UnixMilli() }
	h := s.Mux()
	check := func(method, route, body string, code int) []byte {
		t.Helper()
		status, raw := doRequest(t, h, method, "/api/v1/"+route, body, nil)
		if (code == 0 && status/100 != 2) || (code != 0 && status != code) {
			t.Fatalf("%s %s: %d %.200s", method, route, status, raw)
		}
		return raw
	}
	check("POST", "sensor-types", `{"key":"trial-lux","name":"Light","unit":"lx","units":["lx"],"cal_days":7}`, 0)
	check("POST", "devices", `{"device_id":"soil-node-77","bed":"test","sensors":["trial-lux"]}`, 0)
	time.Sleep(15 * time.Millisecond)
	at := time.Now().UTC().Format(time.RFC3339Nano)
	time.Sleep(15 * time.Millisecond)
	check("DELETE", "devices/soil-node-77/sensors/trial-lux", "", 0)
	check("DELETE", "sensor-types/trial-lux", "", 409)
	body := `{"readings":[{"schema_version":2,"device_id":"soil-node-77","timestamp":"` + at + `","boot_id":"sensor-probe","sequence":1,"soil_temperature_c":19.0},{"schema_version":2,"device_id":"soil-node-77","timestamp":"` + at + `","boot_id":"sensor-probe","sequence":2,"sensor_values":{"trial-lux":850}}]}`
	check("POST", "readings", body, 0)
	check("POST", "readings", body, 0)
	out := string(check("GET", "history.csv?hours=1&catalog=1", "", 200))
	if !strings.Contains(out, "sensor:trial-lux Light [lx]") || !strings.Contains(out, "850") {
		t.Fatal("buffered reading missing from CSV")
	}
	rows, err := db.QueryRows(t.Context(), "SELECT value FROM sensor_reading_values WHERE sensor_type='trial-lux'")
	if err != nil || len(rows) != 1 {
		t.Fatalf("unexpected buffered rows: %d, %v", len(rows), err)
	}
}
