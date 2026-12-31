package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// These are the shipped value layouts, not names inferred from a user's file.
// Columns in an archive are always sorted by name, regardless of ALTER order.
// Keep these layouts frozen when adding a new revision.
type tableSpec struct {
	integers, reals, texts, blobs, key string
}

var layouts = map[string]tableSpec{
	"alert_events":   {"alert_id at id", "", "note state", "", "id"},
	"alert_settings": {"offline_interval_factor offline_min_minutes updated_at", "battery_low_crit_pct battery_low_warn_pct ec_out_high_factor ec_out_low_factor moist_margin_pct ph_out_margin", "profile", "", "profile"},
	"alerts":         {"acknowledged_at auto_resolved detected_at id resolved_at updated_at", "", "detail device_id note severity state title type", "", "id"},
	"calibrations":   {"id recorded_at", "", "device_id note performed_at performed_by types_json", "", "id"},
	"crop_profiles":  {"builtin created_at sort_order updated_at", "", "crop label ranges_json recommended_json required_json", "", "crop"},

	"device_pins":          {"revision", "", "applied desired device_id profile staged", "", "device_id"},
	"devices":              {"active interval_minutes models_managed registered_at reported_interval_at reported_interval_minutes", "depth_cm", "bed block calibrated_at crop device_id display_id note ph_calibrated_at", "", "device_id"},
	"documents":            {"added_at chunk_count enabled id size_bytes", "", "content error kind name source_url", "", "id"},
	"farm_settings":        {"interval_minutes map_cols map_rows updated_at", "", "area_text default_crop farm_name farm_note planted_at profile units", "", "profile"},
	"llm_settings":         {"citations local_priority max_tokens timeout_sec updated_at", "temperature", "aggregate api_key_enc embedding_endpoint embedding_model embedding_provider endpoint fallback language metrics_json mode model node_scope period profile prompt provider reasoning_effort tone", "", "profile"},
	"rag_chunks":           {"dim document_id id pdf_page seq", "", "model text", "embedding", "id"},
	"readings":             {"id measured_at received_at schema_version sensor_ok sequence", "battery_mv battery_pct nitrogen_est_mg_kg phosphorus_est_mg_kg potassium_est_mg_kg salt_est_raw soil_ec_us_cm soil_moisture_pct soil_ph soil_temperature_c wifi_rssi_dbm", "boot_id device_id errors_json firmware_version quality_json sensor_id site_id time_source", "", "id"},
	"register_map_config":  {"preset_id register_count start_register updated_at", "", "device_id", "", "device_id"},
	"register_map_presets": {"builtin created_at preset_id register_count start_register", "", "entries_json name", "", "preset_id"},
	"register_maps":        {"decimals ec_derived reference_only register signed updated_at", "max_value min_value scale", "device_id metric_key unit", "", "device_id register"},

	"sensor_configs":        {"effective_at id", "", "device_id roster_json", "", "id"},
	"sensor_parts":          {"installed_at updated_at", "", "calibrated_at depth device_id model_config note sensor_type", "", "device_id sensor_type"},
	"sensor_reading_values": {"measured_at reading_id", "value", "device_id model_config sensor_type", "", "reading_id sensor_type"},
	"sensor_types":          {"builtin cal_days created_at", "", "key name unit units_json", "", "key"},
}

// Beta 2 did not yet store per-device configuration history.
var beta2Tables = append(slices.Clone(backupTables[:len(backupTables)-1]), "llm_settings", "documents", "rag_chunks")
var beta3Tables = append(slices.Clone(beta2Tables), "sensor_configs")

func (spec tableSpec) columns() ([]string, []string) {
	var names []string
	byName := map[string]string{}
	for typ, list := range map[string]string{"INTEGER": spec.integers, "REAL": spec.reals, "TEXT": spec.texts, "BLOB": spec.blobs} {
		for _, name := range strings.Fields(list) {
			names = append(names, name)
			byName[name] = typ
		}
	}
	slices.Sort(names)
	types := make([]string, len(names))
	for i, k := range names {
		types[i] = byName[k]
	}
	return names, types
}

// Read only metadata before deciding whether it is safe to initialize or migrate.
// Zero is also the version of a complete, non-empty beta 3 receiver.
type dbState int

const (
	emptyDB dbState = iota
	legacyHTTPDB
	beta2DB
	currentDB
)

func (state dbState) tables() []string {
	switch state {
	case legacyHTTPDB, beta2DB:
		return beta2Tables
	case currentDB:
		return beta3Tables
	}
	return nil
}

// HTTP receivers lack the embedding options and PDF page number.
func (state dbState) spec(table string) tableSpec {
	spec := layouts[table]
	if state == legacyHTTPDB {
		switch table {
		case "llm_settings":
			spec.texts = strings.Replace(spec.texts, "embedding_endpoint embedding_model embedding_provider ", "", 1)
		case "rag_chunks":
			spec.integers = "dim document_id id seq"
		}
	}
	return spec
}

func inspectSchema(ctx context.Context, tx execer) (dbState, error) {
	var ver int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&ver); err != nil || ver < 0 || ver > desktopDBVersion {
		return 0, errors.New("unsupported database version")
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*'`).Scan(&n); err != nil {
		return 0, err
	}
	if n == 0 && ver == 0 {
		return emptyDB, nil
	}
	state := currentDB
	switch ver {
	case 0:
		var history, embedding bool
		if err := tx.QueryRowContext(ctx, `SELECT
			EXISTS(SELECT 1 FROM sqlite_schema WHERE name='sensor_configs'),
			EXISTS(SELECT 1 FROM pragma_table_info('llm_settings') WHERE name='embedding_model')`).Scan(&history, &embedding); err != nil {
			return 0, err
		}
		if !history {
			state = beta2DB
			if !embedding {
				state = legacyHTTPDB
			}
		}
	case desktopDBVersion:
		state = currentDB
	default:
		return 0, errors.New("unsupported database version")
	}
	expected := state.tables()
	rows, err := tx.QueryContext(ctx, `SELECT s.name, p.name, upper(p.type), p.pk, p.hidden
        FROM sqlite_schema s LEFT JOIN pragma_table_xinfo(s.name) p
        WHERE s.type='table' AND s.name NOT GLOB 'sqlite_*' ORDER BY s.name,p.name`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var table string
	var keys, names, types []string
	count, pos := 0, 0
	invalid := errors.New("unexpected database schema")
	for rows.Next() {
		var t, name, typ string
		var pk, hidden int
		if err = rows.Scan(&t, &name, &typ, &pk, &hidden); err != nil {
			return 0, invalid
		}
		if table != t {
			spec := state.spec(t)
			if pos != len(names) || !slices.Contains(expected, t) {
				return 0, invalid
			}
			names, types = spec.columns()
			keys = strings.Fields(spec.key)
			table, pos = t, 0
			count++
		}
		if pos >= len(names) || name != names[pos] || types[pos] != typ || hidden != 0 || pk != slices.Index(keys, name)+1 {
			return 0, fmt.Errorf("incompatible database table: %s", table)
		}
		pos++
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	if pos != len(names) || count != len(expected) {
		return 0, invalid
	}
	return state, nil
}
