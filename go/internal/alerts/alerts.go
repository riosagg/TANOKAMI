// Package alerts はアラート判定と DB 反映（API_CONTRACT.md §5.2）。
//
// Python 版 alerts.py と同じ判定式・同じ自動解決の挙動を返すことが要件。
// 判定（純粋関数）と反映（DB）を分ける構成も同じ。
package alerts

import (
	"context"
	"fmt"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/settings"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

const msPerDay = 86_400_000

// Evaluation は「どの種別が、どんな説明で出ているか」。
type Evaluation map[string]string

// SyncResult は反映結果（Python 版と同じ3キー）。
type SyncResult struct {
	Created  []string `json:"created"`
	Updated  []string `json:"updated"`
	Resolved []string `json:"resolved"`
}

// Service は判定と反映を担う。
type Service struct {
	Store    *store.Store
	Settings *settings.Service
}

// New は Service を作る。
func New(st *store.Store, set *settings.Service) *Service {
	return &Service{Store: st, Settings: set}
}

// fmt0 は `%.0f` 相当（小数0桁で四捨五入）。
func fmt0(v float64) string { return fmt.Sprintf("%.0f", v) }

// fmt1 は `%.1f` 相当。
func fmt1(v float64) string { return fmt.Sprintf("%.1f", v) }

// rangeOf は作物の目安帯（DB 優先、無ければ config）。
//
// P1 では config 固定だったが、P3 で settings.CropRanges を通すようにした。
// これで設定画面の目安帯変更がアラート判定に即反映される。
func (s *Service) rangeOf(ctx context.Context, crop string) map[string][2]float64 {
	return s.Settings.CropRanges(ctx, crop)
}

// EvaluateMeasurementRules は計測値系（水分 / EC / pH）だけを評価する。
//
// 監視系（通信停止・電池・校正期限）は EvaluateHealthRules が担当する。
// 呼び出し元を分けることで、片方の評価が他方のアラートを自動解決しない。
func (s *Service) EvaluateMeasurementRules(
	ctx context.Context, device store.Row, values map[string]any, thresholds quality.Thresholds,
) Evaluation {
	found := Evaluation{}
	ranges := s.rangeOf(ctx, strVal(device, "crop"))

	// --- 土壌水分 ---
	if moisture, ok := numeric(values["soil_moisture_pct"]); ok {
		band, has := ranges["moist"]
		if has {
			low, high := band[0], band[1]
			switch {
			case moisture < low-thresholds.MoistMarginPct:
				found[config.AlertMoistLow] = fmt.Sprintf(
					"土壌水分 %s%% が目安下限 %s%% を下回っています（差は%sポイント超）。",
					fmt1(moisture), fmt1(low), fmt0(thresholds.MoistMarginPct))
			case moisture < low:
				found[config.AlertMoistWarnLow] = fmt.Sprintf(
					"土壌水分 %s%% が目安下限 %s%% を下回っています。", fmt1(moisture), fmt1(low))
			case moisture > high+thresholds.MoistMarginPct:
				found[config.AlertMoistHigh] = fmt.Sprintf(
					"土壌水分 %s%% が目安上限 %s%% を上回っています（差は%sポイント超）。",
					fmt1(moisture), fmt1(high), fmt0(thresholds.MoistMarginPct))
			}
		}
	}

	// --- EC（参考値） ---
	if ec, ok := numeric(values["soil_ec_us_cm"]); ok {
		band, has := ranges["ec"]
		if has {
			low, high := band[0], band[1]
			if ec < low*thresholds.ECOutLowFactor || ec > high*thresholds.ECOutHighFactor {
				found[config.AlertECOut] = fmt.Sprintf(
					"EC %s µS/cm が目安 %s〜%s µS/cm の範囲外です。",
					fmt0(ec), fmt0(low), fmt0(high))
			}
		}
	}

	// --- pH（参考値） ---
	if ph, ok := numeric(values["soil_ph"]); ok {
		band, has := ranges["ph"]
		if has {
			low, high := band[0], band[1]
			if ph < low-thresholds.PHOutMargin || ph > high+thresholds.PHOutMargin {
				found[config.AlertPHOut] = fmt.Sprintf(
					"pH %s が目安 %s〜%s の範囲外です。土壌pHは参考値です。",
					fmt1(ph), fmt1(low), fmt1(high))
			}
		}
	}
	return found
}

// EvaluateHealthRules は計測値に依存しない監視系（通信停止・電池・校正期限）を評価する。
func (s *Service) EvaluateHealthRules(
	device store.Row, lastSeenMS int64, hasLastSeen bool, batteryPct *float64,
	nowMS int64, thresholds quality.Thresholds,
) Evaluation {
	found := Evaluation{}
	interval := effectiveInterval(device)

	if hasLastSeen && lastSeenMS != 0 {
		gap := nowMS - lastSeenMS
		if gap > quality.OfflineThresholdMS(float64(interval), thresholds) {
			hours := float64(gap) / 3_600_000
			var waited string
			if hours >= 1 {
				waited = fmt.Sprintf("%.1f時間", hours)
			} else {
				waited = fmt.Sprintf("%d分", int(gap/60_000))
			}
			found[config.AlertCommStop] = fmt.Sprintf(
				"最終受信 %s。%s受信がありません。電池と設置状態を確認してください。",
				timeutil.ShortTS(lastSeenMS), waited)
		}
	}

	if batteryPct != nil && *batteryPct < thresholds.BatteryLowWarnPct {
		note := "交換時期を計画してください。"
		if *batteryPct < thresholds.BatteryLowCritPct {
			note = "直ちに交換してください。"
		}
		found[config.AlertBatteryLow] = fmt.Sprintf("電池残量 %s%%。%s", fmt0(*batteryPct), note)
	}

	cal := strVal(device, "ph_calibrated_at")
	if cal == "" {
		cal = strVal(device, "calibrated_at")
	}
	if cal != "" {
		if calMS, ok := timeutil.Parse(cal); ok {
			days := float64(nowMS-calMS) / msPerDay
			limit := config.CalibrationDays("ph")
			if days > float64(limit) {
				found[config.AlertCalExpired] = fmt.Sprintf(
					"pH の校正から %d日経過しています（目安 %d日）。",
					int(days), limit)
			}
		}
	}
	return found
}

// Severity は種別ごとの重要度（電池だけ値で昇格する）。
func Severity(typeKey string, values map[string]any, thresholds quality.Thresholds) string {
	if typeKey == config.AlertBatteryLow {
		if battery, ok := numeric(values["battery_pct"]); ok {
			if battery < thresholds.BatteryLowCritPct {
				return "注意"
			}
		}
	}
	return config.AlertSeverity[typeKey]
}

// SyncAlerts は判定結果を DB に反映する（作成・更新・自動解決）。
//
// types を渡すと、その種別だけを対象にする（計測値系と監視系を別ループから更新する）。
func (s *Service) SyncAlerts(
	ctx context.Context, device store.Row, evaluations Evaluation,
	values map[string]any, nowMS int64, types []string, thresholds quality.Thresholds,
) (SyncResult, error) {
	result := SyncResult{Created: []string{}, Updated: []string{}, Resolved: []string{}}
	deviceID := strVal(device, "device_id")
	targets := types
	if targets == nil {
		targets = config.AlertTypes
	}

	for _, typeKey := range targets {
		detail, active := evaluations[typeKey]
		existing, err := s.Store.OpenAlert(ctx, deviceID, typeKey)
		if err != nil {
			return result, err
		}
		if active {
			severity := Severity(typeKey, values, thresholds)
			if existing == nil {
				if err := s.Store.CreateAlert(ctx, store.Row{
					"device_id":   deviceID,
					"type":        typeKey,
					"severity":    severity,
					"title":       config.AlertTitles[typeKey],
					"detail":      detail,
					"state":       "unconfirmed",
					"detected_at": nowMS,
					"updated_at":  nowMS,
				}); err != nil {
					return result, err
				}
				result.Created = append(result.Created, typeKey)
				continue
			}
			if strVal(existing, "severity") != severity || strVal(existing, "detail") != detail {
				if err := s.Store.RefreshAlert(ctx, intVal(existing, "id"), severity, detail); err != nil {
					return result, err
				}
			}
			result.Updated = append(result.Updated, typeKey)
			continue
		}
		if existing != nil {
			autoDetail := strVal(existing, "detail") + " → 条件解消のため自動復旧。"
			if err := s.Store.ResolveAlert(ctx, intVal(existing, "id"), autoDetail, true); err != nil {
				return result, err
			}
			result.Resolved = append(result.Resolved, typeKey)
		}
	}
	return result, nil
}

// numeric は DB/JSON の値を float64 にする（bool と nil は無効）。
func numeric(v any) (float64, bool) {
	switch n := v.(type) {
	case nil:
		return 0, false
	case bool:
		return 0, false
	case int64:
		return float64(n), true
	case float64:
		if n != n {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

// effectiveInterval は判定に使う周期（申告値 > 設定値 > 既定値）。
func effectiveInterval(device store.Row) int {
	if reported, ok := intOf(device["reported_interval_minutes"]); ok && reported != 0 {
		return clamp(int(reported))
	}
	if configured, ok := intOf(device["interval_minutes"]); ok && configured != 0 {
		return clamp(int(configured))
	}
	return config.DefaultIntervalMinutes
}

func clamp(v int) int {
	if v < 1 {
		return 1
	}
	if v > 1440 {
		return 1440
	}
	return v
}

func intOf(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case float64:
		return int64(n), true
	}
	return 0, false
}

func strVal(row store.Row, key string) string {
	if row == nil {
		return ""
	}
	if s, ok := row[key].(string); ok {
		return s
	}
	return ""
}

func intVal(row store.Row, key string) int64 {
	if row == nil {
		return 0
	}
	if v, ok := intOf(row[key]); ok {
		return v
	}
	return 0
}
