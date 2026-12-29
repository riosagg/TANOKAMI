package api

// 設定の書き込み（API_CONTRACT.md §4.8）。
//
// 圃場設定・作物プロファイル・しきい値。書き込み後はキャッシュを捨て、
// 監視を1回まわす（Python 版と同じ）。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"tanokami/internal/settings"
	"tanokami/internal/store"
)

// handlePatchFarm は PATCH /api/v1/settings/farm。
func (s *Server) handlePatchFarm(w http.ResponseWriter, r *http.Request) {
	payload, err := readJSONBody(r)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	dict, err := asDict(payload)
	if err != nil {
		s.writeValidation(w, err)
		return
	}

	errors := &errorList{}
	updates := store.Row{}

	if _, has := dict["farm_name"]; has {
		name := strings.TrimSpace(stringOf(dict["farm_name"]))
		switch {
		case name == "":
			errors.add("farm_name: 空にできません。")
		case len([]rune(name)) > 60:
			errors.add("farm_name: 60文字以内で指定してください。")
		default:
			updates["farm_name"] = name
		}
	}
	if _, has := dict["area_text"]; has {
		updates["area_text"] = limitRunes(strings.TrimSpace(stringOf(dict["area_text"])), 40)
	}
	if _, has := dict["planted_at"]; has {
		raw := dict["planted_at"]
		if raw == nil || stringOf(raw) == "" {
			updates["planted_at"] = nil
		} else {
			date, err := validateDate(raw, "planted_at")
			if err != nil {
				errors.add("%s", detailMessage(err))
			} else {
				updates["planted_at"] = date
			}
		}
	}
	if _, has := dict["farm_note"]; has {
		note := strings.TrimSpace(stringOf(dict["farm_note"]))
		if len([]rune(note)) > 300 {
			errors.add("farm_note: 300文字以内で指定してください。")
		} else {
			updates["farm_note"] = note
		}
	}
	if _, has := dict["default_crop"]; has {
		crop := strings.ToLower(strings.TrimSpace(stringOf(dict["default_crop"])))
		crops, err := s.Settings.Crops(r.Context())
		if err != nil {
			s.writeServerError(w, "作物プロファイルを取得できません", err)
			return
		}
		known := false
		keys := make([]string, 0, len(crops))
		for _, profile := range crops {
			keys = append(keys, profile.Crop)
			if profile.Crop == crop {
				known = true
			}
		}
		if !known {
			errors.add("default_crop: %s のいずれかです。", strings.Join(keys, ", "))
		} else {
			updates["default_crop"] = crop
		}
	}
	if _, has := dict["interval_minutes"]; has {
		raw := dict["interval_minutes"]
		interval, ok := toInt64(raw)
		if !ok {
			errors.add("interval_minutes: 整数で指定してください。")
		} else if interval < 1 || interval > 1440 {
			errors.add("interval_minutes: 1〜1440 の範囲で指定してください。")
		} else {
			updates["interval_minutes"] = interval
		}
	}
	if _, has := dict["units"]; has {
		units := strings.TrimSpace(stringOf(dict["units"]))
		if units != "°C / %" && units != "°F / %" {
			errors.messages = append(errors.messages,
				"units: '°C / %' または '°F / %' を指定してください。")
		} else {
			updates["units"] = units
		}
	}
	for _, spec := range []struct {
		key       string
		low, high int64
	}{
		{"map_rows", 1, 10},
		{"map_cols", 1, 10},
	} {
		if _, has := dict[spec.key]; !has {
			continue
		}
		value, ok := toInt64(dict[spec.key])
		if !ok {
			errors.add("%s: 整数で指定してください。", spec.key)
			continue
		}
		if value < spec.low || value > spec.high {
			errors.add("%s: %d〜%d の範囲で指定してください。", spec.key, spec.low, spec.high)
			continue
		}
		updates[spec.key] = value
	}

	if err := errors.toError(); err != nil {
		s.writeValidation(w, err)
		return
	}
	if _, err := s.Store.SaveFarmSettings(r.Context(), updates); err != nil {
		s.writeServerError(w, "圃場設定を保存できません", err)
		return
	}
	// 保存直後の応答には新しい値を返す（Python 版 settings.invalidate と同じ）
	settings.Invalidate(r.Context())

	// 「更新間隔」は新規子機の既定値。稼働中の子機へ反映するのは明示操作のときだけ
	var applied map[string]any
	if truthy(dict["apply_interval_to_devices"]) {
		if rawInterval, has := updates["interval_minutes"]; has {
			interval, _ := toInt64(rawInterval)
			result, err := s.Store.SetDevicesInterval(r.Context(), int(interval))
			if err != nil {
				s.writeServerError(w, "子機の更新間隔を変更できません", err)
				return
			}
			if _, err := s.runHealthMonitor(r.Context()); err != nil {
				s.writeServerError(w, "監視の実行に失敗しました", err)
				return
			}
			changed, _ := result["updated"].(int)
			result["interval_minutes"] = interval
			if changed > 0 {
				result["note"] = fmt.Sprintf("%d台の更新間隔を変更しました。", changed)
			}
			applied = result
		}
	}

	out, err := s.settingsPayload(r)
	if err != nil {
		s.writeServerError(w, "設定を取得できません", err)
		return
	}
	out["ok"] = true
	if applied != nil {
		out["applied"] = applied
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePostCrop は POST /api/v1/settings/crops（追加・更新）。
func (s *Server) handlePostCrop(w http.ResponseWriter, r *http.Request) {
	payload, err := readJSONBody(r)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	dict, err := asDict(payload)
	if err != nil {
		s.writeValidation(w, err)
		return
	}

	errors := &errorList{}
	crop := strings.ToLower(strings.TrimSpace(stringOf(dict["crop"])))
	switch {
	case crop == "":
		errors.add("crop: 必須です。")
	case !cropRe.MatchString(crop):
		errors.add("crop: ^[a-z0-9][a-z0-9-]{1,30}$ に一致しません。")
	}
	label := strings.TrimSpace(stringOf(dict["label"]))
	switch {
	case label == "":
		errors.add("label: 必須です。")
	case len([]rune(label)) > 40:
		errors.add("label: 40文字以内で指定してください。")
	}

	knownTypes, err := s.sensorTypeKeys(r)
	if err != nil {
		s.writeServerError(w, "種別を取得できません", err)
		return
	}
	for _, field := range []string{"required", "recommended"} {
		raw, has := dict[field]
		if !has || raw == nil {
			continue
		}
		list, ok := raw.([]any)
		if !ok {
			errors.add("%s: 配列で指定してください。", field)
			continue
		}
		for _, item := range list {
			text := stringOf(item)
			if !knownTypes[text] {
				errors.add("%s: 未登録のセンサー種別です（%s）。", field, text)
			}
		}
	}

	ranges := map[string][2]float64{}
	if raw, has := dict["ranges"]; has && raw != nil {
		rangeDict, ok := raw.(map[string]any)
		if !ok {
			errors.add("ranges: オブジェクトで指定してください。")
		} else {
			for _, key := range rangeKeys {
				pairRaw, exists := rangeDict[key]
				if !exists || pairRaw == nil {
					continue
				}
				pair, ok := pairRaw.([]any)
				if !ok || len(pair) != 2 {
					errors.add("ranges.%s: [下限, 上限] の配列で指定してください。", key)
					continue
				}
				low, ok1 := toFloat64(pair[0])
				high, ok2 := toFloat64(pair[1])
				if !ok1 || !ok2 {
					errors.add("ranges.%s: 数値で指定してください。", key)
					continue
				}
				if low >= high {
					errors.add("ranges.%s: 下限は上限より小さくしてください。", key)
					continue
				}
				ranges[key] = [2]float64{low, high}
			}
			for key := range rangeDict {
				if !containsString(rangeKeys, key) {
					errors.add("ranges: 未知の項目です（%s）。", key)
				}
			}
		}
	}

	existing, err := s.Store.GetCropProfile(r.Context(), crop)
	if err != nil {
		s.writeServerError(w, "作物プロファイルを取得できません", err)
		return
	}
	if existing == nil && len(ranges) == 0 {
		errors.add("ranges: 新しい作物には目安帯が必要です。")
	}
	if err := errors.toError(); err != nil {
		s.writeValidation(w, err)
		return
	}

	var finalRanges map[string][2]float64
	var finalRequired, finalRecommended []string
	builtin := false
	if existing != nil {
		finalRanges = jsonRanges(strVal(existing, "ranges_json"))
		for key, pair := range ranges {
			finalRanges[key] = pair
		}
		if raw, has := dict["required"]; has && raw != nil {
			finalRequired = toStringList(raw)
		} else {
			finalRequired = jsonStrings(existing["required_json"])
		}
		if raw, has := dict["recommended"]; has && raw != nil {
			finalRecommended = toStringList(raw)
		} else {
			finalRecommended = jsonStrings(existing["recommended_json"])
		}
		builtin = boolVal(existing, "builtin")
	} else {
		finalRanges = ranges
		finalRequired = toStringList(dict["required"])
		finalRecommended = toStringList(dict["recommended"])
	}
	// required に含まれるものは recommended から外す（Python 版と同じ）
	requiredSet := map[string]bool{}
	for _, item := range finalRequired {
		requiredSet[item] = true
	}
	filtered := make([]string, 0, len(finalRecommended))
	for _, item := range finalRecommended {
		if !requiredSet[item] {
			filtered = append(filtered, item)
		}
	}

	row, err := s.Store.SaveCropProfile(r.Context(), crop, label,
		finalRequired, filtered, finalRanges, builtin)
	if err != nil {
		s.writeServerError(w, "作物プロファイルを保存できません", err)
		return
	}
	settings.Invalidate(r.Context())
	// 目安帯が変わるとアラート判定の前提が変わるので監視を1回まわす
	if _, err := s.runHealthMonitor(r.Context()); err != nil {
		s.writeServerError(w, "監視の実行に失敗しました", err)
		return
	}

	out, err := s.settingsPayload(r)
	if err != nil {
		s.writeServerError(w, "設定を取得できません", err)
		return
	}
	out["ok"] = true
	out["crop"] = cropProfilePayload(row)
	writeJSON(w, http.StatusOK, out)
}

// handleDeleteCrop は DELETE /api/v1/settings/crops/{crop}。
func (s *Server) handleDeleteCrop(w http.ResponseWriter, r *http.Request) {
	crop := r.PathValue("crop")
	row, err := s.Store.GetCropProfile(r.Context(), crop)
	if err != nil {
		s.writeServerError(w, "作物プロファイルを取得できません", err)
		return
	}
	if row == nil {
		s.writeDetailString(w, http.StatusNotFound, "指定された作物は存在しません。")
		return
	}
	if boolVal(row, "builtin") {
		s.writeDetailString(w, http.StatusConflict,
			"組み込みの作物は削除できません。目安帯の変更はできます。")
		return
	}
	inUse, err := s.Store.CropInUse(r.Context(), crop)
	if err != nil {
		s.writeServerError(w, "作物の使用状況を取得できません", err)
		return
	}
	if inUse {
		s.writeDetailString(w, http.StatusConflict,
			"この作物は子機に割り当てられているため削除できません。先に作物を変更してください。")
		return
	}
	if _, err := s.Store.DeleteCropProfile(r.Context(), crop); err != nil {
		s.writeServerError(w, "作物プロファイルを削除できません", err)
		return
	}
	settings.Invalidate(r.Context())
	out, err := s.settingsPayload(r)
	if err != nil {
		s.writeServerError(w, "設定を取得できません", err)
		return
	}
	out["ok"] = true
	out["deleted"] = crop
	writeJSON(w, http.StatusOK, out)
}

// handlePatchThresholds は PATCH /api/v1/settings/thresholds。
func (s *Server) handlePatchThresholds(w http.ResponseWriter, r *http.Request) {
	payload, err := readJSONBody(r)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	dict, err := asDict(payload)
	if err != nil {
		s.writeValidation(w, err)
		return
	}

	errors := &errorList{}
	updates := store.Row{}
	bounds := []struct {
		key       string
		low, high float64
		integer   bool
	}{
		{"moist_margin_pct", 0.0, 50.0, false},
		{"ec_out_low_factor", 0.1, 2.0, false},
		{"ec_out_high_factor", 0.5, 3.0, false},
		{"ph_out_margin", 0.0, 3.0, false},
		{"battery_low_warn_pct", 0.0, 100.0, false},
		{"battery_low_crit_pct", 0.0, 100.0, false},
		{"offline_interval_factor", 1, 20, true},
		{"offline_min_minutes", 1, 1440, true},
	}
	for _, spec := range bounds {
		raw, has := dict[spec.key]
		if !has {
			continue
		}
		value, ok := toFloat64(raw)
		if !ok {
			errors.add("%s: 数値で指定してください。", spec.key)
			continue
		}
		if value < spec.low || value > spec.high {
			errors.add("%s: %s〜%s の範囲で指定してください。",
				spec.key, trimFloat(spec.low), trimFloat(spec.high))
			continue
		}
		if spec.integer {
			updates[spec.key] = int64(value)
		} else {
			updates[spec.key] = value
		}
	}

	if len(updates) == 0 && !errors.has() {
		out, err := s.settingsPayload(r)
		if err != nil {
			s.writeServerError(w, "設定を取得できません", err)
			return
		}
		out["ok"] = true
		writeJSON(w, http.StatusOK, out)
		return
	}

	// 電池の警告値 < 危険値 の関係は保つ
	current := s.thresholds(r.Context())
	warn := current.BatteryLowWarnPct
	if v, ok := updates["battery_low_warn_pct"]; ok {
		warn, _ = toFloat64(v)
	}
	crit := current.BatteryLowCritPct
	if v, ok := updates["battery_low_crit_pct"]; ok {
		crit, _ = toFloat64(v)
	}
	if crit > warn {
		errors.add("battery_low_crit_pct: 警告値（battery_low_warn_pct）以下にしてください。")
	}
	if err := errors.toError(); err != nil {
		s.writeValidation(w, err)
		return
	}

	if _, err := s.Store.SaveAlertSettings(r.Context(), updates); err != nil {
		s.writeServerError(w, "しきい値を保存できません", err)
		return
	}
	settings.Invalidate(r.Context())
	if _, err := s.runHealthMonitor(r.Context()); err != nil {
		s.writeServerError(w, "監視の実行に失敗しました", err)
		return
	}
	out, err := s.settingsPayload(r)
	if err != nil {
		s.writeServerError(w, "設定を取得できません", err)
		return
	}
	out["ok"] = true
	writeJSON(w, http.StatusOK, out)
}

var (
	cropRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}$`)
	rangeKeys = []string{"moist", "temp", "ph", "ec"}
)

// settingsPayload は GET /settings の本文（Python 版 _settings_payload と同じ）。
func (s *Server) settingsPayload(r *http.Request) (map[string]any, error) {
	ctx := r.Context()
	crops, err := s.Settings.Crops(ctx)
	if err != nil {
		return nil, err
	}
	farm := s.Settings.Farm(ctx)
	return map[string]any{
		"farm":       farmMap(farm),
		"thresholds": s.Settings.ThresholdsMap(ctx),
		"crops":      cropsMap(crops),
		"meta": map[string]any{
			"range_keys":     rangeKeys,
			"threshold_keys": thresholdKeys,
		},
	}, nil
}

var thresholdKeys = []string{
	"moist_margin_pct", "ec_out_low_factor", "ec_out_high_factor", "ph_out_margin",
	"battery_low_warn_pct", "battery_low_crit_pct",
	"offline_interval_factor", "offline_min_minutes",
}

// cropProfilePayload は作物プロファイル1件（Python 版と同じ6キー）。
func cropProfilePayload(row store.Row) map[string]any {
	ranges := jsonRanges(strVal(row, "ranges_json"))
	rangesOut := map[string]any{}
	for key, pair := range ranges {
		rangesOut[key] = []float64{pair[0], pair[1]}
	}
	return map[string]any{
		"crop":        strVal(row, "crop"),
		"label":       strVal(row, "label"),
		"required":    jsonStrings(row["required_json"]),
		"recommended": jsonStrings(row["recommended_json"]),
		"ranges":      rangesOut,
		"builtin":     boolVal(row, "builtin"),
	}
}

func (s *Server) sensorTypeKeys(r *http.Request) (map[string]bool, error) {
	rows, err := s.Store.ListSensorTypes(r.Context())
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, row := range rows {
		out[strVal(row, "key")] = true
	}
	return out, nil
}

func toStringList(raw any) []string {
	list, ok := raw.([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, stringOf(item))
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
		list, ok := value.([]any)
		if !ok || len(list) != 2 {
			continue
		}
		low, ok1 := toFloat64(list[0])
		high, ok2 := toFloat64(list[1])
		if ok1 && ok2 {
			out[key] = [2]float64{low, high}
		}
	}
	return out
}

func trimFloat(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%g", v)
}
