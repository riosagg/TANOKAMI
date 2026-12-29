package api

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHistoryReplay(t *testing.T) {
	t.Setenv("TANOKAMI_ALLOW_BACKFILL", "0")
	t.Setenv("TANOKAMI_ADMIN_KEY", "")
	s, db := newWriteServer(t)
	defer db.Close()
	// This disposable fixture tests API semantics. Avoid 240 disk syncs on CI.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA synchronous=OFF"); err != nil {
		t.Fatal(err)
	}
	handler := s.Routes()
	post := func(payload string, want int, ack bool) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/readings", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want || (rec.Header().Get("X-Tanokami-Replay") == "stored") != ack {
			t.Fatalf("status=%v ack=%v response=%.300s", rec.Code, rec.Header().Get("X-Tanokami-Replay"), rec.Body.String())
		}
	}
	start := time.Now().UTC().Truncate(time.Second)
	sample := func(i int) string {
		stamp := start.Add(-time.Duration(i) * 5 * time.Minute).Format(time.RFC3339)
		return fmt.Sprintf(`{"schema_version":2,"device_id":"node-01","boot_id":"earlier","sequence":%d,"timestamp":"%s","soil_temperature_c":null,"soil_moisture_pct":0,"interval_minutes":60,"sensor_ok":false}`, i, stamp)
	}
	post(sample(1), 409, false)
	post(`{"schema_version":1,"device_id":"node-01","boot_id":"live","sequence":1,"soil_moisture_pct":35,"interval_minutes":5}`, 200, false)
	count := func(table string) int {
		var n int
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	alerts := count("alerts")
	for _, invalid := range []string{
		sample(15 * 288), sample(-3),
		strings.Replace(sample(1), `"earlier"`, `""`, 1),
		strings.Replace(sample(1), `"sequence":1`, `"sequence":1.1`, 1),
		strings.Replace(sample(1), `"sequence":1`, `"sequence":null`, 1),
		strings.Replace(sample(1), `"timestamp"`, `"unknown"`, 1),
		strings.Replace(sample(1), `"timestamp"`, `"received_at":0,"timestamp"`, 1),
	} {
		post(`{"readings":[`+sample(2)+","+invalid+"]}", 422, false)
	}
	if count("readings") != 1 {
		t.Fatal("partial batch stored")
	}
	// Recover the entire ten-day buffer, simulating an ACK lost after commit.
	for end := 2880; end > 0; end -= 12 {
		var rows []string
		for i := end; i > end-12; i-- {
			rows = append(rows, sample(i))
		}
		batch := `{"readings":[` + strings.Join(rows, ",") + "]}"
		post(batch, 200, true)
		if end == 2880 {
			post(batch, 200, true)
		}
	}
	if count("readings") != 2881 || count("alerts") != alerts {
		t.Fatal("history lost, duplicated or alerted")
	}
	var oldest, received int64
	var missing *float64
	var moisture float64
	var source string
	if err := db.QueryRow("SELECT measured_at, received_at, time_source, soil_temperature_c,soil_moisture_pct FROM readings WHERE sequence=2880").Scan(&oldest, &received, &source, &missing, &moisture); err != nil {
		t.Fatal(err)
	}
	if oldest != start.Add(-240*time.Hour).UnixMilli() || received < start.UnixMilli() || source != "device" || missing != nil || moisture != 0 {
		t.Fatal("corrupted sample or clock")
	}
	for _, ids := range [][]string{nil, {"node-01"}} {
		latest, err := s.Store.LatestReadings(context.Background(), ids)
		if err != nil || latest["node-01"]["boot_id"] != "live" {
			t.Fatalf("latest overwritten %v", err)
		}
	}
	var interval int
	if err := db.QueryRow("SELECT reported_interval_minutes FROM devices WHERE device_id='node-01'").Scan(&interval); err != nil || interval != 5 {
		t.Fatalf("interval=%v err=%v", interval, err)
	}
}
