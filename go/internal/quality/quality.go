// Package quality は品質フラグの算出（API_CONTRACT.md §5.1）。
//
// Python 版 quality.py と同じ判定順序・同じフラグを返すことが要件。
// DB に依存しない純粋関数のみ。
package quality

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/timeutil"
)

const msPerDay = 86_400_000

// Thresholds はアラート判定のしきい値（DB の alert_settings を正とする）。
// P1 では設定読み取りの実装前なので、既定値で動く。P3 で DB から読むようにする。
type Thresholds struct {
	MoistMarginPct      float64
	ECOutLowFactor      float64
	ECOutHighFactor     float64
	PHOutMargin         float64
	BatteryLowWarnPct   float64
	BatteryLowCritPct   float64
	OfflineIntervalFact int
	OfflineMinMinutes   int
}

// DefaultThresholds は config の既定値と同じ（契約 §5.2）。
func DefaultThresholds() Thresholds {
	return Thresholds{
		MoistMarginPct:      5.0,
		ECOutLowFactor:      0.8,
		ECOutHighFactor:     1.3,
		PHOutMargin:         0.3,
		BatteryLowWarnPct:   30.0,
		BatteryLowCritPct:   20.0,
		OfflineIntervalFact: 3,
		OfflineMinMinutes:   15,
	}
}

// OfflineThresholdMS は「この時間受信が無ければ offline」をミリ秒で返す。
//
// Python 版: max(offline_interval_factor × interval, offline_min_minutes) 分。
func OfflineThresholdMS(intervalMinutes float64, t Thresholds) int64 {
	interval := int(intervalMinutes)
	if interval <= 0 {
		interval = config.DefaultIntervalMinutes
	}
	minutes := t.OfflineIntervalFact * interval
	if minutes < t.OfflineMinMinutes {
		minutes = t.OfflineMinMinutes
	}
	return int64(minutes) * 60_000
}

// IsOutOfRange は測定範囲外かを返す（値が nil なら false）。
func IsOutOfRange(key string, value *float64) bool {
	if value == nil {
		return false
	}
	defn, ok := config.MeasurementByKey(key)
	if !ok {
		return false
	}
	return *value < defn.Min || *value > defn.Max
}

func hasError(errors []string, code string) bool {
	for _, item := range errors {
		if strings.EqualFold(item, code) {
			return true
		}
	}
	return false
}

// parseDateMS は `YYYY-MM-DD` または ISO 文字列を epoch ミリ秒にする。
func parseDateMS(value any) (int64, bool) {
	text, ok := value.(string)
	if !ok || text == "" {
		return 0, false
	}
	text = strings.TrimSpace(text)
	if len(text) == 10 && text[4] == '-' && text[7] == '-' {
		text += "T00:00:00+09:00"
	}
	return timeutil.Parse(text)
}

// Numeric は DB から来る数値（int64/float64）を *float64 に変換する。
// nil や変換不能は nil を返す（Python 版の _num と同じ）。
func Numeric(value any) *float64 {
	switch v := value.(type) {
	case nil:
		return nil
	case int64:
		f := float64(v)
		return &f
	case float64:
		return &v
	case bool:
		return nil
	default:
		return nil
	}
}

// FlagsInput は quality_flags の入力。
type FlagsInput struct {
	Values          map[string]*float64
	SensorOK        bool
	Errors          []string
	CalibratedAt    any
	PHCalibratedAt  any
	BatteryPct      *float64
	BatteryMv       *float64
	MeasuredAt      int64
	ReceivedAt      int64
	IntervalMinutes float64
	NowMS           int64
	Backfill        bool
	Thresholds      Thresholds
}

// Flags は計測値の品質フラグを返す（項目キー -> フラグ）。
//
// 値が無い項目にはフラグを付けない（欠測は null のまま）。
func Flags(in FlagsInput) map[string]string {
	flags := make(map[string]string, len(in.Values))
	t := in.Thresholds
	if t == (Thresholds{}) {
		t = DefaultThresholds()
	}

	commBad := !in.SensorOK || hasError(in.Errors, "CRC_ERROR")

	stale := false
	if !in.Backfill && in.MeasuredAt != 0 && in.ReceivedAt != 0 {
		stale = (in.ReceivedAt - in.MeasuredAt) > OfflineThresholdMS(in.IntervalMinutes, t)
	}

	calOther, hasCalOther := parseDateMS(in.CalibratedAt)
	calPH, hasCalPH := parseDateMS(in.PHCalibratedAt)
	if !hasCalPH {
		calPH, hasCalPH = calOther, hasCalOther
	}

	calibrationExpired := false
	if hasCalOther {
		days := float64(in.NowMS-calOther) / msPerDay
		if days > float64(config.CalibrationDays("default")) {
			calibrationExpired = true
		}
	}
	phCalibrationExpired := false
	if hasCalPH {
		days := float64(in.NowMS-calPH) / msPerDay
		if days > float64(config.CalibrationDays("ph")) {
			phCalibrationExpired = true
		}
	}

	lowBattery := false
	if in.BatteryPct != nil {
		lowBattery = *in.BatteryPct < t.BatteryLowCritPct
	}
	if !lowBattery && in.BatteryMv != nil {
		lowBattery = *in.BatteryMv < config.BatteryLowCritMV
	}

	for key, value := range in.Values {
		if value == nil {
			continue
		}
		defn, ok := config.MeasurementByKey(key)
		if !ok {
			continue
		}
		switch {
		case commBad:
			flags[key] = "crc_error"
		case IsOutOfRange(key, value):
			flags[key] = "out_of_range"
		case stale:
			flags[key] = "stale"
		case lowBattery:
			flags[key] = "low_battery"
		case defn.ECDereived:
			flags[key] = "ec_derived_reference_only"
		case key == "soil_ph":
			if phCalibrationExpired {
				flags[key] = "calibration_expired"
			} else {
				flags[key] = "reference_only"
			}
		case calibrationExpired:
			flags[key] = "calibration_expired"
		case !hasCalOther && (key == "soil_temperature_c" || key == "soil_moisture_pct" || key == "soil_ec_us_cm"):
			flags[key] = "unverified"
		}
	}
	return flags
}

// FlagsFromJSON は DB の quality_json（JSON 文字列 or map）を map に戻す。
func FlagsFromJSON(raw any) map[string]string {
	out := map[string]string{}
	switch v := raw.(type) {
	case nil:
		return out
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return out
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(text), &parsed); err != nil {
			return out
		}
		for key, value := range parsed {
			if s, ok := value.(string); ok {
				out[key] = s
			} else {
				out[key] = ""
			}
		}
	case map[string]any:
		for key, value := range v {
			if s, ok := value.(string); ok {
				out[key] = s
			}
		}
	}
	return out
}

// FlagEntry は quality_json の1項目（JSON に書かれた順序を保つ）。
//
// **順序が重要**: Python の worst_flag は「同じ重さなら先に見た方を採る」ので、
// map の反復順（Go ではランダム）に頼ると `reference_only` と
// `ec_derived_reference_only`（同じ重さ2）のどちらが出るかが変わる。
type FlagEntry struct {
	Key   string
	Value string
}

// FlagsOrdered は quality_json を JSON の並び順で返す。
func FlagsOrdered(raw any) []FlagEntry {
	text, ok := raw.(string)
	if !ok || strings.TrimSpace(text) == "" {
		// map の場合は順序情報が無いのでキー昇順（Python 側でも dict の順序は入力順）
		if parsed, ok := raw.(map[string]any); ok {
			keys := make([]string, 0, len(parsed))
			for key := range parsed {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			out := make([]FlagEntry, 0, len(keys))
			for _, key := range keys {
				value, _ := parsed[key].(string)
				out = append(out, FlagEntry{Key: key, Value: value})
			}
			return out
		}
		return nil
	}

	decoder := json.NewDecoder(strings.NewReader(text))
	token, err := decoder.Token()
	if err != nil {
		return nil
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil
	}
	out := make([]FlagEntry, 0, 8)
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return out
		}
		key, _ := keyToken.(string)
		valueToken, err := decoder.Token()
		if err != nil {
			return out
		}
		value, _ := valueToken.(string)
		out = append(out, FlagEntry{Key: key, Value: value})
	}
	return out
}

// BucketQualityOrdered は順序を保ったまま最悪フラグを返す（Python 版と同じ）。
func BucketQualityOrdered(entries []FlagEntry) string {
	values := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Value != "" {
			values = append(values, entry.Value)
		}
	}
	return BucketQuality(values)
}

// WorstFlag は最も重いフラグを返す。
func WorstFlag(flags []string) string {
	worst := "ok"
	worstScore := -1
	for _, flag := range flags {
		score, ok := config.QualitySeverity[flag]
		if !ok {
			score = 0
		}
		if score > worstScore {
			worst = flag
			worstScore = score
		}
	}
	return worst
}

// NodeQualityLabel はノード単位の日本語品質ラベル。
func NodeQualityLabel(flags map[string]string) string {
	has := func(flag string) bool {
		for _, value := range flags {
			if value == flag {
				return true
			}
		}
		return false
	}
	for flag := range config.BadNodeFlags {
		if has(flag) {
			return "要確認"
		}
	}
	if has("calibration_expired") {
		return "要校正"
	}
	return "良好"
}

// NodeQualityLabelFromList はスライス版。
func NodeQualityLabelFromList(flags []string) string {
	for _, flag := range flags {
		if config.BadNodeFlags[flag] {
			return "要確認"
		}
	}
	for _, flag := range flags {
		if flag == "calibration_expired" {
			return "要校正"
		}
	}
	return "良好"
}

// BucketQuality はバケット内の最悪フラグを返す。
//
// Python 版と同じく、low_battery / calibration_expired / unverified / stale の扱いだけ
// 個別に丸める（unverified は reference_only に読み替える）。
func BucketQuality(flags []string) string {
	values := make([]string, 0, len(flags))
	for _, flag := range flags {
		if flag != "" {
			values = append(values, flag)
		}
	}
	if len(values) == 0 {
		return "ok"
	}
	worst := WorstFlag(values)
	switch worst {
	case "low_battery", "calibration_expired", "stale":
		return worst
	case "unverified":
		return "reference_only"
	}
	return worst
}

// RoundDecimal は Python の round(x, digits) に一致させる。
//
// Python の round は「2進値の正確な10進展開に対して最近接偶数丸め」を行う。
// Go の strconv.FormatFloat('f', digits) も同じ規則なので、文字列経由で丸める。
// （0.5 を足して切り捨てる実装では 47.5625 -> 47.563 になり Python と食い違う）
func RoundDecimal(v float64, digits int) float64 {
	text := strconv.FormatFloat(v, 'f', digits, 64)
	parsed, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return v
	}
	return parsed
}
