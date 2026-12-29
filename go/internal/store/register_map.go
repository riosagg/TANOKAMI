package store

// レジスタマップの読み書き（D-20 / D-21）。
//
// 子機は生レジスタを送り、解釈はサーバが持つ。ここはその解釈表の永続化。

import (
	"context"
)

// RegisterMapEntry は1レジスタ分の定義。
type RegisterMapEntry struct {
	Register      int
	MetricKey     string
	Scale         float64
	Signed        bool
	Unit          *string
	Decimals      int
	MinValue      *float64
	MaxValue      *float64
	ReferenceOnly bool
	ECDereived    bool
}

// RegisterMapConfig は読み取り設定。
type RegisterMapConfig struct {
	StartRegister int
	RegisterCount int
	PresetID      *int64
}

// RegisterMap は子機のレジスタマップ全体。
type RegisterMap struct {
	Config  RegisterMapConfig
	Entries []RegisterMapEntry
}

// GetRegisterMap は子機のレジスタマップを返す。未登録なら (nil, nil)。
func (s *Store) GetRegisterMap(ctx context.Context, deviceID string) (*RegisterMap, error) {
	configRows, err := s.queryRows(ctx,
		"SELECT * FROM register_map_config WHERE device_id = ?", deviceID)
	if err != nil {
		return nil, err
	}
	entryRows, err := s.queryRows(ctx,
		"SELECT * FROM register_maps WHERE device_id = ? ORDER BY register ASC", deviceID)
	if err != nil {
		return nil, err
	}
	if len(configRows) == 0 && len(entryRows) == 0 {
		return nil, nil
	}

	out := &RegisterMap{Config: RegisterMapConfig{StartRegister: 0, RegisterCount: 8}}
	if len(configRows) > 0 {
		row := configRows[0]
		out.Config.StartRegister = int(intVal(row, "start_register", 0))
		out.Config.RegisterCount = int(intVal(row, "register_count", 8))
		if preset, ok := intOf(row["preset_id"]); ok {
			value := preset
			out.Config.PresetID = &value
		}
	}
	for _, row := range entryRows {
		entry := RegisterMapEntry{
			Register:      int(intVal(row, "register", 0)),
			MetricKey:     strVal(row, "metric_key"),
			Scale:         scaleOf(row["scale"]),
			Signed:        intVal(row, "signed", 0) != 0,
			Decimals:      int(intVal(row, "decimals", 0)),
			ReferenceOnly: intVal(row, "reference_only", 0) != 0,
			ECDereived:    intVal(row, "ec_derived", 0) != 0,
		}
		if unit := strVal(row, "unit"); unit != "" {
			value := unit
			entry.Unit = &value
		}
		if value, ok := AsFloat(row["min_value"]); ok {
			entry.MinValue = &value
		}
		if value, ok := AsFloat(row["max_value"]); ok {
			entry.MaxValue = &value
		}
		out.Entries = append(out.Entries, entry)
	}
	return out, nil
}

// SaveRegisterMap はレジスタマップを全体置換する（D-21）。
func (s *Store) SaveRegisterMap(
	ctx context.Context, deviceID string, config RegisterMapConfig, entries []RegisterMapEntry,
) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	ts := timeNowMillis()
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM register_maps WHERE device_id = ?", deviceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO register_map_config
			(device_id, start_register, register_count, preset_id, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			start_register = excluded.start_register,
			register_count = excluded.register_count,
			preset_id = excluded.preset_id,
			updated_at = excluded.updated_at`,
		deviceID, config.StartRegister, config.RegisterCount, config.PresetID, ts); err != nil {
		return err
	}
	for _, entry := range entries {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO register_maps
				(device_id, register, metric_key, scale, signed, unit, decimals,
				 min_value, max_value, reference_only, ec_derived, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			deviceID, entry.Register, entry.MetricKey, entry.Scale, boolToInt(entry.Signed),
			entry.Unit, entry.Decimals, entry.MinValue, entry.MaxValue,
			boolToInt(entry.ReferenceOnly), boolToInt(entry.ECDereived), ts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteRegisterMap はマップを削除する。削除したら true。
func (s *Store) DeleteRegisterMap(ctx context.Context, deviceID string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	first, err := tx.ExecContext(ctx, "DELETE FROM register_maps WHERE device_id = ?", deviceID)
	if err != nil {
		return false, err
	}
	second, err := tx.ExecContext(ctx,
		"DELETE FROM register_map_config WHERE device_id = ?", deviceID)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	removed, _ := first.RowsAffected()
	removedConfig, _ := second.RowsAffected()
	return removed > 0 || removedConfig > 0, nil
}

// scaleOf は scale 列を float64 にする（未設定なら 1.0）。
func scaleOf(v any) float64 {
	if value, ok := AsFloat(v); ok {
		return value
	}
	return 1.0
}

// RegisterMapPreset はマップの雛形。
type RegisterMapPreset struct {
	PresetID      int64
	Name          string
	StartRegister int
	RegisterCount int
	EntriesJSON   string
	Builtin       bool
}

// ListRegisterMapPresets はプリセット一覧を返す。
func (s *Store) ListRegisterMapPresets(ctx context.Context) ([]RegisterMapPreset, error) {
	rows, err := s.queryRows(ctx,
		"SELECT * FROM register_map_presets ORDER BY preset_id ASC")
	if err != nil {
		return nil, err
	}
	out := make([]RegisterMapPreset, 0, len(rows))
	for _, row := range rows {
		preset, _ := intOf(row["preset_id"])
		out = append(out, RegisterMapPreset{
			PresetID:      preset,
			Name:          strVal(row, "name"),
			StartRegister: int(intVal(row, "start_register", 0)),
			RegisterCount: int(intVal(row, "register_count", 8)),
			EntriesJSON:   strVal(row, "entries_json"),
			Builtin:       intVal(row, "builtin", 0) != 0,
		})
	}
	return out, nil
}
