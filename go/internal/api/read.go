package api

// P1 の読み取り系ハンドラ。
//
// **応答の形（キー・型・丸め・並び）は Python 版と完全一致が要件**。
// 差分検証（MIGRATION_GO.md P5）で1バイトでも違えば落ちる。

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/settings"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

// handleNodes は GET /api/v1/nodes。
func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	snapshot, err := s.nodesSnapshot(r.Context())
	if err != nil {
		s.writeServerError(w, "ノード一覧を取得できません", err)
		return
	}
	var measurements []map[string]any
	if r.URL.Query().Get("catalog") == "1" {
		fields, err := s.measurementCatalog(r.Context())
		if err == nil {
			err = s.addSensorReadings(r.Context(), snapshot)
		}
		if err != nil {
			s.writeServerError(w, "測定項目を取得できません", err)
			return
		}
		measurements = describeMeasurements(fields)
	}
	updatedMS := lastUpdatedMS(snapshot)
	farm, _ := s.Settings.Farm(r.Context()), error(nil)

	result := map[string]any{
		"farm":    farm.FarmName,
		"today":   timeutil.DateText(updatedMS),
		"updated": timeutil.DateTimeText(updatedMS),
		"nodes":   snapshot,
	}
	if measurements != nil {
		result["measurements"] = measurements
	}
	writeJSON(w, 200, result)
}

// 子機一覧・機器管理・画面用 data.js の共通データ。並び順は ListDevices に従う。
type nodeListData struct {
	devices    []store.Row
	latest     map[string]store.Row
	openAlerts map[string]int
	parts      map[string][]store.Row
}

type nodeListFailure struct {
	detail string
	cause  error
}

func (s *Server) loadNodeList(ctx context.Context) (*nodeListData, *nodeListFailure) {
	devices, err := s.Store.ListDevices(ctx)
	if err != nil {
		return nil, &nodeListFailure{"子機一覧を取得できません", err}
	}
	ids := make([]string, 0, len(devices))
	for _, d := range devices {
		ids = append(ids, strVal(d, "device_id"))
	}
	latest, err := s.Store.LatestReadings(ctx, ids)
	if err != nil {
		return nil, &nodeListFailure{"最新値を取得できません", err}
	}
	counts, err := s.Store.OpenAlertCounts(ctx, ids)
	if err != nil {
		return nil, &nodeListFailure{"アラート数を取得できません", err}
	}
	parts, err := s.Store.SensorParts(ctx, "")
	if err != nil {
		return nil, &nodeListFailure{"搭載センサーを取得できません", err}
	}
	return &nodeListData{devices: devices, latest: latest, openAlerts: counts, parts: parts}, nil
}

// nodesSnapshot は全子機の応答を組み立てる（Python 版 _nodes_snapshot）。
func (s *Server) nodesSnapshot(ctx context.Context) ([]map[string]any, error) {
	data, failure := s.loadNodeList(ctx)
	if failure != nil {
		return nil, failure.cause
	}
	out := make([]map[string]any, 0, len(data.devices))
	for _, device := range data.devices {
		id := strVal(device, "device_id")
		out = append(out, s.nodePayload(ctx, device, data.latest[id], data.openAlerts[id], data.parts[id]))
	}
	return out, nil
}

// lastUpdatedMS は全ノードの measured_at の最大。無ければ現在時刻（Python 版と同じ）。
func lastUpdatedMS(nodes []map[string]any) int64 {
	var best int64
	for _, node := range nodes {
		value, ok := node["measured_at"].(string)
		if !ok || value == "" {
			continue
		}
		ms, ok := timeutil.Parse(value)
		if ok && ms > best {
			best = ms
		}
	}
	if best == 0 {
		return timeutil.NowMS()
	}
	return best
}

// handleNode は GET /api/v1/nodes/{device_id}。
func (s *Server) handleNode(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("device_id")
	device, err := s.resolveDevice(r.Context(), deviceID)
	if err != nil {
		s.writeServerError(w, "子機を引けません", err)
		return
	}
	if device == nil {
		s.writeDeviceNotFound(w)
		return
	}
	id := strVal(device, "device_id")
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

	node := s.nodePayload(r.Context(), device, latest[id], counts[id], parts)

	end := s.now()
	start := end - 24*3_600_000
	stats, err := s.Store.RangeStats(r.Context(), id, start, end)
	if err != nil {
		s.writeServerError(w, "24時間の統計を取得できません", err)
		return
	}
	node["history_summary"] = map[string]any{
		"hours":       24,
		"count":       stats.Count,
		"missing_pct": stats.MissingPct,
		"range":       stats.Range,
	}

	alerts, err := s.Store.QueryRows(r.Context(),
		"SELECT * FROM alerts WHERE device_id = ? AND state != 'resolved' "+
			"ORDER BY detected_at DESC, id DESC LIMIT 20", id)
	if err != nil {
		s.writeServerError(w, "アラートを取得できません", err)
		return
	}
	alertList := make([]map[string]any, 0, len(alerts))
	for _, a := range alerts {
		alertList = append(alertList, s.alertPayload(a, device))
	}
	node["alerts"] = alertList

	cals, err := s.Store.ListCalibrations(r.Context(), id, 50)
	if err != nil {
		s.writeServerError(w, "校正履歴を取得できません", err)
		return
	}
	calList := make([]map[string]any, 0, len(cals))
	for _, c := range cals {
		calList = append(calList, calibrationPayload(c))
	}
	node["calibrations"] = calList

	writeJSON(w, http.StatusOK, map[string]any{"node": node})
}

// resolveDevice は device_id または display_id から子機を引く。
// 論理削除済み（active=0）は nil を返す（Python 版 _resolve_device と同じ）。
func (s *Server) resolveDevice(ctx context.Context, raw string) (store.Row, error) {
	if raw == "" {
		return nil, nil
	}
	device, err := s.Store.GetDevice(ctx, raw)
	if err != nil {
		return nil, err
	}
	if device == nil {
		device, err = s.Store.GetDevice(ctx, store.DisplayToDeviceID(raw))
		if err != nil {
			return nil, err
		}
	}
	if device == nil {
		return nil, nil
	}
	if !boolVal(device, "active") {
		return nil, nil
	}
	return device, nil
}

// handleHistory は GET /api/v1/history。
func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	hours, err := intQuery(r, "hours", 24, 1, 8760)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	interval, err := intQuery(r, "interval", 60, 1, 4320)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	var deviceID string
	resolved := ""
	var deviceRow store.Row
	if device := r.URL.Query().Get("device"); device != "" {
		found, err := s.resolveDeviceAnyState(r.Context(), device)
		if err != nil {
			s.writeServerError(w, "子機を引けません", err)
			return
		}
		if found == nil {
			s.writeDeviceNotFound(w)
			return
		}
		deviceID = strVal(found, "device_id")
		deviceRow = found
		resolved = deviceID
	}

	if r.URL.Query().Has("analysis_days") {
		s.handleConsultHistory(w, r, resolved)
		return
	}
	end := s.now()
	var fields []config.Measurement
	if r.URL.Query().Get("catalog") == "1" {
		fields, err = s.measurementCatalog(r.Context())
		if err != nil {
			s.writeServerError(w, "測定項目を取得できません", err)
			return
		}
	}
	points, err := s.aggregateHistory(r.Context(), hours, interval, resolved, end, fields)
	if err != nil {
		if _, ok := err.(detailStringError); ok {
			s.writeValidation(w, err)
			return
		}
		if _, ok := err.(validationError); ok {
			s.writeValidation(w, err)
			return
		}
		s.writeServerError(w, "履歴を集計できません", err)
		return
	}
	if r.URL.Query().Get("chart") == "1" {
		points["end_ms"] = end
	}
	if deviceRow != nil && r.URL.Query().Get("dashboard") == "1" {
		previous, err := s.dashboardComparison(r.Context(), deviceRow)
		if err != nil {
			s.writeServerError(w, "前日値を取得できません", err)
			return
		}
		points["comparison"] = previous
	}
	writeJSON(w, http.StatusOK, points)
}

// bucketHistoryAt はグラフとその相談で同じ集計終了時刻を使う。
func (s *Server) bucketHistoryAt(ctx context.Context, hours, intervalMinutes int, deviceID string, end int64) (map[string]any, error) {
	return s.aggregateHistory(ctx, hours, intervalMinutes, deviceID, end, nil)
}

func (s *Server) aggregateHistory(ctx context.Context, hours, intervalMinutes int, deviceID string, end int64, fields []config.Measurement) (map[string]any, error) {
	detailed := fields != nil
	if !detailed {
		fields = config.Measurements
	}
	stepMS := int64(intervalMinutes) * 60_000
	start := end - int64(hours)*3_600_000

	pointCount := int(float64(hours)*60/float64(intervalMinutes)) + 1
	if pointCount > config.MaxHistoryPoints {
		hint := int(float64(hours)*60/float64(config.MaxHistoryPoints)) + 1
		// Python 版は detail を「文字列」で返す（配列ではない）。形を合わせる。
		return nil, detailStringError{message: fmt.Sprintf(
			"interval: %d時間を %d 分刻みにすると %d 点になり上限 %d 点を超えます。interval を %d 分以上にしてください。",
			hours, intervalMinutes, pointCount, config.MaxHistoryPoints, hint)}
	}
	firstBucket := (start / stepMS) * stepMS
	if detailed && len(fields)*int((end-firstBucket)/stepMS+1) > 500000 {
		return nil, detailStringError{message: "集計する項目と時間枠の組み合わせが多すぎます。期間を短くするか、集計間隔を広げてください。"}
	}
	type bucket struct {
		sums     []float64
		counts   []int
		rows     int
		perField []string
		worst    string
		score    int
	}
	buckets := make(map[int64]*bucket)
	err := s.Store.VisitMeasurements(ctx, firstBucket, end+1, deviceID, extendedFields(fields), func(row store.Row) error {
		ms, _ := nsInt64(row, "measured_at")
		at := (ms / stepMS) * stepMS
		group := buckets[at]
		if group == nil {
			group = &bucket{sums: make([]float64, len(fields)), counts: make([]int, len(fields)), score: -1}
			if detailed {
				group.perField = make([]string, len(fields))
			}
			buckets[at] = group
		}
		group.rows++
		var flags map[string]string
		if detailed {
			flags = quality.FlagsFromJSON(row["quality_json"])
		}
		for i, m := range fields {
			if v := quality.Numeric(row[m.Key]); v != nil {
				group.sums[i] += *v
				group.counts[i]++
				if detailed {
					flag := measurementFlag(m, flags, row)
					group.perField[i] = worseFlag(group.perField[i], flag)
					group.worst = worseFlag(group.worst, flag)
				}
			}
		}
		if detailed {
			return nil
		}
		for _, flag := range quality.FlagsOrdered(row["quality_json"]) {
			if score := config.QualitySeverity[flag.Value]; flag.Value != "" && score > group.score {
				group.worst, group.score = flag.Value, score
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	points := make([]map[string]any, 0, pointCount)
	for at := firstBucket; at <= end; at += stepMS {
		group := buckets[at]
		point := map[string]any{"ts": timeutil.ISO(at), "count": 0, "quality": "missing"}
		if group != nil {
			point["count"] = group.rows
			if !detailed {
				point["quality"] = quality.BucketQuality([]string{group.worst})
			} else if group.worst != "" {
				point["quality"] = group.worst
			}
		}
		var flags map[string]string
		if detailed {
			flags = make(map[string]string, len(fields))
			point["quality_flags"] = flags
		}
		for i, m := range fields {
			if detailed {
				flags[m.Short] = "missing"
			}
			point[m.Key] = nil
			if group != nil && group.counts[i] > 0 {
				if detailed {
					flags[m.Short] = group.perField[i]
				}
				point[m.Key] = quality.RoundDecimal(group.sums[i]/float64(group.counts[i]), 3)
			}
		}
		points = append(points, point)
	}

	result := map[string]any{
		"device":           nullableString(deviceID),
		"hours":            hours,
		"interval_minutes": intervalMinutes,
		"start":            timeutil.ISO(firstBucket),
		"end":              timeutil.ISO(end),
		"points":           points,
	}
	if detailed {
		result["measurements"] = describeMeasurements(fields)
	}
	return result, nil
}

// handleHistoryCSV は GET /api/v1/history.csv。
func (s *Server) handleHistoryCSV(w http.ResponseWriter, r *http.Request) {
	hours, err := intQuery(r, "hours", 168, 1, 8760)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	resolved := ""
	if device := r.URL.Query().Get("device"); device != "" {
		found, err := s.resolveDeviceAnyState(r.Context(), device)
		if err != nil {
			s.writeServerError(w, "子機を引けません", err)
			return
		}
		if found == nil {
			s.writeDeviceNotFound(w)
			return
		}
		resolved = strVal(found, "device_id")
	}
	end := s.now()
	start := end - int64(hours)*3_600_000
	var fields []config.Measurement
	if r.URL.Query().Get("catalog") == "1" {
		fields, err = s.measurementCatalog(r.Context())
		if err != nil {
			s.writeServerError(w, "測定項目を取得できません", err)
			return
		}
	}
	started := false
	out := bufio.NewWriter(w)
	startCSV := func() error {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="tanokami-history.csv"`)
		started = true
		header := append([]string{"ts", "device_id"}, config.MeasurementKeys()...)
		header = append(header, "quality")
		if fields != nil {
			header = []string{"ts", "device_id", "quality"}
			for _, m := range fields {
				header = append(header, m.Key+" "+m.Label+" ["+m.Unit+"]", "quality:"+m.Short)
			}
		}
		_, err := out.WriteString("\ufeff" + strings.Join(csvCells(header), ",") + "\r\n")
		return err
	}
	err = s.Store.VisitMeasurementPages(r.Context(), start, end+1, resolved, fields != nil, func(row store.Row) error {
		if !started {
			if err := startCSV(); err != nil {
				return err
			}
		}
		var cells []string
		if fields == nil {
			cells = historyCSVRow(row)
		} else {
			cells = measurementCSVRow(row, fields)
		}
		_, err := out.WriteString(strings.Join(csvCells(cells), ",") + "\r\n")
		return err
	})
	if err != nil {
		if started {
			panic(http.ErrAbortHandler)
		}
		s.writeServerError(w, "履歴を取得できません", err)
		return
	}
	if !started {
		if err := startCSV(); err != nil {
			return
		}
	}
	if err := out.Flush(); err != nil {
		return
	}

}

// handleCalibrationsCSV は GET /api/v1/calibrations.csv。
func (s *Server) handleCalibrationsCSV(w http.ResponseWriter, r *http.Request) {
	limit, err := intQuery(r, "limit", 1000, 1, 5000)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	resolved := ""
	if device := r.URL.Query().Get("device"); device != "" {
		found, err := s.resolveDeviceAnyState(r.Context(), device)
		if err != nil {
			s.writeServerError(w, "子機を引けません", err)
			return
		}
		if found == nil {
			s.writeDeviceNotFound(w)
			return
		}
		resolved = strVal(found, "device_id")
	}
	rows, err := s.Store.ListCalibrations(r.Context(), resolved, limit)
	if err != nil {
		s.writeServerError(w, "校正履歴を取得できません", err)
		return
	}

	devices, err := s.Store.ListDevices(r.Context())
	if err != nil {
		s.writeServerError(w, "子機一覧を取得できません", err)
		return
	}
	displayIDs := make(map[string]string, len(devices))
	for _, d := range devices {
		displayIDs[strVal(d, "device_id")] = strVal(d, "display_id")
	}
	body := calibrationCSV(rows, displayIDs)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="tanokami-calibrations.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// handleAlerts は GET /api/v1/alerts。
func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	if state != "" && state != "all" && state != "open" && !isAlertState(state) {
		// Python 版は HTTPException(detail="...") なので detail は文字列（配列ではない）
		s.writeDetailString(w, http.StatusUnprocessableEntity,
			fmt.Sprintf("state は open / %s のいずれかです。", "unconfirmed, holding, resolved"))
		return
	}
	limit, err := intQuery(r, "limit", 200, 1, 1000)
	if err != nil {
		s.writeValidation(w, err)
		return
	}

	var conditions []string
	if state != "" && state != "all" && state != "open" {
		conditions = append(conditions, "state = ?")
	}
	if state == "open" {
		conditions = append(conditions, "state != 'resolved'")
	}
	deviceID := ""
	if device := r.URL.Query().Get("device"); device != "" {
		found, err := s.resolveDeviceAnyState(r.Context(), device)
		if err != nil {
			s.writeServerError(w, "子機を引けません", err)
			return
		}
		if found == nil {
			s.writeDeviceNotFound(w)
			return
		}
		deviceID = strVal(found, "device_id")
		conditions = append(conditions, "device_id = ?")
	}
	query := "SELECT * FROM alerts"
	if len(conditions) > 0 {
		query += " WHERE " + joinConditions(conditions)
	}
	query += " ORDER BY detected_at DESC, id DESC LIMIT ?"

	args := make([]any, 0, 3)
	if state != "" && state != "all" && state != "open" {
		args = append(args, state)
	}
	if deviceID != "" {
		args = append(args, deviceID)
	}
	args = append(args, limit)

	rows, err := s.Store.QueryRows(r.Context(), query, args...)
	if err != nil {
		s.writeServerError(w, "アラートを取得できません", err)
		return
	}
	devices, err := s.Store.ListDevices(r.Context())
	if err != nil {
		s.writeServerError(w, "子機一覧を取得できません", err)
		return
	}
	byID := map[string]store.Row{}
	for _, d := range devices {
		byID[strVal(d, "device_id")] = d
	}

	list := make([]map[string]any, 0, len(rows))
	openCount := 0
	for _, row := range rows {
		list = append(list, s.alertPayload(row, byID[strVal(row, "device_id")]))
		if strVal(row, "state") != "resolved" {
			openCount++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"alerts": list, "open": openCount})
}

// handleDevices は GET /api/v1/devices。
func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	data, failure := s.loadNodeList(r.Context())
	if failure != nil {
		s.writeServerError(w, failure.detail, failure.cause)
		return
	}
	cals, err := s.Store.ListCalibrations(r.Context(), "", 500)
	if err != nil {
		s.writeServerError(w, "校正履歴を取得できません", err)
		return
	}
	byDevice := map[string][]map[string]any{}
	for _, c := range cals {
		id := strVal(c, "device_id")
		byDevice[id] = append(byDevice[id], calibrationPayload(c))
	}

	out := make([]map[string]any, 0, len(data.devices))
	for _, device := range data.devices {
		id := strVal(device, "device_id")
		payload := s.nodePayload(r.Context(), device, data.latest[id], data.openAlerts[id], data.parts[id])
		registeredMS, _ := nsInt64(device, "registered_at")
		payload["registered_at"] = timeutil.ISO(registeredMS)
		calList := byDevice[id]
		if calList == nil {
			calList = []map[string]any{}
		}
		payload["calibrations"] = calList
		out = append(out, payload)
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

// handleReadings は GET /api/v1/readings。
func (s *Server) handleReadings(w http.ResponseWriter, r *http.Request) {
	limit, err := intQuery(r, "limit", 100, 1, 1000)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	resolved := ""
	if device := r.URL.Query().Get("device"); device != "" {
		found, err := s.resolveDeviceAnyState(r.Context(), device)
		if err != nil {
			s.writeServerError(w, "子機を引けません", err)
			return
		}
		if found == nil {
			s.writeDeviceNotFound(w)
			return
		}
		resolved = strVal(found, "device_id")
	}
	rows, err := s.Store.RecentReadings(r.Context(), resolved, limit)
	if err != nil {
		s.writeServerError(w, "計測値を取得できません", err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		measuredMS, _ := nsInt64(row, "measured_at")
		receivedMS, _ := nsInt64(row, "received_at")
		entry := map[string]any{
			"id":          intVal(row, "id", 0),
			"device_id":   strVal(row, "device_id"),
			"measured_at": timeutil.ISO(measuredMS),
			"received_at": timeutil.ISO(receivedMS),
			"time_source": rawVal(row, "time_source"),
		}
		for _, m := range config.Measurements {
			entry[m.Key] = rawVal(row, m.Key)
		}
		entry["sensor_ok"] = boolVal(row, "sensor_ok")
		entry["quality_flags"] = quality.FlagsFromJSON(row["quality_json"])
		entry["wifi_rssi_dbm"] = rawVal(row, "wifi_rssi_dbm")
		entry["battery_pct"] = rawVal(row, "battery_pct")
		entry["battery_mv"] = rawVal(row, "battery_mv")
		entry["boot_id"] = rawVal(row, "boot_id")
		entry["sequence"] = rawVal(row, "sequence")
		out = append(out, entry)
	}
	writeJSON(w, http.StatusOK, map[string]any{"readings": out})
}

func (s *Server) handleSensorHistory(w http.ResponseWriter, r *http.Request) {
	device, err := s.resolveDeviceAnyState(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を確認できません", err)
		return
	}
	if device == nil {
		s.writeDeviceNotFound(w)
		return
	}
	timeline, err := s.Store.SensorTimeline(r.Context(), strVal(device, "device_id"))
	if err != nil {
		s.writeServerError(w, "構成履歴を取得できません", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": timeline.Changes()})
}

// handleSensorValues returns actual observations for an additional measurement.
func (s *Server) handleSensorValues(w http.ResponseWriter, r *http.Request) {
	limit, err := intQuery(r, "limit", 50, 1, 1000)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	device, err := s.resolveDevice(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を引けません", err)
		return
	}
	if device == nil {
		s.writeDeviceNotFound(w)
		return
	}
	metric := r.PathValue("sensor_type")
	timeline, err := s.Store.SensorTimeline(r.Context(), strVal(device, "device_id"))
	if err != nil {
		s.writeServerError(w, "構成履歴を取得できません", err)
		return
	}
	column := "sensor:" + metric
	for _, m := range config.Measurements {
		if m.Short == metric {
			column = m.Key
			break
		}
	}
	rows, err := s.Store.QueryRows(r.Context(), "SELECT measured_at, value FROM sensor_reading_values WHERE device_id=? AND sensor_type=? ORDER BY measured_at DESC, reading_id DESC LIMIT ?",
		device["device_id"], metric, limit)
	if err != nil {
		s.writeServerError(w, "測定履歴を取得できません", err)
		return
	}
	out := make([]store.Row, 0, len(rows))
	for _, row := range rows {
		at := intVal(row, "measured_at", 0)
		if timeline.UnsupportedAt(at)[column] {
			continue
		}
		row["measured_at"] = timeutil.ISO(at)
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"readings": out})
}

// handleReadingsLatest は GET /api/v1/readings/latest。
func (s *Server) handleReadingsLatest(w http.ResponseWriter, r *http.Request) {
	latest, err := s.Store.LatestReadings(r.Context(), nil)
	if err != nil {
		s.writeServerError(w, "最新値を取得できません", err)
		return
	}
	out := map[string]any{}
	for deviceID, row := range latest {
		measuredMS, _ := nsInt64(row, "measured_at")
		receivedMS, _ := nsInt64(row, "received_at")
		entry := map[string]any{
			"measured_at": timeutil.ISO(measuredMS),
			"received_at": timeutil.ISO(receivedMS),
		}
		for _, m := range config.Measurements {
			entry[m.Key] = rawVal(row, m.Key)
		}
		out[deviceID] = entry
	}
	writeJSON(w, http.StatusOK, map[string]any{"readings": out})
}

// handleSensorTypes は GET /api/v1/sensor-types。
func (s *Server) handleSensorTypes(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.ListSensorTypes(r.Context())
	if err != nil {
		s.writeServerError(w, "種別カタログを取得できません", err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, sensorTypePayload(row))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sensor_types": out})
}

// handleCalibrations は GET /api/v1/calibrations。
func (s *Server) handleCalibrations(w http.ResponseWriter, r *http.Request) {
	limit, err := intQuery(r, "limit", 200, 1, 1000)
	if err != nil {
		s.writeValidation(w, err)
		return
	}
	resolved := ""
	if device := r.URL.Query().Get("device"); device != "" {
		found, err := s.resolveDeviceAnyState(r.Context(), device)
		if err != nil {
			s.writeServerError(w, "子機を引けません", err)
			return
		}
		if found == nil {
			s.writeDeviceNotFound(w)
			return
		}
		resolved = strVal(found, "device_id")
	}
	rows, err := s.Store.ListCalibrations(r.Context(), resolved, limit)
	if err != nil {
		s.writeServerError(w, "校正履歴を取得できません", err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, calibrationPayload(row))
	}
	writeJSON(w, http.StatusOK, map[string]any{"calibrations": out})
}

// handleSettings は GET /api/v1/settings。
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	crops, err := s.Settings.Crops(r.Context())
	if err != nil {
		s.writeServerError(w, "作物プロファイルを取得できません", err)
		return
	}
	farm := s.Settings.Farm(r.Context())

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"farm":       farmMap(farm),
		"thresholds": s.Settings.ThresholdsMap(r.Context()),
		"crops":      cropsMap(crops),
		"meta": map[string]any{
			"range_keys":     []string{"moist", "temp", "ph", "ec"},
			"threshold_keys": []string{"moist_margin_pct", "ec_out_low_factor", "ec_out_high_factor", "ph_out_margin", "battery_low_warn_pct", "battery_low_crit_pct", "offline_interval_factor", "offline_min_minutes"},
		},
	})
}

func farmMap(farm settings.Farm) map[string]any {
	return map[string]any{
		"farm_name":        farm.FarmName,
		"area_text":        farm.AreaText,
		"planted_at":       farm.PlantedAt,
		"farm_note":        farm.FarmNote,
		"default_crop":     farm.DefaultCrop,
		"interval_minutes": farm.IntervalMinutes,
		"units":            farm.Units,
		"map_rows":         farm.MapRows,
		"map_cols":         farm.MapCols,
	}
}

func cropsMap(crops []settings.CropProfile) []map[string]any {
	out := make([]map[string]any, 0, len(crops))
	for _, crop := range crops {
		ranges := map[string]any{}
		for key, pair := range crop.Ranges {
			ranges[key] = []float64{pair[0], pair[1]}
		}
		out = append(out, map[string]any{
			"crop":        crop.Crop,
			"label":       crop.Label,
			"required":    crop.Required,
			"recommended": crop.Recommended,
			"ranges":      ranges,
			"builtin":     crop.Builtin,
		})
	}
	return out
}

// writeServerError は 503 を返す（例外を握りつぶして 200 にしない。契約 §9）。
func (s *Server) writeServerError(w http.ResponseWriter, message string, err error) {
	s.Log.Error(message, "err", err)
	writeJSON(w, http.StatusServiceUnavailable, map[string]any{"detail": message})
}

// writeValidation は 422 を返す。
//
// 3種類の形を出し分ける（Python 版と同じ）:
//   - pydanticError: detail はオブジェクトの配列（FastAPI のクエリ検証）
//   - validationError: detail は文字列の配列（アプリ側の複数エラー）
//   - detailStringError: detail は文字列（HTTPException(detail="...")）
func (s *Server) writeValidation(w http.ResponseWriter, err error) {
	switch e := err.(type) {
	case pydanticError:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"detail": []any{e},
		})
	case detailStringError:
		writeJSON(w, e.statusOf(), map[string]any{"detail": e.message})
	case validationError:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": e.messages})
	default:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": err.Error()})
	}
}

// detailStringError は detail が文字列のエラー（Python 版 HTTPException 相当）。
//
// status を 0 以外にすると、その status で返す（409 など 422 以外の用途）。
type detailStringError struct {
	message string
	status  int
}

func (e detailStringError) Error() string { return e.message }

// statusOf は返すべき status を決める（既定は 422）。
func (e detailStringError) statusOf() int {
	if e.status != 0 {
		return e.status
	}
	return http.StatusUnprocessableEntity
}

// writeDetailString は detail が文字列の応答を返す。
//
// Python 版は HTTPException(status_code=..., detail="...") を文字列で投げる箇所があり、
// その場合は detail が配列ではなく文字列になる。形が違うと差分検証で落ちる。
func (s *Server) writeDetailString(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"detail": message})
}

// 404 の文言は Python 版と同じ（差分検証で比較される）。
const deviceNotFoundMessage = "指定された子機は登録されていません。"

// writeDeviceNotFound は子機が存在しないときの 404。
func (s *Server) writeDeviceNotFound(w http.ResponseWriter) {
	s.writeDetailString(w, http.StatusNotFound, deviceNotFoundMessage)
}

// writeDeviceNotFoundOrDeleted は 404 の文言を「存在しない」と「削除済み」で出し分ける。
func (s *Server) writeDeviceNotFoundOrDeleted(w http.ResponseWriter, r *http.Request) {
	raw := r.PathValue("device_id")
	device, err := s.Store.GetDevice(r.Context(), raw)
	if err != nil || device == nil {
		device, err = s.Store.GetDevice(r.Context(), store.DisplayToDeviceID(raw))
		if err != nil {
			s.writeServerError(w, "子機を取得できません", err)
			return
		}
	}
	if device != nil && !boolVal(device, "active") {
		s.writeDetailString(w, http.StatusNotFound,
			"指定された子機は削除済みです。同じ device_id で再登録すると復帰します。")
		return
	}
	s.writeDeviceNotFound(w)
}

// pydanticError は FastAPI（pydantic）が返すクエリ検証エラーの1件。
type pydanticError struct {
	Type  string         `json:"type"`
	Loc   []string       `json:"loc"`
	Msg   string         `json:"msg"`
	Input string         `json:"input"`
	Ctx   map[string]any `json:"ctx,omitempty"`
}

func (e pydanticError) Error() string { return e.Msg }

// validationError は 422 として返すべきエラー。
type validationError struct {
	messages []string
}

func (e validationError) Error() string { return fmt.Sprint(e.messages) }

// intQuery は整数クエリを範囲検証付きで読む。
//
// Python 版は FastAPI（pydantic）が検証するため、エラーの形が
// `{"detail":[{"type":"greater_than_equal","loc":["query","hours"],...}]}` になる。
// 同じ形を返さないと差分検証（P5）で落ちる。
func intQuery(r *http.Request, key string, def, min, max int) (int, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, pydanticError{
			Type:  "int_parsing",
			Loc:   []string{"query", key},
			Msg:   "Input should be a valid integer, unable to parse string as an integer",
			Input: raw,
		}
	}
	if v < min {
		return 0, pydanticError{
			Type:  "greater_than_equal",
			Loc:   []string{"query", key},
			Msg:   fmt.Sprintf("Input should be greater than or equal to %d", min),
			Input: raw,
			// Python 側は int で出す（1.0 ではなく 1）
			Ctx: map[string]any{"ge": min},
		}
	}
	if v > max {
		return 0, pydanticError{
			Type:  "less_than_equal",
			Loc:   []string{"query", key},
			Msg:   fmt.Sprintf("Input should be less than or equal to %d", max),
			Input: raw,
			Ctx:   map[string]any{"le": max},
		}
	}
	return v, nil
}

func isAlertState(state string) bool {
	return state == "unconfirmed" || state == "holding" || state == "resolved"
}

func joinConditions(conditions []string) string {
	out := ""
	for i, c := range conditions {
		if i > 0 {
			out += " AND "
		}
		out += c
	}
	return out
}

// resolveDeviceAnyState は論理削除済みも含めて引く（履歴参照用）。
func (s *Server) resolveDeviceAnyState(ctx context.Context, raw string) (store.Row, error) {
	device, err := s.Store.GetDevice(ctx, raw)
	if err != nil {
		return nil, err
	}
	if device == nil {
		device, err = s.Store.GetDevice(ctx, store.DisplayToDeviceID(raw))
		if err != nil {
			return nil, err
		}
	}
	return device, nil
}

func nullableString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func flagValues(flags map[string]string) []string {
	out := make([]string, 0, len(flags))
	for _, flag := range flags {
		out = append(out, flag)
	}
	return out
}

func csvNumber(v any) string {
	switch n := v.(type) {
	case nil:
		return ""
	case int64:
		return strconv.FormatInt(n, 10)
	case float64:
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	return ""
}

// sliceWriter は []byte に書き込む io.Writer（CSV 組み立て用）。
type sliceWriter struct{ buf *[]byte }

func (w *sliceWriter) Write(p []byte) (int, error) {
	*w.buf = append(*w.buf, p...)
	return len(p), nil
}
