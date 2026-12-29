package config

// AlertType の定義（API_CONTRACT.md §5.2）。
const (
	AlertCommStop     = "comm_stop"
	AlertMoistLow     = "moist_low"
	AlertMoistWarnLow = "moist_warn_low"
	AlertMoistHigh    = "moist_high"
	AlertECOut        = "ec_out"
	AlertPHOut        = "ph_out"
	AlertBatteryLow   = "battery_low"
	AlertCalExpired   = "cal_expired"
)

// AlertTypes は全種別（順序は Python 版と同じ）。
var AlertTypes = []string{
	AlertCommStop, AlertMoistLow, AlertMoistWarnLow, AlertMoistHigh,
	AlertECOut, AlertPHOut, AlertBatteryLow, AlertCalExpired,
}

// HealthTypes は計測値に依存しない監視系。
var HealthTypes = []string{AlertCommStop, AlertBatteryLow, AlertCalExpired}

// MeasurementTypes は計測値系（受信時に評価する）。
var MeasurementTypes = []string{
	AlertMoistLow, AlertMoistWarnLow, AlertMoistHigh, AlertECOut, AlertPHOut,
}

// AlertTitles は一覧の見出し。
var AlertTitles = map[string]string{
	AlertCommStop:     "通信が停止",
	AlertMoistLow:     "土壌水分が下限を下回る",
	AlertMoistWarnLow: "土壌水分が下限未満",
	AlertMoistHigh:    "土壌水分が上限を上回る",
	AlertECOut:        "ECが目安範囲外",
	AlertPHOut:        "pHが目安範囲外",
	AlertBatteryLow:   "電池残量の低下",
	AlertCalExpired:   "校正期限の超過",
}

// AlertSeverity は既定の重要度。
var AlertSeverity = map[string]string{
	AlertCommStop:     "注意",
	AlertMoistLow:     "注意",
	AlertMoistWarnLow: "情報",
	AlertMoistHigh:    "注意",
	AlertECOut:        "情報",
	AlertPHOut:        "情報",
	AlertBatteryLow:   "情報",
	AlertCalExpired:   "情報",
}

// AlertActions は「次に取る行動」。画面がそのまま表示する。
var AlertActions = map[string]string{
	AlertCommStop:     "子機の電源とアンテナを確認し、再同期を試してください。改善しない場合は設置位置の電波状況を確認します。",
	AlertMoistLow:     "測定位置の土の状態を確かめ、直近の水分の推移と見比べてください。",
	AlertMoistWarnLow: "前後の測定値と比べて、下限を下回った状態が続いているか確認してください。",
	AlertMoistHigh:    "測定位置の土の状態と、水分が上限を超えた時刻を確認してください。",
	AlertECOut:        "ECの推移と同じ時間帯の土壌水分を見比べてください。ECだけでは肥料の過不足は分かりません。",
	AlertPHOut:        "土壌pHは参考値です。測定の推移と、最後に校正した日を確認してください。",
	AlertBatteryLow:   "電池残量が低下しています。交換時期を計画してください。",
	AlertCalExpired:   "画面の期限は登録した校正日から計算した目安です。機器の説明書で校正方法を確認してください。",
}

// QualityFlags は語彙（順序は Python 版と同じ）。
var QualityFlags = []string{
	"crc_error", "out_of_range", "stale", "calibration_expired",
	"low_battery", "ec_derived_reference_only", "reference_only", "unverified",
}

// DisplayID は device_id -> 表示ID（soil-node-01 -> node-01）。
func DisplayID(deviceID string) string {
	if len(deviceID) > len("soil-") && deviceID[:len("soil-")] == "soil-" {
		return deviceID[len("soil-"):]
	}
	return deviceID
}
