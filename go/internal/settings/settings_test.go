package settings

// リクエスト内キャッシュのテスト（Python 版 test_settings_cache.py の移植）。

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"tanokami/internal/config"
	"tanokami/internal/store"

	_ "modernc.org/sqlite"
)

// newTestService は最小スキーマの DB を持つ Service を返す。
func newTestService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cache.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE farm_settings (
			profile TEXT PRIMARY KEY, farm_name TEXT, area_text TEXT,
			planted_at TEXT, farm_note TEXT, default_crop TEXT,
			interval_minutes INTEGER, units TEXT, map_rows INTEGER,
			map_cols INTEGER, updated_at INTEGER
		);
		CREATE TABLE alert_settings (
			profile TEXT PRIMARY KEY, moist_margin_pct REAL, ec_out_low_factor REAL,
			ec_out_high_factor REAL, ph_out_margin REAL, battery_low_warn_pct REAL,
			battery_low_crit_pct REAL, offline_interval_factor INTEGER,
			offline_min_minutes INTEGER, updated_at INTEGER
		);
		CREATE TABLE crop_profiles (
			crop TEXT PRIMARY KEY, label TEXT, required_json TEXT,
			recommended_json TEXT, ranges_json TEXT, builtin INTEGER,
			sort_order INTEGER, created_at INTEGER, updated_at INTEGER
		);
		INSERT INTO farm_settings VALUES
			('default', 'キャッシュ圃場', '100 m²', NULL, '', 'spinach', 5, '°C / %', 3, 4, 0);
		INSERT INTO alert_settings VALUES
			('default', 5.0, 0.8, 1.3, 0.3, 30.0, 20.0, 3, 15, 0);
	`)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	return New(store.New(db, path)), db
}

// TestFarmIsCachedInScope は同一リクエスト内でキャッシュされることを確認する。
func TestFarmIsCachedInScope(t *testing.T) {
	service, db := newTestService(t)
	defer db.Close()

	ctx := RequestScope(context.Background())
	first := service.Farm(ctx)
	if first.FarmName != "キャッシュ圃場" {
		t.Fatalf("farm_name = %q", first.FarmName)
	}

	// DB を直接書き換えても、キャッシュが効いていれば古い値が返る
	if _, err := db.Exec(
		"UPDATE farm_settings SET farm_name = '変更後' WHERE profile = 'default'"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if second := service.Farm(ctx); second.FarmName != "キャッシュ圃場" {
		t.Fatalf("キャッシュが効いていない: %q", second.FarmName)
	}
}

// TestInvalidateReflectsNewValues は invalidate 後に新しい値が返ることを確認する。
//
// **書き込み系ハンドラが保存直後の応答に新値を返すための仕組み**。
func TestInvalidateReflectsNewValues(t *testing.T) {
	service, db := newTestService(t)
	defer db.Close()

	ctx := RequestScope(context.Background())
	_ = service.Farm(ctx)

	if _, err := db.Exec(
		"UPDATE farm_settings SET farm_name = '新しい圃場' WHERE profile = 'default'"); err != nil {
		t.Fatalf("update: %v", err)
	}
	Invalidate(ctx)
	if got := service.Farm(ctx).FarmName; got != "新しい圃場" {
		t.Fatalf("invalidate 後も古い値: %q", got)
	}
}

// TestWithoutScopeDoesNotCache はリクエスト外ではキャッシュしないことを確認する。
func TestWithoutScopeDoesNotCache(t *testing.T) {
	service, db := newTestService(t)
	defer db.Close()

	plain := context.Background()
	if got := service.Farm(plain).FarmName; got != "キャッシュ圃場" {
		t.Fatalf("farm_name = %q", got)
	}
	if _, err := db.Exec(
		"UPDATE farm_settings SET farm_name = '更新済み' WHERE profile = 'default'"); err != nil {
		t.Fatalf("update: %v", err)
	}
	// スコープ外なので毎回 DB を読む
	if got := service.Farm(plain).FarmName; got != "更新済み" {
		t.Fatalf("スコープ外でキャッシュされた: %q", got)
	}
}

// TestNestedScopesAreIndependent はスコープが入れ子になっても壊れないことを確認する。
func TestNestedScopesAreIndependent(t *testing.T) {
	service, db := newTestService(t)
	defer db.Close()

	outer := RequestScope(context.Background())
	_ = service.Farm(outer)

	if _, err := db.Exec(
		"UPDATE farm_settings SET farm_name = '内側' WHERE profile = 'default'"); err != nil {
		t.Fatalf("update: %v", err)
	}
	inner := RequestScope(outer)
	if got := service.Farm(inner).FarmName; got != "内側" {
		t.Fatalf("内側のスコープが独立していない: %q", got)
	}
	// 外側は元の値のまま
	if got := service.Farm(outer).FarmName; got != "キャッシュ圃場" {
		t.Fatalf("外側のスコープが壊れた: %q", got)
	}
}

// TestThresholdsAreCached はしきい値もキャッシュされることを確認する。
func TestThresholdsAreCached(t *testing.T) {
	service, db := newTestService(t)
	defer db.Close()

	ctx := RequestScope(context.Background())
	first := service.Thresholds(ctx)
	if first.MoistMarginPct != 5.0 {
		t.Fatalf("moist_margin_pct = %v", first.MoistMarginPct)
	}
	if _, err := db.Exec(
		"UPDATE alert_settings SET moist_margin_pct = 9.0 WHERE profile = 'default'"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if second := service.Thresholds(ctx); second.MoistMarginPct != 5.0 {
		t.Fatalf("キャッシュが効いていない: %v", second.MoistMarginPct)
	}
	Invalidate(ctx)
	if third := service.Thresholds(ctx); third.MoistMarginPct != 9.0 {
		t.Fatalf("invalidate 後も古い値: %v", third.MoistMarginPct)
	}
}

// TestCropRangesFallBackToConfig は DB に作物が無いとき config に戻ることを確認する。
func TestCropRangesFallBackToConfig(t *testing.T) {
	service, db := newTestService(t)
	defer db.Close()

	ctx := RequestScope(context.Background())
	ranges := service.CropRanges(ctx, "spinach")
	band, ok := ranges["moist"]
	if !ok {
		t.Fatalf("moist の帯が無い: %v", ranges)
	}
	want := config.CropProfiles["spinach"].Ranges["moist"]
	if band != want {
		t.Fatalf("moist = %v, want %v", band, want)
	}
}

// TestCropLabelUsesDB は DB の作物ラベルが優先されることを確認する。
func TestCropLabelUsesDB(t *testing.T) {
	service, db := newTestService(t)
	defer db.Close()
	if _, err := db.Exec(`
		INSERT INTO crop_profiles
			(crop, label, required_json, recommended_json, ranges_json, builtin, sort_order, created_at, updated_at)
		VALUES ('mycrop', '独自作物', '["moist"]', '[]', '{"moist": [20.0, 40.0]}', 0, 0, 0, 0)`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	ctx := RequestScope(context.Background())
	if got := service.CropLabel(ctx, "mycrop"); got != "独自作物" {
		t.Fatalf("CropLabel = %q", got)
	}
}
