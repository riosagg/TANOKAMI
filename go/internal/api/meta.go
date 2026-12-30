package api

// P1 の残り: /meta と /data.js（モックアップ互換）。
//
// /data.js は **既存画面が壊れないための互換レイヤー**（AGENTS.md の不変条件）。
// 画面は window.TANOKAMI_DATA を読むので、形は Python 版と完全一致させる。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/timeutil"
)

// handleMeta は GET /api/v1/meta（計測項目・作物・しきい値・センサー仕様）。
func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	crops, err := s.Settings.Crops(r.Context())
	if err != nil {
		s.writeServerError(w, "作物プロファイルを取得できません", err)
		return
	}

	measurements := make([]map[string]any, 0, len(config.Measurements))
	for _, m := range config.Measurements {
		measurements = append(measurements, map[string]any{
			"key":            m.Key,
			"label":          m.Label,
			"unit":           m.Unit,
			"decimals":       m.Decimals,
			"register":       fmt.Sprintf("0x%04X", m.Register),
			"min":            m.Min,
			"max":            m.Max,
			"reference_only": m.ReferenceOK,
			"ec_derived":     m.ECDereived,
			"short":          m.Short,
		})
	}

	// /meta の crops は **キー -> プロファイルのオブジェクト**（Python 版 crop_catalog と同じ）。
	// /settings の crops は配列なので形が違う。混同すると差分検証で落ちる。
	cropCatalog := make(map[string]any, len(crops))
	for _, profile := range crops {
		ranges := map[string]any{}
		for key, pair := range profile.Ranges {
			ranges[key] = []float64{pair[0], pair[1]}
		}
		cropCatalog[profile.Crop] = map[string]any{
			"label":       profile.Label,
			"required":    profile.Required,
			"recommended": profile.Recommended,
			"ranges":      ranges,
			"builtin":     profile.Builtin,
		}
	}

	thresholds := s.Settings.ThresholdsMap(r.Context())
	thresholds["calibration_days"] = map[string]any{
		"ph":      60,
		"default": 180,
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"version":             config.AppVersion,
		"schema_version":      config.SchemaVersion,
		"measurements":        measurements,
		"crops":               cropCatalog,
		"quality_flags":       config.QualityFlags,
		"quality_flag_labels": config.QualityFlagLabels,
		"alert_types":         config.AlertTypes,
		"thresholds":          thresholds,
		"sensor": map[string]any{
			"baud":           config.SensorBaud,
			"slave_address":  config.SensorSlaveAddr,
			"register_start": config.SensorRegisterStart,
			"register_count": config.SensorRegisterCount,
			"work_modes":     config.SensorWorkModes,
		},
		"backfill_allowed":  config.AllowBackfill(),
		"backfill_max_days": config.BackfillMaxDays,
	})
}

// shortValues は /data.js 用の短縮キー値（decimals=0 は整数、それ以外は小数1桁）。
func shortValues(row any) map[string]any {
	out := make(map[string]any, len(config.Measurements))
	values, _ := row.(map[string]any)
	for _, m := range config.Measurements {
		var raw any
		if values != nil {
			raw = values[m.Key]
		}
		number, ok := numericAny(raw)
		if !ok {
			out[m.Short] = nil
			continue
		}
		if m.Decimals == 0 {
			out[m.Short] = intRound(number)
		} else {
			out[m.Short] = quality.RoundDecimal(number, 1)
		}
	}
	return out
}

func numericAny(v any) (float64, bool) {
	switch n := v.(type) {
	case nil:
		return 0, false
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// intRound は Python の int(round(x)) と同じ（最近接偶数丸め）。
func intRound(v float64) int64 {
	return int64(quality.RoundDecimal(v, 0))
}

// handleDataJS は GET /api/v1/data.js（画面互換）。
func (s *Server) handleDataJS(w http.ResponseWriter, r *http.Request) {
	desktopScope(w)
	roster, failure := s.loadNodeList(r.Context())
	if failure != nil {
		s.writeServerError(w, failure.detail, failure.cause)
		return
	}

	extras, err := s.latestSensorReadings(r.Context())
	if err != nil {
		s.writeServerError(w, "追加の測定値を取得できません", err)
		return
	}
	var fields []config.Measurement
	if r.URL.Query().Get("catalog") == "1" {
		fields, err = s.measurementCatalog(r.Context())
		if err != nil {
			s.writeServerError(w, "測定項目を取得できません", err)
			return
		}
	}
	latestMeasured := map[string]any{}
	nodeOut := make([]map[string]any, 0, len(roster.devices))
	for _, device := range roster.devices {
		id := strVal(device, "device_id")
		row := roster.latest[id]
		node := s.nodePayload(r.Context(), device, row, roster.openAlerts[id], roster.parts[id])

		measuredMS, hasMeasured := nsInt64(row, "measured_at")
		var battery, rssi any
		if row != nil {
			battery = row["battery_pct"]
			rssi = row["wifi_rssi_dbm"]
		}

		batteryText := "—"
		if value, ok := numericAny(battery); ok {
			batteryText = fmt.Sprintf("%d%%", intRound(value))
		}
		signalText := "—"
		if value, ok := numericAny(rssi); ok {
			abs := value
			if abs < 0 {
				abs = -abs
			}
			signalText = fmt.Sprintf("−%d dBm", intRound(abs))
		}
		timeText := "—"
		if hasMeasured && measuredMS != 0 {
			timeText = timeutil.TimeOnly(measuredMS)
		}

		mergeSensorReadings(node, extras[id])
		times := node["sensor_times"].(map[string]string)
		raw := node["values"].(map[string]any)
		values := shortValues(raw)
		for _, m := range config.Measurements {
			v, ok := raw[m.Key]
			if !ok {
				delete(values, m.Short)
			} else if fields != nil || times[m.Short] != "" {
				values[m.Short] = v
			}
		}
		for key, v := range raw {
			if short, ok := strings.CutPrefix(key, "sensor:"); ok {
				values[short] = v
			}
		}
		entry := map[string]any{
			"id":                        node["display_id"],
			"bed":                       node["bed"],
			"block":                     node["block"],
			"crop":                      node["crop"],
			"cropLabel":                 node["crop_label"],
			"sensors":                   node["sensors"],
			"modelLimit":                node["model_limit"],
			"depth":                     depthText(device),
			"cal":                       calText(device),
			"battery":                   batteryText,
			"signal":                    signalText,
			"time":                      timeText,
			"status":                    node["status"],
			"quality":                   node["quality"],
			"note":                      node["note"],
			"intervalMinutes":           node["interval_minutes"],
			"intervalSource":            node["interval_source"],
			"configuredIntervalMinutes": node["configured_interval_minutes"],
			"values":                    values,
		}
		if fields != nil {
			flags := node["quality_flags"].(map[string]string)
			labels := map[string]string{}
			for _, m := range fields {
				if flag := flags[m.Key]; values[m.Short] != nil && config.QualitySeverity[flag] > 2 {
					labels[m.Short] = config.QualityFlagLabels[flag]
				}
			}
			if len(labels) > 0 {
				entry["qualityWarnings"] = labels
			}
		}
		if len(times) > 0 {
			entry["sensorTimes"] = times
		}
		nodeOut = append(nodeOut, entry)
		if hasMeasured && measuredMS != 0 {
			latestMeasured[id] = timeutil.ISO(measuredMS)
		}
	}

	updatedMS := lastUpdatedMSFromMap(latestMeasured)

	// モックアップは nodes[0] を「基準子機」に使うため、圃場割当済みを先頭に置く。
	// API（/nodes）は契約どおり display_id 昇順のまま（Python 版と同じ扱い）。
	sort.SliceStable(nodeOut, func(i, j int) bool {
		leftBed, _ := nodeOut[i]["bed"].(string)
		rightBed, _ := nodeOut[j]["bed"].(string)
		leftUnassigned := leftBed == "—"
		rightUnassigned := rightBed == "—"
		if leftUnassigned != rightUnassigned {
			return !leftUnassigned
		}
		leftID, _ := nodeOut[i]["id"].(string)
		rightID, _ := nodeOut[j]["id"].(string)
		return leftID < rightID
	})

	payload := map[string]any{
		"sensorTypes": config.SensorTypes,
		"nodes":       nodeOut,
		"today":       timeutil.DateText(updatedMS),
		"updated":     timeutil.DateTimeText(updatedMS),
	}
	if fields != nil {
		payload["measurements"] = describeMeasurements(fields)
	}
	body, err := json.Marshal(pythonize(payload))
	if err != nil {
		s.writeServerError(w, "data.js を作れません", err)
		return
	}

	text := "/* TANOKAMI live data (generated by backend/app/main.py) */\n" +
		"window.TANOKAMI_DATA = " + string(body) + ";\n" +
		"window.TANOKAMI_LIVE = true;\n"

	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(text))
}

func lastUpdatedMSFromMap(values map[string]any) int64 {
	var best int64
	for _, value := range values {
		text, ok := value.(string)
		if !ok {
			continue
		}
		ms, ok := timeutil.Parse(text)
		if ok && ms > best {
			best = ms
		}
	}
	if best == 0 {
		return timeutil.NowMS()
	}
	return best
}
