package config

// Measurement は計測項目の定義（API_CONTRACT.md §3）。
//
// Python 版 config.MEASUREMENTS と同じ値・同じ順序（order）を持つこと。
// 順序が変わると /meta と values の並びが変わるので差分検出（P5）で落ちる。
type Measurement struct {
	Key         string
	Label       string
	Unit        string
	Decimals    int
	Order       int
	Register    int
	Scale       float64
	Signed      bool
	Min         float64
	Max         float64
	ReferenceOK bool
	ECDereived  bool
	Short       string
}

// Measurements は計測項目を order 昇順で定義する。
var Measurements = []Measurement{
	{"soil_temperature_c", "土壌温度", "°C", 1, 10, 0, 0.1, true, -40.0, 80.0, false, false, "temp"},
	{"soil_moisture_pct", "土壌水分", "%", 1, 20, 1, 0.1, false, 0.0, 100.0, false, false, "moist"},
	{"soil_ec_us_cm", "EC", "µS/cm", 0, 30, 2, 1.0, false, 0.0, 20000.0, false, false, "ec"},
	{"soil_ph", "pH", "pH", 1, 40, 7, 0.1, false, 3.0, 9.0, true, false, "ph"},
	{"nitrogen_est_mg_kg", "窒素 N", "mg/kg", 0, 50, 4, 1.0, false, 0.0, 2000.0, true, true, "n"},
	{"phosphorus_est_mg_kg", "リン P", "mg/kg", 0, 60, 5, 1.0, false, 0.0, 2000.0, true, true, "p"},
	{"potassium_est_mg_kg", "カリウム K", "mg/kg", 0, 70, 6, 1.0, false, 0.0, 2000.0, true, true, "k"},
	{"salt_est_raw", "塩分", "", 0, 80, 3, 1.0, false, 0.0, 20000.0, true, true, "salt"},
}

// MeasurementKeys は計測項目のキーを order 昇順で返す。
func MeasurementKeys() []string {
	keys := make([]string, 0, len(Measurements))
	for _, m := range Measurements {
		keys = append(keys, m.Key)
	}
	return keys
}

// MeasurementByKey はキーから定義を引く。無ければ ok=false。
func MeasurementByKey(key string) (Measurement, bool) {
	for _, m := range Measurements {
		if m.Key == key {
			return m, true
		}
	}
	return Measurement{}, false
}

// QualitySeverity はフラグの重さ（大きいほど悪い）。
var QualitySeverity = map[string]int{
	"ok":                        0,
	"unverified":                1,
	"reference_only":            2,
	"ec_derived_reference_only": 2,
	"low_battery":               3,
	"calibration_expired":       3,
	"stale":                     4,
	"out_of_range":              5,
	"crc_error":                 6,
}

// QualityFlagLabels は画面表示用の日本語ラベル。
var QualityFlagLabels = map[string]string{
	"ok":                        "正常",
	"reference_only":            "参考値",
	"ec_derived_reference_only": "EC由来の参考値",
	"out_of_range":              "範囲外",
	"crc_error":                 "CRC異常",
	"stale":                     "古いデータ",
	"low_battery":               "電池低下",
	"calibration_expired":       "校正期限切れ",
	"unverified":                "未検証",
}

// BadNodeFlags はノード品質を「要確認」に落とすフラグ。
var BadNodeFlags = map[string]bool{
	"crc_error":    true,
	"low_battery":  true,
	"out_of_range": true,
	"stale":        true,
}

// CalibrationDay は校正期限（日）。key が空なら既定。
func CalibrationDays(sensorType string) int {
	if sensorType == "ph" {
		return 60
	}
	return 180
}

// BatteryLowCritMV は電池の危険しきい値（mV）。
const BatteryLowCritMV = 3300.0

// DefaultCrop は既定の作物。
const DefaultCrop = "spinach"
