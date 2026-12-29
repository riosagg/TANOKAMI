package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// openTestDB は Python 版と同じスキーマの最小 DB を作る（テスト専用）。
func openTestDB(t *testing.T) *sql.DB {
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
	`)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	for _, stmt := range []string{
		"INSERT INTO devices VALUES ('soil-node-01')",
		"INSERT INTO readings (device_id) VALUES ('soil-node-01'), ('soil-node-02')",
		"INSERT INTO alerts (state) VALUES ('unconfirmed'), ('holding'), ('resolved')",
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	return db
}

func TestStats(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Store を経由せず直接ハンドラ相当を呼べるよう、既存 DB を Store で包む
	st := &Store{db: db, path: "test.db"}
	stats, err := st.Stats(ctx)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.Devices != 1 {
		t.Fatalf("Devices = %d, want 1", stats.Devices)
	}
	if stats.Readings != 2 {
		t.Fatalf("Readings = %d, want 2", stats.Readings)
	}
	// resolved は除く（Python 版 `state != 'resolved'` と同じ）
	if stats.AlertsOpen != 2 {
		t.Fatalf("AlertsOpen = %d, want 2", stats.AlertsOpen)
	}
}

func TestRequireSchemaRejectsEmptyDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	if err := st.RequireSchema(context.Background()); err == nil {
		t.Fatal("テーブルが無い DB を受理してしまった")
	}
}

func TestTableNames(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	st := &Store{db: db}
	names, err := st.TableNames(context.Background())
	if err != nil {
		t.Fatalf("TableNames: %v", err)
	}
	want := map[string]bool{"devices": false, "readings": false, "alerts": false}
	for _, n := range names {
		if _, ok := want[n]; ok {
			want[n] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Fatalf("テーブル %s が見つからない: %v", name, names)
		}
	}
}

// TestOpenRealDBIfPresent は実際の Python 版 DB を開けることを確認する。
// DB が無い環境（CI の新規チェックアウト）では skip する。
//
// テストの作業ディレクトリは go/internal/store なので、リポジトリ直下は 3 階層上。
func TestOpenRealDBIfPresent(t *testing.T) {
	// セキュリティレビュー指摘16: 本番 DB を暗黙に開かない。
	// TANOKAMI_TEST_DB を設定したときだけ実行する。
	path := os.Getenv("TANOKAMI_TEST_DB")
	if path == "" {
		t.Skip("実 DB の確認は TANOKAMI_TEST_DB を設定したときだけ実行します")
	}
	st, err := Open(path)
	if err != nil {
		t.Skipf("実 DB が無いため skip: %v", err)
	}
	defer st.Close()
	if err := st.RequireSchema(context.Background()); err != nil {
		t.Fatalf("実 DB のスキーマを読めない: %v", err)
	}
	stats, err := st.Stats(context.Background())
	if err != nil {
		t.Fatalf("実 DB の Stats: %v", err)
	}
	if stats.Devices == 0 {
		t.Fatalf("devices が 0 件（DB が空?）")
	}
	t.Logf("実DB: devices=%d readings=%d alerts_open=%d",
		stats.Devices, stats.Readings, stats.AlertsOpen)
}
