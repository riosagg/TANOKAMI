package api

// LLM へ渡すセンサー文脈の組み立て（API_CONTRACT.md §4.7 / 仕様書 v0.9 §9.2）。
//
// **不変条件**: 閾値判定・異常検知はプログラムが行う。LLM には
// 「計算済みの事実」だけを渡して文章化させる。生値を渡して判定させない。

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

// sensorContext は選択された子機と計測項目に限り、計測値と判定済みの事実を返す。
func (s *Server) sensorContext(
	ctx context.Context, scope string, metrics []string,
) (string, []string, error) {
	selected, err := s.selectedSensorNodes(ctx, scope)
	if err != nil {
		return "", nil, err
	}
	fields, err := s.resolveMeasurements(ctx, metrics)
	if err != nil {
		return "", nil, err
	}
	return s.latestSensorContext(ctx, selected, fields)
}

func (s *Server) latestSensorContext(ctx context.Context, selected []map[string]any, definitions []config.Measurement) (string, []string, error) {
	if len(definitions) == 0 || len(selected) == 0 {
		return "選択範囲に計測データはありません。", nil, nil
	}
	allowed := make(map[string]bool)
	for _, m := range definitions {
		allowed[m.Key] = true
	}
	deviceIDs := make([]string, 0, len(selected))
	lines := make([]string, 0, len(selected))
	used := make([]string, 0, len(selected))
	for _, node := range selected {
		fields := supportedFields(node, definitions)
		if len(fields) == 0 {
			continue
		}
		displayID, _ := node["display_id"].(string)
		used = append(used, displayID)
		values, _ := node["values"].(map[string]any)

		deviceIDs = append(deviceIDs, strVal(node, "device_id"))
		items := make([]string, 0, len(fields))
		flags, _ := node["quality_flags"].(map[string]string)
		for _, m := range fields {
			number, ok := toFloat64(values[m.Key])
			if !ok {
				items = append(items, m.Label+"=欠測")
				continue
			}
			note := config.QualityFlagLabels[flags[m.Key]]
			if m.ReferenceOK {
				reference := "参考値"
				if m.ECDereived {
					reference = "EC由来の参考値"
				}
				if note == "" || note == "正常" || note == "参考値" || note == reference {
					note = reference
				} else {
					note = reference + "・" + note
				}
			}
			if note != "" {
				note = "（" + note + "）"
			}
			times, _ := node["sensor_times"].(map[string]string)
			if at := times[m.Short]; at != "" && at != strVal(node, "measured_at") {
				note += "（測定時刻 " + at + "）"
			}
			items = append(items, fmt.Sprintf("%s=%s%s%s", m.Label, formatDecimals(number, m.Decimals), m.Unit, note))
		}

		bed, _ := node["bed"].(string)
		cropLabel, _ := node["crop_label"].(string)
		status, _ := node["status"].(string)
		lines = append(lines, fmt.Sprintf("- %s（%s/%s・%s） 最新 %s: %s",
			displayID, bed, cropLabel, status, strVal(node, "measured_at"), strings.Join(items, " / ")))
	}

	if len(lines) == 0 {
		return "選択範囲に計測データはありません。", nil, nil
	}
	// プログラム側で計算した逸脱（目安帯との比較）
	deviations := make([]string, 0, 16)
	for _, node := range selected {
		displayID, _ := node["display_id"].(string)
		crop, _ := node["crop"].(string)
		ranges := s.Settings.CropRanges(ctx, crop)
		values, _ := node["values"].(map[string]any)

		checks := []struct {
			label string
			key   string
			band  string
			unit  string
		}{
			{"土壌水分", "soil_moisture_pct", "moist", "%"},
			{"地温", "soil_temperature_c", "temp", "°C"},
			{"pH", "soil_ph", "ph", ""},
			{"EC", "soil_ec_us_cm", "ec", " µS/cm"},
		}
		for _, check := range checks {
			if !allowed[check.key] {
				continue
			}
			number, ok := toFloat64(values[check.key])
			if !ok {
				continue
			}
			band, found := ranges[check.band]
			if !found {
				continue
			}
			low, high := band[0], band[1]
			switch {
			case number < low:
				deviations = append(deviations, fmt.Sprintf("- %s %s: %s%s < 目安下限 %s%s",
					displayID, check.label, formatDecimals(number, 1), check.unit,
					formatDecimals(low, 1), check.unit))
			case number > high:
				deviations = append(deviations, fmt.Sprintf("- %s %s: %s%s > 目安上限 %s%s",
					displayID, check.label, formatDecimals(number, 1), check.unit,
					formatDecimals(high, 1), check.unit))
			}
		}
	}

	// 開いているアラートも「判定済みの事実」として渡す
	alertTypes := []string{}
	if allowed["soil_moisture_pct"] {
		alertTypes = append(alertTypes, config.AlertMoistLow, config.AlertMoistWarnLow, config.AlertMoistHigh)
	}
	if allowed["soil_ec_us_cm"] {
		alertTypes = append(alertTypes, config.AlertECOut)
	}
	if allowed["soil_ph"] {
		alertTypes = append(alertTypes, config.AlertPHOut)
	}
	idsJSON, _ := json.Marshal(deviceIDs)
	typesJSON, _ := json.Marshal(alertTypes)
	alerts, err := s.Store.QueryRows(ctx,
		"SELECT device_id, type, severity FROM alerts WHERE state != 'resolved' AND device_id IN (SELECT value FROM json_each(?)) AND type IN (SELECT value FROM json_each(?)) ORDER BY detected_at DESC, id DESC LIMIT 20",
		string(idsJSON), string(typesJSON))

	if err != nil {
		return "", nil, err
	}
	for _, alert := range alerts {
		alertType := strVal(alert, "type")
		title := config.AlertTitles[alertType]
		if title == "" {
			title = alertType
		}
		deviations = append(deviations, fmt.Sprintf("- アラート: %s %s（%s）",
			config.DisplayID(strVal(alert, "device_id")), title, strVal(alert, "severity")))
	}

	var builder strings.Builder
	builder.WriteString(strings.Join(lines, "\n"))
	if len(deviations) > 0 {
		builder.WriteString("\n\n## プログラムが判定した逸脱（この一覧を事実として扱う）\n")
		builder.WriteString(strings.Join(deviations, "\n"))
	} else {
		builder.WriteString("\n\n## プログラムが判定した逸脱\n選択範囲で該当する逸脱はありません。")
	}
	builder.WriteString("\n品質注記は各項目のみに適用。灌水・施肥の自動判断はしない。")
	return builder.String(), used, nil
}

// formatDecimals は Python の `round(value, decimals)` を str() した表記にする。
//
// **Python は round() が float を返すため、小数0桁でも "420.0" のように .0 が付く**。
// `%.0f` で書くと "420" になり、プロンプトが1文字違って LLM への指示が変わる。
func formatDecimals(value float64, decimals int) string {
	text := strconv.FormatFloat(value, 'f', decimals, 64)
	// Python の round と同じ丸め（最近接偶数）を経た値を、float の表記で出す
	rounded, err := strconv.ParseFloat(text, 64)
	if err != nil {
		rounded = value
	}
	out := strconv.FormatFloat(rounded, 'f', -1, 64)
	if !strings.ContainsAny(out, ".eE") {
		out += ".0"
	}
	return out
}

// selectedMeasurements は metrics（表示用の短いキー）に対応する計測定義を返す。
//
// 明示的な空配列または未知の項目だけのとき、送信対象は空になる。
func selectedMeasurements(metrics []string) []config.Measurement {
	return filterMeasurements(config.Measurements, metrics)
}

func filterMeasurements(catalog []config.Measurement, metrics []string) []config.Measurement {
	wanted := make(map[string]bool, len(metrics))
	for _, key := range metrics {
		wanted[key] = true
	}
	out := make([]config.Measurement, 0, len(metrics))
	for _, m := range catalog {
		if wanted[m.Short] || wanted[m.Key] {
			out = append(out, m)
		}
	}
	return out
}

func (s *Server) selectedSensorNodes(ctx context.Context, scope string) ([]map[string]any, error) {
	snapshot, err := s.nodesSnapshot(ctx)
	if err != nil {
		return nil, err
	}

	var selected []map[string]any
	switch scope {
	case "all":
		selected = snapshot
	case "selected":
		// 画面の「選択した子機」は代表3台（Python 版と同じ）
		wanted := map[string]bool{"node-01": true, "node-07": true, "node-12": true}
		for _, node := range snapshot {
			if id, _ := node["display_id"].(string); wanted[id] {
				selected = append(selected, node)
			}
		}
	case "online":
		for _, node := range snapshot {
			if status, _ := node["status"].(string); status == "online" {
				selected = append(selected, node)
			}
		}
	}
	if len(selected) > 12 {
		selected = selected[:12]
	}

	if len(selected) > 0 {
		if err := s.addSensorReadings(ctx, selected); err != nil {
			return nil, err
		}
	}
	return selected, nil
}

// Historical prompts contain only the requested period, devices and metric values.
func (s *Server) historicalSensorContext(ctx context.Context, scope string, metrics []string, period, aggregate string) (string, error) {
	const hour int64 = 3_600_000
	var step int64
	switch aggregate {
	case "raw":
	case "hourly":
		step = hour
	case "daily":
		step = 24 * hour
	default:
		return "", detailStringError{message: "aggregate: raw / hourly / daily を指定してください。"}
	}
	end := s.now()
	var span int64
	switch period {
	case "latest":
		span = step
	case "24h":
		span = 24 * hour
	case "7d":
		span = 7 * 24 * hour
	default:
		return "", detailStringError{message: "period: latest / 24h / 7d を指定してください。"}
	}
	nodes, err := s.selectedSensorNodes(ctx, scope)
	if err != nil {
		return "", err
	}
	fields, err := s.resolveMeasurements(ctx, metrics)
	if err != nil {
		return "", err
	}
	if len(nodes) == 0 || len(fields) == 0 {
		return "選択範囲に計測データはありません。", nil
	}
	var lines []string
	for _, node := range nodes {
		fields, selectErr := s.historicalFields(ctx, node, fields, end-span, end)
		if selectErr != nil {
			return "", selectErr
		}
		if len(fields) == 0 {
			continue
		}
		var at int64
		var hasBucket bool
		startLine := len(lines)
		stats := make([]metricStats, len(fields))
		sums, counts := make([]float64, len(fields)), make([]int, len(fields))
		emit := func() {
			items := make([]string, len(fields))
			for i, m := range fields {
				value := "欠測"
				if counts[i] > 0 {
					value = formatDecimals(sums[i]/float64(counts[i]), m.Decimals) + m.Unit
				}
				items[i] = m.Label + "=" + value
				sums[i], counts[i] = 0, 0
			}
			lines = append(lines, fmt.Sprintf("%s %s %s", strVal(node, "display_id"), timeutil.ISO(at), strings.Join(items, " / ")))
		}
		err := s.Store.VisitMeasurements(ctx, end-span, end+1, strVal(node, "device_id"), extendedFields(fields), func(row store.Row) error {
			ms, _ := nsInt64(row, "measured_at")
			bucket := ms
			if step > 0 {
				bucket = ((ms+9*hour)/step)*step - 9*hour
			}
			if period == "latest" {
				bucket = end - span
			}
			if hasBucket && (step == 0 || bucket != at) {
				emit()
			}
			if step == 0 && len(lines) >= 256 {
				return detailStringError{message: "選択範囲の生データが256件を超えます。時間平均または日平均を選んでください。"}
			}
			hasBucket, at = true, bucket
			for i, m := range fields {
				if v := quality.Numeric(row[m.Key]); v != nil {
					stats[i].add(ms, *v)
					sums[i] += *v
					counts[i]++
				}
			}
			return nil
		})
		if err != nil {
			return "", err
		}
		if hasBucket {
			emit()
			coverage, _ := observationRange(stats, fields)
			lines[startLine] = strVal(node, "display_id") + " " + coverage + "\n" + lines[startLine]
		}
	}
	if len(lines) == 0 {
		return "選択範囲に計測データはありません。", nil
	}
	return fmt.Sprintf("実測分の集計 %s（集計時刻は区間の始まり）\n%s", aggregate, strings.Join(lines, "\n")), nil
}
