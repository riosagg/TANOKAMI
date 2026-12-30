package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"tanokami/internal/config"
)

var ErrModelConflict = errors.New("型番設定の競合")

// SetSensorModel claims all outputs together. Repeating a PUT preserves installation time.
func (s *Store) SetSensorModel(ctx context.Context, device string, setup config.ModelSetup, remove bool) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	// Acquire the write lock before inspecting shared bus addresses and measurement owners.
	result, err := tx.ExecContext(ctx, "UPDATE devices SET active=active WHERE device_id=? AND active=1", device)
	if err != nil {
		return "", err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if count == 0 {
		return "", fmt.Errorf("%w: 子機が無効です。", ErrModelConflict)
	}
	rows, err := queryRowsTx(ctx, tx, "SELECT DISTINCT model_config FROM sensor_parts WHERE device_id=? AND model_config IS NOT NULL", device)
	if err != nil {
		return "", err
	}
	other := 0
	var old string
	var same bool
	for _, r := range rows {
		token := strVal(r, "model_config")
		if strings.HasPrefix(token, "r~") {
			reader, e := config.ParseReader(token)
			if e != nil {
				return "", e
			}
			if !remove && reader.ConflictsModel(setup) {
				return "", fmt.Errorf("%w: 試し読みで登録した測定項目または接続先と重なります。", ErrModelConflict)
			}
			other++
			continue
		}
		current, e := config.ParseModelToken(token)
		if e != nil {
			return "", e
		}
		if current.ID == setup.ID {
			old = token
			same = current.Slot == setup.Slot && slices.Equal(current.Params, setup.Params)
			continue
		}
		other++
		if !remove && config.SetupsConflict(setup, current) {
			return "", fmt.Errorf("%w: %sと測定項目または配線端子が重なります。", ErrModelConflict, config.ModelsByID[current.ID].Name)
		}
	}
	if remove {
		if old != "" {
			if _, err = tx.ExecContext(ctx, "DELETE FROM sensor_parts WHERE device_id=? AND model_config=?", device, old); err != nil {
				return "", err
			}
		}
		return old, commitConfig(ctx, tx, device)
	}
	if other >= config.ModelCatalog.LegacyMax {
		var firmware string
		if err = tx.QueryRowContext(ctx, "SELECT COALESCE(("+latestFirmwareSQL+"), '')", device).Scan(&firmware); err != nil {
			return "", err
		}
		if limit := config.ModelLimit(firmware); other >= limit {
			return "", fmt.Errorf("%w: %s", ErrModelConflict, config.ModelLimitError(limit))
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE devices SET models_managed=1 WHERE device_id=?", device); err != nil {
		return "", err
	}
	token := old
	if !same {
		var revision string
		if err = tx.QueryRowContext(ctx, "SELECT lower(hex(randomblob(8)))").Scan(&revision); err != nil {
			return "", err
		}
		token = setup.Token() + "@" + revision
	}
	size := len("v2|15") + 1 + len(token)
	for _, r := range rows {
		if t := strVal(r, "model_config"); t != old {
			size += 1 + len(t)
		}
	}
	if size > config.ModelConfigBytes {
		return "", fmt.Errorf("%w: 設定の送信サイズが%dバイトを超えます。", ErrModelConflict, config.ModelConfigBytes)
	}
	for _, key := range config.ModelsByID[setup.ID].Metrics {
		ts := nowMS()
		_, err = tx.ExecContext(ctx, `INSERT INTO sensor_parts(device_id,sensor_type,model_config,installed_at,updated_at,note)
			VALUES(?,?,?,?,?,'') ON CONFLICT(device_id,sensor_type) DO UPDATE SET
			installed_at=CASE WHEN sensor_parts.model_config=excluded.model_config THEN sensor_parts.installed_at ELSE excluded.installed_at END,
			model_config=excluded.model_config,updated_at=excluded.updated_at`, device, key, token, ts, ts)
		if err != nil {
			return "", err
		}
	}
	return token, commitConfig(ctx, tx, device)
}
