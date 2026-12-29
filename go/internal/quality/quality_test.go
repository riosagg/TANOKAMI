// quality パッケージの単体テスト（Python 版と同じ判定になることを確認する）。
package quality

import (
	"testing"

	"tanokami/internal/config"
	"tanokami/internal/timeutil"
)

// TestOfflineThreshold は max(factor × interval, floor) を確認する。
func TestOfflineThreshold(t *testing.T) {
	thresholds := DefaultThresholds()
	cases := []struct {
		interval float64
		wantMin  int64
	}{
		{5, 15},  // 3×5=15
		{10, 30}, // 3×10=30
		{1, 15},  // 3×1=3 < 15 → 15
		{0, 15},  // 既定5分 → 15
		{60, 180},
	}
	for _, tc := range cases {
		got := OfflineThresholdMS(tc.interval, thresholds)
		if got != tc.wantMin*60_000 {
			t.Fatalf("interval=%v: %d, want %d", tc.interval, got, tc.wantMin*60_000)
		}
	}
}

// TestFlagsPrecedence は判定順序を確認する（CRC > 範囲外 > stale > 電池 > EC由来 > pH > 校正 > 未検証）。
func TestFlagsPrecedence(t *testing.T) {
	now := timeutil.MustParse("2026-11-28T12:00:00+09:00")
	value := 35.0

	// 正常な水分（校正日が新しい）
	flags := Flags(FlagsInput{
		Values:         map[string]*float64{"soil_moisture_pct": &value},
		SensorOK:       true,
		CalibratedAt:   "2026-11-01",
		PHCalibratedAt: "2026-11-01",
		MeasuredAt:     now,
		ReceivedAt:     now,
		NowMS:          now,
		Thresholds:     DefaultThresholds(),
	})
	if flags["soil_moisture_pct"] != "" {
		t.Fatalf("正常値にフラグが付いた: %q", flags["soil_moisture_pct"])
	}

	// CRC 異常は最優先
	flags = Flags(FlagsInput{
		Values:       map[string]*float64{"soil_moisture_pct": &value},
		SensorOK:     false,
		Errors:       []string{"CRC_ERROR"},
		CalibratedAt: "2026-11-01",
		MeasuredAt:   now,
		ReceivedAt:   now,
		NowMS:        now,
		Thresholds:   DefaultThresholds(),
	})
	if flags["soil_moisture_pct"] != "crc_error" {
		t.Fatalf("crc_error にならない: %q", flags["soil_moisture_pct"])
	}
}

// TestMissingValuesGetNoFlag は欠測（nil）にフラグを付けないことを確認する（不変条件）。
func TestMissingValuesGetNoFlag(t *testing.T) {
	now := timeutil.MustParse("2026-11-28T12:00:00+09:00")
	flags := Flags(FlagsInput{
		Values: map[string]*float64{
			"soil_moisture_pct":  nil,
			"soil_temperature_c": nil,
		},
		SensorOK:   true,
		MeasuredAt: now,
		ReceivedAt: now,
		NowMS:      now,
		Thresholds: DefaultThresholds(),
	})
	if len(flags) != 0 {
		t.Fatalf("欠測にフラグが付いた: %v", flags)
	}
}

// TestOutOfRange は測定範囲の境界を確認する（契約 §3）。
func TestOutOfRange(t *testing.T) {
	low := -40.0
	high := 80.0
	below := -40.1
	above := 80.1

	if IsOutOfRange("soil_temperature_c", &low) {
		t.Fatal("下限は範囲内")
	}
	if IsOutOfRange("soil_temperature_c", &high) {
		t.Fatal("上限は範囲内")
	}
	if !IsOutOfRange("soil_temperature_c", &below) {
		t.Fatal("下限未満は範囲外")
	}
	if !IsOutOfRange("soil_temperature_c", &above) {
		t.Fatal("上限超は範囲外")
	}
	if IsOutOfRange("soil_temperature_c", nil) {
		t.Fatal("nil は範囲外ではない")
	}
}

// TestECDerivedAndPH は参考値の区別を確認する（不変条件）。
func TestECDerivedAndPH(t *testing.T) {
	now := timeutil.MustParse("2026-11-28T12:00:00+09:00")
	n := 350.0
	ph := 6.5

	flags := Flags(FlagsInput{
		Values:         map[string]*float64{"nitrogen_est_mg_kg": &n, "soil_ph": &ph},
		SensorOK:       true,
		CalibratedAt:   "2026-11-01",
		PHCalibratedAt: "2026-11-01",
		MeasuredAt:     now,
		ReceivedAt:     now,
		NowMS:          now,
		Thresholds:     DefaultThresholds(),
	})
	if flags["nitrogen_est_mg_kg"] != "ec_derived_reference_only" {
		t.Fatalf("N は EC 由来の参考値: %q", flags["nitrogen_est_mg_kg"])
	}
	if flags["soil_ph"] != "reference_only" {
		t.Fatalf("pH は参考値: %q", flags["soil_ph"])
	}
}

// TestCalibrationExpired は校正期限（pH 60日 / その他 180日）を確認する。
func TestCalibrationExpired(t *testing.T) {
	now := timeutil.MustParse("2026-11-28T12:00:00+09:00")
	moist := 35.0
	ph := 6.5

	// 200日前に校正 → 温度・水分は期限切れ
	flags := Flags(FlagsInput{
		Values:         map[string]*float64{"soil_moisture_pct": &moist, "soil_ph": &ph},
		SensorOK:       true,
		CalibratedAt:   "2026-05-01",
		PHCalibratedAt: "2026-05-01",
		MeasuredAt:     now,
		ReceivedAt:     now,
		NowMS:          now,
		Thresholds:     DefaultThresholds(),
	})
	if flags["soil_moisture_pct"] != "calibration_expired" {
		t.Fatalf("水分は校正期限切れ: %q", flags["soil_moisture_pct"])
	}
	if flags["soil_ph"] != "calibration_expired" {
		t.Fatalf("pH は校正期限切れ: %q", flags["soil_ph"])
	}
}

// TestBucketQualityTieBreak は同点時に「先に見た方」が採られることを確認する。
//
// Python の worst_flag は同じ重さなら先勝ち。reference_only と
// ec_derived_reference_only は同じ重さ2なので、順序で結果が変わる。
func TestBucketQualityTieBreak(t *testing.T) {
	entries := []FlagEntry{
		{Key: "soil_ph", Value: "reference_only"},
		{Key: "nitrogen_est_mg_kg", Value: "ec_derived_reference_only"},
	}
	if got := BucketQualityOrdered(entries); got != "reference_only" {
		t.Fatalf("先勝ちになっていない: %q", got)
	}

	// 逆順なら ec_derived_reference_only が勝つ
	reversed := []FlagEntry{
		{Key: "nitrogen_est_mg_kg", Value: "ec_derived_reference_only"},
		{Key: "soil_ph", Value: "reference_only"},
	}
	if got := BucketQualityOrdered(reversed); got != "ec_derived_reference_only" {
		t.Fatalf("逆順の先勝ちになっていない: %q", got)
	}
}

// TestNodeQualityLabel は「要確認 / 要校正 / 良好」の判定を確認する。
func TestNodeQualityLabel(t *testing.T) {
	if got := NodeQualityLabel(map[string]string{"soil_moisture_pct": "out_of_range"}); got != "要確認" {
		t.Fatalf("範囲外は要確認: %q", got)
	}
	if got := NodeQualityLabel(map[string]string{"soil_moisture_pct": "calibration_expired"}); got != "要校正" {
		t.Fatalf("校正期限切れは要校正: %q", got)
	}
	if got := NodeQualityLabel(map[string]string{"soil_ph": "reference_only"}); got != "良好" {
		t.Fatalf("参考値のみは良好: %q", got)
	}
	if got := NodeQualityLabel(nil); got != "良好" {
		t.Fatalf("空は良好: %q", got)
	}
}

// TestMeasurementCatalog は契約 §3 の8項目と範囲を確認する。
func TestMeasurementCatalog(t *testing.T) {
	if len(config.Measurements) != 8 {
		t.Fatalf("計測項目 = %d, want 8", len(config.Measurements))
	}
	keys := config.MeasurementKeys()
	want := []string{
		"soil_temperature_c", "soil_moisture_pct", "soil_ec_us_cm", "soil_ph",
		"nitrogen_est_mg_kg", "phosphorus_est_mg_kg", "potassium_est_mg_kg", "salt_est_raw",
	}
	for i, key := range want {
		if keys[i] != key {
			t.Fatalf("順序が違う: %d = %q, want %q", i, keys[i], key)
		}
	}
}
