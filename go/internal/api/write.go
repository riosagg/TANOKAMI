package api

// 書き込み系ハンドラ（devices / sensors / calibrations / alerts / sensor-types）。
//
// 応答の形と 422 の文言は Python 版と一致させる（差分検証の前提）。

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

// handlePostReadings は POST /api/v1/readings。
//
// 全件を先に検証し、1件でも不正なら保存しない（部分成功させない）。
func (s *Server) handlePostReadings(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(probeHeader) == "result" {
		s.acceptProbe(w, r)
		return
	}
	w.Header().Set("X-Tanokami-Replay", "supported")
	payload, err := readJSONBody(r)
	if err != nil {
		s.writeValidation(w, err)
		return
	}

	var items []any
	if dict, ok := payload.(map[string]any); ok {
		if raw, exists := dict["readings"]; exists {
			list, ok := raw.([]any)
			if !ok || len(list) == 0 {
				s.writeValidation(w, detailStringError{
					message: "readings: 1件以上の配列を指定してください。"})
				return
			}
			if len(list) > config.MaxBatchReadings {
				s.writeValidation(w, detailStringError{message: sprintf(
					"readings: 1回の送信は最大 %d 件です。", config.MaxBatchReadings)})
				return
			}
			items = list
		}
	}
	if items == nil {
		items = []any{payload}
	}

	if device, _ := r.Context().Value(deviceKeyScope{}).(string); device != "" && device != "*" {
		for _, item := range items {
			dict, _ := item.(map[string]any)
			if strings.ToLower(strings.TrimSpace(stringOf(dict["device_id"]))) != device {
				writeJSON(w, http.StatusForbidden, map[string]any{"detail": "この鍵で送信できる子機 ID と一致しません。"})
				return
			}
		}
	}
	catalog := make(map[string]bool)
	timelines := make(map[string]store.SensorTimeline)
	prepared := make([]preparedReading, 0, len(items))
	for _, item := range items {
		one, err := s.prepareReading(r.Context(), item, catalog, timelines)
		if err != nil {
			s.writeValidation(w, err)
			return
		}
		prepared = append(prepared, one)
	}

	records := make([]store.Row, 0, len(prepared))
	for _, one := range prepared {
		records = append(records, one.Record)
	}
	ids, err := s.Store.InsertReadings(r.Context(), records)
	if err != nil {
		s.writeServerError(w, "計測値を保存できません", err)
		return
	}

	results := make([]any, 0, len(prepared))
	for index, one := range prepared {
		out, err := s.postProcess(r.Context(), one, ids[index])
		if err != nil {
			s.writeServerError(w, "受信後の処理に失敗しました", err)
			return
		}
		results = append(results, out)
	}

	// 応答の形は Python 版と同じ（ok / accepted / duplicate / saved）
	saved := make([]any, 0, len(results))
	accepted := 0
	allDuplicate := len(results) > 0
	for _, item := range results {
		entry, _ := item.(map[string]any)
		out := map[string]any{
			"id":             entry["reading_id"],
			"device_id":      entry["device_id"],
			"received_at":    entry["received_at"],
			"quality":        entry["quality"],
			"flags":          flagsOf(entry["quality"]),
			"alerts_created": entry["alerts_created"],
			"duplicate":      entry["duplicate"],
		}
		saved = append(saved, out)
		if dup, ok := entry["duplicate"].(bool); ok && !dup {
			accepted++
		}
		if dup, ok := entry["duplicate"].(bool); ok && !dup {
			allDuplicate = false
		}
	}
	replayOnly := len(prepared) > 0
	for _, one := range prepared {
		if one.Parsed.SchemaVersion != 2 {
			replayOnly = false
			break
		}
	}
	if replayOnly {
		w.Header().Set("X-Tanokami-Replay", "stored")
	}
	if len(prepared) == 1 && prepared[0].Parsed.SchemaVersion == 1 && !allDuplicate {
		s.syncPins(w, r, prepared[0].Parsed.DeviceID)
		s.syncProbe(w, r, prepared[0].Parsed.DeviceID)
	}
	if version := r.Header.Get("X-Tanokami-Sensor-Config"); (version == "1" || version == "2") && len(prepared) == 1 {
		parts, err := s.Store.SensorPartsFor(r.Context(), prepared[0].Parsed.DeviceID)
		if err != nil {
			s.writeServerError(w, "搭載センサーを取得できません", err)
			return
		}
		header := sensorConfigHeader(parts, version, boolVal(prepared[0].Device, "models_managed"))
		// A downgraded node keeps its last usable settings. Never truncate
		// the user's roster or send a configuration the board cannot parse.
		if version == "1" || strings.Count(header, "|")-1 <= config.ModelLimit(strVal(prepared[0].Record, "firmware_version")) {
			w.Header().Set("X-Tanokami-Sensor-Config", header)
		}
	}
	if len(results) == 0 {
		allDuplicate = false
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"accepted":  accepted,
		"duplicate": allDuplicate,
		"saved":     saved,
	})
}

// flagsOf は品質フラグのうち "ok" 以外をソートした一覧を返す（Python 版と同じ）。
func flagsOf(qualityValue any) []any {
	flags := map[string]bool{}
	if dict, ok := qualityValue.(map[string]any); ok {
		for _, value := range dict {
			if text, ok := value.(string); ok && text != "ok" {
				flags[text] = true
			}
		}
	}
	out := make([]string, 0, len(flags))
	for flag := range flags {
		out = append(out, flag)
	}
	sort.Strings(out)
	items := make([]any, len(out))
	for i, flag := range out {
		items[i] = flag
	}
	return items
}

// handlePostDevice は POST /api/v1/devices（子機の登録・復帰）。
func (s *Server) handlePostDevice(w http.ResponseWriter, r *http.Request) {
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

	rawID := strings.TrimSpace(stringOf(dict["device_id"]))
	if rawID == "" {
		rawID = strings.TrimSpace(stringOf(dict["display_id"]))
	}
	if rawID == "" {
		rawID = strings.TrimSpace(stringOf(dict["id"]))
	}
	deviceID := ""
	if rawID != "" {
		deviceID = store.DisplayToDeviceID(strings.ToLower(rawID))
	}

	errors := &errorList{}
	var existing store.Row
	if deviceID != "" {
		existing, err = s.Store.GetDevice(r.Context(), deviceID)
		if err != nil {
			s.writeServerError(w, "子機を取得できません", err)
			return
		}
	}
	// 論理削除済みなら同じ ID で再登録できる（復帰）。稼働中は重複として拒否。
	reactivate := existing != nil && !boolVal(existing, "active")

	switch {
	case deviceID == "":
		errors.add("device_id: 必須です。")
	case !deviceIDRe.MatchString(deviceID):
		errors.add("device_id: ^[a-z0-9][a-z0-9-]{1,62}$ に一致しません。")
	case existing != nil && boolVal(existing, "active"):
		errors.add("device_id: %s は既に登録されています。", deviceID)
	}

	// 空の場合はエラーを出さないので、必須チェックを別に行う（LESSON 2）
	beforeBed := len(errors.messages)
	bed := cleanText(dict["bed"], "bed", errors)
	if bed == "" && len(errors.messages) == beforeBed {
		errors.add("bed: 必須です。")
	}

	crop := strings.ToLower(strings.TrimSpace(stringOf(dict["crop"])))
	if crop == "" {
		crop = config.DefaultCrop
	}
	crops, err := s.Settings.Crops(r.Context())
	if err != nil {
		s.writeServerError(w, "作物プロファイルを取得できません", err)
		return
	}
	cropKeys := make([]string, 0, len(crops))
	knownCrop := false
	for _, profile := range crops {
		cropKeys = append(cropKeys, profile.Crop)
		if profile.Crop == crop {
			knownCrop = true
		}
	}
	if !knownCrop {
		errors.add("crop: %s のいずれかです。", strings.Join(cropKeys, ", "))
	}

	var depth *float64
	depthRaw := dict["depth_cm"]
	if depthRaw == nil {
		depthRaw = dict["depth"]
	}
	if depthRaw != nil {
		text := strings.ReplaceAll(stringOf(depthRaw), "cm", "")
		parsed, ok := parseFloatText(text)
		if !ok {
			errors.add("depth_cm: 数値で指定してください。")
		} else {
			depth = &parsed
			if parsed < 1 || parsed > 100 {
				errors.add("depth_cm: 1〜100 の範囲で指定してください。")
			}
		}
	}

	var calDate string
	hasCal := false
	calRaw := dict["calibrated_at"]
	if calRaw == nil {
		calRaw = dict["cal"]
	}
	if calRaw != nil && stringOf(calRaw) != "" {
		date, err := validateDate(calRaw, "calibrated_at")
		if err != nil {
			errors.add("%s", detailMessage(err))
		} else {
			calDate = date
			hasCal = true
		}
	}

	rawSensors := dict["sensors"]
	if rawSensors == nil {
		rawSensors = dict["sensor_types"]
	}
	types := []string{}
	if list, ok := rawSensors.([]any); !ok || len(list) == 0 {
		errors.add("sensors: 初期搭載センサーを1つ以上の配列で指定してください。")
	} else {
		for _, item := range list {
			raw := item
			if m, ok := item.(map[string]any); ok {
				raw = m["type"]
			}
			sensorType, err := s.checkSensorType(r.Context(), raw)
			if err != nil {
				errors.add("%s", detailMessage(err))
				continue
			}
			types = append(types, sensorType)
		}
		types = uniqueStrings(types)
	}

	// block は bed から補完する場合もあるため、ここで検証する（bed の検証より後）
	blockRaw := dict["block"]
	if blockRaw == nil {
		blockRaw = ""
		if bed != "" && strings.Contains(bed, "-") {
			blockRaw = strings.SplitN(bed, "-", 2)[0]
		}
	}
	block := cleanText(blockRaw, "block", errors)
	note := cleanText(dict["note"], "note", errors)

	if err := errors.toError(); err != nil {
		s.writeValidation(w, err)
		return
	}

	ts := timeutil.NowMS()
	display := store.DisplayIDFor(deviceID)
	var phCal any
	if hasCal && containsString(types, "ph") {
		phCal = calDate
	}
	var calValue any
	if hasCal {
		calValue = calDate
	}
	var blockValue any
	if block != "" {
		blockValue = block
	}
	var depthValue any
	if depth != nil {
		depthValue = *depth
	}

	if reactivate {
		// 前回の搭載・校正日の残骸を残さない
		parts, err := s.Store.SensorPartsFor(r.Context(), deviceID)
		if err != nil {
			s.writeServerError(w, "搭載センサーを取得できません", err)
			return
		}
		for _, part := range parts {
			if _, err := s.Store.RemoveSensorPart(r.Context(), deviceID,
				strVal(part, "sensor_type")); err != nil {
				s.writeServerError(w, "搭載センサーを外せません", err)
				return
			}
		}
	}

	if err := s.Store.SaveDevice(r.Context(), store.Row{
		"device_id":        deviceID,
		"display_id":       display,
		"bed":              bed,
		"block":            blockValue,
		"crop":             crop,
		"depth_cm":         depthValue,
		"note":             note,
		"calibrated_at":    calValue,
		"ph_calibrated_at": phCal,
		"interval_minutes": s.defaultInterval(r.Context()),
		"registered_at":    ts,
	}); err != nil {
		s.writeServerError(w, "子機を保存できません", err)
		return
	}

	depthText := ""
	if depth != nil {
		depthText = fmt.Sprintf("%d cm", int(*depth))
	}
	for _, sensorType := range types {
		var depthArg, calArg any
		if depthText != "" {
			depthArg = depthText
		}
		if hasCal {
			calArg = calDate
		}
		if _, err := s.Store.AddSensorPart(r.Context(), deviceID, sensorType,
			depthArg, calArg, ""); err != nil {
			s.writeServerError(w, "搭載センサーを保存できません", err)
			return
		}
	}
	if hasCal && len(types) > 0 {
		if _, err := s.Store.AddCalibration(r.Context(), deviceID, calDate, types,
			nil, "設置時の校正"); err != nil {
			s.writeServerError(w, "校正履歴を保存できません", err)
			return
		}
	}

	device, err := s.resolveDeviceAnyState(r.Context(), deviceID)
	if err != nil || device == nil {
		s.writeServerError(w, "登録した子機を取得できません", err)
		return
	}
	latest, err := s.Store.LatestReadings(r.Context(), []string{deviceID})
	if err != nil {
		s.writeServerError(w, "最新値を取得できません", err)
		return
	}
	parts, err := s.Store.SensorPartsFor(r.Context(), deviceID)
	if err != nil {
		s.writeServerError(w, "搭載センサーを取得できません", err)
		return
	}
	cals, err := s.Store.ListCalibrations(r.Context(), deviceID, 30)
	if err != nil {
		s.writeServerError(w, "校正履歴を取得できません", err)
		return
	}
	calList := make([]any, 0, len(cals))
	for _, c := range cals {
		calList = append(calList, calibrationPayload(c))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"node":         s.nodePayload(r.Context(), device, latest[deviceID], 0, parts),
		"calibrations": calList,
	})
}

// handlePatchDevice は PATCH /api/v1/devices/{device_id}。
func (s *Server) handlePatchDevice(w http.ResponseWriter, r *http.Request) {
	device, err := s.resolveDevice(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を取得できません", err)
		return
	}
	if device == nil {
		s.writeDeviceNotFoundOrDeleted(w, r)
		return
	}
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

	if _, has := dict["bed"]; has {
		bed := cleanText(dict["bed"], "bed", errors)
		switch {
		case bed == "":
			// bed のエラーが既に出ていなければ「空にできません」
			if !hasPrefix(errors.messages, "bed:") {
				errors.add("bed: 空にできません。")
			}
		default:
			updates["bed"] = bed
		}
	}
	if _, has := dict["block"]; has {
		block := cleanText(dict["block"], "block", errors)
		if block == "" {
			updates["block"] = nil
		} else {
			updates["block"] = block
		}
	}
	if _, has := dict["note"]; has {
		note := cleanText(dict["note"], "note", errors)
		updates["note"] = note
	}
	if _, has := dict["crop"]; has {
		crop := strings.ToLower(strings.TrimSpace(stringOf(dict["crop"])))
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
			errors.add("crop: %s のいずれかです。", strings.Join(keys, ", "))
		} else {
			updates["crop"] = crop
		}
	}
	if _, has := dict["depth_cm"]; has {
		if err := s.parseDepth(dict["depth_cm"], &updates, errors); err != nil {
			s.writeValidation(w, err)
			return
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
	if _, has := dict["active"]; has {
		updates["active"] = boolToInt(truthy(dict["active"]))
	}

	if err := errors.toError(); err != nil {
		s.writeValidation(w, err)
		return
	}
	updated, err := s.Store.UpdateDevice(r.Context(), strVal(device, "device_id"), updates)
	if err != nil {
		s.writeServerError(w, "子機を更新できません", err)
		return
	}
	if updated == nil {
		updated = device
	}
	id := strVal(updated, "device_id")
	latest, err := s.Store.LatestReadings(r.Context(), []string{id})
	if err != nil {
		s.writeServerError(w, "最新値を取得できません", err)
		return
	}
	counts, err := s.Store.OpenAlertCounts(r.Context(), []string{id})
	if err != nil {
		s.writeServerError(w, "アラート数を取得できません", err)
		return
	}
	parts, err := s.Store.SensorPartsFor(r.Context(), id)
	if err != nil {
		s.writeServerError(w, "搭載センサーを取得できません", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"node": s.nodePayload(r.Context(), updated, latest[id], counts[id], parts),
	})
}

// parseDepth は depth_cm を検証して updates に入れる。
func (s *Server) parseDepth(raw any, updates *store.Row, errors *errorList) error {
	text := strings.ReplaceAll(stringOf(raw), "cm", "")
	depth, ok := parseFloatText(text)
	if !ok {
		errors.add("depth_cm: 数値で指定してください。")
		return nil
	}
	if depth < 1 || depth > 100 {
		errors.add("depth_cm: 1〜100 の範囲で指定してください。")
		return nil
	}
	(*updates)["depth_cm"] = depth
	return nil
}

// handleDeleteDevice は DELETE /api/v1/devices/{device_id}（論理削除）。
func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request) {
	device, err := s.resolveDevice(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を取得できません", err)
		return
	}
	if device == nil {
		s.writeDeviceNotFoundOrDeleted(w, r)
		return
	}
	id := strVal(device, "device_id")
	// active=0 以外は UpdateDevice が nil を弾くので直接実行する
	if _, err := s.Store.UpdateDevice(r.Context(), id, store.Row{"active": 0}); err != nil {
		s.writeServerError(w, "子機を削除できません", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"deleted": strVal(device, "display_id"),
		"active":  false,
	})
}

// handlePostSensor は POST /api/v1/devices/{device_id}/sensors。
func (s *Server) handlePostSensor(w http.ResponseWriter, r *http.Request) {
	device, err := s.resolveDevice(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を取得できません", err)
		return
	}
	if device == nil {
		s.writeDeviceNotFoundOrDeleted(w, r)
		return
	}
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
	rawType := dict["type"]
	if rawType == nil {
		rawType = dict["sensor_type"]
	}
	sensorType, typeErr := s.checkSensorType(r.Context(), rawType)
	if typeErr != nil {
		errors.add("%s", detailMessage(typeErr))
	}

	depth := strings.TrimSpace(stringOf(dict["depth"]))
	if len([]rune(depth)) > 24 {
		errors.add("depth: 24文字以内で指定してください。")
	}
	note := limitRunes(strings.TrimSpace(stringOf(dict["note"])), 120)

	var calDate string
	hasCal := false
	if raw := dict["cal"]; raw != nil && stringOf(raw) != "" {
		date, err := validateDate(raw, "cal")
		if err != nil {
			errors.add("%s", detailMessage(err))
		} else {
			calDate = date
			hasCal = true
		}
	}

	id := strVal(device, "device_id")
	parts, err := s.Store.SensorPartsFor(r.Context(), id)
	if err != nil {
		s.writeServerError(w, "搭載センサーを取得できません", err)
		return
	}
	existing := map[string]bool{}
	for _, part := range parts {
		existing[strVal(part, "sensor_type")] = true
	}
	if sensorType != "" && existing[sensorType] {
		errors.add("type: %s は既に搭載されています。", sensorType)
	}
	if err := errors.toError(); err != nil {
		s.writeValidation(w, err)
		return
	}

	var depthArg, calArg, noteArg any
	if depth != "" {
		depthArg = depth
	}
	if hasCal {
		calArg = calDate
	}
	noteArg = note
	if _, err := s.Store.AddSensorPart(r.Context(), id, sensorType, depthArg, calArg, noteArg); err != nil {
		s.writeServerError(w, "搭載センサーを保存できません", err)
		return
	}
	parts, err = s.Store.SensorPartsFor(r.Context(), id)
	if err != nil {
		s.writeServerError(w, "搭載センサーを取得できません", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"sensors": sensorEntries(parts),
	})
}

// handlePatchSensor は PATCH /api/v1/devices/{device_id}/sensors/{sensor_type}。
func (s *Server) handlePatchSensor(w http.ResponseWriter, r *http.Request) {
	device, err := s.resolveDevice(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を取得できません", err)
		return
	}
	if device == nil {
		s.writeDeviceNotFoundOrDeleted(w, r)
		return
	}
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

	sensorType := r.PathValue("sensor_type")
	id := strVal(device, "device_id")
	parts, err := s.Store.SensorPartsFor(r.Context(), id)
	if err != nil {
		s.writeServerError(w, "搭載センサーを取得できません", err)
		return
	}
	var current store.Row
	for _, part := range parts {
		if strVal(part, "sensor_type") == sensorType {
			current = part
			break
		}
	}
	if current == nil {
		s.writeDetailString(w, http.StatusNotFound, sensorType+" は搭載されていません。")
		return
	}

	depth := strings.TrimSpace(stringOf(dict["depth"]))
	if depth == "" {
		depth = strVal(current, "depth")
	}
	note := strVal(current, "note")
	if rawNote, has := dict["note"]; has {
		note = limitRunes(strings.TrimSpace(stringOf(rawNote)), 120)
	}
	calDate := strVal(current, "calibrated_at")
	if raw := dict["cal"]; raw != nil && stringOf(raw) != "" {
		date, err := validateDate(raw, "cal")
		if err != nil {
			s.writeValidation(w, err)
			return
		}
		calDate = date
	}

	var depthArg, calArg, noteArg any
	if depth != "" {
		depthArg = depth
	}
	if calDate != "" {
		calArg = calDate
	}
	noteArg = note
	if _, err := s.Store.AddSensorPart(r.Context(), id, sensorType, depthArg, calArg, noteArg); err != nil {
		s.writeServerError(w, "搭載センサーを更新できません", err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"sensor": map[string]any{
			"type":  sensorType,
			"depth": orDash(depth),
			"cal":   orDash(calDate),
			"note":  note,
		},
	})
}

// handleDeleteSensor は DELETE /api/v1/devices/{device_id}/sensors/{sensor_type}。
func (s *Server) handleDeleteSensor(w http.ResponseWriter, r *http.Request) {
	device, err := s.resolveDevice(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を取得できません", err)
		return
	}
	if device == nil {
		s.writeDeviceNotFoundOrDeleted(w, r)
		return
	}
	sensorType := r.PathValue("sensor_type")
	id := strVal(device, "device_id")
	partsBefore, err := s.Store.SensorPartsFor(r.Context(), id)
	if err != nil {
		s.writeServerError(w, "搭載構成を取得できません", err)
		return
	}
	for _, p := range partsBefore {
		if token := strVal(p, "model_config"); strVal(p, "sensor_type") == sensorType && token != "" && !strings.HasPrefix(token, "r~") {
			s.writeDetailString(w, 409, "型番単位で取り外してください。")
			return
		}
	}
	removed, err := s.Store.RemoveSensorPart(r.Context(), id, sensorType)
	if err != nil {
		s.writeServerError(w, "搭載センサーを外せません", err)
		return
	}
	if !removed {
		s.writeDetailString(w, http.StatusNotFound, sensorType+" は搭載されていません。")
		return
	}
	parts, err := s.Store.SensorPartsFor(r.Context(), id)
	if err != nil {
		s.writeServerError(w, "搭載センサーを取得できません", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"sensors": sensorEntries(parts),
	})
}

// handlePostCalibration は POST /api/v1/devices/{device_id}/calibrations。
func (s *Server) handlePostCalibration(w http.ResponseWriter, r *http.Request) {
	device, err := s.resolveDevice(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を取得できません", err)
		return
	}
	if device == nil {
		s.writeDeviceNotFoundOrDeleted(w, r)
		return
	}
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
	rawDate := dict["performed_at"]
	if rawDate == nil {
		rawDate = dict["date"]
	}
	performedAt, err := validateDate(rawDate, "performed_at")
	if err != nil {
		errors.add("%s", detailMessage(err))
	}

	rawTypes := dict["types"]
	if text, ok := rawTypes.(string); ok {
		parts := []any{}
		for _, part := range strings.Split(text, ",") {
			if strings.TrimSpace(part) != "" {
				parts = append(parts, strings.TrimSpace(part))
			}
		}
		rawTypes = parts
	}
	id := strVal(device, "device_id")
	parts, err := s.Store.SensorPartsFor(r.Context(), id)
	if err != nil {
		s.writeServerError(w, "搭載センサーを取得できません", err)
		return
	}
	installed := map[string]bool{}
	for _, part := range parts {
		installed[strVal(part, "sensor_type")] = true
	}

	types := []string{}
	if list, ok := rawTypes.([]any); !ok || len(list) == 0 {
		errors.add("types: 対象センサー種別を1つ以上の配列で指定してください。")
	} else {
		for _, item := range list {
			text := strings.TrimSpace(stringOf(item))
			if !installed[text] {
				errors.add("types: %s はこの子機に搭載されていません。", text)
			} else {
				types = append(types, text)
			}
		}
		types = uniqueStrings(types)
	}

	performedBy := strings.TrimSpace(stringOf(dict["performed_by"]))
	if performedBy == "" {
		performedBy = strings.TrimSpace(stringOf(dict["by"]))
	}
	switch {
	case performedBy == "":
		errors.add("performed_by: 必須です。")
	case len([]rune(performedBy)) > 40:
		errors.add("performed_by: 40文字以内で指定してください。")
	}
	note := strings.TrimSpace(stringOf(dict["note"]))
	if len([]rune(note)) > 200 {
		errors.add("note: 200文字以内で指定してください。")
	}
	if err := errors.toError(); err != nil {
		s.writeValidation(w, err)
		return
	}

	var noteArg any
	if note != "" {
		noteArg = note
	}
	created, err := s.Store.AddCalibration(r.Context(), id, performedAt, types, performedBy, noteArg)
	if err != nil {
		s.writeServerError(w, "校正履歴を保存できません", err)
		return
	}
	// 校正で品質フラグ・校正期限アラートの前提が変わるので、監視を1回まわす
	if _, err := s.runHealthMonitor(r.Context()); err != nil {
		s.writeServerError(w, "監視の実行に失敗しました", err)
		return
	}

	refreshed, err := s.resolveDeviceAnyState(r.Context(), id)
	if err != nil || refreshed == nil {
		s.writeServerError(w, "子機を取得できません", err)
		return
	}
	latest, err := s.Store.LatestReadings(r.Context(), []string{id})
	if err != nil {
		s.writeServerError(w, "最新値を取得できません", err)
		return
	}
	counts, err := s.Store.OpenAlertCounts(r.Context(), []string{id})
	if err != nil {
		s.writeServerError(w, "アラート数を取得できません", err)
		return
	}
	parts, err = s.Store.SensorPartsFor(r.Context(), id)
	if err != nil {
		s.writeServerError(w, "搭載センサーを取得できません", err)
		return
	}
	cals, err := s.Store.ListCalibrations(r.Context(), id, 50)
	if err != nil {
		s.writeServerError(w, "校正履歴を取得できません", err)
		return
	}
	calList := make([]any, 0, len(cals))
	for _, c := range cals {
		calList = append(calList, calibrationPayload(c))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"calibration":  calibrationPayload(created),
		"node":         s.nodePayload(r.Context(), refreshed, latest[id], counts[id], parts),
		"calibrations": calList,
	})
}

// handleAlertAck は POST /api/v1/alerts/{alert_id}/ack。
func (s *Server) handleAlertAck(w http.ResponseWriter, r *http.Request) {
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
	state := strings.TrimSpace(stringOf(dict["state"]))
	if !isAlertState(state) {
		s.writeDetailString(w, http.StatusUnprocessableEntity,
			"state は unconfirmed, holding, resolved のいずれかです。")
		return
	}
	alertID, ok := toInt64(r.PathValue("alert_id"))
	if !ok {
		s.writeDetailString(w, http.StatusNotFound, "指定されたアラートは存在しません。")
		return
	}
	var note any
	if raw := dict["note"]; raw != nil {
		note = limitRunes(stringOf(raw), 500)
	}
	updated, err := s.Store.SetAlertState(r.Context(), alertID, state, note)
	if err != nil {
		s.writeServerError(w, "アラートを更新できません", err)
		return
	}
	if updated == nil {
		s.writeDetailString(w, http.StatusNotFound, "指定されたアラートは存在しません。")
		return
	}
	device, err := s.Store.GetDevice(r.Context(), strVal(updated, "device_id"))
	if err != nil {
		s.writeServerError(w, "子機を取得できません", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"alert": s.alertPayload(updated, device),
	})
}

// handleRunMonitor は POST /api/v1/admin/run-monitor。
func (s *Server) handleRunMonitor(w http.ResponseWriter, r *http.Request) {
	changed, err := s.runHealthMonitor(r.Context())
	if err != nil {
		s.writeServerError(w, "監視の実行に失敗しました", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"changed":     changed,
		"server_time": timeutil.ISO(timeutil.NowMS()),
	})
}

// handlePostSensorType は POST /api/v1/sensor-types。
func (s *Server) handlePostSensorType(w http.ResponseWriter, r *http.Request) {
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
	key := strings.ToLower(strings.TrimSpace(stringOf(dict["key"])))
	name := strings.TrimSpace(stringOf(dict["name"]))
	unit := strings.TrimSpace(stringOf(dict["unit"]))
	if unit == "" {
		unit = "none"
	}
	rawUnits := dict["units"]
	rawCalDays := dict["cal_days"]
	if rawCalDays == nil {
		rawCalDays = dict["calDays"]
	}

	switch {
	case key == "":
		errors.add("key: 必須です。")
	case !sensorTypeRe.MatchString(key):
		errors.add("key: ^[a-z0-9][a-z0-9-]{0,46}$ に一致しません。")
	default:
		existing, err := s.Store.QueryRows(r.Context(), "SELECT 1 FROM sensor_types WHERE key = ?", key)
		if err != nil {
			s.writeServerError(w, "種別を取得できません", err)
			return
		}
		if len(existing) > 0 {
			errors.add("key: 同じ種別キーが既に存在します。")
		}
	}

	switch {
	case name == "":
		errors.add("name: 必須です。")
	case len([]rune(name)) > 40:
		errors.add("name: 40文字以内で指定してください。")
	}

	units := []string{}
	if list, ok := rawUnits.([]any); !ok || len(list) == 0 {
		errors.add("units: 1つ以上の単位を配列で指定してください。")
	} else {
		for _, item := range list {
			text := strings.TrimSpace(stringOf(item))
			if text != "" {
				units = append(units, text)
			}
		}
	}
	if !containsString(units, unit) {
		if len(units) > 0 {
			unit = units[0]
		} else {
			unit = "none"
		}
	}

	calDays := int64(0)
	// Python 版は `payload.get("cal_days") or payload.get("calDays")` を int() するため、
	// **未指定なら TypeError → 「整数で指定してください」エラー**になる。同じ挙動にする。
	if rawCalDays == nil || stringOf(rawCalDays) == "" {
		errors.add("cal_days: 整数で指定してください。")
	} else {
		parsed, ok := toInt64(rawCalDays)
		if !ok {
			errors.add("cal_days: 整数で指定してください。")
		} else {
			calDays = parsed
		}
	}
	if calDays != 0 && (calDays < 7 || calDays > 730) {
		errors.add("cal_days: 7〜730 の範囲で指定してください。")
	}
	if err := errors.toError(); err != nil {
		s.writeValidation(w, err)
		return
	}

	key = strings.ToLower(strings.TrimSpace(stringOf(dict["key"])))
	units = []string{}
	if list, ok := rawUnits.([]any); ok {
		for _, item := range list {
			text := strings.TrimSpace(stringOf(item))
			if text != "" {
				units = append(units, text)
			}
		}
	}
	validatedUnit := unit
	if !containsString(units, validatedUnit) && len(units) > 0 {
		validatedUnit = units[0]
	}

	row, err := s.Store.AddSensorType(r.Context(), key, name, units, validatedUnit, int(calDays), false)
	if err == store.ErrTypeReserved {
		s.writeDetailString(w, http.StatusConflict, "このIDは過去の記録で使われています。別のIDを指定してください。")
		return
	}
	if err != nil {
		s.writeServerError(w, "種別を保存できません", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"sensor_type": sensorTypePayload(row),
	})
}

// handleDeleteSensorType は DELETE /api/v1/sensor-types/{key}。
func (s *Server) handleDeleteSensorType(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	rows, err := s.Store.QueryRows(r.Context(), "SELECT * FROM sensor_types WHERE key = ?", key)
	if err != nil {
		s.writeServerError(w, "種別を取得できません", err)
		return
	}
	if len(rows) == 0 {
		s.writeDetailString(w, http.StatusNotFound, "指定された種別は存在しません。")
		return
	}
	if boolVal(rows[0], "builtin") {
		s.writeDetailString(w, http.StatusConflict, "組み込みの種別は削除できません。")
		return
	}
	inUse, err := s.Store.SensorTypeInUse(r.Context(), key)
	if err != nil {
		s.writeServerError(w, "種別の使用状況を取得できません", err)
		return
	}
	if inUse {
		s.writeDetailString(w, http.StatusConflict,
			"この種別は子機に搭載されているため削除できません。先に搭載を外してください。")
		return
	}
	if removed, err := s.Store.RemoveSensorType(r.Context(), key); err != nil {
		s.writeServerError(w, "種別を削除できません", err)
		return
	} else if !removed {
		s.writeDetailString(w, http.StatusConflict, "記録がある種別は削除できません。測定をやめる場合は子機から取り外してください。")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": key})
}

// runHealthMonitor は全機器の監視系アラートを評価し、変化した種別を返す。
func (s *Server) runHealthMonitor(ctx context.Context) (map[string][]string, error) {
	changed := map[string][]string{"created": {}, "resolved": {}}
	devices, err := s.Store.ListDevices(ctx)
	if err != nil {
		return changed, err
	}
	ids := make([]string, 0, len(devices))
	for _, device := range devices {
		ids = append(ids, strVal(device, "device_id"))
	}
	latest, err := s.Store.LatestReadings(ctx, ids)
	if err != nil {
		return changed, err
	}
	nowMS := timeutil.NowMS()
	thresholds := s.thresholds(ctx)

	for _, device := range devices {
		row := latest[strVal(device, "device_id")]
		if row == nil {
			// 未受信の機器は comm_stop の対象外（初回設置前）
			continue
		}
		lastSeen, hasLastSeen := nsInt64(row, "received_at")
		var batteryPct *float64
		if v := quality.Numeric(row["battery_pct"]); v != nil {
			batteryPct = v
		}
		evaluations := s.Alerts.EvaluateHealthRules(device, lastSeen, hasLastSeen,
			batteryPct, nowMS, thresholds)
		values := map[string]any{"battery_pct": row["battery_pct"]}
		result, err := s.Alerts.SyncAlerts(ctx, device, evaluations, values, nowMS,
			config.HealthTypes, thresholds)
		if err != nil {
			return changed, err
		}
		for _, t := range result.Created {
			changed["created"] = append(changed["created"], strVal(device, "device_id")+":"+t)
		}
		for _, t := range result.Resolved {
			changed["resolved"] = append(changed["resolved"], strVal(device, "device_id")+":"+t)
		}
	}
	return changed, nil
}

// --- 小道具 ---

func detailMessage(err error) string {
	if e, ok := err.(detailStringError); ok {
		return e.message
	}
	return err.Error()
}

func hasPrefix(messages []string, prefix string) bool {
	for _, message := range messages {
		if strings.HasPrefix(message, prefix) {
			return true
		}
	}
	return false
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func limitRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func parseFloatText(text string) (float64, bool) {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	return parsed, err == nil
}

func truthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case int64:
		return v != 0
	case float64:
		return v != 0
	case string:
		return v != ""
	}
	return true
}

// sensorEntries は搭載センサーの応答（Python 版と同じ4キー）。
func sensorEntries(parts []store.Row) []any {
	out := make([]any, 0, len(parts))
	for _, part := range parts {
		out = append(out, map[string]any{
			"type":  strVal(part, "sensor_type"),
			"depth": orDash(strVal(part, "depth")),
			"cal":   orDash(strVal(part, "calibrated_at")),
			"note":  strVal(part, "note"),
		})
	}
	return out
}

// sortStrings は決定的な順序にする（テストの安定用）。
func sortStrings(values []string) []string {
	out := append([]string{}, values...)
	sort.Strings(out)
	return out
}
