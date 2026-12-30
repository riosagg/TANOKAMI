package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"tanokami/internal/quality"
)

// Row は DB の1行を列名 -> 値で表す。
//
// Python 版の `dict(sqlite3.Row)` と同じ表現にするため、
// map で返して画面・応答の組み立てを Python と揃える。
// 値は int64 / float64 / string / nil のいずれかになる。
type Row = map[string]any

// queryRows は SELECT の結果を []Row で返す。
func (s *Store) queryRows(ctx context.Context, query string, args ...any) ([]Row, error) {
	out := make([]Row, 0, 16)
	err := s.visitRows(ctx, func(row Row) error { out = append(out, row); return nil }, query, args...)
	return out, err
}

func (s *Store) visitRows(ctx context.Context, visit func(Row) error, query string, args ...any) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("クエリに失敗しました: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		row := make(Row, len(cols))
		for i, name := range cols {
			row[name] = normalizeValue(values[i])
		}
		if err := visit(row); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return nil
}

// normalizeValue はドライバの返す値を JSON に載せられる型へ揃える。
func normalizeValue(v any) any {
	switch value := v.(type) {
	case nil:
		return nil
	case int64:
		return value
	case float64:
		return value
	case string:
		return value
	case []byte:
		// **[]byte は string に変換しない**。埋め込みベクトル（float32 の生バイト）が
		// 文字列になると、以降の類似度計算で型アサーションに失敗し、
		// 「参照資料が 0 件」になる（P4 で実際に踏んだ）。
		return value
	case bool:
		if value {
			return int64(1)
		}
		return int64(0)
	default:
		return fmt.Sprint(v)
	}
}

// QueryRows は queryRows の公開版（テスト・他パッケージから使う）。
func (s *Store) QueryRows(ctx context.Context, query string, args ...any) ([]Row, error) {
	return s.queryRows(ctx, query, args...)
}

// ListDevices は子機を display_id 昇順で返す（契約 §4.2）。
func (s *Store) ListDevices(ctx context.Context) ([]Row, error) {
	return s.queryRows(ctx,
		"SELECT * FROM devices WHERE active = 1 ORDER BY display_id ASC")
}

// GetDevice は device_id で子機を引く（active に関係なく返す）。
func (s *Store) GetDevice(ctx context.Context, deviceID string) (Row, error) {
	rows, err := s.queryRows(ctx, "SELECT * FROM devices WHERE device_id = ?", deviceID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[0], nil
}

// DisplayToDeviceID は表示ID（node-01）から device_id（soil-node-01）を作る。
//
// Python 版 config.device_id_from_display と同じ規則:
//   - `soil-` で始まるものはそのまま
//   - `node-NN` は `soil-node-NN`
//   - その他は `soil-` を前置
func DisplayToDeviceID(display string) string {
	display = strings.TrimSpace(display)
	if display == "" {
		return ""
	}
	if strings.HasPrefix(display, "soil-") {
		return display
	}
	return "soil-" + display
}

// SensorParts は device_id -> 搭載センサー配列を返す。deviceID が空なら全機器。
func (s *Store) SensorParts(ctx context.Context, deviceID string) (map[string][]Row, error) {
	query := "SELECT * FROM sensor_parts ORDER BY device_id ASC, installed_at ASC, sensor_type ASC"
	var args []any
	if deviceID != "" {
		query = "SELECT * FROM sensor_parts WHERE device_id = ? " +
			"ORDER BY installed_at ASC, sensor_type ASC"
		args = append(args, deviceID)
	}
	rows, err := s.queryRows(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]Row, len(rows))
	for _, row := range rows {
		id, _ := row["device_id"].(string)
		out[id] = append(out[id], row)
	}
	return out, nil
}

// SensorPartsFor は1台分の搭載センサー。
func (s *Store) SensorPartsFor(ctx context.Context, deviceID string) ([]Row, error) {
	all, err := s.SensorParts(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	return all[deviceID], nil
}

// ListSensorTypes は種別カタログ（組み込み優先・作成順）。
func (s *Store) ListSensorTypes(ctx context.Context) ([]Row, error) {
	return s.queryRows(ctx,
		"SELECT * FROM sensor_types ORDER BY builtin DESC, created_at ASC, key ASC")
}

// ListCalibrations は校正履歴を新しい順に返す。deviceID が空なら全機器。
func (s *Store) ListCalibrations(ctx context.Context, deviceID string, limit int) ([]Row, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	if deviceID != "" {
		return s.queryRows(ctx,
			"SELECT * FROM calibrations WHERE device_id = ? "+
				"ORDER BY performed_at DESC, id DESC LIMIT ?", deviceID, limit)
	}
	return s.queryRows(ctx,
		"SELECT * FROM calibrations ORDER BY performed_at DESC, id DESC LIMIT ?", limit)
}

// LatestReadings は機器ごとの最終通常レコードを返す。schema_version=2 は履歴専用。
//
// 全機器を対象にするときは Python 版と同じく MAX(id) の JOIN を使う（1クエリ）。
func (s *Store) LatestReadings(ctx context.Context, deviceIDs []string) (map[string]Row, error) {
	device := ""
	if len(deviceIDs) == 1 {
		device = deviceIDs[0]
	}
	masks, err := s.sensorTimelines(ctx, device)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Row, len(deviceIDs))
	if len(deviceIDs) == 0 {
		rows, err := s.queryRows(ctx, `
			SELECT r.* FROM readings r
			JOIN (SELECT device_id, MAX(id) AS max_id FROM readings WHERE COALESCE(schema_version,1)<>2 GROUP BY device_id) t
			  ON r.id = t.max_id`)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			id, _ := row["device_id"].(string)
			masks[id].applyLatest(row)
			out[id] = row
		}
		return out, nil
	}
	for _, id := range deviceIDs {
		rows, err := s.queryRows(ctx,
			"SELECT * FROM readings WHERE device_id = ? AND COALESCE(schema_version,1)<>2 ORDER BY id DESC LIMIT 1", id)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			masks[id].applyLatest(rows[0])
			out[id] = rows[0]
		}
	}
	return out, nil
}

// RecentReadings は生レコードを新しい順に返す。
func (s *Store) RecentReadings(ctx context.Context, deviceID string, limit int) ([]Row, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	masks, err := s.sensorTimelines(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	var rows []Row
	if deviceID != "" {
		rows, err = s.queryRows(ctx, "SELECT * FROM readings WHERE device_id = ? ORDER BY id DESC LIMIT ?", deviceID, limit)
	} else {
		rows, err = s.queryRows(ctx, "SELECT * FROM readings ORDER BY id DESC LIMIT ?", limit)
	}
	for _, r := range rows {
		masks[strVal(r, "device_id")].apply(r)
	}
	return rows, err
}

// Keep each observation on one row, even for a device with multiple outputs.
// The primary key starts with reading_id. Never join by time alone (replays).
const extendedReadingColumns = `readings.*, (
 SELECT json_group_object(sensor_type, value)
 FROM sensor_reading_values v WHERE v.reading_id = readings.id
) AS extra_json`

func expandReading(row Row) error {
	raw, _ := row["extra_json"].(string)
	if raw == "" || raw == "{}" {
		return nil
	}
	var values map[string]*float64
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return err
	}
	for key, v := range values {
		if v != nil {
			row["sensor:"+key] = *v
		}
	}
	return nil
}

// VisitReadingsBetween processes the ordered SQLite cursor without retaining the period in memory.
func (s *Store) VisitReadingsBetween(ctx context.Context, startMS, endMS int64, deviceID string, visit func(Row) error) error {
	return s.VisitMeasurements(ctx, startMS, endMS, deviceID, false, visit)
}

func (s *Store) VisitMeasurements(ctx context.Context, startMS, endMS int64, deviceID string, extended bool, visit func(Row) error) error {
	masks, err := s.sensorTimelines(ctx, deviceID)
	if err != nil {
		return err
	}
	columns := "*"
	if extended {
		columns = extendedReadingColumns
	}
	next := visit
	visit = func(row Row) error {
		if extended {
			if err := expandReading(row); err != nil {
				return err
			}
		}
		masks[strVal(row, "device_id")].apply(row)
		return next(row)
	}
	query := "SELECT " + columns + " FROM readings WHERE measured_at >= ? AND measured_at < ?"
	args := []any{startMS, endMS}
	if deviceID != "" {
		query += " AND device_id = ?"
		args = append(args, deviceID)
	}
	return s.visitRows(ctx, visit, query+" ORDER BY measured_at ASC", args...)
}

// VisitReadingPages releases SQLite between CSV writes. The upper ID excludes new arrivals.
func (s *Store) VisitReadingPages(ctx context.Context, start, end int64, device string, visit func(Row) error) error {
	return s.VisitMeasurementPages(ctx, start, end, device, false, visit)
}

func (s *Store) VisitMeasurementPages(ctx context.Context, start, end int64, device string, extended bool, visit func(Row) error) error {
	masks, err := s.sensorTimelines(ctx, device)
	if err != nil {
		return err
	}
	columns := "*"
	if extended {
		columns = extendedReadingColumns
	}
	var upper int64
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(id),0) FROM readings").Scan(&upper); err != nil {
		return err
	}
	at, id := start, int64(-1)
	const pageSize = 128
	for {
		query := "SELECT " + columns + " FROM readings WHERE (measured_at,id) > (?,?) AND measured_at < ? AND id <= ?"
		args := []any{at, id, end, upper}
		if device != "" {
			query += " AND device_id=?"
			args = append(args, device)
		}
		page, err := s.queryRows(ctx, query+" ORDER BY measured_at,id LIMIT ?", append(args, pageSize)...)
		if err != nil {
			return err
		}
		for _, row := range page {
			if extended {
				if err := expandReading(row); err != nil {
					return err
				}
			}
			masks[strVal(row, "device_id")].apply(row)
			if err := visit(row); err != nil {
				return err
			}
			at, id = intVal(row, "measured_at", 0), intVal(row, "id", 0)
		}
		if len(page) < pageSize {
			return nil
		}
	}
}

// OpenAlertCounts は機器ごとの未解決アラート数を返す。
func (s *Store) OpenAlertCounts(ctx context.Context, deviceIDs []string) (map[string]int, error) {
	ids := make([]any, 0, len(deviceIDs))
	for _, id := range deviceIDs {
		ids = append(ids, id)
	}
	rows, err := s.queryRows(ctx,
		"SELECT device_id, COUNT(*) AS n FROM alerts WHERE state != 'resolved' "+
			"AND device_id IN (SELECT value FROM json_each(?)) GROUP BY device_id",
		jsonArray(deviceIDs))
	if err != nil {
		// json_each が使えない古い SQLite は IN 展開にフォールバック
		return s.openAlertCountsExpanded(ctx, ids)
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		id, _ := row["device_id"].(string)
		if n, ok := row["n"].(int64); ok {
			out[id] = int(n)
		}
	}
	return out, nil
}

func (s *Store) openAlertCountsExpanded(ctx context.Context, ids []any) (map[string]int, error) {
	if len(ids) == 0 {
		return map[string]int{}, nil
	}
	placeholders := make([]string, len(ids))
	for i := range ids {
		placeholders[i] = "?"
	}
	query := "SELECT device_id, COUNT(*) AS n FROM alerts " +
		"WHERE state != 'resolved' AND device_id IN (" + strings.Join(placeholders, ", ") + ") " +
		"GROUP BY device_id"
	rows, err := s.queryRows(ctx, query, ids...)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		id, _ := row["device_id"].(string)
		if n, ok := row["n"].(int64); ok {
			out[id] = int(n)
		}
	}
	return out, nil
}

// jsonArray は string スライスを JSON 配列文字列にする（json_each 用）。
func jsonArray(values []string) string {
	var b strings.Builder
	b.WriteString("[")
	for i, v := range values {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"`)
		b.WriteString(strings.ReplaceAll(v, `"`, `\"`))
		b.WriteString(`"`)
	}
	b.WriteString("]")
	return b.String()
}

// RangeStats は min/max/avg/件数を返す（ノード詳細の 24h サマリ）。
type RangeStats struct {
	Count      int
	MissingPct float64
	Range      map[string]any
}

// RangeStats は計測項目ごとの統計を返す。
func (s *Store) RangeStats(ctx context.Context, deviceID string, startMS, endMS int64) (RangeStats, error) {
	stats := RangeStats{Range: map[string]any{}}

	type aggregate struct {
		n           int
		sum, lo, hi float64
	}
	values := make([]aggregate, len(measurementColumns))
	err := s.VisitReadingsBetween(ctx, startMS, endMS, deviceID, func(row Row) error {
		stats.Count++
		for i, key := range measurementColumns {
			v := quality.Numeric(row[key])
			if v == nil {
				continue
			}
			a := &values[i]
			if a.n == 0 || *v < a.lo {
				a.lo = *v
			}
			if a.n == 0 || *v > a.hi {
				a.hi = *v
			}
			a.sum += *v
			a.n++
		}
		return nil
	})
	if err != nil {
		return stats, err
	}
	for i, key := range measurementColumns {
		a := values[i]
		if a.n == 0 {
			stats.Range[key] = nil
			continue
		}
		stats.Range[key] = map[string]any{"count": a.n, "min": quality.RoundDecimal(a.lo, 3), "max": quality.RoundDecimal(a.hi, 3), "avg": quality.RoundDecimal(a.sum/float64(a.n), 3)}
	}
	total := stats.Count
	if total == 0 {
		stats.MissingPct = 100
		return stats, nil
	}
	// 欠測率は土壌水分の件数を基準にする（Python 版と同じ）
	var moistureCount int64
	if entry, ok := stats.Range["soil_moisture_pct"].(map[string]any); ok {
		if c, ok := entry["count"].(int); ok {
			moistureCount = int64(c)
		}
	}
	stats.MissingPct = quality.RoundDecimal((1-float64(moistureCount)/float64(total))*100, 1)
	return stats, nil
}

// measurementColumns は readings テーブルの計測値カラム（config と同じ並び）。
var measurementColumns = []string{
	"soil_temperature_c",
	"soil_moisture_pct",
	"soil_ec_us_cm",
	"soil_ph",
	"nitrogen_est_mg_kg",
	"phosphorus_est_mg_kg",
	"potassium_est_mg_kg",
	"salt_est_raw",
}
