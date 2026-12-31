package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

// The DB revision, backup format and sensor wire protocol are independent.
const desktopDBVersion = 1

var ErrUpgradeRequired = errors.New("旧版のDBです。受信機を停止し、インストーラーの更新または -db 旧DB -migrate-db-to 新DB で移行してください")

func checkIntegrity(ctx context.Context, tx execer) error {
	var result string
	var bad int
	if err := tx.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil || result != "ok" {
		return errors.New("integrity check failed")
	}
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)").Scan(&bad); err != nil || bad != 0 {
		return errors.New("foreign key check failed")
	}
	return nil
}

// Stream complete rows in primary-key order. Preserve SQLite storage classes,
// field boundaries, int64 precision and binary embeddings. No values are logged.
func tableDigest(ctx context.Context, tx execer, tables []string) ([32]byte, error) {
	return tableDigestFor(ctx, tx, tables, currentDB)
}

func tableDigestFor(ctx context.Context, tx execer, tables []string, state dbState) ([32]byte, error) {
	var digest [32]byte
	h := sha256.New()
	var buf [9]byte
	field := func(kind byte, n uint64) {
		buf[0] = kind
		binary.BigEndian.PutUint64(buf[1:], n)
		h.Write(buf[:])
	}
	for _, table := range tables {
		spec := state.spec(table)
		cols, _ := spec.columns()
		field('T', uint64(len(table)))
		h.Write([]byte(table))
		rows, err := tx.QueryContext(ctx, "SELECT "+columnList(cols)+" FROM "+table+" ORDER BY "+columnList(strings.Fields(spec.key)))
		if err != nil {
			return digest, err
		}
		values, dest := make([]any, len(cols)), make([]any, len(cols))
		for i := range values {
			dest[i] = &values[i]
		}
		for rows.Next() {
			if err = rows.Scan(dest...); err != nil {
				rows.Close()
				return digest, err
			}
			for _, value := range values {
				switch x := value.(type) {
				case nil:
					field('n', 0)
				case int64:
					field('i', uint64(x))
				case float64:
					field('f', math.Float64bits(x))
				case []byte:
					field('b', uint64(len(x)))
					h.Write(x)
				case string:
					field('s', uint64(len(x)))
					h.Write([]byte(x))
				default:
					rows.Close()
					return digest, errors.New("unknown SQLite value type")
				}
			}
		}
		if err = rows.Err(); err != nil {
			return digest, err
		}
	}
	h.Sum(digest[:0])
	return digest, nil
}

type upgradeSummary struct {
	devices, readings int64
	latest            sql.NullInt64
	contents          [32]byte
}

func verifyDesktopDB(ctx context.Context, tx execer, state dbState) (upgradeSummary, error) {
	var summary upgradeSummary
	if err := checkIntegrity(ctx, tx); err != nil {
		return summary, err
	}
	err := tx.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM devices), COUNT(*), MAX(measured_at) FROM readings").Scan(&summary.devices, &summary.readings, &summary.latest)
	if err == nil {
		summary.contents, err = tableDigestFor(ctx, tx, state.tables(), state)
	}
	return summary, err
}

// Only a stopped receiver's private staging copy is passed here. All checks
// including the final comparison run before committing any schema changes.
func (s *Store) PrepareDesktopCopy(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state, err := inspectSchema(ctx, tx)
	if err != nil {
		return err
	}
	if state == emptyDB {
		return errors.New("empty update copy")
	}
	before, err := verifyDesktopDB(ctx, tx, state)
	if err != nil {
		return err
	}
	if state <= beta2DB {
		if _, err = tx.ExecContext(ctx, rosterSQL); err != nil {
			return err
		}
		if state == legacyHTTPDB {
			if err = s.migrateTx(ctx, tx); err != nil {
				return err
			}
		}
	}
	// Run the same legacy repairs as a normal startup. If they would alter
	// any existing value the candidate cannot be promoted automatically.
	if err = repairLegacy(ctx, tx); err != nil {
		return err
	}
	after, err := verifyDesktopDB(ctx, tx, state)
	if err != nil {
		return err
	}
	if before != after {
		return errors.New("stored data changed during migration")
	}
	return commitSchema(ctx, tx)
}

func commitSchema(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version=%d", desktopDBVersion)); err != nil {
		return err
	}
	if state, err := inspectSchema(ctx, tx); err != nil || state != currentDB {
		return errors.New("incomplete database migration")
	}
	return tx.Commit()
}

// Startup probes must not repair or seed a staged database.
func (s *Store) RequireCurrentDB(ctx context.Context) error {
	state, err := inspectSchema(ctx, s.db)
	if err != nil {
		return err
	}
	if state != currentDB {
		return ErrUpgradeRequired
	}
	return nil
}
