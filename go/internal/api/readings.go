package api

// 計測値の受信（API_CONTRACT.md §4.1）。
//
// 重要（不変条件）:
//   - **部分成功させない**: 1件でも不正なら全体 422、保存もしない
//   - 論理削除済みの子機からの受信は 409
//   - 欠測は null のまま保持（0埋めしない）
//   - 閾値判定はプログラム（alerts パッケージ）が行う

import (
	"context"
	"math"
	"strconv"
	"strings"

	"tanokami/internal/alerts"
	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

// parsedReading は検証済みの1件（Python 版 _parse_payload の戻り値相当）。
type parsedReading struct {
	SchemaVersion    int
	DeviceID         string
	SiteID           *string
	SensorID         *string
	BootID           any
	Sequence         any
	Values           map[string]*float64
	ModelTags        map[string]string
	SensorValues     map[string]*float64
	SensorOK         bool
	Errors           []string
	MeasuredAt       int64
	ReceivedAt       int64
	TimeSource       string
	Archival         bool
	WifiRSSIDbm      any
	BatteryPct       any
	BatteryMv        any
	FirmwareVersion  any
	DataQuality      map[string]any
	ReportedInterval any
}

// preparedReading は品質フラグまで確定した1件（DB へはまだ書かない）。
type preparedReading struct {
	Parsed  parsedReading
	Device  store.Row
	Record  store.Row
	Quality map[string]string
}

// parsePayload は1件分の受信 JSON を検証して正規化する。
func parsePayload(raw any) (parsedReading, error) {
	dict, ok := raw.(map[string]any)
	if !ok {
		return parsedReading{}, detailStringError{
			message: "readings の要素は JSON オブジェクトである必要があります。"}
	}
	errors := &errorList{}
	out := parsedReading{SchemaVersion: config.SchemaVersion}

	deviceID := strings.ToLower(strings.TrimSpace(stringOf(dict["device_id"])))
	if deviceID == "" {
		errors.add("device_id: 必須です。")
	} else if !deviceIDRe.MatchString(deviceID) {
		errors.add("device_id: ^[a-z0-9][a-z0-9-]{1,62}$ に一致しません。")
	}
	out.DeviceID = deviceID

	if rawVersion, exists := dict["schema_version"]; exists && rawVersion != nil {
		version, ok := toInt64(rawVersion)
		n, isFloat := rawVersion.(float64)
		if !ok || (isFloat && n != float64(version)) || (version != 1 && version != 2) {
			errors.add("schema_version: 通常は1、履歴再送は2を指定してください。")
		} else {
			out.SchemaVersion = int(version)
		}
	}

	out.Values = make(map[string]*float64, len(config.Measurements))
	for _, m := range config.Measurements {
		out.Values[m.Key] = number(dict[m.Key], m.Key, errors)
	}

	if rawValues, exists := dict["sensor_values"]; exists {
		items, ok := rawValues.(map[string]any)
		if !ok || len(items) > 64 {
			errors.add("sensor_values: 最大64項目のオブジェクトで指定してください。")
		} else {
			out.SensorValues = make(map[string]*float64, len(items))
			for key, v := range items {
				if !sensorTypeRe.MatchString(key) {
					errors.add("sensor_values: 測定項目の識別子が正しくありません。")
					continue
				}
				out.SensorValues[key] = number(v, "sensor_values."+key, errors)
			}
		}
	}

	if rawCfg, exists := dict["model_config"]; exists {
		cfg, ok := rawCfg.(string)
		if !ok {
			errors.add("model_config: 文字列で指定してください。")
		} else {
			tags, e := config.FrameModels(cfg)
			if e != nil {
				errors.add("%s", e.Error())
			} else {
				out.ModelTags = tags
			}
		}
	}
	sensorOK := true
	if rawValue, exists := dict["sensor_ok"]; exists && rawValue != nil {
		if b, ok := rawValue.(bool); ok {
			sensorOK = b
		} else {
			errors.add("sensor_ok: true/false で指定してください。")
		}
	}
	out.SensorOK = sensorOK

	out.Errors = []string{}
	if rawErrors, exists := dict["errors"]; exists && rawErrors != nil {
		list, ok := rawErrors.([]any)
		if !ok {
			errors.add("errors: 文字列の配列で指定してください。")
		} else {
			allowed := map[string]bool{
				"CRC_ERROR": true, "TIMEOUT": true, "OUT_OF_RANGE": true,
				"SENSOR_NO_RESPONSE": true, "WIFI_FAIL": true, "SERVER_FAIL": true,
			}
			unknown := []string{}
			for _, item := range list {
				text := strings.ToUpper(strings.TrimSpace(stringOf(item)))
				if text == "" {
					continue
				}
				out.Errors = append(out.Errors, text)
				if !allowed[text] {
					unknown = append(unknown, text)
				}
			}
			if len(unknown) > 0 {
				errors.add("errors: 未知のコード %v。許可: [CRC_ERROR OUT_OF_RANGE SENSOR_NO_RESPONSE SERVER_FAIL TIMEOUT WIFI_FAIL]",
					pythonList(unknown))
			}
		}
	}

	if rawBoot, exists := dict["boot_id"]; exists && rawBoot != nil {
		text := strings.TrimSpace(stringOf(rawBoot))
		if len(text) > 64 {
			text = text[:64]
		}
		if text != "" {
			out.BootID = text
		}
	}
	if seq := intOrNone(dict["sequence"], "sequence", errors); seq != nil {
		out.Sequence = *seq
	}

	if v := number(dict["wifi_rssi_dbm"], "wifi_rssi_dbm", errors); v != nil {
		out.WifiRSSIDbm = *v
	}
	if v := number(dict["battery_pct"], "battery_pct", errors); v != nil {
		if *v < 0 || *v > 100 {
			errors.add("battery_pct: 0〜100 の範囲で指定してください。")
		} else {
			out.BatteryPct = *v
		}
	}
	if v := number(dict["battery_mv"], "battery_mv", errors); v != nil {
		out.BatteryMv = *v
	}

	if rawQuality, exists := dict["data_quality"]; exists && rawQuality != nil {
		if m, ok := rawQuality.(map[string]any); ok {
			out.DataQuality = m
		} else {
			errors.add("data_quality: オブジェクトで指定してください。")
		}
	}

	// 子機が「実際に動いている周期」を申告できる（案C）
	if v := intOrNone(dict["interval_minutes"], "interval_minutes", errors); v != nil {
		if *v < 1 || *v > 1440 {
			errors.add("interval_minutes: 1〜1440 の範囲で指定してください。")
		} else {
			out.ReportedInterval = *v
		}
	}

	out.SiteID = cleanIdentifier(dict["site_id"], "site_id", errors)
	out.SensorID = cleanIdentifier(dict["sensor_id"], "sensor_id", errors)
	if text := strings.TrimSpace(stringOf(dict["firmware_version"])); text != "" {
		if len(text) > 32 {
			text = text[:32]
		}
		out.FirmwareVersion = text
	}

	if err := errors.toError(); err != nil {
		return parsedReading{}, err
	}

	received := timeutil.NowMS()
	// 子機の履歴は実際の受信時刻を保持する。旧版の時刻補正やデモ用の
	// received_at 上書きを使わない。再送が続いても同じ測定を一度だけ保存する。
	if out.SchemaVersion == 2 {
		measured, ok := timeutil.Parse(dict["timestamp"])
		boot, _ := dict["boot_id"].(string)
		seq, hasSeq := toInt64(dict["sequence"])
		number, isFloat := dict["sequence"].(float64)
		_, hasReceived := dict["received_at"]
		if !ok || measured < received-14*24*3_600_000 || measured > received+60_000 || hasReceived {
			return parsedReading{}, detailStringError{message: "履歴再送には14日以内の測定時刻 timestamp が必要です。received_at は指定できません。"}
		}
		if out.BootID == nil || strings.TrimSpace(boot) == "" || len(boot) > 64 || !hasSeq || seq < 0 || seq > math.MaxUint32 || (isFloat && number != float64(seq)) {
			return parsedReading{}, detailStringError{message: "履歴再送には boot_id と整数の sequence が必要です。"}
		}
		out.MeasuredAt, out.ReceivedAt, out.TimeSource, out.Archival = measured, received, "device", true
		return out, nil
	}
	if config.AllowBackfill() {
		if supplied, ok := timeutil.Parse(dict["received_at"]); ok && supplied <= received+60_000 {
			received = supplied
			out.Archival = true
		}
	}
	out.ReceivedAt = received

	measured, hasMeasured := timeutil.Parse(dict["timestamp"])
	out.TimeSource = "device"
	switch {
	case !hasMeasured:
		measured = received
		out.TimeSource = "server"
	case !config.AllowBackfill() && abs64(received-measured) > 24*3_600_000:
		measured = received
		out.TimeSource = "server"
	case config.AllowBackfill():
		floor := received - config.BackfillMaxDays*86_400_000
		if measured < floor || measured > received+3_600_000 {
			measured = received
			out.TimeSource = "server"
		}
	}
	out.MeasuredAt = measured
	return out, nil
}

// prepareReading は1件分を検証し、品質フラグまで確定させる（DB へはまだ書かない）。
func (s *Server) prepareReading(ctx context.Context, raw any, catalog map[string]bool, timelines map[string]store.SensorTimeline) (preparedReading, error) {
	parsed, err := parsePayload(raw)
	if err != nil {
		return preparedReading{}, err
	}

	if len(parsed.SensorValues) > 0 {
		if len(catalog) == 0 {
			rows, err := s.Store.ListSensorTypes(ctx)
			if err != nil {
				return preparedReading{}, err
			}
			for _, row := range rows {
				catalog[strVal(row, "key")] = true
			}
			for _, short := range config.LongToShort {
				catalog[short] = false
			}
		}
		for key := range parsed.SensorValues {
			if !catalog[key] {
				return preparedReading{}, detailStringError{message: "sensor_values." + key + ": 追加項目の登録を確認してください。土壌8項目は専用フィールドで送信します。"}
			}
		}
	}
	interval := s.defaultInterval(ctx)
	siteID := ""
	if parsed.SiteID != nil {
		siteID = *parsed.SiteID
	}
	var device store.Row
	if parsed.SchemaVersion == 2 {
		device, err = s.Store.GetDevice(ctx, parsed.DeviceID)
		if err == nil && device == nil {
			return preparedReading{}, detailStringError{status: 409, message: "先に子機から通常の測定値を送信してください。"}
		}
	} else {
		device, err = s.Store.EnsureDevice(ctx, parsed.DeviceID, siteID, interval)
	}
	if err != nil {
		return preparedReading{}, err
	}
	// 論理削除済みの子機からの計測値は受け付けない（削除が意味を失うため）
	if !boolVal(device, "active") {
		return preparedReading{}, detailStringError{
			status: 409,
			message: sprintf(
				"device_id: %s は削除済みのため計測値を受け付けません。"+
					"同じ device_id で POST /api/v1/devices すると復帰します。", parsed.DeviceID),
		}
	}

	// A probe may send placeholders (including nonzero values) in unused registers.
	// Apply the same per-device rule before quality, alerts and tagged copies.
	timeline, known := timelines[parsed.DeviceID]
	if !known {
		timeline, err = s.Store.SensorTimeline(ctx, parsed.DeviceID)
		if err != nil {
			return preparedReading{}, err
		}
		timelines[parsed.DeviceID] = timeline
	}
	blocked := timeline.UnsupportedAt(parsed.MeasuredAt)
	for key := range blocked {
		if short, extra := strings.CutPrefix(key, "sensor:"); extra {
			delete(parsed.SensorValues, short)
			delete(parsed.ModelTags, short)
			continue
		}
		parsed.Values[key] = nil
		delete(parsed.DataQuality, key)
		delete(parsed.ModelTags, config.LongToShort[key])
	}

	effectiveInterval := effectiveIntervalOf(device)
	values := make(map[string]*float64, len(parsed.Values))
	for key, value := range parsed.Values {
		values[key] = value
	}
	batteryPct := floatPtr(parsed.BatteryPct)
	batteryMv := floatPtr(parsed.BatteryMv)

	computed := quality.Flags(quality.FlagsInput{
		Values:          values,
		SensorOK:        parsed.SensorOK,
		Errors:          parsed.Errors,
		CalibratedAt:    device["calibrated_at"],
		PHCalibratedAt:  device["ph_calibrated_at"],
		BatteryPct:      batteryPct,
		BatteryMv:       batteryMv,
		MeasuredAt:      parsed.MeasuredAt,
		ReceivedAt:      parsed.ReceivedAt,
		IntervalMinutes: float64(effectiveInterval),
		NowMS:           parsed.ReceivedAt,
		Backfill:        parsed.Archival,
		Thresholds:      s.thresholds(ctx),
	})
	merged := make(map[string]string, len(computed))
	for key, flag := range computed {
		merged[key] = flag
	}
	// 子機の自己申告は「サーバーの判定より重い場合だけ」採用する（指摘11）。
	// 子機が正常と申告しても、サーバーの範囲外・通信不良判定は消えない。
	for key, flag := range parsed.DataQuality {
		defn, known := config.MeasurementByKey(key)
		if !known {
			continue
		}
		text, ok := flag.(string)
		if !ok || text == "" {
			continue
		}
		// 許可された語彙だけ（未知の文字列を保存しない）
		severity, allowed := config.QualitySeverity[text]
		if !allowed {
			continue
		}
		// 参考値の由来は測定種別の定義が正。子機は変えられない。
		if defn.ECDereived || defn.ReferenceOK {
			if text == "ok" || severity < config.QualitySeverity["reference_only"] {
				continue
			}
		}
		current, hasCurrent := merged[key]
		if hasCurrent {
			currentSeverity, currentAllowed := config.QualitySeverity[current]
			if !currentAllowed || severity <= currentSeverity {
				continue
			}
		}
		merged[key] = text
	}

	// Keep source-tagged observations for the fixed soil columns as well.
	for long, short := range config.LongToShort {
		if parsed.ModelTags[short] != "" {
			if parsed.SensorValues == nil {
				parsed.SensorValues = map[string]*float64{}
			}
			parsed.SensorValues[short] = parsed.Values[long]
		}
	}
	record := store.Row{
		"device_id":        parsed.DeviceID,
		"site_id":          parsed.SiteID,
		"sensor_id":        parsed.SensorID,
		"boot_id":          parsed.BootID,
		"sequence":         parsed.Sequence,
		"schema_version":   parsed.SchemaVersion,
		"measured_at":      parsed.MeasuredAt,
		"received_at":      parsed.ReceivedAt,
		"time_source":      parsed.TimeSource,
		"sensor_ok":        boolToInt(parsed.SensorOK),
		"errors_json":      jsonText(parsed.Errors),
		"quality_json":     jsonText(merged),
		"wifi_rssi_dbm":    parsed.WifiRSSIDbm,
		"battery_mv":       parsed.BatteryMv,
		"battery_pct":      parsed.BatteryPct,
		"firmware_version": parsed.FirmwareVersion,
		"sensor_values":    parsed.SensorValues,
		"model_tags":       parsed.ModelTags,
	}
	for _, m := range config.Measurements {
		record[m.Key] = parsed.Values[m.Key]
	}

	return preparedReading{
		Parsed:  parsed,
		Device:  device,
		Record:  record,
		Quality: merged,
	}, nil
}

// postProcess は保存後の後処理（地点補完・周期記録・アラート同期）と応答整形。
func (s *Server) postProcess(ctx context.Context, prepared preparedReading, readingID any) (map[string]any, error) {
	parsed := prepared.Parsed
	device := prepared.Device
	duplicate := readingID == nil

	patch := store.Row{}
	if parsed.SchemaVersion != 2 && device["bed"] == nil && parsed.SiteID != nil {
		patch["bed"] = parsed.SiteID
	}
	if len(patch) > 0 {
		updated, err := s.Store.UpdateDevice(ctx, parsed.DeviceID, patch)
		if err != nil {
			return nil, err
		}
		if updated != nil {
			device = updated
		}
	}

	if parsed.ReportedInterval != nil && !parsed.Archival {
		updated, err := s.Store.RecordReportedInterval(ctx, parsed.DeviceID,
			int(toInt64Value(parsed.ReportedInterval)), timeutil.NowMS())
		if err != nil {
			return nil, err
		}
		if updated != nil {
			device = updated
		}
	}

	syncResult := alerts.SyncResult{Created: []string{}, Updated: []string{}, Resolved: []string{}}
	if !duplicate && !parsed.Archival {
		result, err := s.syncMeasurementAlerts(ctx, parsed)
		if err != nil {
			return nil, err
		}
		syncResult = result
	}

	out := map[string]any{
		"reading_id":      readingID,
		"duplicate":       duplicate,
		"device_id":       parsed.DeviceID,
		"received_at":     timeutil.ISO(parsed.ReceivedAt),
		"quality":         qualityMap(prepared.Quality),
		"alerts_created":  stringList(syncResult.Created),
		"alerts_resolved": stringList(syncResult.Resolved),
	}
	return out, nil
}

// syncMeasurementAlerts は計測値系アラートだけを評価・反映する。
func (s *Server) syncMeasurementAlerts(ctx context.Context, parsed parsedReading) (alerts.SyncResult, error) {
	device, err := s.Store.GetDevice(ctx, parsed.DeviceID)
	if err != nil {
		return alerts.SyncResult{}, err
	}
	if device == nil {
		return alerts.SyncResult{Created: []string{}, Updated: []string{}, Resolved: []string{}}, nil
	}
	values := make(map[string]any, len(parsed.Values))
	for key, value := range parsed.Values {
		if value == nil {
			values[key] = nil
			continue
		}
		values[key] = *value
	}
	values["battery_pct"] = parsed.BatteryPct

	thresholds := s.thresholds(ctx)
	evaluations := s.Alerts.EvaluateMeasurementRules(ctx, device, values, thresholds)
	return s.Alerts.SyncAlerts(ctx, device, evaluations, values, timeutil.NowMS(),
		config.MeasurementTypes, thresholds)
}

// defaultInterval は新規子機の更新間隔の初期値（圃場設定の「更新間隔」）。
func (s *Server) defaultInterval(ctx context.Context) int {
	farm := s.Settings.Farm(ctx)
	if farm.IntervalMinutes > 0 {
		return farm.IntervalMinutes
	}
	return config.DefaultIntervalMinutes
}

// effectiveIntervalOf は判定に使う周期（申告値 > 設定値 > 既定値）。
func effectiveIntervalOf(device store.Row) int {
	if reported, ok := intOfValue(device["reported_interval_minutes"]); ok && reported != 0 {
		return clampIntValue(int(reported), 1, 1440)
	}
	if configured, ok := intOfValue(device["interval_minutes"]); ok && configured != 0 {
		return clampIntValue(int(configured), 1, 1440)
	}
	return config.DefaultIntervalMinutes
}

// --- 小道具 ---

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func floatPtr(value any) *float64 {
	if value == nil {
		return nil
	}
	f, ok := toFloat64(value)
	if !ok {
		return nil
	}
	return &f
}

func toFloat64(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case int64:
		return float64(v), true
	case int:
		return float64(v), true
	}
	return 0, false
}

func toInt64(value any) (int64, bool) {
	switch v := value.(type) {
	case int64:
		return v, true
	case float64:
		return int64(v), true
	case int:
		return int64(v), true
	case string:
		// パスパラメータ（/alerts/{alert_id}/ack など）は文字列で来る
		parsed, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return parsed, err == nil
	}
	return 0, false
}

func toInt64Value(value any) int64 {
	if v, ok := toInt64(value); ok {
		return v
	}
	return 0
}

func intOfValue(value any) (int64, bool) {
	if value == nil {
		return 0, false
	}
	return toInt64(value)
}

func clampIntValue(v, low, high int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

// pythonList は Python の list repr に近い表記（エラーメッセージ用）。
func pythonList(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = "'" + item + "'"
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// jsonText は JSON 文字列。空スライスは "[]"、nil は nil。
func jsonText(value any) any {
	if value == nil {
		return nil
	}
	switch v := value.(type) {
	case []string:
		if len(v) == 0 {
			return "[]"
		}
	case map[string]string:
		if len(v) == 0 {
			return "{}"
		}
	}
	buf, err := marshalNoEscape(value)
	if err != nil {
		return nil
	}
	return buf
}

// qualityMap は quality を map[string]any にする。
func qualityMap(flags map[string]string) map[string]any {
	out := make(map[string]any, len(flags))
	for key, flag := range flags {
		out[key] = flag
	}
	return out
}

func stringList(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

var _ = math.Trunc

// cleanIdentifier は子機が申告する識別子を検証する（セキュリティレビュー指摘1）。
//
// site_id / sensor_id は画面に表示され得るため、HTML のタグや制御文字を
// 受け付けない。サーバー側でも弾くことで、画面のエスケープ漏れに対する
// 多層防御にする。
func cleanIdentifier(value any, field string, errors *errorList) *string {
	if value == nil {
		return nil
	}
	text := strings.TrimSpace(stringOf(value))
	if text == "" {
		return nil
	}
	if len([]rune(text)) > 64 {
		errors.add("%s: 64文字以内で指定してください。", field)
		return nil
	}
	if strings.ContainsAny(text, "<>&\"'`") {
		errors.add("%s: HTML の記号（< > & \" ' `）は使用できません。", field)
		return nil
	}
	for _, r := range text {
		if r < 0x20 || r == 0x7F {
			errors.add("%s: 制御文字は使用できません。", field)
			return nil
		}
	}
	return &text
}
