package store

import "context"

// Do not replace an outstanding request with the board's previous state.
// A changed chip/console layout invalidates any request for the old hardware.
func (s *Store) ReportPins(ctx context.Context, id, profile, applied, staged string) (string, error) {
	var target string
	err := s.db.QueryRowContext(ctx, `INSERT INTO device_pins(device_id,profile,applied,staged,desired)
    SELECT device_id,?,?,?,? FROM devices WHERE device_id=? AND active=1
    ON CONFLICT(device_id) DO UPDATE SET
        applied=excluded.applied, staged=excluded.staged, profile=excluded.profile,
        desired=CASE WHEN profile=excluded.profile THEN desired ELSE excluded.staged END,
        revision=revision+(profile<>excluded.profile)
    RETURNING desired`, profile, applied, staged, staged, id).Scan(&target)
	return target, err
}

func (s *Store) SetPins(ctx context.Context, id, profile, desired string, revision int64) (bool, error) {
	r, err := s.db.ExecContext(ctx, `UPDATE device_pins SET desired=?,revision=revision+1
        WHERE device_id=? AND profile=? AND revision=?`, desired, id, profile, revision)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}
