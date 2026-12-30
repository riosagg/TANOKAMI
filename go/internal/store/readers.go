package store

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"tanokami/internal/config"
)

// Use the same view for scheduling, dispatch and the final write. A changed pin
// assignment or sensor roster invalidates an outstanding preview.
const latestFirmwareSQL = `SELECT firmware_version FROM readings
 WHERE device_id=? AND COALESCE(schema_version,1)<>2 ORDER BY id DESC LIMIT 1`

const wiringSQL = `SELECT d.registered_at,p.sensor_type,p.model_config,p.installed_at,
 (` + latestFirmwareSQL + `) AS firmware_version,
 t.profile,t.applied,t.staged,t.desired,t.revision
 FROM devices d LEFT JOIN sensor_parts p ON d.device_id=p.device_id
 LEFT JOIN device_pins t ON t.device_id=d.device_id
 WHERE d.device_id=? AND d.active=1 ORDER BY p.sensor_type`

type Wiring []Row

func (s *Store) Wiring(ctx context.Context, device string) (Wiring, error) {
	return s.QueryRows(ctx, wiringSQL, device, device)
}
func (w Wiring) Same(other Wiring) bool { return reflect.DeepEqual(w, other) }

func (w Wiring) Installed(key string) bool {
	for _, row := range w {
		if strVal(row, "sensor_type") == key {
			return true
		}
	}
	return false
}

func (w Wiring) ReaderLimit() int {
	if len(w) == 0 {
		return 0
	}
	return config.ModelLimit(strVal(w[0], "firmware_version"))
}

func (w Wiring) FreeReaderSlots() int {
	used := map[string]bool{}
	for _, row := range w {
		if token := strVal(row, "model_config"); token != "" {
			used[token] = true
		}
	}
	return max(0, w.ReaderLimit()-len(used))
}

func (w Wiring) Check(link config.Reader, group bool) error {
	if len(w) == 0 || !link.Valid() {
		return fmt.Errorf("%w: 読み取り設定を確認してください。", ErrModelConflict)
	}
	if w[0]["desired"] != w[0]["applied"] || w[0]["staged"] != w[0]["applied"] {
		return fmt.Errorf("%w: ピン設定の反映を待ってください。", ErrModelConflict)
	}
	unique := map[string]bool{}
	conflict := fmt.Errorf("%w: 測定項目または接続先が使用中です。", ErrModelConflict)
	for _, row := range w {
		k, token := strVal(row, "sensor_type"), strVal(row, "model_config")
		// Single edits can switch readers. A grouped preview can only show
		// an installed metric on its actual reader (or the fixed default).
		if group && k == link.Metric {
			if token == "" {
				auto := config.AutoReaders(k)
				if len(auto) == 0 || auto[0] != link {
					return conflict
				}
			} else if !strings.HasPrefix(token, link.Token()+"@") {
				return conflict
			}
		}
		if token == "" {
			if k != link.Metric {
				// An untagged soil entry already owns the fixed RS485 probe.
				if auto := config.AutoReaders(k); len(auto) > 0 && auto[0].Method == "soil8" && link.ConflictsReader(auto[0]) {
					return conflict
				}
			}
			continue
		}
		if strings.HasPrefix(token, "r~") {
			if k == link.Metric {
				continue
			}
			other, err := config.ParseReader(token)
			if err != nil || link.ConflictsReader(other) {
				return conflict
			}
		} else {
			m, err := config.ParseModelToken(token)
			if err != nil || link.ConflictsModel(m) {
				return conflict
			}
		}
		unique[token] = true
	}
	size := len("v2|15") + 1 + len(link.Token()) + 17
	for t := range unique {
		size += 1 + len(t)
	}
	if limit := w.ReaderLimit(); len(unique) >= limit {
		return fmt.Errorf("%w: %s", ErrModelConflict, config.ModelLimitError(limit))
	}
	if size > config.ModelConfigBytes {
		return fmt.Errorf("%w: 設定の送信サイズが%dバイトを超えます。", ErrModelConflict, config.ModelConfigBytes)
	}
	return nil
}

// A grouped confirmation only adds outputs. Explicit single-reader edits
// retain the original replace behaviour. Recheck the growing roster inside
// one transaction, including every token in the slot and byte limits.
func (s *Store) SaveReaders(ctx context.Context, device string, before Wiring, links []config.Reader, addOnly bool) ([]string, error) {
	if len(links) == 0 || len(links) > config.ModelCatalog.MaxPerDevice || (!addOnly && len(links) != 1) {
		return nil, fmt.Errorf("%w: 登録する項目を確認してください。", ErrModelConflict)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "UPDATE devices SET models_managed=1 WHERE device_id=? AND active=1", device); err != nil {
		return nil, err
	}
	tokens := make([]string, len(links))
	ts := nowMS()
	for i, link := range links {
		rows, e := queryRowsTx(ctx, tx, wiringSQL, device, device)
		if e != nil {
			return nil, e
		}
		current := Wiring(rows)
		if i == 0 && !before.Same(current) {
			return nil, fmt.Errorf("%w: センサー構成が変わりました。もう一度試し読みしてください。", ErrModelConflict)
		}
		if addOnly && (current.Installed(link.Metric) || link.Method != links[0].Method || link.Source() != links[0].Source()) {
			return nil, fmt.Errorf("%w: 同じ接続先の未登録の項目を選んでください。", ErrModelConflict)
		}
		if err = current.Check(link, addOnly); err != nil {
			return nil, err
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO sensor_parts(device_id,sensor_type,model_config,installed_at,updated_at,note)
 SELECT ?,key,?||'@'||lower(hex(randomblob(8))),?,?,''
 FROM sensor_types WHERE key=?
 ON CONFLICT(device_id,sensor_type) DO UPDATE SET model_config=excluded.model_config,installed_at=excluded.installed_at,updated_at=excluded.updated_at
 RETURNING model_config`, device, link.Token(), ts, ts, link.Metric).Scan(&tokens[i])
		if err != nil {
			return nil, err
		}
	}
	return tokens, commitConfig(ctx, tx, device)
}
