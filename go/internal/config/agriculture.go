package config

import (
	_ "embed"
	"encoding/json"
)

//go:embed agriculture.json
var agricultureJSON []byte

// CatalogSensorTypes adds agricultural measurements to the legacy dashboard defaults.
var CatalogSensorTypes = func() []map[string]any {
	var groups []struct {
		Types [][3]string `json:"types"`
	}
	if err := json.Unmarshal(agricultureJSON, &groups); err != nil {
		panic(err)
	}
	out := append([]map[string]any(nil), SensorTypes...)
	known := make(map[string]bool)
	for _, row := range out {
		known[row["key"].(string)] = true
	}
	for _, group := range groups {
		for _, row := range group.Types {
			key, name, unit := row[0], row[1], row[2]
			if !known[key] {
				out = append(out, map[string]any{"key": key, "name": name, "unit": unit, "units": []string{unit}, "calDays": 0})
				known[key] = true
			}
		}
	}
	return out
}()
