// Package settings は圃場設定・作物プロファイル・しきい値の読み取り。
//
// Python 版 settings.py と同じく「DB が正、無ければ config にフォールバック」。
//
// **リクエスト内キャッシュ**:
// 判定に使うしきい値・作物カタログは1リクエストの中で何度も参照される
// （子機1台ごとに crop_label / thresholds を引くため、/nodes で12台なら24回）。
// 同じリクエスト中に設定が変わることはないので、リクエスト単位でキャッシュする。
// 書き込み系は保存後に Invalidate を呼び、**保存直後の応答には新しい値を返す**。
//
// Python の ContextVar に相当するものとして、Go では context.Context に
// キャッシュ（map + mutex）を載せる。
package settings

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/store"
)

// Service は設定の読み取りを担う。
type Service struct {
	Store *store.Store
}

// New は Service を作る。
func New(st *store.Store) *Service { return &Service{Store: st} }

// cache はリクエスト内キャッシュ。値は読み込み済みの設定。
type cache struct {
	mu     sync.Mutex
	values map[string]any
}

type cacheKey struct{}

// RequestScope は1リクエスト分のキャッシュを持つ context を返す。
//
// ミドルウェアがリクエスト開始時に呼び、終了時に破棄される
// （context が捨てられればキャッシュも GC される）。
func RequestScope(ctx context.Context) context.Context {
	return context.WithValue(ctx, cacheKey{}, &cache{values: map[string]any{}})
}

// Invalidate は設定を書き換えた直後に呼ぶ（同一リクエスト内のキャッシュを捨てる）。
func Invalidate(ctx context.Context) {
	if c, ok := ctx.Value(cacheKey{}).(*cache); ok && c != nil {
		c.mu.Lock()
		c.values = map[string]any{}
		c.mu.Unlock()
	}
}

// cached はキャッシュがあれば使い、無ければ factory を実行して保持する。
//
// **リクエスト外（バックグラウンド処理・テスト）はキャッシュしない**
// （Python 版 _cached と同じ）。
func cached[T any](ctx context.Context, key string, factory func() T) T {
	c, ok := ctx.Value(cacheKey{}).(*cache)
	if !ok || c == nil {
		return factory()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if value, found := c.values[key]; found {
		if typed, ok := value.(T); ok {
			return typed
		}
	}
	value := factory()
	c.values[key] = value
	return value
}

// Farm は圃場設定。
type Farm struct {
	FarmName        string
	AreaText        string
	PlantedAt       any
	FarmNote        string
	DefaultCrop     string
	IntervalMinutes int
	Units           string
	MapRows         int
	MapCols         int
}

// Farm は圃場設定を読む（DB 優先、無ければ config）。
func (s *Service) Farm(ctx context.Context) Farm {
	return cached(ctx, "farm", func() Farm {
		out := Farm{
			FarmName:        config.FarmName,
			FarmNote:        "",
			DefaultCrop:     config.DefaultCrop,
			IntervalMinutes: config.DefaultIntervalMinutes,
			Units:           "°C / %",
			MapRows:         3,
			MapCols:         4,
		}
		rows, err := s.Store.QueryRows(ctx,
			"SELECT * FROM farm_settings WHERE profile = 'default'")
		if err != nil || len(rows) == 0 {
			rows, err = s.Store.QueryRows(ctx, "SELECT * FROM farm_settings LIMIT 1")
			if err != nil || len(rows) == 0 {
				return out
			}
		}
		row := rows[0]
		if v := strOf(row["farm_name"]); v != "" {
			out.FarmName = v
		}
		out.AreaText = strOf(row["area_text"])
		if v := row["planted_at"]; v != nil {
			out.PlantedAt = v
		}
		out.FarmNote = strOf(row["farm_note"])
		if v := strOf(row["default_crop"]); v != "" {
			out.DefaultCrop = v
		}
		if v, ok := intOf(row["interval_minutes"]); ok && v > 0 {
			out.IntervalMinutes = int(v)
		}
		if v := strOf(row["units"]); v != "" {
			out.Units = v
		}
		if v, ok := intOf(row["map_rows"]); ok && v > 0 {
			out.MapRows = int(v)
		}
		if v, ok := intOf(row["map_cols"]); ok && v > 0 {
			out.MapCols = int(v)
		}
		return out
	})
}

// Thresholds はアラート判定のしきい値を読む（DB 優先）。
func (s *Service) Thresholds(ctx context.Context) quality.Thresholds {
	return cached(ctx, "thresholds", func() quality.Thresholds {
		out := quality.DefaultThresholds()
		rows, err := s.Store.QueryRows(ctx,
			"SELECT * FROM alert_settings WHERE profile = 'default'")
		if err != nil || len(rows) == 0 {
			rows, err = s.Store.QueryRows(ctx, "SELECT * FROM alert_settings LIMIT 1")
			if err != nil || len(rows) == 0 {
				return out
			}
		}
		row := rows[0]
		if v, ok := floatOf(row["moist_margin_pct"]); ok && v != 0 {
			out.MoistMarginPct = v
		}
		if v, ok := floatOf(row["ec_out_low_factor"]); ok && v != 0 {
			out.ECOutLowFactor = v
		}
		if v, ok := floatOf(row["ec_out_high_factor"]); ok && v != 0 {
			out.ECOutHighFactor = v
		}
		if v, ok := floatOf(row["ph_out_margin"]); ok && v != 0 {
			out.PHOutMargin = v
		}
		if v, ok := floatOf(row["battery_low_warn_pct"]); ok && v != 0 {
			out.BatteryLowWarnPct = v
		}
		if v, ok := floatOf(row["battery_low_crit_pct"]); ok && v != 0 {
			out.BatteryLowCritPct = v
		}
		if v, ok := intOf(row["offline_interval_factor"]); ok && v > 0 {
			out.OfflineIntervalFact = int(v)
		}
		if v, ok := intOf(row["offline_min_minutes"]); ok && v > 0 {
			out.OfflineMinMinutes = int(v)
		}
		return out
	})
}

// ThresholdsMap は /settings と /meta に出す形（Python 版と同じキー）。
func (s *Service) ThresholdsMap(ctx context.Context) map[string]any {
	t := s.Thresholds(ctx)
	return map[string]any{
		"moist_margin_pct":        t.MoistMarginPct,
		"ec_out_low_factor":       t.ECOutLowFactor,
		"ec_out_high_factor":      t.ECOutHighFactor,
		"ph_out_margin":           t.PHOutMargin,
		"battery_low_warn_pct":    t.BatteryLowWarnPct,
		"battery_low_crit_pct":    t.BatteryLowCritPct,
		"offline_interval_factor": t.OfflineIntervalFact,
		"offline_min_minutes":     t.OfflineMinMinutes,
	}
}

// CropProfile は作物プロファイル（DB の crop_profiles が正）。
type CropProfile struct {
	Crop        string
	Label       string
	Required    []string
	Recommended []string
	Ranges      map[string][2]float64
	Builtin     bool
}

// Crops は作物プロファイル一覧（sort_order 順）。
func (s *Service) Crops(ctx context.Context) ([]CropProfile, error) {
	type result struct {
		crops []CropProfile
		err   error
	}
	loaded := cached(ctx, "crops", func() result {
		rows, err := s.Store.QueryRows(ctx,
			"SELECT * FROM crop_profiles ORDER BY sort_order ASC, crop ASC")
		if err != nil {
			return result{err: err}
		}
		if len(rows) == 0 {
			// DB に無ければ config の組み込み3作物（順序は安定させる）
			out := make([]CropProfile, 0, len(config.CropProfiles))
			for _, key := range config.CropOrder {
				profile := config.CropProfiles[key]
				out = append(out, CropProfile{
					Crop:        key,
					Label:       profile.Label,
					Required:    profile.Required,
					Recommended: profile.Recommended,
					Ranges:      profile.Ranges,
					Builtin:     true,
				})
			}
			return result{crops: out}
		}
		out := make([]CropProfile, 0, len(rows))
		for _, row := range rows {
			out = append(out, CropProfile{
				Crop:        strOf(row["crop"]),
				Label:       strOf(row["label"]),
				Required:    jsonStrings(strOf(row["required_json"])),
				Recommended: jsonStrings(strOf(row["recommended_json"])),
				Ranges:      jsonRanges(strOf(row["ranges_json"])),
				Builtin:     boolOf(row["builtin"]),
			})
		}
		return result{crops: out}
	})
	return loaded.crops, loaded.err
}

// CropLabel は作物のラベル（DB 優先）。
//
// 未知の作物は既定作物のラベルにフォールバックする（Python 版 config.crop_label と同じ）。
func (s *Service) CropLabel(ctx context.Context, crop string) string {
	key := crop
	if key == "" {
		key = config.DefaultCrop
	}
	crops, err := s.Crops(ctx)
	if err == nil {
		for _, profile := range crops {
			if profile.Crop == key {
				return profile.Label
			}
		}
		for _, profile := range crops {
			if profile.Crop == config.DefaultCrop {
				return profile.Label
			}
		}
	}
	return config.CropLabel(crop)
}

// CropRanges は作物の目安帯（DB 優先、無ければ config）。
//
// 空の帯は無効として config にフォールバックする（Python 版 crop_ranges と同じ）。
func (s *Service) CropRanges(ctx context.Context, crop string) map[string][2]float64 {
	key := crop
	if key == "" {
		key = config.DefaultCrop
	}
	crops, err := s.Crops(ctx)
	if err == nil {
		for _, profile := range crops {
			if profile.Crop == key {
				if len(profile.Ranges) > 0 {
					return profile.Ranges
				}
				break
			}
		}
		for _, profile := range crops {
			if profile.Crop == config.DefaultCrop && len(profile.Ranges) > 0 {
				return profile.Ranges
			}
		}
	}
	if profile, ok := config.CropProfiles[key]; ok {
		return profile.Ranges
	}
	return config.CropProfiles[config.DefaultCrop].Ranges
}

func jsonStrings(raw string) []string {
	out := []string{}
	if raw == "" {
		return out
	}
	var parsed []any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return out
	}
	for _, item := range parsed {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func jsonRanges(raw string) map[string][2]float64 {
	out := map[string][2]float64{}
	if raw == "" {
		return out
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return out
	}
	for key, value := range parsed {
		items, ok := value.([]any)
		if !ok || len(items) != 2 {
			continue
		}
		low, ok1 := toFloat(items[0])
		high, ok2 := toFloat(items[1])
		if ok1 && ok2 && low < high {
			out[key] = [2]float64{low, high}
		}
	}
	return out
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func strOf(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func intOf(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case float64:
		return int64(n), true
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		return parsed, err == nil
	}
	return 0, false
}

func floatOf(v any) (float64, bool) {
	switch n := v.(type) {
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return parsed, err == nil
	}
	return 0, false
}

func boolOf(v any) bool {
	switch b := v.(type) {
	case int64:
		return b != 0
	case bool:
		return b
	}
	return false
}
