package store

import "context"

// AddUSBNode uses insert-only operations. Pairing can never replace an old node
// or leave just some of its measurement channels installed.
func (s *Store) AddUSBNode(ctx context.Context, id, bed, crop string, parts map[string]string, publish func() error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts := nowMS()
	_, err = tx.ExecContext(ctx, `INSERT INTO devices(device_id,display_id,bed,crop,interval_minutes,registered_at,models_managed)
 VALUES(?,?,?,?,5,?,1)`, id, DisplayIDFor(id), bed, crop, ts)
	if err != nil {
		return err
	}
	for key, token := range parts {
		_, err = tx.ExecContext(ctx, `INSERT INTO sensor_parts(device_id,sensor_type,model_config,installed_at,updated_at,note) VALUES(?,?,?,?,?,'')`, id, key, token, ts, ts)
		if err != nil {
			return err
		}
	}
	if err = recordConfig(ctx, tx, id, ts); err != nil {
		return err
	}
	if err = publish(); err != nil {
		return err
	}
	return tx.Commit()
}
