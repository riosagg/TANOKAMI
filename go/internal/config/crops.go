package config

// CropProfile は作物プロファイル（API_CONTRACT.md §4.8 / §5.2）。
//
// DB の crop_profiles が正だが、P1 では設定の読み取り（settings パッケージ）を
// 実装する前段として config の既定値を持つ。Python 版 config.CROP_PROFILES と同じ値。
type CropProfile struct {
	Label       string
	Required    []string
	Recommended []string
	Ranges      map[string][2]float64
}

// CropOrder は組み込み作物の表示順（Python 版 CROP_PROFILES の定義順）。
var CropOrder = []string{"spinach", "komatsuna", "lettuce"}

// CropProfiles は組み込み3作物。
var CropProfiles = map[string]CropProfile{
	"spinach": {
		Label:       "ほうれん草",
		Required:    []string{"moist", "temp", "ph"},
		Recommended: []string{"ec"},
		Ranges: map[string][2]float64{
			"moist": {30.0, 35.0},
			"temp":  {15.0, 22.0},
			"ph":    {6.3, 7.0},
			"ec":    {300.0, 600.0},
		},
	},
	"komatsuna": {
		Label:       "小松菜",
		Required:    []string{"moist", "temp"},
		Recommended: []string{"ph", "ec"},
		Ranges: map[string][2]float64{
			"moist": {30.0, 38.0},
			"temp":  {15.0, 22.0},
			"ph":    {6.0, 7.0},
			"ec":    {300.0, 700.0},
		},
	},
	"lettuce": {
		Label:       "リーフレタス",
		Required:    []string{"moist", "temp", "ec"},
		Recommended: []string{"ph"},
		Ranges: map[string][2]float64{
			"moist": {35.0, 45.0},
			"temp":  {15.0, 22.0},
			"ph":    {6.0, 7.0},
			"ec":    {400.0, 800.0},
		},
	},
}

// CropLabel は作物の日本語ラベル。未知の作物はキーをそのまま返す。
func CropLabel(crop string) string {
	if profile, ok := CropProfiles[crop]; ok {
		return profile.Label
	}
	if crop == "" {
		return CropProfiles[DefaultCrop].Label
	}
	return crop
}

// NodeSensors は機種ごとの搭載センサー（config で補う場合のみ使う）。
var NodeSensors = map[string][]string{
	"node-01": {"moist", "temp", "ph", "ec", "co2"},
	"node-02": {"moist", "temp", "ph", "ec"},
	"node-03": {"moist", "temp", "ph", "ec"},
	"node-04": {"moist", "temp", "ph"},
	"node-05": {"moist", "temp", "ph", "ec", "co2"},
	"node-06": {"moist", "temp"},
	"node-07": {"moist", "temp", "ph", "ec", "n", "p", "k"},
	"node-08": {"moist", "temp", "ph", "ec"},
	"node-09": {"moist", "temp", "ph", "ec", "co2"},
	"node-10": {"moist", "temp"},
	"node-11": {"moist", "temp", "ph", "ec", "co2"},
	"node-12": {"moist", "temp", "ph", "ec", "n", "p", "k"},
}

// LongToShort は計測項目キー -> センサー種別キー。
var LongToShort = map[string]string{
	"soil_temperature_c":   "temp",
	"soil_moisture_pct":    "moist",
	"soil_ec_us_cm":        "ec",
	"soil_ph":              "ph",
	"nitrogen_est_mg_kg":   "n",
	"phosphorus_est_mg_kg": "p",
	"potassium_est_mg_kg":  "k",
	"salt_est_raw":         "salt",
}

// SensorTypes は組み込み8種（DB に無い場合のフォールバック）。
var SensorTypes = []map[string]any{
	{"key": "moist", "name": "土壌水分", "units": []string{"pct"}, "unit": "pct", "calDays": 180},
	{"key": "temp", "name": "地温", "units": []string{"c", "f"}, "unit": "c", "calDays": 180},
	{"key": "ph", "name": "pH", "units": []string{"none"}, "unit": "none", "calDays": 60},
	{"key": "ec", "name": "EC", "units": []string{"us", "ms"}, "unit": "us", "calDays": 180},
	{"key": "n", "name": "窒素 N", "units": []string{"mgkg"}, "unit": "mgkg", "calDays": 180},
	{"key": "p", "name": "リン P", "units": []string{"mgkg"}, "unit": "mgkg", "calDays": 180},
	{"key": "k", "name": "カリウム K", "units": []string{"mgkg"}, "unit": "mgkg", "calDays": 180},
	{"key": "co2", "name": "CO2", "units": []string{"ppm"}, "unit": "ppm", "calDays": 180},
}
