package store

// alert_events（アラートの状態遷移履歴）のテスト。
//
// **P5 で見つかったバグの再発防止**: Python 版はアラートの作成・解決・
// 手動更新のたびに alert_events へ1行残すが、Go 版で書き忘れていた。
// 応答（`/alerts`）は一致するのに DB だけ欠けるため、応答比較では検出できない。

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// newAlertStore は最小スキーマ（alerts + alert_events）の Store を返す。
func newAlertStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "alert.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE alerts (
			id INTEGER PRIMARY KEY AUTOINCREMENT, device_id TEXT, type TEXT,
			severity TEXT, title TEXT, detail TEXT, state TEXT, detected_at INTEGER,
			updated_at INTEGER, acknowledged_at INTEGER, resolved_at INTEGER,
			note TEXT, auto_resolved INTEGER DEFAULT 0
		);
		CREATE TABLE alert_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT, alert_id INTEGER NOT NULL,
			at INTEGER NOT NULL, state TEXT NOT NULL, note TEXT
		);
	`)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	return New(db, path), db
}

// countEvents は alert_events の行数を返す。
func countEvents(t *testing.T, db *sql.DB, alertID int64) int {
	t.Helper()
	var count int
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM alert_events WHERE alert_id = ?", alertID).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	return count
}

// TestCreateAlertRecordsEvent は作成時に履歴が1行増えることを確認する。
func TestCreateAlertRecordsEvent(t *testing.T) {
	st, db := newAlertStore(t)
	defer db.Close()
	ctx := context.Background()

	if err := st.CreateAlert(ctx, Row{
		"device_id":   "ev-01",
		"type":        "moist_low",
		"severity":    "注意",
		"title":       "土壌水分が下限を下回る",
		"detail":      "水分 5.0% が目安下限を下回っています",
		"state":       "unconfirmed",
		"detected_at": int64(1000),
		"updated_at":  int64(1000),
	}); err != nil {
		t.Fatalf("CreateAlert: %v", err)
	}
	if got := countEvents(t, db, 1); got != 1 {
		t.Fatalf("events = %d, want 1", got)
	}
	var state, note string
	if err := db.QueryRow(
		"SELECT state, note FROM alert_events WHERE alert_id = 1").Scan(&state, &note); err != nil {
		t.Fatalf("query: %v", err)
	}
	if state != "unconfirmed" {
		t.Fatalf("state = %q, want unconfirmed", state)
	}
	if note != "アラートを検知。" {
		t.Fatalf("note = %q", note)
	}
}

// TestResolveAlertRecordsEvent は解決時に履歴が増えることを確認する。
func TestResolveAlertRecordsEvent(t *testing.T) {
	st, db := newAlertStore(t)
	defer db.Close()
	ctx := context.Background()

	if _, err := db.Exec(`INSERT INTO alerts
		(device_id, type, severity, title, detail, state, detected_at, updated_at)
		VALUES ('ev-01', 'moist_low', '注意', 't', 'd', 'unconfirmed', 1000, 1000)`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := st.ResolveAlert(ctx, 1, "解決", true); err != nil {
		t.Fatalf("ResolveAlert: %v", err)
	}
	if got := countEvents(t, db, 1); got != 1 {
		t.Fatalf("events = %d, want 1", got)
	}
	var note string
	if err := db.QueryRow(
		"SELECT note FROM alert_events WHERE alert_id = 1").Scan(&note); err != nil {
		t.Fatalf("query: %v", err)
	}
	if note != "条件が解消したため自動復旧。" {
		t.Fatalf("note = %q", note)
	}
	// auto_resolved が立つ
	var autoResolved int
	if err := db.QueryRow(
		"SELECT auto_resolved FROM alerts WHERE id = 1").Scan(&autoResolved); err != nil {
		t.Fatalf("query: %v", err)
	}
	if autoResolved != 1 {
		t.Fatalf("auto_resolved = %d, want 1", autoResolved)
	}
}

// TestSetAlertStateRecordsEvent は手動更新で履歴が増えることを確認する。
func TestSetAlertStateRecordsEvent(t *testing.T) {
	st, db := newAlertStore(t)
	defer db.Close()
	ctx := context.Background()

	if _, err := db.Exec(`INSERT INTO alerts
		(device_id, type, severity, title, detail, state, detected_at, updated_at)
		VALUES ('ev-01', 'moist_low', '注意', 't', 'd', 'unconfirmed', 1000, 1000)`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// holding に変更
	updated, err := st.SetAlertState(ctx, 1, "holding", "確認しました")
	if err != nil {
		t.Fatalf("SetAlertState: %v", err)
	}
	if updated == nil {
		t.Fatal("更新結果が nil")
	}
	if got := countEvents(t, db, 1); got != 1 {
		t.Fatalf("events = %d, want 1", got)
	}
	// acknowledged_at が入る
	var ackAt sql.NullInt64
	if err := db.QueryRow("SELECT acknowledged_at FROM alerts WHERE id = 1").Scan(&ackAt); err != nil {
		t.Fatalf("query: %v", err)
	}
	if !ackAt.Valid {
		t.Fatal("acknowledged_at が入っていない")
	}

	// resolved に変更（履歴が2行目）
	if _, err := st.SetAlertState(ctx, 1, "resolved", nil); err != nil {
		t.Fatalf("SetAlertState(resolved): %v", err)
	}
	if got := countEvents(t, db, 1); got != 2 {
		t.Fatalf("events = %d, want 2", got)
	}
	// resolved 以外に戻すと resolved_at が消える
	if _, err := st.SetAlertState(ctx, 1, "unconfirmed", nil); err != nil {
		t.Fatalf("SetAlertState(unconfirmed): %v", err)
	}
	var resolvedAt sql.NullInt64
	if err := db.QueryRow("SELECT resolved_at FROM alerts WHERE id = 1").Scan(&resolvedAt); err != nil {
		t.Fatalf("query: %v", err)
	}
	if resolvedAt.Valid {
		t.Fatalf("resolved 以外に戻したのに resolved_at が残っている: %d", resolvedAt.Int64)
	}
	if got := countEvents(t, db, 1); got != 3 {
		t.Fatalf("events = %d, want 3", got)
	}
}

// TestSetAlertStateMissingAlert は存在しないアラートで nil を返すことを確認する。
func TestSetAlertStateMissingAlert(t *testing.T) {
	st, db := newAlertStore(t)
	defer db.Close()
	updated, err := st.SetAlertState(context.Background(), 999, "holding", nil)
	if err != nil {
		t.Fatalf("SetAlertState: %v", err)
	}
	if updated != nil {
		t.Fatalf("存在しないアラートで %v を返した", updated)
	}
}

// TestSyncAlertsCreatesAndResolvesEvents は sync_alerts 経由でも履歴が残ることを確認する。
func TestSyncAlertsCreatesAndResolvesEvents(t *testing.T) {
	st, db := newAlertStore(t)
	defer db.Close()
	ctx := context.Background()

	device := Row{"device_id": "ev-02"}
	// 作成
	if err := st.CreateAlert(ctx, Row{
		"device_id": device["device_id"], "type": "comm_stop", "severity": "注意",
		"title": "通信が停止", "detail": "5分受信なし", "state": "unconfirmed",
		"detected_at": int64(2000), "updated_at": int64(2000),
	}); err != nil {
		t.Fatalf("CreateAlert: %v", err)
	}
	open, err := st.OpenAlert(ctx, "ev-02", "comm_stop")
	if err != nil || open == nil {
		t.Fatalf("OpenAlert: %v", err)
	}
	// 解決
	if err := st.ResolveAlert(ctx, intVal(open, "id", 0),
		"5分受信なし → 条件解消のため自動復旧。", true); err != nil {
		t.Fatalf("ResolveAlert: %v", err)
	}
	if got := countEvents(t, db, 1); got != 2 {
		t.Fatalf("events = %d, want 2（作成1 + 解決1）", got)
	}
}
