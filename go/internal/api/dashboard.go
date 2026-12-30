package api

import (
	"context"
	"net/http"

	"tanokami/internal/config"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

// Anchor to the last regular sample shown by data.js, even when a replay arrived later.
func (s *Server) dashboardComparison(ctx context.Context, device store.Row) (map[string]any, error) {
	id := strVal(device, "device_id")
	latest, err := s.Store.LatestReadings(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	ms, ok := nsInt64(latest[id], "measured_at")
	if !ok {
		return nil, nil
	}
	yesterday := ms - 86400000
	radius := int64(min(effectiveInterval(device), 60)) * 30000
	rows, err := s.Store.QueryRows(ctx, `SELECT * FROM readings WHERE device_id=? AND measured_at BETWEEN ? AND ?
 ORDER BY abs(measured_at-?), id DESC LIMIT 1`, id, yesterday-radius, yesterday+radius, yesterday)
	if err != nil {
		return nil, err
	}
	previous := map[string]any{}
	if len(rows) > 0 {
		timeline, err := s.Store.SensorTimeline(ctx, id)
		if err != nil {
			return nil, err
		}
		blocked := timeline.UnsupportedAt(intVal(rows[0], "measured_at", 0))
		for _, m := range config.Measurements {
			if blocked[m.Key] {
				continue
			}
			previous[m.Short] = rows[0][m.Key]
		}
	}
	// Additional sensors may have been installed later or replaced. Never compare
	// against another reader configuration, or silently substitute a soil register.
	extras, err := s.Store.QueryRows(ctx, `SELECT p.sensor_type, v.value,p.model_config
 FROM sensor_parts p LEFT JOIN sensor_reading_values v ON v.rowid=(
 SELECT x.rowid FROM sensor_reading_values x
 WHERE x.device_id=p.device_id AND x.sensor_type=p.sensor_type
 AND x.measured_at>=p.installed_at AND x.measured_at BETWEEN ? AND ?
 AND (p.model_config IS NULL OR x.model_config=p.model_config)
 ORDER BY abs(x.measured_at-?),x.reading_id DESC LIMIT 1)
 WHERE p.device_id=?`, yesterday-radius, yesterday+radius, yesterday, id)
	if err != nil {
		return nil, err
	}
	for _, row := range extras {
		key := strVal(row, "sensor_type")
		if _, fixed := previous[key]; fixed && row["value"] == nil && row["model_config"] == nil {
			continue
		}
		previous[key] = row["value"]
	}
	for key := range store.UnsupportedSoil(extras) {
		previous[config.LongToShort[key]] = nil
	}
	return map[string]any{"measured_at": timeutil.ISO(ms), "previous": previous}, nil
}

func dashboardTarget(cfg store.LLMSettings) map[string]any {
	t, ok := weatherTarget(cfg)
	if !ok {
		return nil
	}
	return map[string]any{"model": t.Model, "provider": t.Provider, "endpoint": store.DocumentSource(t.Endpoint), "local": t.Local}
}

// Pin the destination the user saw. Re-read settings on each request, never
// use the endpoint from the browser as a destination.
func confirmDashboardTarget(w http.ResponseWriter, dict map[string]any, cfg store.LLMSettings) bool {
	expected := dashboardTarget(cfg)
	target, _ := dict["dashboard_target"].(map[string]any)
	if expected == nil || target == nil || target["model"] != expected["model"] || target["provider"] != expected["provider"] || target["endpoint"] != expected["endpoint"] || target["local"] != expected["local"] {
		writeJSON(w, 409, map[string]any{"detail": "相談先が変更されました。画面を閉じてもう一度確認してください。"})
		return false
	}
	metrics, ok := dict["metrics"].([]any)
	_, unified := dict["consultation"]
	sensors := len(metrics) > 0 && dict["use_sensors"] == true
	general := unified && dict["dashboard_node"] == "" && len(metrics) == 0 && dict["use_sensors"] == false
	if !ok || (!sensors && !general) || (!unified && dict["use_rag"] != false) || (expected["local"] != true && dict["cloud_consent"] != true) {
		writeJSON(w, 422, map[string]any{"detail": "測定項目と送信先を確認してください。"})
		return false
	}
	return true
}

// The browser supplies only the selected values for comparison. Prompts always
// use the receiver's own data, never the copy sent back by the browser.
func matchesDashboardSample(sample any, node map[string]any, fields []config.Measurement) bool {
	seen, ok := sample.(map[string]any)
	measured := strVal(node, "measured_at")
	if !ok || len(measured) < 19 || seen["time"] != measured[11:19] || seen["crop"] != strVal(node, "crop_label") {
		return false
	}
	shown, _ := seen["values"].(map[string]any)
	actual, _ := node["values"].(map[string]any)
	if len(shown) != len(fields) {
		return false
	}
	times, _ := node["sensor_times"].(map[string]string)
	stamps, _ := seen["sensor_times"].(map[string]any)
	for _, field := range fields {
		if stamps != nil && stringOf(stamps[field.Short]) != times[field.Short] {
			return false
		}
		a, aOK := toFloat64(shown[field.Short])
		b, bOK := toFloat64(actual[field.Key])
		if !aOK || !bOK || a != b {
			return false
		}
	}
	return true
}
