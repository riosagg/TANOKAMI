package api

import (
	"context"
	"strings"
	"unicode"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

// Short is the sensor type and consultation ID. Key is a collision-free
// reading column, including for user types like "ts", "count" and "quality".
func (s *Server) measurementCatalog(ctx context.Context) ([]config.Measurement, error) {
	rows, err := s.Store.ListSensorTypes(ctx)
	if err != nil {
		return nil, err
	}
	fields := append([]config.Measurement(nil), config.Measurements...)
	known := map[string]bool{}
	for _, m := range fields {
		known[m.Short] = true
	}
	units := map[string]string{"pct": "%", "c": "°C", "f": "°F", "us": "µS/cm", "ms": "mS/cm", "mgkg": "mg/kg", "none": ""}
	for _, row := range rows {
		key := strVal(row, "key")
		if known[key] || !sensorTypeRe.MatchString(key) {
			continue
		}
		unit := metricText(strVal(row, "unit"))
		if u, ok := units[unit]; ok {
			unit = u
		}
		fields = append(fields, config.Measurement{Short: key, Key: "sensor:" + key, Label: metricText(strVal(row, "name")), Unit: unit, Decimals: 3, Scale: 0.001})
	}
	return fields, nil
}

// Labels are user input. Keep a single bounded line in exports and AI context.
func metricText(text string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, text)
	r := []rune(clean)
	return string(r[:min(64, len(r))])
}

func describeMeasurements(fields []config.Measurement) []map[string]any {
	out := make([]map[string]any, 0, len(fields))
	for _, m := range fields {
		out = append(out, map[string]any{"id": m.Short, "key": m.Key, "name": m.Label, "unit": m.Unit, "decimals": m.Decimals, "derived": m.ECDereived, "reference": m.ReferenceOK})
	}
	return out
}

func extendedFields(fields []config.Measurement) bool {
	for _, m := range fields {
		if strings.HasPrefix(m.Key, "sensor:") {
			return true
		}
	}
	return false
}

func (s *Server) resolveMeasurements(ctx context.Context, metrics []string) ([]config.Measurement, error) {
	fields := selectedMeasurements(metrics)
	if len(fields) == len(metrics) {
		return fields, nil
	}
	catalog, err := s.measurementCatalog(ctx)
	if err != nil {
		return nil, err
	}
	return filterMeasurements(catalog, metrics), nil
}

func measurementFlag(m config.Measurement, flags map[string]string, row store.Row) string {
	flag := flags[m.Key]
	if _, known := config.QualitySeverity[flag]; !known {
		flag = "unverified"
		if m.ECDereived {
			flag = "ec_derived_reference_only"
		} else if m.ReferenceOK {
			flag = "reference_only"
		}
	}
	if (row["sensor_ok"] != nil && !boolVal(row, "sensor_ok")) || strings.Contains(strings.ToUpper(strVal(row, "errors_json")), `"CRC_ERROR"`) {
		return "crc_error"
	}
	return flag
}

func worseFlag(old, flag string) string {
	if old == "" || config.QualitySeverity[flag] > config.QualitySeverity[old] {
		return flag
	}
	return old
}

func (s *Server) latestSensorReadings(ctx context.Context) (map[string][]store.Row, error) {
	extraRows, err := s.Store.QueryRows(ctx, `SELECT p.device_id, p.sensor_type, v.value, v.measured_at, packet.quality_json, packet.sensor_ok, packet.errors_json
FROM sensor_parts AS p
JOIN sensor_reading_values AS v ON v.rowid = (
    SELECT x.rowid FROM sensor_reading_values AS x JOIN readings AS source ON source.id=x.reading_id AND COALESCE(source.schema_version,1)<>2
    WHERE x.device_id = p.device_id AND x.sensor_type = p.sensor_type AND x.measured_at >= p.installed_at
      AND (p.model_config IS NULL OR x.model_config = p.model_config)
    ORDER BY x.measured_at DESC, x.reading_id DESC LIMIT 1
) JOIN readings packet ON packet.id=v.reading_id`)
	if err != nil {
		return nil, err
	}
	extras := map[string][]store.Row{}
	for _, sample := range extraRows {
		id := strVal(sample, "device_id")
		extras[id] = append(extras[id], sample)
	}
	return extras, nil
}

// Match data.js: only the current installation, excluding archived replays.
// A sparse channel can have a different timestamp from the last packet.
func (s *Server) addSensorReadings(ctx context.Context, nodes []map[string]any) error {
	extra, err := s.latestSensorReadings(ctx)
	if err != nil {
		return err
	}
	for _, node := range nodes {
		mergeSensorReadings(node, extra[strVal(node, "device_id")])
	}
	return nil
}

// Use registered parts only. Fallback icons based on the display ID are
// not evidence that a device cannot measure a channel.
func unsupportedForNode(node map[string]any) store.UnsupportedColumns {
	parts, _ := node["sensors"].([]sensorEntry)
	roster := make(store.SoilRoster, len(parts))
	for _, p := range parts {
		if !p.inferred {
			roster[p.Type] = p.ModelConfig
		}
	}
	return roster.Unsupported()
}

// Do not describe a physically unavailable channel as a missing measurement.
func supportedFields(node map[string]any, fields []config.Measurement) []config.Measurement {
	blocked := unsupportedForNode(node)
	if len(blocked) == 0 {
		return fields
	}
	out := make([]config.Measurement, 0, len(fields))
	for _, m := range fields {
		if !blocked[m.Key] {
			out = append(out, m)
		}
	}
	return out
}

// History can include a sensor that has since been removed. Only restore
// a hidden field to the prompt if the requested period contains a real value.
func (s *Server) historicalFields(ctx context.Context, node map[string]any, fields []config.Measurement, start, end int64) ([]config.Measurement, error) {
	blocked := unsupportedForNode(node)
	var check []config.Measurement
	for _, m := range fields {
		if blocked[m.Key] {
			check = append(check, m)
		}
	}
	if len(check) == 0 {
		return fields, nil
	}
	err := s.Store.VisitMeasurements(ctx, start, end+1, strVal(node, "device_id"), extendedFields(check), func(row store.Row) error {
		for _, m := range check {
			if row[m.Key] != nil {
				delete(blocked, m.Key)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]config.Measurement, 0, len(fields))
	for _, m := range fields {
		if !blocked[m.Key] {
			out = append(out, m)
		}
	}
	return out, nil
}

// Use the same source and measurement time in the dashboard, nodes and prompts.
// A device can send a fixed soil column even when a different reader is selected.
func mergeSensorReadings(node map[string]any, samples []store.Row) {
	values, _ := node["values"].(map[string]any)
	flags, _ := node["quality_flags"].(map[string]string)
	if values == nil {
		values = map[string]any{}
		node["values"] = values
	}
	if flags == nil {
		flags = map[string]string{}
		node["quality_flags"] = flags
	}
	times := map[string]string{}
	parts, _ := node["sensors"].([]sensorEntry)
	for _, p := range parts {
		if p.ModelConfig != "" {
			for _, m := range config.Measurements {
				if m.Short == p.Type {
					delete(values, m.Key)
					delete(flags, m.Key)
				}
			}
		}
	}
	for key := range unsupportedForNode(node) {
		values[key] = nil
		delete(flags, key)
	}
	for _, sample := range samples {
		short := strVal(sample, "sensor_type")
		field := config.Measurement{Short: short, Key: "sensor:" + short}
		for _, m := range config.Measurements {
			if m.Short == short {
				field = m
				break
			}
		}
		values[field.Key] = sample["value"]
		times[short] = timeutil.ISO(intVal(sample, "measured_at", 0))
		flags[field.Key] = measurementFlag(field, quality.FlagsFromJSON(sample["quality_json"]), sample)
	}
	node["sensor_times"] = times
}
