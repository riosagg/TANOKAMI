package store

// 初回起動時のスキーマ生成と初期データ投入。
//
// Python 版 db.py の SCHEMA / init_db / _migrate / _seed_* を移植したもの。
// **配布物は空の状態から起動する**ため、この処理が無いと動かない。
//
// 旧版のDBは更新用コピーだけで移行する。通常起動では不明な表や列を補修しない。

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/quality"
)

const rosterSQL = `
CREATE TABLE IF NOT EXISTS sensor_configs (
    id           INTEGER PRIMARY KEY,
    device_id    TEXT NOT NULL REFERENCES devices(device_id),
    effective_at INTEGER NOT NULL CHECK (effective_at >= 0),
    roster_json  TEXT NOT NULL CHECK (json_valid(roster_json) AND json_type(roster_json)='object')
);
CREATE INDEX IF NOT EXISTS idx_sensor_config_time ON sensor_configs(device_id,effective_at,id);
`

// schemaSQL は全テーブルとインデックスの定義（Python 版 SCHEMA と同じ）。
const schemaSQL = `
CREATE TABLE IF NOT EXISTS devices (
    device_id        TEXT PRIMARY KEY,
    display_id       TEXT NOT NULL UNIQUE,
    bed              TEXT,
    block            TEXT,
    crop             TEXT,
    depth_cm         REAL,
    note             TEXT,
    calibrated_at    TEXT,
    ph_calibrated_at TEXT,
    interval_minutes INTEGER NOT NULL DEFAULT 5,
    -- 子機が送信時に申告した実際の周期（案C）。未申告は NULL。
    reported_interval_minutes INTEGER,
    reported_interval_at      INTEGER,
    registered_at    INTEGER NOT NULL,
    active           INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS device_pins (
    device_id TEXT PRIMARY KEY REFERENCES devices(device_id) ON DELETE CASCADE,
    profile TEXT NOT NULL,
    applied TEXT NOT NULL,
    staged TEXT NOT NULL,
    desired TEXT NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1
);
CREATE TRIGGER IF NOT EXISTS forget_inactive_pins AFTER UPDATE OF active ON devices
WHEN NEW.active=0 BEGIN
    DELETE FROM device_pins WHERE device_id=NEW.device_id;
END;

CREATE TABLE IF NOT EXISTS readings (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id         TEXT NOT NULL,
    site_id           TEXT,
    sensor_id         TEXT,
    boot_id           TEXT,
    sequence          INTEGER,
    schema_version    INTEGER NOT NULL DEFAULT 1,
    measured_at       INTEGER NOT NULL,
    received_at       INTEGER NOT NULL,
    time_source       TEXT NOT NULL DEFAULT 'device',
    soil_temperature_c   REAL,
    soil_moisture_pct    REAL,
    soil_ec_us_cm        REAL,
    soil_ph              REAL,
    nitrogen_est_mg_kg   REAL,
    phosphorus_est_mg_kg REAL,
    potassium_est_mg_kg  REAL,
    salt_est_raw         REAL,
    sensor_ok         INTEGER NOT NULL DEFAULT 1,
    errors_json       TEXT,
    quality_json      TEXT,
    wifi_rssi_dbm     REAL,
    battery_mv        REAL,
    battery_pct       REAL,
    firmware_version  TEXT,
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

CREATE TABLE IF NOT EXISTS sensor_reading_values (
    reading_id INTEGER NOT NULL REFERENCES readings(id) ON DELETE CASCADE,
    device_id TEXT NOT NULL,
    sensor_type TEXT NOT NULL,
    measured_at INTEGER NOT NULL,
    value REAL,
    PRIMARY KEY (reading_id, sensor_type)
);
CREATE INDEX IF NOT EXISTS idx_sensor_values_latest
    ON sensor_reading_values (device_id, sensor_type, measured_at DESC, reading_id DESC);

CREATE INDEX IF NOT EXISTS idx_readings_device_time ON readings (device_id, measured_at);
CREATE INDEX IF NOT EXISTS idx_readings_time ON readings (measured_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_readings_dedupe
    ON readings (device_id, boot_id, sequence)
    WHERE boot_id IS NOT NULL AND sequence IS NOT NULL;

CREATE TABLE IF NOT EXISTS alerts (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id        TEXT NOT NULL,
    type             TEXT NOT NULL,
    severity         TEXT NOT NULL,
    title            TEXT NOT NULL,
    detail           TEXT,
    state            TEXT NOT NULL DEFAULT 'unconfirmed',
    detected_at      INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    acknowledged_at  INTEGER,
    resolved_at      INTEGER,
    note             TEXT,
    auto_resolved    INTEGER NOT NULL DEFAULT 0,
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

CREATE INDEX IF NOT EXISTS idx_alerts_state ON alerts (state, detected_at DESC);
CREATE INDEX IF NOT EXISTS idx_alerts_device_type ON alerts (device_id, type, state);

CREATE TABLE IF NOT EXISTS alert_events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    alert_id   INTEGER NOT NULL,
    at         INTEGER NOT NULL,
    state      TEXT NOT NULL,
    note       TEXT,
    FOREIGN KEY (alert_id) REFERENCES alerts (id)
);

CREATE TABLE IF NOT EXISTS sensor_parts (
    device_id     TEXT NOT NULL,
    sensor_type   TEXT NOT NULL,
    depth         TEXT,
    calibrated_at TEXT,
    note          TEXT,
    installed_at  INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    PRIMARY KEY (device_id, sensor_type),
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

` + rosterSQL + `

CREATE TABLE IF NOT EXISTS calibrations (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id   TEXT NOT NULL,
    performed_at TEXT NOT NULL,   -- YYYY-MM-DD
    types_json  TEXT NOT NULL,    -- ["moist","ph"] など対象センサー種別
    performed_by TEXT,
    note        TEXT,
    recorded_at INTEGER NOT NULL,
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

CREATE INDEX IF NOT EXISTS idx_calibrations_device
    ON calibrations (device_id, performed_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS sensor_types (
    key         TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    units_json  TEXT NOT NULL,
    unit        TEXT NOT NULL,
    cal_days    INTEGER NOT NULL,
    builtin     INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS llm_settings (
    profile        TEXT PRIMARY KEY,
    mode           TEXT NOT NULL,
    provider       TEXT NOT NULL,
    model          TEXT NOT NULL,
    endpoint       TEXT,
    api_key_enc    TEXT,          -- 保存しない（キーはサーバの環境変数から読む）
    timeout_sec    INTEGER NOT NULL,
    max_tokens     INTEGER NOT NULL,
    temperature    REAL NOT NULL,
    local_priority INTEGER NOT NULL DEFAULT 0,
    fallback       TEXT,
    node_scope     TEXT,
    metrics_json   TEXT,
    period         TEXT,
    aggregate      TEXT,
    prompt         TEXT,
    language       TEXT,
    tone           TEXT,
    citations      INTEGER NOT NULL DEFAULT 1,
    -- 推論の深さ（"none" / "low" / "medium" / "high"）。推論型モデルの待ち時間を調整する。
    reasoning_effort TEXT,
    embedding_provider TEXT,
    embedding_endpoint TEXT,
    embedding_model TEXT,
    updated_at     INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS documents (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    name         TEXT NOT NULL,
    kind         TEXT NOT NULL,        -- pdf / md / txt / csv / url
    source_url   TEXT,
    content      TEXT NOT NULL,        -- 抽出したプレーンテキスト
    size_bytes   INTEGER,
    enabled      INTEGER NOT NULL DEFAULT 1,
    chunk_count  INTEGER NOT NULL DEFAULT 0,
    added_at     INTEGER NOT NULL,
    error        TEXT
);

CREATE TABLE IF NOT EXISTS rag_chunks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    document_id INTEGER NOT NULL,
    seq         INTEGER NOT NULL,
    text        TEXT NOT NULL,
    embedding   BLOB,                  -- float32 の生配列（numpy 無しでも扱える）
    dim         INTEGER,
    model       TEXT,
    pdf_page    INTEGER,
    FOREIGN KEY (document_id) REFERENCES documents (id)
);

CREATE INDEX IF NOT EXISTS idx_rag_chunks_doc ON rag_chunks (document_id, seq);

CREATE TABLE IF NOT EXISTS farm_settings (
    profile        TEXT PRIMARY KEY,
    farm_name      TEXT,
    area_text      TEXT,
    planted_at     TEXT,
    farm_note      TEXT,
    default_crop   TEXT,
    interval_minutes INTEGER,
    units          TEXT,
    map_rows       INTEGER,
    map_cols       INTEGER,
    updated_at     INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS crop_profiles (
    crop        TEXT PRIMARY KEY,
    label       TEXT NOT NULL,
    required_json    TEXT NOT NULL,
    recommended_json TEXT NOT NULL,
    ranges_json      TEXT NOT NULL,
    builtin     INTEGER NOT NULL DEFAULT 0,
    sort_order  INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS register_maps (
    device_id     TEXT NOT NULL,
    register      INTEGER NOT NULL,
    metric_key    TEXT NOT NULL,
    scale         REAL NOT NULL DEFAULT 1.0,
    signed        INTEGER NOT NULL DEFAULT 0,
    unit          TEXT,
    decimals      INTEGER NOT NULL DEFAULT 0,
    min_value     REAL,
    max_value     REAL,
    reference_only INTEGER NOT NULL DEFAULT 0,
    ec_derived    INTEGER NOT NULL DEFAULT 0,
    updated_at    INTEGER NOT NULL,
    PRIMARY KEY (device_id, register),
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

CREATE TABLE IF NOT EXISTS register_map_config (
    device_id      TEXT PRIMARY KEY,
    start_register INTEGER NOT NULL DEFAULT 0,
    register_count INTEGER NOT NULL DEFAULT 8,
    preset_id      INTEGER,
    updated_at     INTEGER NOT NULL,
    FOREIGN KEY (device_id) REFERENCES devices (device_id)
);

CREATE TABLE IF NOT EXISTS register_map_presets (
    preset_id      INTEGER PRIMARY KEY,
    name           TEXT NOT NULL,
    start_register INTEGER NOT NULL,
    register_count INTEGER NOT NULL,
    entries_json   TEXT NOT NULL,
    builtin        INTEGER NOT NULL DEFAULT 0,
    created_at     INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS alert_settings (
    profile             TEXT PRIMARY KEY,
    moist_margin_pct    REAL NOT NULL,
    ec_out_low_factor   REAL NOT NULL,
    ec_out_high_factor  REAL NOT NULL,
    ph_out_margin       REAL NOT NULL,
    battery_low_warn_pct REAL NOT NULL,
    battery_low_crit_pct REAL NOT NULL,
    offline_interval_factor INTEGER NOT NULL,
    offline_min_minutes     INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL
);
`

// InitSchema creates a fresh database atomically. A known older schema is
// eligible for PrepareDesktopCopy, never an in-place migration at startup.
func (s *Store) InitSchema(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state, err := inspectSchema(ctx, tx)
	if err != nil {
		return err
	}
	switch state {
	case legacyHTTPDB, beta2DB:
		return ErrUpgradeRequired
	case currentDB:
		if err = repairLegacy(ctx, tx); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err = s.createBase(ctx, tx, strings.TrimSpace(getenv("TANOKAMI_SEED_DEMO")) == "1"); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) createBase(ctx context.Context, tx *sql.Tx, seedDemo bool) error {
	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("スキーマを作成できません: %w", err)
	}
	if err := s.migrateTx(ctx, tx); err != nil {
		return err
	}
	seeders := []func(context.Context, *sql.Tx) error{
		s.seedSensorTypes,
		s.seedFarmSettings,
		s.seedCropProfiles,
		s.seedAlertSettings,
	}
	if seedDemo {
		seeders = append(seeders, s.seedDevices)
	}
	for _, seed := range seeders {
		if err := seed(ctx, tx); err != nil {
			return err
		}
	}
	return baselineConfigs(ctx, tx)
}

// Only repair missing initial rosters and legacy URL redaction. Do not
// re-seed user-deleted records, or generate new revisions on every start.
func repairLegacy(ctx context.Context, tx *sql.Tx) error {
	if err := repairDocumentSources(ctx, tx); err != nil {
		return err
	}
	return baselineConfigs(ctx, tx)
}

// migrate は既存 DB に後から増えた列を足す（単体実行用）。
func (s *Store) migrate(ctx context.Context) error {
	return s.migrateTx(ctx, s.db)
}

// execer は *sql.DB と *sql.Tx の共通部分。
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// migrateTx は既存 DB に後から増えた列を足す。
//
// CREATE TABLE IF NOT EXISTS では既存テーブルに列は増えないため必要。
func (s *Store) migrateTx(ctx context.Context, ex execer) error {
	migrations := []struct{ table, column, ddl string }{
		{"llm_settings", "reasoning_effort", "TEXT"},
		{"llm_settings", "embedding_provider", "TEXT"},
		{"llm_settings", "embedding_endpoint", "TEXT"},
		{"llm_settings", "embedding_model", "TEXT"},
		{"rag_chunks", "pdf_page", "INTEGER"},
		{"devices", "reported_interval_minutes", "INTEGER"},
		{"devices", "reported_interval_at", "INTEGER"},
		{"devices", "models_managed", "INTEGER NOT NULL DEFAULT 0"},
		{"sensor_parts", "model_config", "TEXT"},
		{"sensor_reading_values", "model_config", "TEXT"},
	}
	for _, m := range migrations {
		existing, err := s.columnNames(ctx, ex, m.table)
		if err != nil {
			return err
		}
		if existing[m.column] {
			continue
		}
		query := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", m.table, m.column, m.ddl)
		if _, err := ex.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("%s.%s を追加できません: %w", m.table, m.column, err)
		}
	}
	return repairDocumentSources(ctx, ex)
}

func repairDocumentSources(ctx context.Context, ex execer) error {
	// Repair old source URLs and URL-derived titles together inside the startup transaction.
	var lastID int64
	for {
		var id int64
		var name, source string
		err := ex.QueryRowContext(ctx, "SELECT id, name, source_url FROM documents WHERE id > ? AND source_url IS NOT NULL ORDER BY id LIMIT 1", lastID).Scan(&id, &name, &source)
		if err == sql.ErrNoRows {
			break
		}
		if err != nil {
			return err
		}
		lastID = id
		cleanName, cleanSource := DocumentName(name), DocumentSource(source)
		if cleanName != name || cleanSource != source {
			if _, err := ex.ExecContext(ctx, "UPDATE documents SET name=?, source_url=? WHERE id=?", cleanName, cleanSource, id); err != nil {
				return err
			}
		}
	}

	return nil
}

// columnNames はテーブルの列名集合を返す。
func (s *Store) columnNames(ctx context.Context, ex execer, table string) (map[string]bool, error) {
	rows, err := ex.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(cols))
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		for i, name := range cols {
			if name == "name" {
				if text, ok := normalizeValue(values[i]).(string); ok {
					out[text] = true
				}
			}
		}
	}
	return out, rows.Err()
}

// seedSensorTypes は旧版の DB にも未登録の候補を追加する。独自定義は上書きしない。
func (s *Store) seedSensorTypes(ctx context.Context, tx *sql.Tx) error {
	ts := nowMS()
	for _, item := range config.CatalogSensorTypes {
		key, _ := item["key"].(string)
		name, _ := item["name"].(string)
		units, _ := item["units"].([]string)
		unit, _ := item["unit"].(string)
		calDays, _ := item["calDays"].(int)
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO sensor_types
				(key, name, units_json, unit, cal_days, builtin, created_at)
			VALUES (?, ?, ?, ?, ?, 1, ?)`,
			key, name, pyJSON(units), unit, calDays, ts); err != nil {
			return err
		}
	}
	return nil
}

// seedFarmSettings は圃場設定の初期値を1行投入する（冪等）。
func (s *Store) seedFarmSettings(ctx context.Context, tx *sql.Tx) error {
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM farm_settings").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO farm_settings
			(profile, farm_name, area_text, planted_at, farm_note, default_crop,
			 interval_minutes, units, map_rows, map_cols, updated_at)
		VALUES ('default', ?, '', NULL, '', ?, ?, '°C / %', 3, 4, ?)`,
		config.FarmName,
		config.DefaultCrop,
		config.DefaultIntervalMinutes,
		nowMS())
	return err
}

// seedCropProfiles は組み込み3作物を投入する（冪等・既存行は上書きしない）。
func (s *Store) seedCropProfiles(ctx context.Context, tx *sql.Tx) error {
	ts := nowMS()
	for order, key := range config.CropOrder {
		profile := config.CropProfiles[key]
		ranges := map[string][]float64{}
		for name, pair := range profile.Ranges {
			ranges[name] = []float64{pair[0], pair[1]}
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO crop_profiles
				(crop, label, required_json, recommended_json, ranges_json,
				 builtin, sort_order, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?)`,
			key, profile.Label, pyJSON(profile.Required), pyJSON(profile.Recommended),
			pyJSON(ranges), order, ts, ts); err != nil {
			return err
		}
	}
	return nil
}

// seedAlertSettings はしきい値の初期値を1行投入する（冪等）。
func (s *Store) seedAlertSettings(ctx context.Context, tx *sql.Tx) error {
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM alert_settings").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	// 既定値は quality.DefaultThresholds を単一の正とする（二重管理しない）
	defaults := quality.DefaultThresholds()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO alert_settings
			(profile, moist_margin_pct, ec_out_low_factor, ec_out_high_factor, ph_out_margin,
			 battery_low_warn_pct, battery_low_crit_pct, offline_interval_factor, offline_min_minutes,
			 updated_at)
		VALUES ('default', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		defaults.MoistMarginPct, defaults.ECOutLowFactor, defaults.ECOutHighFactor,
		defaults.PHOutMargin, defaults.BatteryLowWarnPct, defaults.BatteryLowCritPct,
		defaults.OfflineIntervalFact, defaults.OfflineMinMinutes, nowMS())
	return err
}

// seedDevices は devices が空のときだけ12台を投入する（冪等）。
//
// Windows 配布版は TANOKAMI_SEED_DEMO=0 でこの処理を呼ばない。
func (s *Store) seedDevices(ctx context.Context, tx *sql.Tx) error {
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM devices").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	ts := nowMS()
	for _, display := range config.FieldNoteOrder {
		note := config.FieldNotes[display]
		deviceID := "soil-" + display
		calMS := ts - int64(note.CalDaysAgo)*86_400_000
		calDate := dateText(calMS)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO devices
				(device_id, display_id, bed, block, crop, depth_cm, note,
				 calibrated_at, ph_calibrated_at, interval_minutes, registered_at, active)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
			deviceID, display, note.Bed, note.Block, note.Crop, note.Depth, note.Text,
			calDate, calDate, config.DefaultIntervalMinutes, ts); err != nil {
			return err
		}
	}
	// Only seed the devices just inserted. An existing empty configuration is intentional.
	devices, err := queryRowsTx(ctx, tx, "SELECT * FROM devices")
	if err != nil {
		return err
	}
	for _, device := range devices {
		display := strVal(device, "display_id")
		sensors, ok := config.NodeSensors[display]
		if !ok {
			continue
		}
		calDate := strVal(device, "calibrated_at")
		if calDate == "" {
			calDate = dateText(ts)
		}
		depth := ""
		if d, ok := intOf(device["depth_cm"]); ok && d != 0 {
			depth = fmt.Sprintf("%d cm", d)
		}
		for _, sensorType := range sensors {
			if sensorType == "co2" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT OR IGNORE INTO sensor_parts
					(device_id, sensor_type, depth, calibrated_at, note, installed_at, updated_at)
				VALUES (?, ?, ?, ?, '', ?, ?)`,
				strVal(device, "device_id"), sensorType, nilIfEmpty(depth), calDate, ts, ts); err != nil {
				return err
			}
		}
	}
	return nil
}

// queryRowsTx はトランザクション内で SELECT して []Row を返す。
func queryRowsTx(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]Row, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, 16)
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(Row, len(cols))
		for i, name := range cols {
			row[name] = normalizeValue(values[i])
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// hasSchema は必須テーブルがあるかを返す（起動時の判定用）。
func (s *Store) hasSchema(ctx context.Context) (bool, error) {
	rows, err := s.queryRows(ctx,
		"SELECT name FROM sqlite_master WHERE type='table' AND name = 'devices'")
	if err != nil {
		return false, err
	}
	return len(rows) > 0, nil
}

// HasSchema は必須テーブルがあるかを返す（起動時の判定用）。
func (s *Store) HasSchema(ctx context.Context) (bool, error) {
	return s.hasSchema(ctx)
}

// getenv は環境変数を読む（テストで差し替えられるようにラップ）。
func getenv(key string) string {
	return os.Getenv(key)
}
