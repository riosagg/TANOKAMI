package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sort"

	"tanokami/internal/config"
)

// Zero denotes an imported roster. We don't know when older hardware changed.
// Never rewrite observations or manufacture an installation date.
func baselineConfigs(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO sensor_configs(device_id,effective_at,roster_json)
        SELECT p.device_id,0,json_group_object(p.sensor_type,coalesce(p.model_config,''))
        FROM sensor_parts p WHERE NOT EXISTS (
            SELECT 1 FROM sensor_configs c WHERE c.device_id=p.device_id)
        GROUP BY p.device_id`)
	return err
}

// One revision per transaction, even for a kit with multiple outputs.
// Calibration dates, depth and notes aren't reader configuration.
func commitConfig(ctx context.Context, tx *sql.Tx, id string) error {
	if err := recordConfig(ctx, tx, id, nowMS()); err != nil {
		return err
	}
	return tx.Commit()
}

func recordConfig(ctx context.Context, tx *sql.Tx, id string, at int64) error {
	var raw, previous string
	var last int64
	if err := tx.QueryRowContext(ctx, `SELECT json_group_object(sensor_type,coalesce(model_config,''))
        FROM sensor_parts WHERE device_id=?`, id).Scan(&raw); err != nil {
		return err
	}
	err := tx.QueryRowContext(ctx, `SELECT effective_at,roster_json FROM sensor_configs WHERE device_id=?
        ORDER BY effective_at DESC,id DESC LIMIT 1`, id).Scan(&last, &previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		var a, b SoilRoster
		if json.Unmarshal([]byte(previous), &a) != nil || json.Unmarshal([]byte(raw), &b) != nil {
			return ErrBackup
		}
		if maps.Equal(a, b) {
			return nil
		}
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO sensor_configs(device_id,effective_at,roster_json) VALUES(?,?,?)", id, max(last, at), raw)
	return err
}

type configVersion struct {
	at      int64
	roster  SoilRoster
	blocked UnsupportedColumns
}
type SensorTimeline []configVersion

// A late upload belongs to the roster at measurement time, including the
// boundary itself. For identical timestamps the last committed revision wins.
func (t SensorTimeline) UnsupportedAt(ms int64) UnsupportedColumns {
	i := sort.Search(len(t), func(i int) bool { return t[i].at > ms })
	if i == 0 {
		return nil
	}
	return t[i-1].blocked
}

// Current readings must be valid both then and now. A removed sensor can
// still contribute to the history of the period in which it was installed.
func (t SensorTimeline) applyLatest(row Row) {
	t.apply(row)
	if len(t) > 0 {
		t[len(t)-1].blocked.apply(row)
	}
}

func (t SensorTimeline) apply(row Row) {
	t.UnsupportedAt(intVal(row, "measured_at", 0)).apply(row)
}

func (s *Store) sensorTimelines(ctx context.Context, device string) (map[string]SensorTimeline, error) {
	query := "SELECT device_id,effective_at,roster_json FROM sensor_configs"
	var args []any
	if device != "" {
		query += " WHERE device_id=?"
		args = append(args, device)
	}
	out := map[string]SensorTimeline{}
	var lastDevice string
	var managed bool
	var removed map[string]bool
	err := s.visitRows(ctx, func(row Row) error {
		id := strVal(row, "device_id")
		var roster SoilRoster
		if err := json.Unmarshal([]byte(strVal(row, "roster_json")), &roster); err != nil {
			return err
		}
		if id != lastDevice || removed == nil {
			lastDevice = id
			managed = false
			removed = map[string]bool{}
		}
		t := out[id]
		if len(t) > 0 {
			for key := range t[len(t)-1].roster {
				if _, ok := roster[key]; !ok {
					removed[key] = true
				}
			}
		}
		blocked := roster.Unsupported()
		if len(blocked) > 0 || hasAllSoil(roster) {
			managed = true
		}
		if managed {
			// Removing the last reader or one member of a full kit must not
			// reactivate registers the old firmware still transmits.
			blocked = roster.uninstalled()
		}
		for key := range removed {
			if _, ok := roster[key]; ok {
				delete(removed, key)
				continue
			}
			if blocked == nil {
				blocked = UnsupportedColumns{}
			}
			column := "sensor:" + key
			for _, m := range config.Measurements {
				if m.Short == key {
					column = m.Key
					break
				}
			}
			blocked[column] = true
		}
		out[id] = append(t, configVersion{intVal(row, "effective_at", 0), roster, blocked})
		return nil
	}, query+" ORDER BY device_id,effective_at,id", args...)
	return out, err
}

func hasAllSoil(r SoilRoster) bool {
	for _, m := range config.Measurements {
		if _, ok := r[m.Short]; !ok {
			return false
		}
	}
	return true
}

func (s *Store) SensorTimeline(ctx context.Context, id string) (SensorTimeline, error) {
	timelines, err := s.sensorTimelines(ctx, id)
	return timelines[id], err
}

// Only IDs leave the store. Never expose model tokens or calibration notes.
type ConfigChange struct {
	EffectiveAt int64    `json:"effective_at"`
	Sensors     []string `json:"sensors"`
	Added       []string `json:"added"`
	Removed     []string `json:"removed"`
	Changed     []string `json:"changed"`
}

func (t SensorTimeline) Changes() []ConfigChange {
	changes := make([]ConfigChange, len(t))
	var prev SoilRoster
	for i, v := range t {
		delta := ConfigChange{v.at, []string{}, []string{}, []string{}, []string{}}
		for k, token := range v.roster {
			delta.Sensors = append(delta.Sensors, k)
			if before, ok := prev[k]; !ok {
				delta.Added = append(delta.Added, k)
			} else if token != before {
				delta.Changed = append(delta.Changed, k)
			}
		}
		for k := range prev {
			if _, ok := v.roster[k]; !ok {
				delta.Removed = append(delta.Removed, k)
			}
		}
		for _, keys := range [][]string{delta.Sensors, delta.Added, delta.Changed, delta.Removed} {
			slices.Sort(keys)
		}
		changes[len(t)-i-1] = delta
		prev = v.roster
	}
	return changes
}
