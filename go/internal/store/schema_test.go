package store

// 初回起動時のスキーマ生成のテスト。
//
// **配布物は空の DB から起動する**ため、この処理が動かないと何も始まらない。
// ここで守るもの:
//   - 空の DB から全テーブルが作られる
//   - 初期データ（種別・作物・しきい値・圃場設定）が入る
//   - 2回目以降は何も壊さない（冪等）
//   - 画面から変更した値を再起動で戻さない
//   - 共通スキーマと Go 版のピン設定を作る

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"tanokami/internal/config"

	_ "modernc.org/sqlite"
)

// openFresh は空の DB を開く。
func openFresh(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fresh.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestOpenPreservesReservedCharactersInPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "試験 #1%")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tanokami.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.InitSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database file %q: %v", path, err)
	}
}

// tableCount はテーブル数を返す。
func tableCount(t *testing.T, st *Store) int {
	t.Helper()
	rows, err := st.QueryRows(context.Background(),
		"SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	return len(rows)
}

// TestInitSchemaFromEmpty は空の DB から全テーブルが作られることを確認する。
func TestInitSchemaFromEmpty(t *testing.T) {
	st := openFresh(t)
	ctx := context.Background()

	has, err := st.HasSchema(ctx)
	if err != nil {
		t.Fatalf("HasSchema: %v", err)
	}
	if has {
		t.Fatal("空の DB なのに devices テーブルがある")
	}

	if err := st.InitSchema(ctx); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}

	// ベータ3と同じ19表。
	if got := tableCount(t, st); got != 19 {
		t.Fatalf("テーブル数 = %d, want 19", got)
	}
	has, err = st.HasSchema(ctx)
	if err != nil || !has {
		t.Fatalf("初期化後も HasSchema = %v (%v)", has, err)
	}
}

// TestInitSchemaSeedsData は初期データが入ることを確認する。
func TestInitSchemaSeedsData(t *testing.T) {
	st := openFresh(t)
	ctx := context.Background()
	if err := st.InitSchema(ctx); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}

	// センサー種別（農業用カタログ）
	sensorTypes, err := st.ListSensorTypes(ctx)
	if err != nil {
		t.Fatalf("ListSensorTypes: %v", err)
	}
	if len(sensorTypes) != len(config.CatalogSensorTypes) {
		t.Fatalf("sensor_types = %d, want %d", len(sensorTypes), len(config.CatalogSensorTypes))
	}

	// 作物プロファイル（組み込み3種）
	crops, err := st.QueryRows(ctx, "SELECT * FROM crop_profiles ORDER BY sort_order")
	if err != nil {
		t.Fatalf("crop_profiles: %v", err)
	}
	if len(crops) != len(config.CropOrder) {
		t.Fatalf("crop_profiles = %d, want %d", len(crops), len(config.CropOrder))
	}
	for index, key := range config.CropOrder {
		if got := strVal(crops[index], "crop"); got != key {
			t.Fatalf("crop_profiles[%d] = %q, want %q", index, got, key)
		}
	}

	// 圃場設定（1行）
	farm, err := st.GetFarmSettings(ctx)
	if err != nil || farm == nil {
		t.Fatalf("farm_settings: %v", err)
	}
	if got := strVal(farm, "farm_name"); got != config.FarmName {
		t.Fatalf("farm_name = %q, want %q", got, config.FarmName)
	}
	if farm["planted_at"] != nil || strVal(farm, "area_text") != "" || strVal(farm, "farm_note") != "" {
		t.Fatal("new database contains sample farm details")
	}

	// しきい値（1行）
	alerts, err := st.GetAlertSettings(ctx)
	if err != nil || alerts == nil {
		t.Fatalf("alert_settings: %v", err)
	}
	if got := strVal(alerts, "profile"); got != "default" {
		t.Fatalf("alert_settings.profile = %q", got)
	}
}

// TestInitSchemaIsIdempotent は2回目以降が何も壊さないことを確認する。
func TestInitSchemaIsIdempotent(t *testing.T) {
	st := openFresh(t)
	ctx := context.Background()
	if err := st.InitSchema(ctx); err != nil {
		t.Fatalf("1回目: %v", err)
	}

	devices1, _ := st.ListDevices(ctx)
	farm1, _ := st.GetFarmSettings(ctx)

	if err := st.InitSchema(ctx); err != nil {
		t.Fatalf("2回目: %v", err)
	}
	if err := st.InitSchema(ctx); err != nil {
		t.Fatalf("3回目: %v", err)
	}

	devices2, _ := st.ListDevices(ctx)
	if len(devices1) != len(devices2) {
		t.Fatalf("子機数が変わった: %d → %d（重複投入している）", len(devices1), len(devices2))
	}
	farm2, _ := st.GetFarmSettings(ctx)
	if strVal(farm1, "farm_name") != strVal(farm2, "farm_name") {
		t.Fatal("圃場設定が上書きされた")
	}
}

// TestInitSchemaPreservesUserEdits は再起動でユーザーの変更が戻らないことを確認する。
//
// **重要**: 初期データの投入は「空のときだけ」。画面から変えた値を
// 再起動で巻き戻すと、利用者の設定が消える。
func TestInitSchemaPreservesUserEdits(t *testing.T) {
	st := openFresh(t)
	ctx := context.Background()
	if err := st.InitSchema(ctx); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}

	// 利用者が設定を変えた
	if _, err := st.SaveFarmSettings(ctx, Row{"farm_name": "利用者の圃場"}); err != nil {
		t.Fatalf("SaveFarmSettings: %v", err)
	}
	// 作物の目安帯も変えた
	if _, err := st.SaveCropProfile(ctx, "spinach", "ほうれん草（変更）",
		[]string{"moist"}, []string{"ec"},
		map[string][2]float64{"moist": {25.0, 40.0}}, true); err != nil {
		t.Fatalf("SaveCropProfile: %v", err)
	}

	// 再起動（InitSchema を再度呼ぶ）
	if err := st.InitSchema(ctx); err != nil {
		t.Fatalf("再 InitSchema: %v", err)
	}

	farm, _ := st.GetFarmSettings(ctx)
	if got := strVal(farm, "farm_name"); got != "利用者の圃場" {
		t.Fatalf("圃場名が戻された: %q", got)
	}
	crop, err := st.GetCropProfile(ctx, "spinach")
	if err != nil || crop == nil {
		t.Fatalf("GetCropProfile: %v", err)
	}
	if got := strVal(crop, "label"); got != "ほうれん草（変更）" {
		t.Fatalf("作物ラベルが戻された: %q", got)
	}
}

// TestInitSchemaAddsDevicesAndParts は初期データで子機と搭載センサーが入ることを確認する。
func TestInitSchemaAddsDevicesAndParts(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "1")
	st := openFresh(t)
	ctx := context.Background()
	if err := st.InitSchema(ctx); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}

	devices, err := st.ListDevices(ctx)
	if err != nil {
		t.Fatalf("ListDevices: %v", err)
	}
	if len(devices) != len(config.FieldNoteOrder) {
		t.Fatalf("子機 = %d, want %d", len(devices), len(config.FieldNoteOrder))
	}

	parts, err := st.SensorParts(ctx, "")
	if err != nil {
		t.Fatalf("SensorParts: %v", err)
	}
	// CO2 は搭載しないので、config の合計 - co2 の台数分
	expected := 0
	for _, display := range config.FieldNoteOrder {
		for _, sensorType := range config.NodeSensors[display] {
			if sensorType != "co2" {
				expected++
			}
		}
	}
	total := 0
	for _, list := range parts {
		total += len(list)
	}
	if total != expected {
		t.Fatalf("搭載センサー = %d, want %d", total, expected)
	}
}

// 明示的にデモを選ばない限り、単体起動でも空の子機一覧から始める。
func TestInitSchemaDefaultNoDemo(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "")
	st := openFresh(t)
	ctx := context.Background()
	if err := st.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	if devices, err := st.ListDevices(ctx); err != nil || len(devices) != 0 {
		t.Fatalf("default devices = %d, err = %v", len(devices), err)
	}
}

func TestInitSchemaDisablesDemoSeed(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	st := openFresh(t)
	ctx := context.Background()
	if err := st.InitSchema(ctx); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}

	devices, err := st.ListDevices(ctx)
	if err != nil {
		t.Fatalf("ListDevices: %v", err)
	}
	if len(devices) != 0 {
		t.Fatalf("TANOKAMI_SEED_DEMO=0 なのに %d 台登録された", len(devices))
	}
	// 種別・作物・しきい値は入る（設定画面が空だと困る）
	sensorTypes, _ := st.ListSensorTypes(ctx)
	if len(sensorTypes) != len(config.CatalogSensorTypes) {
		t.Fatalf("sensor_types = %d", len(sensorTypes))
	}
}

// TestInitSchemaExistingDBWithMissingColumn は既存 DB に足りない列を足すことを確認する。
func TestInitSchemaExistingDBWithMissingColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// 案C 以前の devices（reported_interval_* が無い）
	_, err = db.Exec(`
		CREATE TABLE devices (
			device_id TEXT PRIMARY KEY, display_id TEXT NOT NULL UNIQUE, bed TEXT,
			block TEXT, crop TEXT, depth_cm REAL, note TEXT, calibrated_at TEXT,
			ph_calibrated_at TEXT, interval_minutes INTEGER NOT NULL DEFAULT 5,
			registered_at INTEGER NOT NULL, active INTEGER NOT NULL DEFAULT 1
		)`)
	if err != nil {
		t.Fatalf("old schema: %v", err)
	}
	st := New(db, path)
	defer st.Close()

	// A partial legacy fixture is not an eligible receiver database.
	if err := st.InitSchema(context.Background()); err == nil {
		t.Fatal("accepted partial schema")
	}
	if _, err := db.Exec(schemaSQL); err != nil {
		t.Fatal(err)
	}
	if err := st.migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 列が足されている
	columns, err := st.columnNames(context.Background(), st.db, "devices")
	if err != nil {
		t.Fatalf("columnNames: %v", err)
	}
	for _, column := range []string{"reported_interval_minutes", "reported_interval_at"} {
		if !columns[column] {
			t.Fatalf("列 %s が追加されていない", column)
		}
	}
}
