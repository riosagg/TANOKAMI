package store

// 書き込み系クエリ（API_CONTRACT.md §4.1〜§4.8）。
//
// Python 版 db.py と同じ順序・同じ条件で更新する。差分検証（P5）では
// 「操作後の DB 状態」を比較するため、UPDATE の対象列も一致させること。

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// asJSON は DB 保存用の JSON 文字列（Python 版 db.as_json と同じ）。
//
// **区切り文字まで Python に合わせる**（`, ` と `: `）。DB に保存された
// 文字列を差分検証で比較するため。
func asJSON(value any) any {
	if value == nil {
		return nil
	}
	return pyJSON(value)
}

// EnsureDevice は未登録の device_id を仮登録して返す。
//
// interval_minutes は**新規登録時のみ**使う（既存行の設定は書き換えない）。
func (s *Store) EnsureDevice(ctx context.Context, deviceID, siteID string, intervalMinutes int) (Row, error) {
	display := DisplayIDFor(deviceID)
	row, err := s.GetDevice(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if row != nil {
		return row, nil
	}
	// display_id の衝突（soil-a と a）を避ける
	var existingDisplay string
	err = s.db.QueryRowContext(ctx,
		"SELECT device_id FROM devices WHERE display_id = ?", display).Scan(&existingDisplay)
	if err == nil && existingDisplay != deviceID {
		display = display + "-" + deviceID[:min(4, len(deviceID))]
	} else if err != nil && err != sql.ErrNoRows {
		return nil, err
	}

	note := "未登録の子機（自動登録）"
	if siteID != "" {
		note = "未登録の子機（" + siteID + "）"
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO devices (device_id, display_id, bed, block, crop, depth_cm, note,
		                     calibrated_at, ph_calibrated_at, interval_minutes, registered_at, active)
		VALUES (?, ?, NULL, NULL, NULL, NULL, ?, NULL, NULL, ?, ?, 1)`,
		deviceID, display, note, intervalMinutes, nowMS())
	if err != nil {
		return nil, err
	}
	return s.GetDevice(ctx, deviceID)
}

// DisplayIDFor は device_id -> 表示ID。
func DisplayIDFor(deviceID string) string {
	if strings.HasPrefix(deviceID, "soil-") {
		return deviceID[len("soil-"):]
	}
	return deviceID
}

// UpdateDevice は許可された列だけを更新して最新行を返す。
func (s *Store) UpdateDevice(ctx context.Context, deviceID string, fields Row) (Row, error) {
	allowed := []string{
		"bed", "block", "crop", "depth_cm", "note", "calibrated_at",
		"ph_calibrated_at", "interval_minutes", "active",
	}
	assignments := make([]string, 0, len(allowed))
	args := make([]any, 0, len(allowed)+1)
	for _, key := range allowed {
		value, ok := fields[key]
		if !ok || value == nil {
			continue
		}
		assignments = append(assignments, key+" = ?")
		args = append(args, value)
	}
	if len(assignments) == 0 {
		return s.GetDevice(ctx, deviceID)
	}
	args = append(args, deviceID)
	query := "UPDATE devices SET " + strings.Join(assignments, ", ") + " WHERE device_id = ?"
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return nil, err
	}
	return s.GetDevice(ctx, deviceID)
}

// SetDevicesInterval は稼働中の全子機の更新間隔を一括変更する。
func (s *Store) SetDevicesInterval(ctx context.Context, intervalMinutes int) (map[string]any, error) {
	rows, err := s.queryRows(ctx,
		"SELECT device_id, interval_minutes FROM devices WHERE active = 1 ORDER BY display_id")
	if err != nil {
		return nil, err
	}
	changed := make([]string, 0, len(rows))
	for _, row := range rows {
		current, _ := intOf(row["interval_minutes"])
		if int(current) == intervalMinutes {
			continue
		}
		if _, err := s.db.ExecContext(ctx,
			"UPDATE devices SET interval_minutes = ? WHERE device_id = ?",
			intervalMinutes, strVal(row, "device_id")); err != nil {
			return nil, err
		}
		changed = append(changed, strVal(row, "device_id"))
	}
	return map[string]any{"updated": len(changed), "device_ids": changed}, nil
}

// RecordReportedInterval は子機が申告した周期を記録する（案C）。
//
// 同じ値の再申告ではタイムスタンプだけ更新しない（毎回書くと WAL が膨らむ）。
func (s *Store) RecordReportedInterval(ctx context.Context, deviceID string, intervalMinutes int, atMS int64) (Row, error) {
	value := clampInt(intervalMinutes, 1, 1440)
	row, err := s.GetDevice(ctx, deviceID)
	if err != nil || row == nil {
		return nil, err
	}
	current, _ := intOf(row["reported_interval_minutes"])
	hasAt := row["reported_interval_at"] != nil
	switch {
	case int(current) != value:
		_, err = s.db.ExecContext(ctx,
			"UPDATE devices SET reported_interval_minutes = ?, reported_interval_at = ? WHERE device_id = ?",
			value, atMS, deviceID)
	case !hasAt:
		_, err = s.db.ExecContext(ctx,
			"UPDATE devices SET reported_interval_at = ? WHERE device_id = ?", atMS, deviceID)
	}
	if err != nil {
		return nil, err
	}
	return s.GetDevice(ctx, deviceID)
}

// AddSensorPart は搭載センサーを追加・更新する（calibrated_at は新しい方を残す）。
func (s *Store) AddSensorPart(ctx context.Context, deviceID, sensorType string, depth, calibratedAt, note any) (Row, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ts := nowMS()
	result, err := tx.ExecContext(ctx, `
		INSERT INTO sensor_parts
			(device_id, sensor_type, depth, calibrated_at, note, installed_at, updated_at)
		SELECT ?, key, ?, ?, ?, ?, ? FROM sensor_types
		WHERE key = ?
		ON CONFLICT(device_id, sensor_type) DO UPDATE SET
			depth = excluded.depth,
			calibrated_at = CASE
				WHEN sensor_parts.calibrated_at IS NULL THEN excluded.calibrated_at
				WHEN excluded.calibrated_at IS NULL THEN sensor_parts.calibrated_at
				WHEN sensor_parts.calibrated_at < excluded.calibrated_at THEN excluded.calibrated_at
				ELSE sensor_parts.calibrated_at
			END,
			note = excluded.note,
			updated_at = excluded.updated_at`,
		deviceID, depth, calibratedAt, note, ts, ts, sensorType)
	if err != nil {
		return nil, err
	}
	if n, e := result.RowsAffected(); e != nil {
		return nil, e
	} else if n == 0 {
		return nil, ErrTypeUnavailable
	}
	if err = commitConfig(ctx, tx, deviceID); err != nil {
		return nil, err
	}
	rows, err := s.queryRows(ctx,
		"SELECT * FROM sensor_parts WHERE device_id = ? AND sensor_type = ?", deviceID, sensorType)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// RemoveSensorPart は搭載センサーを外す。外せたら true。
func (s *Store) RemoveSensorPart(ctx context.Context, deviceID, sensorType string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx,
		"DELETE FROM sensor_parts WHERE device_id = ? AND sensor_type = ? AND (model_config IS NULL OR model_config GLOB 'r~*')", deviceID, sensorType)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected == 0 {
		return false, err
	}
	if err = commitConfig(ctx, tx, deviceID); err != nil {
		return false, err
	}
	return true, nil
}

var ErrTypeReserved = fmt.Errorf("measurement key in use or previously recorded")
var ErrTypeUnavailable = fmt.Errorf("measurement definition no longer exists")

// These records can outlive their measurement definition on older receivers.
// Even a NULL reading, an empty source tag or an old calibration reserves the ID.
const typeReferences = `
 SELECT sensor_type AS id FROM sensor_reading_values
 UNION ALL SELECT j.key FROM sensor_configs c, json_each(c.roster_json) j
 UNION ALL SELECT j.value FROM calibrations c, json_each(c.types_json) j
 UNION ALL SELECT metric_key FROM register_maps
 UNION ALL SELECT sensor_type FROM sensor_parts`

func (s *Store) AddSensorType(ctx context.Context, key, name string, units []string, unit string, calDays int, builtin bool) (Row, error) {
	// Never upsert. In particular, a stale form must not relabel an old series.
	rows, err := s.queryRows(ctx, `INSERT INTO sensor_types (key,name,units_json,unit,cal_days,builtin,created_at)
		SELECT ?,?,?,?,?,?,? WHERE NOT EXISTS (SELECT 1 FROM (`+typeReferences+`) WHERE id=?)
		ON CONFLICT(key) DO NOTHING RETURNING *`,
		key, name, asJSON(units), unit, calDays, boolToInt(builtin), nowMS(), key)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrTypeReserved
	}
	return rows[0], nil
}

// RemoveSensorType は独自種別のみ削除する（組み込みは消さない）。
func (s *Store) RemoveSensorType(ctx context.Context, key string) (bool, error) {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM sensor_types WHERE key = ? AND builtin = 0
          AND NOT EXISTS (SELECT 1 FROM (`+typeReferences+`) WHERE id=?)`, key, key)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected > 0, err
}

// SensorTypeInUse は種別が子機に搭載されているか。
func (s *Store) SensorTypeInUse(ctx context.Context, key string) (bool, error) {
	rows, err := s.queryRows(ctx,
		"SELECT 1 AS found FROM sensor_parts WHERE sensor_type = ? LIMIT 1", key)
	return len(rows) > 0, err
}

// AddCalibration は校正を1件記録する（追記のみ）。
//
// あわせて対象センサーの calibrated_at と devices の代表校正日を更新する
// （品質フラグ・校正期限アラートの判定基準になる）。
// **過去の日付を後から追記しても最終校正日は新しい方を残す。**
func (s *Store) AddCalibration(ctx context.Context, deviceID, performedAt string, types []string, performedBy, note any) (Row, error) {
	ts := nowMS()
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO calibrations (device_id, performed_at, types_json, performed_by, note, recorded_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		deviceID, performedAt, asJSON(types), performedBy, note, ts)
	if err != nil {
		return nil, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}
	// 搭載センサーごとの校正日（新しい方だけ残す）
	for _, sensorType := range types {
		if _, err := s.db.ExecContext(ctx, `
			UPDATE sensor_parts
			   SET calibrated_at = CASE
			           WHEN calibrated_at IS NULL OR calibrated_at < ? THEN ?
			           ELSE calibrated_at
			       END,
			       updated_at = ?
			 WHERE device_id = ? AND sensor_type = ?`,
			performedAt, performedAt, ts, deviceID, sensorType); err != nil {
			return nil, err
		}
	}
	// 機器の代表校正日（pH は専用列）
	rows, err := s.queryRows(ctx, "SELECT * FROM devices WHERE device_id = ?", deviceID)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		row := rows[0]
		updates := []string{}
		args := []any{}
		if current := strVal(row, "calibrated_at"); current == "" || current < performedAt {
			updates = append(updates, "calibrated_at = ?")
			args = append(args, performedAt)
		}
		if containsStr(types, "ph") {
			if current := strVal(row, "ph_calibrated_at"); current == "" || current < performedAt {
				updates = append(updates, "ph_calibrated_at = ?")
				args = append(args, performedAt)
			}
		}
		if len(updates) > 0 {
			args = append(args, deviceID)
			query := "UPDATE devices SET " + strings.Join(updates, ", ") + " WHERE device_id = ?"
			if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
				return nil, err
			}
		}
	}
	rows, err = s.queryRows(ctx, "SELECT * FROM calibrations WHERE id = ?", id)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// containsStr はスライスに含まれるか。
func containsStr(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// InsertReadings はまとめて保存する。重複（device_id, boot_id, sequence）は nil。
//
// 1トランザクションで処理する（バックフィル時に数千件を送るため）。
func (s *Store) InsertReadings(ctx context.Context, records []Row) ([]any, error) {
	if len(records) == 0 {
		return []any{}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	placeholders := make([]string, len(readingColumns))
	for i := range placeholders {
		placeholders[i] = "?"
	}
	query := "INSERT INTO readings (" + strings.Join(readingColumns, ", ") + ") VALUES (" +
		strings.Join(placeholders, ", ") + ")"

	ids := make([]any, 0, len(records))
	for _, record := range records {
		args := make([]any, len(readingColumns))
		for i, column := range readingColumns {
			args[i] = record[column]
		}
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			if isUniqueViolation(err) {
				ids = append(ids, nil)
				continue
			}
			return nil, err
		}
		id, err := result.LastInsertId()
		if err != nil {
			return nil, err
		}
		extra, _ := record["sensor_values"].(map[string]*float64)
		tags, _ := record["model_tags"].(map[string]string)
		for key, value := range extra {
			// Check the key again under the write lock in case a stale request
			// raced with deletion of a never-used custom definition.
			res, err := tx.ExecContext(ctx, `INSERT INTO sensor_reading_values
                (reading_id,device_id,sensor_type,measured_at,value,model_config)
                SELECT ?,?,key,?,?,? FROM sensor_types WHERE key=?`,
				id, record["device_id"], record["measured_at"], value, tags[key], key)
			if err != nil {
				return nil, err
			}
			if n, err := res.RowsAffected(); err != nil {
				return nil, err
			} else if n == 0 {
				return nil, ErrTypeUnavailable
			}
		}
		ids = append(ids, id)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}

// readingColumns は readings の挿入列（Python 版 READING_COLUMNS と同じ順序）。
var readingColumns = []string{
	"device_id", "site_id", "sensor_id", "boot_id", "sequence", "schema_version",
	"measured_at", "received_at", "time_source",
	"soil_temperature_c", "soil_moisture_pct", "soil_ec_us_cm", "soil_ph",
	"nitrogen_est_mg_kg", "phosphorus_est_mg_kg", "potassium_est_mg_kg", "salt_est_raw",
	"sensor_ok", "errors_json", "quality_json",
	"wifi_rssi_dbm", "battery_mv", "battery_pct", "firmware_version",
}

// OpenAlert は未解決のアラート（同じ種別）を返す。
func (s *Store) OpenAlert(ctx context.Context, deviceID, typeKey string) (Row, error) {
	rows, err := s.queryRows(ctx,
		"SELECT * FROM alerts WHERE device_id = ? AND type = ? AND state != 'resolved' "+
			"ORDER BY id DESC LIMIT 1", deviceID, typeKey)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// CreateAlert はアラートを作成する。
//
// **alert_events にも履歴を1行残す**（Python 版と同じ）。
// これを忘れると「アラートの状態遷移履歴」が欠ける（P5 で実際に踏んだ）。
func (s *Store) CreateAlert(ctx context.Context, record Row) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	result, err := tx.ExecContext(ctx, `
		INSERT INTO alerts (device_id, type, severity, title, detail, state,
		                    detected_at, updated_at, acknowledged_at, resolved_at, note, auto_resolved)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, NULL, 0)`,
		record["device_id"], record["type"], record["severity"], record["title"],
		record["detail"], record["state"], record["detected_at"], record["updated_at"])
	if err != nil {
		return err
	}
	alertID, err := result.LastInsertId()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO alert_events (alert_id, at, state, note) VALUES (?, ?, ?, ?)",
		alertID, record["detected_at"], "unconfirmed", "アラートを検知。"); err != nil {
		return err
	}
	return tx.Commit()
}

// RefreshAlert は重要度と説明を更新する。
func (s *Store) RefreshAlert(ctx context.Context, alertID int64, severity, detail string) error {
	_, err := s.db.ExecContext(ctx,
		"UPDATE alerts SET severity = ?, detail = ?, updated_at = ? WHERE id = ?",
		severity, detail, nowMS(), alertID)
	return err
}

// ResolveAlert はアラートを解決済みにする（alert_events にも記録する）。
func (s *Store) ResolveAlert(ctx context.Context, alertID int64, detail string, auto bool) error {
	ts := nowMS()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE alerts SET state = 'resolved', resolved_at = ?, updated_at = ?, "+
			"detail = COALESCE(?, detail), auto_resolved = ? WHERE id = ?",
		ts, ts, nilIfEmpty(detail), boolToInt(auto), alertID); err != nil {
		return err
	}
	note := "解決済みに更新。"
	if auto {
		note = "条件が解消したため自動復旧。"
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO alert_events (alert_id, at, state, note) VALUES (?, ?, 'resolved', ?)",
		alertID, ts, note); err != nil {
		return err
	}
	return tx.Commit()
}

// SetAlertState はアラートの状態を変更する（ack）。存在しなければ nil。
//
// Python 版と同じ規則:
//   - `holding` / `resolved` にしたとき、未確認なら acknowledged_at を入れる
//   - `resolved` のとき resolved_at を入れる（既にあれば残す）
//   - **resolved 以外に戻したときは resolved_at を消す**
//   - alert_events に1行残す
func (s *Store) SetAlertState(ctx context.Context, alertID int64, state string, note any) (Row, error) {
	ts := nowMS()
	rows, err := s.queryRows(ctx, "SELECT * FROM alerts WHERE id = ?", alertID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	current := rows[0]
	acknowledged := current["acknowledged_at"]
	if (state == "holding" || state == "resolved") && acknowledged == nil {
		acknowledged = ts
	}
	var resolvedAt any
	if state == "resolved" {
		if current["resolved_at"] != nil {
			resolvedAt = current["resolved_at"]
		} else {
			resolvedAt = ts
		}
	}

	noteText := "手動更新。"
	if note != nil {
		if text, ok := note.(string); ok && text != "" {
			noteText = text
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE alerts SET state = ?, acknowledged_at = ?, resolved_at = ?, updated_at = ?, "+
			"note = COALESCE(?, note), auto_resolved = 0 WHERE id = ?",
		state, acknowledged, resolvedAt, ts, note, alertID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO alert_events (alert_id, at, state, note) VALUES (?, ?, ?, ?)",
		alertID, ts, state, noteText); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	rows, err = s.queryRows(ctx, "SELECT * FROM alerts WHERE id = ?", alertID)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// GetFarmSettings は圃場設定の行を返す（無ければ nil）。
func (s *Store) GetFarmSettings(ctx context.Context) (Row, error) {
	rows, err := s.queryRows(ctx, "SELECT * FROM farm_settings LIMIT 1")
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// SaveFarmSettings は圃場設定を保存する（マージ更新）。
func (s *Store) SaveFarmSettings(ctx context.Context, fields Row) (Row, error) {
	current, err := s.GetFarmSettings(ctx)
	if err != nil {
		return nil, err
	}
	keys := []string{
		"farm_name", "area_text", "planted_at", "farm_note", "default_crop",
		"interval_minutes", "units", "map_rows", "map_cols",
	}
	merged := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := fields[key]; ok {
			merged[key] = value
		} else if current != nil {
			merged[key] = current[key]
		} else {
			merged[key] = nil
		}
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO farm_settings
			(profile, farm_name, area_text, planted_at, farm_note, default_crop,
			 interval_minutes, units, map_rows, map_cols, updated_at)
		VALUES ('default', :farm_name, :area_text, :planted_at, :farm_note, :default_crop,
		        :interval_minutes, :units, :map_rows, :map_cols, :updated_at)
		ON CONFLICT(profile) DO UPDATE SET
			farm_name = excluded.farm_name, area_text = excluded.area_text,
			planted_at = excluded.planted_at, farm_note = excluded.farm_note,
			default_crop = excluded.default_crop, interval_minutes = excluded.interval_minutes,
			units = excluded.units, map_rows = excluded.map_rows, map_cols = excluded.map_cols,
			updated_at = excluded.updated_at`,
		sql.Named("farm_name", merged["farm_name"]),
		sql.Named("area_text", merged["area_text"]),
		sql.Named("planted_at", merged["planted_at"]),
		sql.Named("farm_note", merged["farm_note"]),
		sql.Named("default_crop", merged["default_crop"]),
		sql.Named("interval_minutes", merged["interval_minutes"]),
		sql.Named("units", merged["units"]),
		sql.Named("map_rows", merged["map_rows"]),
		sql.Named("map_cols", merged["map_cols"]),
		sql.Named("updated_at", nowMS()))
	if err != nil {
		return nil, err
	}
	return s.GetFarmSettings(ctx)
}

// SaveCropProfile は作物プロファイルを保存する（新規は末尾に追加）。
func (s *Store) SaveCropProfile(ctx context.Context, crop, label string, required, recommended []string, ranges map[string][2]float64, builtin bool) (Row, error) {
	ts := nowMS()
	rangesJSON := map[string][]float64{}
	for key, pair := range ranges {
		rangesJSON[key] = []float64{pair[0], pair[1]}
	}
	existing, err := s.GetCropProfile(ctx, crop)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		_, err = s.db.ExecContext(ctx, `
			UPDATE crop_profiles SET label = ?, required_json = ?, recommended_json = ?,
			       ranges_json = ?, updated_at = ?
			 WHERE crop = ?`,
			label, asJSON(required), asJSON(recommended), asJSON(rangesJSON), ts, crop)
		if err != nil {
			return nil, err
		}
	} else {
		var order int64
		_ = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM crop_profiles").Scan(&order)
		_, err = s.db.ExecContext(ctx, `
			INSERT INTO crop_profiles
				(crop, label, required_json, recommended_json, ranges_json, builtin, sort_order, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			crop, label, asJSON(required), asJSON(recommended), asJSON(rangesJSON),
			boolToInt(builtin), order, ts, ts)
		if err != nil {
			return nil, err
		}
	}
	return s.GetCropProfile(ctx, crop)
}

// GetCropProfile は作物プロファイルを返す（無ければ nil）。
func (s *Store) GetCropProfile(ctx context.Context, crop string) (Row, error) {
	rows, err := s.queryRows(ctx, "SELECT * FROM crop_profiles WHERE crop = ?", crop)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// DeleteCropProfile は組み込み以外を削除する。
func (s *Store) DeleteCropProfile(ctx context.Context, crop string) (bool, error) {
	result, err := s.db.ExecContext(ctx,
		"DELETE FROM crop_profiles WHERE crop = ? AND builtin = 0", crop)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected > 0, err
}

// CropInUse は作物が稼働中の子機に割り当てられているか。
func (s *Store) CropInUse(ctx context.Context, crop string) (bool, error) {
	rows, err := s.queryRows(ctx,
		"SELECT 1 AS found FROM devices WHERE crop = ? AND active = 1 LIMIT 1", crop)
	return len(rows) > 0, err
}

// GetAlertSettings はしきい値の行を返す（無ければ nil）。
func (s *Store) GetAlertSettings(ctx context.Context) (Row, error) {
	rows, err := s.queryRows(ctx, "SELECT * FROM alert_settings LIMIT 1")
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// SaveAlertSettings はしきい値を保存する（マージ更新）。
func (s *Store) SaveAlertSettings(ctx context.Context, fields Row) (Row, error) {
	current, err := s.GetAlertSettings(ctx)
	if err != nil {
		return nil, err
	}
	keys := []string{
		"moist_margin_pct", "ec_out_low_factor", "ec_out_high_factor", "ph_out_margin",
		"battery_low_warn_pct", "battery_low_crit_pct",
		"offline_interval_factor", "offline_min_minutes",
	}
	merged := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := fields[key]; ok {
			merged[key] = value
		} else if current != nil {
			merged[key] = current[key]
		} else {
			merged[key] = nil
		}
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO alert_settings
			(profile, moist_margin_pct, ec_out_low_factor, ec_out_high_factor, ph_out_margin,
			 battery_low_warn_pct, battery_low_crit_pct, offline_interval_factor, offline_min_minutes,
			 updated_at)
		VALUES ('default', :moist_margin_pct, :ec_out_low_factor, :ec_out_high_factor, :ph_out_margin,
		        :battery_low_warn_pct, :battery_low_crit_pct, :offline_interval_factor, :offline_min_minutes,
		        :updated_at)
		ON CONFLICT(profile) DO UPDATE SET
			moist_margin_pct = excluded.moist_margin_pct,
			ec_out_low_factor = excluded.ec_out_low_factor,
			ec_out_high_factor = excluded.ec_out_high_factor,
			ph_out_margin = excluded.ph_out_margin,
			battery_low_warn_pct = excluded.battery_low_warn_pct,
			battery_low_crit_pct = excluded.battery_low_crit_pct,
			offline_interval_factor = excluded.offline_interval_factor,
			offline_min_minutes = excluded.offline_min_minutes,
			updated_at = excluded.updated_at`,
		sql.Named("moist_margin_pct", merged["moist_margin_pct"]),
		sql.Named("ec_out_low_factor", merged["ec_out_low_factor"]),
		sql.Named("ec_out_high_factor", merged["ec_out_high_factor"]),
		sql.Named("ph_out_margin", merged["ph_out_margin"]),
		sql.Named("battery_low_warn_pct", merged["battery_low_warn_pct"]),
		sql.Named("battery_low_crit_pct", merged["battery_low_crit_pct"]),
		sql.Named("offline_interval_factor", merged["offline_interval_factor"]),
		sql.Named("offline_min_minutes", merged["offline_min_minutes"]),
		sql.Named("updated_at", nowMS()))
	if err != nil {
		return nil, err
	}
	return s.GetAlertSettings(ctx)
}

// SaveDevice は devices の全列を上書きする（再登録・復帰用）。
func (s *Store) SaveDevice(ctx context.Context, fields Row) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO devices (device_id, display_id, bed, block, crop, depth_cm, note,
		                     calibrated_at, ph_calibrated_at, interval_minutes, registered_at, active)
		VALUES (:device_id, :display_id, :bed, :block, :crop, :depth_cm, :note,
		        :calibrated_at, :ph_calibrated_at, :interval_minutes, :registered_at, 1)
		ON CONFLICT(device_id) DO UPDATE SET
			display_id = excluded.display_id, bed = excluded.bed, block = excluded.block,
			crop = excluded.crop, depth_cm = excluded.depth_cm, note = excluded.note,
			calibrated_at = excluded.calibrated_at, ph_calibrated_at = excluded.ph_calibrated_at,
			interval_minutes = excluded.interval_minutes, registered_at = excluded.registered_at,
			active = 1`,
		sql.Named("device_id", fields["device_id"]),
		sql.Named("display_id", fields["display_id"]),
		sql.Named("bed", fields["bed"]),
		sql.Named("block", fields["block"]),
		sql.Named("crop", fields["crop"]),
		sql.Named("depth_cm", fields["depth_cm"]),
		sql.Named("note", fields["note"]),
		sql.Named("calibrated_at", fields["calibrated_at"]),
		sql.Named("ph_calibrated_at", fields["ph_calibrated_at"]),
		sql.Named("interval_minutes", fields["interval_minutes"]),
		sql.Named("registered_at", fields["registered_at"]))
	return err
}

// --- 小道具 ---

func nowMS() int64 {
	return nowMSFunc()
}

// nowMSFunc はテストで時刻を固定できるようにする。
var nowMSFunc = func() int64 {
	return timeNowMillis()
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func nilIfEmpty(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func clampInt(v, low, high int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

// isUniqueViolation は重複キー違反かを判定する（modernc.org/sqlite 用）。
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return strings.Contains(text, "UNIQUE constraint failed") ||
		strings.Contains(text, "constraint failed")
}

// intOf / strVal は store パッケージ内の共通ヘルパ。
func intOf(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case float64:
		return int64(n), true
	}
	return 0, false
}

func strVal(row Row, key string) string {
	if row == nil {
		return ""
	}
	if s, ok := row[key].(string); ok {
		return s
	}
	return ""
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var _ = fmt.Sprintf
