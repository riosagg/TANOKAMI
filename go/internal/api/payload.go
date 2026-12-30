package api

// payload は Python 版 main.py の応答組み立て関数を移植したもの。
//
// **キー名・値の型・丸め・並び順を Python 版と一致させること**。
// 差分検証（MIGRATION_GO.md P5）で1バイトでも違えば落ちる。

import (
	"context"
	"encoding/json"
	"fmt"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

// rowValues は readings の1行から計測値だけを取り出す（欠測は nil）。
func rowValues(row store.Row) map[string]any {
	out := make(map[string]any, len(config.Measurements))
	for _, m := range config.Measurements {
		if row == nil {
			out[m.Key] = nil
			continue
		}
		out[m.Key] = row[m.Key]
	}
	return out
}

// numPtr は Row の値を *float64 にする。
func numPtr(row store.Row, key string) *float64 {
	if row == nil {
		return nil
	}
	return quality.Numeric(row[key])
}

// strVal は Row の値を string にする（nil は空文字）。
func strVal(row store.Row, key string) string {
	if row == nil {
		return ""
	}
	if s, ok := row[key].(string); ok {
		return s
	}
	return ""
}

// boolVal は Row の 0/1 を bool にする。
func boolVal(row store.Row, key string) bool {
	if row == nil {
		return false
	}
	switch v := row[key].(type) {
	case int64:
		return v != 0
	case bool:
		return v
	}
	return false
}

// intVal は Row の整数値を取り出す。null は def。
func intVal(row store.Row, key string, def int64) int64 {
	if row == nil {
		return def
	}
	switch v := row[key].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	}
	return def
}

// nsInt64 は「値があるか」を bool で返す int64 取り出し（null 区別用）。
func nsInt64(row store.Row, key string) (int64, bool) {
	if row == nil {
		return 0, false
	}
	switch v := row[key].(type) {
	case int64:
		return v, true
	case float64:
		return int64(v), true
	}
	return 0, false
}

// nsFloat は Row の値を any のまま返す（null を保持する）。
func rawVal(row store.Row, key string) any {
	if row == nil {
		return nil
	}
	return row[key]
}

// isoOrNil は epoch ミリ秒を ISO にする。0 は nil（未設定）。
func isoOrNil(ms int64, ok bool) any {
	if !ok || ms == 0 {
		return nil
	}
	return timeutil.ISO(ms)
}

// sensorEntry は搭載センサー1件の応答。
type sensorEntry struct {
	inferred    bool           // A display fallback is not a sensor registration.
	ModelConfig string         `json:"modelConfig,omitempty"`
	Reader      *config.Reader `json:"reader,omitempty"`
	Source      string         `json:"source,omitempty"`
	Type        string         `json:"type"`
	Depth       string         `json:"depth"`
	Cal         string         `json:"cal"`
	Note        string         `json:"note"`
}

// nodePayload は GET /nodes の1台分（Python 版 _node_payload と同じ27キー）。
func (s *Server) nodePayload(ctx context.Context, device, row store.Row, openAlerts int, parts []store.Row) map[string]any {
	// 判定に使う周期は「申告値 > 設定値 > 既定値」（案C）
	interval := effectiveInterval(device)

	lastSeenMS, hasLastSeen := nsInt64(row, "received_at")
	measuredMS, hasMeasured := nsInt64(row, "measured_at")

	threshold := quality.OfflineThresholdMS(float64(interval), s.thresholds(ctx))
	status := "offline"
	if hasLastSeen && s.now()-lastSeenMS <= threshold {
		status = "online"
	}

	flags := map[string]string{}
	if row != nil {
		flags = quality.FlagsFromJSON(row["quality_json"])
	}
	values := rowValues(row)

	// 搭載センサーは DB が正。未投入の機種だけ config で補う。
	var sensors []sensorEntry
	if len(parts) > 0 || boolVal(device, "models_managed") {
		for _, part := range parts {
			typeKey := strVal(part, "sensor_type")
			entry := sensorEntry{Type: typeKey}
			entry.Depth = orDash(strVal(part, "depth"))
			entry.Cal = orDash(strVal(part, "calibrated_at"))
			entry.Note = strVal(part, "note")
			entry.ModelConfig = strVal(part, "model_config")
			if len(entry.ModelConfig) > 2 && entry.ModelConfig[:2] == "r~" {
				if p, e := config.ParseReader(entry.ModelConfig); e == nil {
					entry.Reader = &p
					entry.Source = p.Source()
				}
			}
			sensors = append(sensors, entry)
		}
	} else {
		keys, ok := config.NodeSensors[strVal(device, "display_id")]
		if !ok {
			for _, m := range config.Measurements {
				if values[m.Key] != nil {
					if short, found := config.LongToShort[m.Key]; found {
						keys = append(keys, short)
					}
				}
			}
			if len(keys) == 0 {
				keys = []string{"moist", "temp"}
			}
		}
		for _, key := range keys {
			if key == "co2" {
				continue
			}
			sensors = append(sensors, sensorEntry{
				Type:     key,
				inferred: true,
				Depth:    depthText(device),
				Cal:      calText(device),
				Note:     "",
			})
		}
	}
	if sensors == nil {
		sensors = []sensorEntry{}
	}

	qualityLabel := "未受信"
	if row != nil {
		qualityLabel = quality.NodeQualityLabel(flags)
	}

	crop := strVal(device, "crop")
	if crop == "" {
		crop = config.DefaultCrop
	}

	var reportedInterval any
	if v := device["reported_interval_minutes"]; v != nil {
		reportedInterval = v
	}
	var reportedAt any
	if ms, ok := nsInt64(device, "reported_interval_at"); ok && ms != 0 {
		reportedAt = timeutil.ISO(ms)
	}
	source := "server"
	if reportedInterval != nil {
		source = "device"
	}

	return map[string]any{
		"device_id":                   strVal(device, "device_id"),
		"display_id":                  strVal(device, "display_id"),
		"bed":                         orDash(strVal(device, "bed")),
		"block":                       orDash(strVal(device, "block")),
		"crop":                        crop,
		"crop_label":                  s.cropLabel(ctx, crop),
		"depth_cm":                    rawVal(device, "depth_cm"),
		"status":                      status,
		"quality":                     qualityLabel,
		"note":                        strVal(device, "note"),
		"battery_pct":                 rawVal(row, "battery_pct"),
		"rssi_dbm":                    rawVal(row, "wifi_rssi_dbm"),
		"last_seen":                   isoOrNil(lastSeenMS, hasLastSeen),
		"measured_at":                 isoOrNil(measuredMS, hasMeasured),
		"received_at":                 isoOrNil(lastSeenMS, hasLastSeen),
		"time_source":                 rawVal(row, "time_source"),
		"calibrated_at":               rawVal(device, "calibrated_at"),
		"ph_calibrated_at":            rawVal(device, "ph_calibrated_at"),
		"interval_minutes":            interval,
		"interval_source":             source,
		"configured_interval_minutes": configuredInterval(device),
		"reported_interval_minutes":   reportedInterval,
		"reported_interval_at":        reportedAt,
		"sensors":                     sensors,
		"model_limit":                 config.ModelLimit(strVal(row, "firmware_version")),
		"values":                      values,
		"quality_flags":               flags,
		"alerts_open":                 openAlerts,
	}
}

// effectiveInterval は判定に使う周期（申告値 > 設定値 > 既定値）。
func effectiveInterval(device store.Row) int {
	if reported, ok := nsInt64(device, "reported_interval_minutes"); ok && reported != 0 {
		return clampInterval(int(reported))
	}
	if configured, ok := nsInt64(device, "interval_minutes"); ok && configured != 0 {
		return clampInterval(int(configured))
	}
	return config.DefaultIntervalMinutes
}

// configuredInterval はサーバ側の設定値（申告では書き換えない）。
func configuredInterval(device store.Row) int {
	if configured, ok := nsInt64(device, "interval_minutes"); ok && configured != 0 {
		return clampInterval(int(configured))
	}
	return config.DefaultIntervalMinutes
}

func clampInterval(v int) int {
	if v < 1 {
		return 1
	}
	if v > 1440 {
		return 1440
	}
	return v
}

// depthText は `10 cm` / `—`。
func depthText(device store.Row) string {
	if depth, ok := nsInt64(device, "depth_cm"); ok && depth != 0 {
		return fmt.Sprintf("%d cm", depth)
	}
	return "—"
}

func calText(device store.Row) string {
	if cal := strVal(device, "calibrated_at"); cal != "" {
		return cal
	}
	return "—"
}

func orDash(v string) string {
	if v == "" {
		return "—"
	}
	return v
}

// cropLabel は作物の日本語ラベル（P1 では config の既定値。P3 で DB 優先にする）。
func (s *Server) cropLabel(ctx context.Context, crop string) string {
	return s.Settings.CropLabel(ctx, crop)
}

// alertPayload はアラート1件の応答（Python 版と同じ13キー）。
func (s *Server) alertPayload(alert, device store.Row) map[string]any {
	alertType := strVal(alert, "type")
	displayID := strVal(device, "display_id")
	if displayID == "" {
		displayID = config.DisplayID(strVal(alert, "device_id"))
	}

	var ackAt, resolvedAt any
	if ms, ok := nsInt64(alert, "acknowledged_at"); ok && ms != 0 {
		ackAt = timeutil.ISO(ms)
	}
	if ms, ok := nsInt64(alert, "resolved_at"); ok && ms != 0 {
		resolvedAt = timeutil.ISO(ms)
	}
	detectedMS, _ := nsInt64(alert, "detected_at")

	return map[string]any{
		"id":              intVal(alert, "id", 0),
		"device_id":       strVal(alert, "device_id"),
		"display_id":      displayID,
		"type":            alertType,
		"severity":        strVal(alert, "severity"),
		"title":           strVal(alert, "title"),
		"detail":          strVal(alert, "detail"),
		"state":           strVal(alert, "state"),
		"detected_at":     timeutil.ISO(detectedMS),
		"acknowledged_at": ackAt,
		"resolved_at":     resolvedAt,
		"action":          config.AlertActions[alertType],
		"auto_resolved":   boolVal(alert, "auto_resolved"),
	}
}

// calibrationPayload は校正1件の応答（Python 版と同じ7キー）。
func calibrationPayload(row store.Row) map[string]any {
	types := []string{}
	if raw := strVal(row, "types_json"); raw != "" {
		var parsed []any
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
			for _, item := range parsed {
				if s, ok := item.(string); ok {
					types = append(types, s)
				}
			}
		}
	}
	recordedMS, _ := nsInt64(row, "recorded_at")
	return map[string]any{
		"id":           intVal(row, "id", 0),
		"device_id":    strVal(row, "device_id"),
		"performed_at": strVal(row, "performed_at"),
		"types":        types,
		"performed_by": rawVal(row, "performed_by"),
		"note":         rawVal(row, "note"),
		"recorded_at":  timeutil.ISO(recordedMS),
	}
}

// sensorTypePayload は種別カタログ1件（Python 版と同じ6キー）。
func sensorTypePayload(row store.Row) map[string]any {
	units := []string{}
	if raw := strVal(row, "units_json"); raw != "" {
		var parsed []any
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
			for _, item := range parsed {
				if s, ok := item.(string); ok {
					units = append(units, s)
				}
			}
		}
	}
	return map[string]any{
		"key":     strVal(row, "key"),
		"name":    strVal(row, "name"),
		"units":   units,
		"unit":    strVal(row, "unit"),
		"calDays": intVal(row, "cal_days", 0),
		"builtin": boolVal(row, "builtin"),
	}
}
