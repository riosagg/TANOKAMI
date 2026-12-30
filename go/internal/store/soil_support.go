package store

import (
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/quality"
)

// Soil probes can fill all eight fixed registers even when only some are
// measured. A configured reader selects its outputs explicitly. For older
// nodes only a complete seven-channel kit identifies the unused salt register.
// A sparse hand-written inventory is not a declaration of unsupported outputs.
type UnsupportedColumns map[string]bool

// SoilRoster maps registered measurement IDs to their reader or model tokens.
type SoilRoster map[string]string

func UnsupportedSoil(parts []Row) UnsupportedColumns {
	roster := make(SoilRoster, len(parts))
	for _, p := range parts {
		roster[strVal(p, "sensor_type")] = strVal(p, "model_config")
	}
	return roster.Unsupported()
}

func (roster SoilRoster) Unsupported() UnsupportedColumns {
	explicit := false
	for key, token := range roster {
		if strings.HasPrefix(token, "r~"+key+"~soil8~") || strings.HasPrefix(token, "soil-kit,") {
			explicit = true
			break
		}
	}
	if !explicit {
		for _, key := range []string{"moist", "temp", "ec", "ph", "n", "p", "k"} {
			if _, installed := roster[key]; !installed {
				return nil
			}
		}
	}
	return roster.uninstalled()
}

func (roster SoilRoster) uninstalled() UnsupportedColumns {
	var blocked UnsupportedColumns
	for _, m := range config.Measurements {
		if _, installed := roster[m.Short]; !installed {
			if blocked == nil {
				blocked = UnsupportedColumns{}
			}
			blocked[m.Key] = true
		}
	}
	return blocked
}

// Only modify the in-memory projection of existing records. Drop stale flags
// as well so an unused register cannot set the severity of the whole sample.
func (blocked UnsupportedColumns) apply(row Row) {
	if len(blocked) == 0 || row == nil {
		return
	}
	for key := range blocked {
		row[key] = nil
	}
	raw, _ := row["quality_json"].(string)
	for key := range blocked {
		if !strings.Contains(raw, key) {
			continue
		}
		flags := quality.FlagsFromJSON(raw)
		cleaned := make(map[string]any, len(flags))
		for name, flag := range flags {
			if !blocked[name] {
				cleaned[name] = flag
			}
		}
		row["quality_json"] = cleaned
		break
	}
}
