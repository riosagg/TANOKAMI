package api

// レジスタマップの API（D-20 / D-21）。
//
// 子機は生レジスタを送り、解釈はサーバが持つ。ここはその解釈表の HTTP 面。
// Python 版 backend/app/main.py と同じ応答を返すこと。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/store"
)

const (
	registerMax      = 124 // FC03 の上限は 125 レジスタ（0〜124）
	registerCountMax = 125
)

// registerMapPayload は GET /devices/{id}/register-map の本文。
func (s *Server) registerMapPayload(
	ctx context.Context, device store.Row,
) (map[string]any, error) {
	mapping, err := s.Store.GetRegisterMap(ctx, strVal(device, "device_id"))
	if err != nil {
		return nil, err
	}
	if mapping == nil {
		return map[string]any{
			"ok":         true,
			"device_id":  strVal(device, "device_id"),
			"display_id": strVal(device, "display_id"),
			"registered": false,
			"config":     nil,
			"entries":    []any{},
			"warnings":   []any{},
		}, nil
	}

	entries := make([]any, 0, len(mapping.Entries))
	for _, entry := range mapping.Entries {
		entries = append(entries, map[string]any{
			"register":       entry.Register,
			"metric_key":     entry.MetricKey,
			"scale":          entry.Scale,
			"signed":         entry.Signed,
			"unit":           entry.Unit,
			"decimals":       entry.Decimals,
			"min_value":      entry.MinValue,
			"max_value":      entry.MaxValue,
			"reference_only": entry.ReferenceOnly,
			"ec_derived":     entry.ECDereived,
		})
	}

	return map[string]any{
		"ok":         true,
		"device_id":  strVal(device, "device_id"),
		"display_id": strVal(device, "display_id"),
		"registered": true,
		"config": map[string]any{
			"start_register": mapping.Config.StartRegister,
			"register_count": mapping.Config.RegisterCount,
			"preset_id":      mapping.Config.PresetID,
		},
		"entries":  entries,
		"warnings": s.registerMapWarnings(ctx, device, mapping.Entries),
	}, nil
}

// registerMapWarnings は登録と実態（sensor_parts）のズレを警告する（保存は止めない）。
func (s *Server) registerMapWarnings(
	ctx context.Context, device store.Row, entries []store.RegisterMapEntry,
) []any {
	warnings := make([]any, 0, 2)
	deviceID := strVal(device, "device_id")

	installed := map[string]bool{}
	if parts, err := s.Store.SensorParts(ctx, deviceID); err == nil {
		for _, part := range parts[deviceID] {
			installed[strVal(part, "sensor_type")] = true
		}
	}

	known := map[string]bool{}
	for _, measurement := range config.Measurements {
		known[measurement.Key] = true
	}

	unknownSet := map[string]bool{}
	extraSet := map[string]bool{}
	for _, entry := range entries {
		if !known[entry.MetricKey] {
			unknownSet[entry.MetricKey] = true
			if !installed[entry.MetricKey] {
				extraSet[entry.MetricKey] = true
			}
		}
	}

	unknown := sortedKeys(unknownSet)
	for _, key := range unknown {
		warnings = append(warnings, fmt.Sprintf(
			"%s: 既知の計測項目ではありません（保存はできますが、グラフ・判定では使われません）。", key))
	}
	extra := sortedKeys(extraSet)
	if len(extra) > 0 {
		warnings = append(warnings,
			"搭載されていないセンサーに計測項目を割り当てています: "+strings.Join(extra, ", "))
	}
	return warnings
}

// handleGetRegisterMap は GET /api/v1/devices/{device_id}/register-map。
func (s *Server) handleGetRegisterMap(w http.ResponseWriter, r *http.Request) {
	device, ok := s.resolveDeviceRow(w, r)
	if !ok {
		return
	}
	payload, err := s.registerMapPayload(r.Context(), device)
	if err != nil {
		s.writeServerError(w, "レジスタマップを取得できません", err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

// handlePostRegisterMap は POST /api/v1/devices/{device_id}/register-map。
func (s *Server) handlePostRegisterMap(w http.ResponseWriter, r *http.Request) {
	device, ok := s.resolveDeviceRow(w, r)
	if !ok {
		return
	}
	body, err := readJSONBody(r)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	dict, err := asDict(body)
	if err != nil {
		s.writeValidation(w, err)
		return
	}

	errors := &errorList{}
	rawEntries, isList := dict["entries"].([]any)
	if !isList || len(rawEntries) == 0 {
		errors.add("entries: 1つ以上のレジスタを配列で指定してください。")
		rawEntries = nil
	}

	startRegister := int64(0)
	if v, has := dict["start_register"]; has {
		if parsed, valid := toInt64(v); valid {
			startRegister = parsed
		} else {
			errors.add("start_register: 整数で指定してください。")
		}
	}
	if startRegister < 0 || startRegister > registerMax {
		errors.add("start_register: 0〜%d の範囲で指定してください。", registerMax)
	}

	registerCount := int64(len(rawEntries))
	if registerCount == 0 {
		registerCount = 8
	}
	if v, has := dict["register_count"]; has {
		if parsed, valid := toInt64(v); valid {
			registerCount = parsed
		} else {
			errors.add("register_count: 整数で指定してください。")
		}
	}
	if registerCount < 1 || registerCount > registerCountMax {
		errors.add("register_count: 1〜%d の範囲で指定してください。", registerCountMax)
	}

	entries := make([]store.RegisterMapEntry, 0, len(rawEntries))
	seen := map[int64]bool{}
	for index, raw := range rawEntries {
		label := fmt.Sprintf("entries[%d]", index)
		item, err := asDict(raw)
		if err != nil {
			errors.add("%s: オブジェクトで指定してください。", label)
			continue
		}

		register, valid := toInt64(item["register"])
		if !valid {
			errors.add("%s.register: 整数で指定してください。", label)
			continue
		}
		if register < 0 || register > registerMax {
			errors.add("%s.register: 0〜%d の範囲で指定してください。", label, registerMax)
		}
		if seen[register] {
			errors.add("%s.register: %d が重複しています。", label, register)
		}
		seen[register] = true

		metricKey := strings.TrimSpace(stringOf(item["metric_key"]))
		if metricKey == "" {
			errors.add("%s.metric_key: 必須です。", label)
		} else if len([]rune(metricKey)) > 120 {
			errors.add("%s.metric_key: 120文字以内で指定してください。", label)
		}

		scale := 1.0
		if v, has := item["scale"]; has {
			if parsed, valid := toFloat64(v); valid {
				scale = parsed
			} else {
				errors.add("%s.scale: 数値で指定してください。", label)
			}
		}
		if scale == 0 {
			errors.add("%s.scale: 0 は指定できません。", label)
		}

		decimals := int64(0)
		if v, has := item["decimals"]; has {
			if parsed, valid := toInt64(v); valid {
				decimals = parsed
			} else {
				errors.add("%s.decimals: 整数で指定してください。", label)
			}
		}
		if decimals < 0 || decimals > 4 {
			errors.add("%s.decimals: 0〜4 の範囲で指定してください。", label)
		}

		var minValue, maxValue *float64
		if v, has := item["min_value"]; has && v != nil {
			if parsed, valid := toFloat64(v); valid {
				minValue = &parsed
			} else {
				errors.add("%s.min_value: 数値で指定してください。", label)
			}
		}
		if v, has := item["max_value"]; has && v != nil {
			if parsed, valid := toFloat64(v); valid {
				maxValue = &parsed
			} else {
				errors.add("%s.max_value: 数値で指定してください。", label)
			}
		}
		if minValue != nil && maxValue != nil && *minValue >= *maxValue {
			errors.add("%s.max_value: min_value より大きい値を指定してください。", label)
		}

		var unit *string
		if text := strings.TrimSpace(stringOf(item["unit"])); text != "" {
			unit = &text
		}

		entries = append(entries, store.RegisterMapEntry{
			Register:      int(register),
			MetricKey:     metricKey,
			Scale:         scale,
			Signed:        truthy(item["signed"]),
			Unit:          unit,
			Decimals:      int(decimals),
			MinValue:      minValue,
			MaxValue:      maxValue,
			ReferenceOnly: truthy(item["reference_only"]),
			ECDereived:    truthy(item["ec_derived"]),
		})
	}

	if errors.has() {
		s.writeValidation(w, errors.toError())
		return
	}

	var presetID *int64
	if v, has := dict["preset_id"]; has && v != nil {
		if parsed, valid := toInt64(v); valid {
			presetID = &parsed
		}
	}

	if err := s.Store.SaveRegisterMap(r.Context(), strVal(device, "device_id"),
		store.RegisterMapConfig{
			StartRegister: int(startRegister),
			RegisterCount: int(registerCount),
			PresetID:      presetID,
		}, entries); err != nil {
		s.writeServerError(w, "レジスタマップを保存できません", err)
		return
	}

	payload, err := s.registerMapPayload(r.Context(), device)
	if err != nil {
		s.writeServerError(w, "レジスタマップを取得できません", err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

// handleDeleteRegisterMap は DELETE /api/v1/devices/{device_id}/register-map。
func (s *Server) handleDeleteRegisterMap(w http.ResponseWriter, r *http.Request) {
	device, ok := s.resolveDeviceRow(w, r)
	if !ok {
		return
	}
	removed, err := s.Store.DeleteRegisterMap(r.Context(), strVal(device, "device_id"))
	if err != nil {
		s.writeServerError(w, "レジスタマップを削除できません", err)
		return
	}
	if !removed {
		s.writeDetailString(w, http.StatusNotFound, "レジスタマップは登録されていません。")
		return
	}
	payload, err := s.registerMapPayload(r.Context(), device)
	if err != nil {
		s.writeServerError(w, "レジスタマップを取得できません", err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

// handleVerifyRegisterMap は POST /api/v1/devices/{device_id}/register-map/verify。
// 生値を換算して返す。**保存しない**（D-21）。
func (s *Server) handleVerifyRegisterMap(w http.ResponseWriter, r *http.Request) {
	device, ok := s.resolveDeviceRow(w, r)
	if !ok {
		return
	}
	body, err := readJSONBody(r)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	dict, err := asDict(body)
	if err != nil {
		s.writeValidation(w, err)
		return
	}

	mapping, err := s.Store.GetRegisterMap(r.Context(), strVal(device, "device_id"))
	if err != nil {
		s.writeServerError(w, "レジスタマップを取得できません", err)
		return
	}
	if mapping == nil {
		s.writeDetailString(w, http.StatusConflict,
			"レジスタマップが未登録です。先にマップを保存してください。")
		return
	}

	rawList, isList := dict["registers"].([]any)
	if !isList || len(rawList) == 0 {
		s.writeValidation(w, detailStringError{
			message: "registers: 1つ以上の配列で指定してください。"})
		return
	}
	if len(rawList) > registerCountMax {
		s.writeValidation(w, detailStringError{message: fmt.Sprintf(
			"registers: %d 個以内で指定してください。", registerCountMax)})
		return
	}

	registers := make([]*int64, 0, len(rawList))
	for index, raw := range rawList {
		if raw == nil {
			registers = append(registers, nil)
			continue
		}
		value, valid := toInt64(raw)
		if !valid {
			s.writeValidation(w, detailStringError{message: fmt.Sprintf(
				"registers[%d]: 整数または null で指定してください。", index)})
			return
		}
		if value < 0 || value > 0xFFFF {
			s.writeValidation(w, detailStringError{message: fmt.Sprintf(
				"registers[%d]: 0〜65535 の範囲で指定してください。", index)})
			return
		}
		copied := value
		registers = append(registers, &copied)
	}

	values, details, conversionErrors := convertRegisters(mapping, registers)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"values":   values,
		"readings": details,
		"errors":   conversionErrors,
	})
}

// handleRegisterMapPresets は GET /api/v1/register-map/presets。
func (s *Server) handleRegisterMapPresets(w http.ResponseWriter, r *http.Request) {
	presets, err := s.Store.ListRegisterMapPresets(r.Context())
	if err != nil {
		s.writeServerError(w, "プリセットを取得できません", err)
		return
	}
	out := make([]any, 0, len(presets))
	for _, preset := range presets {
		out = append(out, map[string]any{
			"preset_id":      preset.PresetID,
			"name":           preset.Name,
			"start_register": preset.StartRegister,
			"register_count": preset.RegisterCount,
			"entries":        parseJSONList(preset.EntriesJSON),
			"builtin":        preset.Builtin,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"presets": out})
}

// resolveDeviceRow はパスの device_id から子機を引く。見つからなければ応答を書いて false。
func (s *Server) resolveDeviceRow(w http.ResponseWriter, r *http.Request) (store.Row, bool) {
	device, err := s.resolveDevice(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を引けません", err)
		return nil, false
	}
	if device == nil {
		s.writeDeviceNotFound(w)
		return nil, false
	}
	return device, true
}

// convertRegisters は生レジスタを計測値に変換する（保存しない）。
func convertRegisters(
	mapping *store.RegisterMap, registers []*int64,
) (map[string]any, []any, []any) {
	byRegister := map[int]store.RegisterMapEntry{}
	for _, entry := range mapping.Entries {
		byRegister[entry.Register] = entry
	}

	values := map[string]any{}
	details := make([]any, 0, len(registers))
	errors := make([]any, 0)

	for offset, raw := range registers {
		absolute := mapping.Config.StartRegister + offset
		entry, exists := byRegister[absolute]
		if !exists {
			continue
		}

		if raw == nil {
			values[entry.MetricKey] = nil
			details = append(details, map[string]any{
				"register": absolute,
				"raw":      nil,
				"signed":   nil,
				"scaled":   nil,
				"quality":  "missing",
			})
			continue
		}

		rawValue := *raw
		signedValue := rawValue
		if entry.Signed && rawValue >= 0x8000 {
			signedValue = rawValue - 0x10000
		}
		scaled := float64(signedValue) * entry.Scale

		flag := "ok"
		if entry.ReferenceOnly {
			if entry.ECDereived {
				flag = "ec_derived_reference_only"
			} else {
				flag = "reference_only"
			}
		} else if entry.ECDereived {
			flag = "ec_derived_reference_only"
		}

		if entry.MinValue != nil && entry.MaxValue != nil {
			if scaled < *entry.MinValue || scaled > *entry.MaxValue {
				flag = "out_of_range"
				// Python 版と同じ表記（40 ではなく 40.0）で出す
				errors = append(errors, fmt.Sprintf(
					"register %d: 値 %s が範囲 %s〜%s の外です。",
					absolute,
					pyFloatText(scaled),
					pyFloatText(*entry.MinValue),
					pyFloatText(*entry.MaxValue)))
			}
		}

		rounded := quality.RoundDecimal(scaled, entry.Decimals)
		values[entry.MetricKey] = rounded
		details = append(details, map[string]any{
			"register": absolute,
			"raw":      rawValue,
			"signed":   signedValue,
			"scaled":   rounded,
			"quality":  flag,
		})
	}

	return values, details, errors
}

// sortedKeys は map のキーをソートして返す。
func sortedKeys(items map[string]bool) []string {
	out := make([]string, 0, len(items))
	for key := range items {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// parseJSONList は JSON 配列の文字列を []any にする（壊れていたら空）。
func parseJSONList(text string) []any {
	var parsed []any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return []any{}
	}
	return parsed
}

// pyFloatText は Python の str(float) に近い表記を返す（40 → "40.0"）。
//
// エラー文言の比較（P5 の差分検証）で `40` と `40.0` の差が出ないようにする。
func pyFloatText(value float64) string {
	text := strconv.FormatFloat(value, 'f', -1, 64)
	if !strings.ContainsAny(text, ".eE") {
		text += ".0"
	}
	return text
}
