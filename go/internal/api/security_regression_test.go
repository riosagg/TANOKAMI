package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"tanokami/internal/store"
)

func TestDeviceKeyAuthorizesOnlyItsOwnReadings(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "admin-test")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", fmt.Sprintf("{\"soil-node-01\":\"%x\"}", sha256.Sum256([]byte("sensor-test"))))
	server, db := newWriteServer(t)
	defer db.Close()
	handler := server.Routes()
	headers := map[string]string{"X-Api-Key": "sensor-test"}
	first := `{"device_id":"soil-node-01","boot_id":"test","sequence":1,"soil_moisture_pct":31}`
	second := strings.ReplaceAll(first, "soil-node-01", "soil-node-02")
	status, _ := doRequest(t, handler, "POST", "/api/v1/readings", `{"readings":[`+first+","+second+"]}", headers)
	if status != 403 {
		t.Fatalf("mixed batch: %d", status)
	}
	for _, table := range []string{"devices", "readings"} {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s changed after rejected batch: count=%d err=%v", table, count, err)
		}
	}
	if status, _ = doRequest(t, handler, "POST", "/api/v1/devices", "{}", headers); status != 403 {
		t.Fatalf("admin operation: %d", status)
	}
	if status, _ = doRequest(t, handler, "POST", "/api/v1/readings", first, headers); status != 200 {
		t.Fatalf("own reading: %d", status)
	}
	var note string
	if err := db.QueryRow("SELECT note FROM devices WHERE device_id='soil-node-01'").Scan(&note); err != nil || note != "未登録の子機（自動登録）" {
		t.Fatal("missing site_id did not preserve the default registration note", err)
	}
	status, _ = doRequest(t, handler, "POST", "/api/v1/readings", first, map[string]string{"X-Api-Key": "admin-test", "Origin": "https://other.example", "Sec-Fetch-Site": "cross-site"})
	if status != 403 {
		t.Fatal("cross-site write accepted")
	}

}

func TestDocumentConnectionUsesOnlyCheckedAddress(t *testing.T) {
	public := netip.MustParseAddr("1.1.1.1")
	for _, tc := range []struct {
		name      string
		addresses []netip.Addr
		dial      bool
	}{
		{"approved", []netip.Addr{public}, true},
		{"mixed-addresses", []netip.Addr{public, netip.MustParseAddr("192.168.1.1")}, false},
		{"empty", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lookups, calls := 0, 0
			lookup := func(_ context.Context, _, host string) ([]netip.Addr, error) {
				lookups++
				if host != "document.example" {
					t.Fatal("unexpected DNS lookup")
				}
				return tc.addresses, nil
			}
			dial := func(_ context.Context, _, address string) (net.Conn, error) {
				calls++
				if address != "1.1.1.1:443" {
					t.Fatal("connection did not use the validated IP")
				}
				return nil, errors.New("fixture transport")
			}
			_, err := dialPublicDocument(t.Context(), "tcp", "document.example:443", lookup, dial)
			if err == nil || lookups != 1 || (calls == 1) != tc.dial {
				t.Fatalf("lookups=%d calls=%d err=%v", lookups, calls, err)
			}
		})
	}
}

func TestLegacyDocumentAndScopedPrompt(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "1")
	path := filepath.Join(t.TempDir(), "old.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := t.Context()
	if err := st.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	source := "https://docs.example/guide?version=fixture"
	if _, err := db.Exec("INSERT INTO documents(name,kind,source_url,content,added_at) VALUES (?,'url',?,'guide',1)", source, source); err != nil {
		t.Fatal(err)
	}
	docs, err := st.ListDocuments(ctx)
	if err != nil || len(docs) != 1 || docs[0].Name != "docs.example" || docs[0].SourceURL != "https://docs.example/guide" {
		t.Fatal("legacy public listing was not redacted", err)
	}
	if err := st.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	var name, stored string
	if err := db.QueryRow("SELECT name,source_url FROM documents").Scan(&name, &stored); err != nil || name != "docs.example" || stored != "https://docs.example/guide" {
		t.Fatal("legacy migration", err)
	}

	s := New(st, nil)
	for _, id := range []string{"soil-node-01", "soil-node-02"} {
		body := fmt.Sprintf(`{"device_id":"%s","soil_moisture_pct":32,"soil_temperature_c":48.7}`, id)
		if status, _ := doRequest(t, s.Routes(), "POST", "/api/v1/readings", body, nil); status != 200 {
			t.Fatalf("fixture reading: %d", status)
		}
	}
	for _, tc := range []struct{ period, aggregate string }{{"latest", "raw"}, {"24h", "hourly"}, {"7d", "daily"}} {
		var block string
		if tc.period == "latest" {
			block, _, err = s.sensorContext(ctx, "selected", []string{"moist"})
		} else {
			block, err = s.historicalSensorContext(ctx, "selected", []string{"moist"}, tc.period, tc.aggregate)
		}
		if err != nil || !strings.Contains(block, "node-01") || !strings.Contains(block, "32.0") || strings.Contains(block, "48.7") || strings.Contains(block, "node-02") {
			t.Errorf("%s/%s sensor scope or metric selection was not preserved: %v", tc.period, tc.aggregate, err)
		}
	}
}

func TestSensorContextUsesRegisteredCropLabel(t *testing.T) {
	s, db := newWriteServer(t)
	defer db.Close()
	for _, label := range []string{"テーブルヤシ", "トマト（Solanum lycopersicum）", "試験区の作物"} {
		nodes := []map[string]any{{
			"display_id": "node-aa", "bed": "A", "crop_label": label, "status": "online",
		}}
		block, _, err := s.latestSensorContext(t.Context(), nodes, selectedMeasurements([]string{"moist"}))
		if err != nil || !strings.Contains(block, "（A/"+label+"・online）") {
			t.Errorf("registered label %q not preserved: %q, %v", label, block, err)
		}
	}
}

func TestHistoryPagingKeepsDuplicateTimesAndExcludesNewRows(t *testing.T) {
	s, db := newWriteServer(t)
	defer db.Close()
	// Prepare the snapshot in one commit. The extra row below must still be
	// committed separately, after the first page has been read.
	const rows = 259
	if _, err := db.Exec(`WITH RECURSIVE seq(n) AS (
		VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n < ?
	) INSERT INTO readings (device_id,measured_at) SELECT 'node-aa',100 FROM seq`, rows); err != nil {
		t.Fatal(err)
	}
	seen := 0
	err := s.Store.VisitReadingPages(t.Context(), 100, 101, "node-aa", func(row store.Row) error {
		seen++
		if seen == 1 {
			_, err := db.Exec("INSERT INTO readings (device_id,measured_at) VALUES ('node-aa',100)")
			return err
		}
		id, _ := store.AsFloat(row["id"])
		if int(id) != seen {
			t.Fatal("unexpected row order")
		}
		return nil
	})
	if err != nil || seen != rows {
		t.Fatalf("rows=%d err=%v", seen, err)
	}
}

func TestSafeCSVAndParityDiagnostics(t *testing.T) {
	for in, want := range map[string]string{"-3.5": "-3.5", "-field": "'-field", "\nfield": "'\nfield"} {
		if got := neutraliseFormula(in); got != want {
			t.Error("CSV text or number changed incorrectly")
		}
	}
	diff := firstDiff("left-fixture", "right-fixture", "document.name")
	if !strings.Contains(diff, "document.name") || strings.Contains(diff, "fixture") {
		t.Fatal("unexpected diagnostic")
	}
}

func TestJSONSizeAndEndOfDocument(t *testing.T) {
	for _, tc := range []struct {
		body     string
		declared int64
		status   int
	}{
		{"{} ", -1, 200},
		{"{} {}", -1, 422},
		{"{}", maxJSONBodyBytes + 1, 413},
	} {
		request := httptest.NewRequest("POST", "/api/v1/readings", strings.NewReader(tc.body))
		request.ContentLength = tc.declared
		_, err := readJSONBody(request)
		status := 200
		if err != nil {
			status = err.(detailStringError).statusOf()
		}
		if status != tc.status {
			t.Fatalf("JSON body status %d, want %d", status, tc.status)
		}
	}
}
