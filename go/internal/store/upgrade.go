package store

import (
	"context"
	"errors"
	"fmt"
)

// This version describes the installed database, not the sensor wire format.
const desktopDBVersion = 1

type upgradeSummary struct {
	devices, readings int
	latest            int64
}

func (s *Store) verifyDesktopDB(ctx context.Context) (upgradeSummary, error) {
	var summary upgradeSummary
	var result string
	var bad, version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version < 0 || version > desktopDBVersion {
		return summary, errors.New("unsupported database version")
	}
	if err := s.db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil || result != "ok" {
		return summary, errors.New("integrity check failed")
	}
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)").Scan(&bad); err != nil || bad != 0 {
		return summary, errors.New("foreign key check failed")
	}
	err := s.db.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM devices), COUNT(*), COALESCE(MAX(measured_at),0) FROM readings").
		Scan(&summary.devices, &summary.readings, &summary.latest)
	return summary, err
}

// PrepareDesktopCopy only runs against the stopped receiver's private staging copy.
func (s *Store) PrepareDesktopCopy(ctx context.Context) error {
	before, err := s.verifyDesktopDB(ctx)
	if err != nil {
		return err
	}
	if err = s.initSchema(ctx, false); err != nil {
		return err
	}
	if _, err = s.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version=%d", desktopDBVersion)); err != nil {
		return err
	}
	after, err := s.verifyDesktopDB(ctx)
	if err != nil {
		return err
	}
	if before != after {
		return errors.New("history changed during migration")
	}
	return nil
}
