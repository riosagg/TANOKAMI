package store

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"
)

// A backup contains values only. Never attach an uploaded database or run SQL from a file.
// Parent tables precede their dependents. Credentials, AI profiles and documents stay local.
var backupTables = []string{
	"farm_settings", "crop_profiles", "alert_settings", "sensor_types", "register_map_presets",
	"devices", "device_pins", "sensor_parts", "calibrations", "register_maps", "register_map_config",
	"readings", "sensor_reading_values", "alerts", "alert_events", "sensor_configs",
}

const BackupLimit = 256 << 20
const archiveFormat = "TANOKAMI/2"
const legacyArchiveFormat = "TANOKAMI/1"

var ErrBackup = errors.New("invalid backup")
var ErrSafety = errors.New("could not save current data")

type BackupInfo struct {
	Format   string    `json:"format"`
	Created  time.Time `json:"created"`
	Farm     string    `json:"farm"`
	Devices  int       `json:"devices"`
	Readings int       `json:"readings"`
	Latest   *int64    `json:"latest"`
}
type section struct {
	Table   string   `json:"table"`
	Columns []string `json:"columns"`
	Count   int64    `json:"count"`
}

func summary(ctx context.Context, tx *sql.Tx) (BackupInfo, error) {
	b := BackupInfo{Format: archiveFormat, Created: time.Now().UTC()}
	err := tx.QueryRowContext(ctx, `SELECT coalesce((SELECT farm_name FROM farm_settings LIMIT 1),''),
 (SELECT count(*) FROM devices WHERE active=1),(SELECT count(*) FROM readings),(SELECT max(measured_at) FROM readings)`).Scan(&b.Farm, &b.Devices, &b.Readings, &b.Latest)
	return b, err
}

func (s *Store) BackupInfo(ctx context.Context) (BackupInfo, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BackupInfo{}, err
	}
	defer tx.Rollback()
	return summary(ctx, tx)
}

// Use the installed schema, including migrated columns, in a deterministic order.
func layout(ctx context.Context, tx *sql.Tx, table string) ([]string, []string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT name,type FROM pragma_table_info(?) ORDER BY name", table)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var names, types []string
	for rows.Next() {
		var name, typ string
		if err = rows.Scan(&name, &typ); err != nil {
			return nil, nil, err
		}
		names = append(names, name)
		types = append(types, strings.ToUpper(typ))
	}
	if len(names) == 0 {
		return nil, nil, ErrBackup
	}
	return names, types, rows.Err()
}
func columnList(names []string) string {
	return `"` + strings.Join(names, `","`) + `"`
}

func writeSection(ctx context.Context, tx *sql.Tx, enc *json.Encoder, table string) error {
	cols, _, err := layout(ctx, tx, table)
	if err != nil {
		return err
	}
	head := section{Table: table, Columns: cols}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&head.Count); err != nil {
		return err
	}
	if err = enc.Encode(head); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+columnList(cols)+" FROM "+table)
	if err != nil {
		return err
	}
	defer rows.Close()
	values := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range values {
		dest[i] = &values[i]
	}
	for rows.Next() {
		if err = rows.Scan(dest...); err != nil {
			return err
		}
		if err = enc.Encode(values); err != nil {
			return err
		}
	}
	return rows.Err()
}

func dump(ctx context.Context, tx *sql.Tx, w io.Writer) (BackupInfo, error) {
	b, err := summary(ctx, tx)
	if err != nil {
		return b, err
	}
	gz := gzip.NewWriter(w)
	enc := json.NewEncoder(gz)
	if err = enc.Encode(b); err != nil {
		return b, err
	}
	for _, table := range backupTables {
		if err = writeSection(ctx, tx, enc, table); err != nil {
			return b, err
		}
	}
	return b, gz.Close()
}

type Snapshot func(io.ReadWriteSeeker) (BackupInfo, error)

func snapshot(ctx context.Context, tx *sql.Tx) Snapshot {
	return func(f io.ReadWriteSeeker) (BackupInfo, error) {
		b, err := dump(ctx, tx, f)
		if err != nil {
			return b, err
		}
		size, err := f.Seek(0, io.SeekCurrent)
		if err != nil || size > BackupLimit {
			return b, ErrBackup
		}
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return b, err
		}
		_, err = readArchive(ctx, tx, f, false)
		return b, err
	}
}
func (s *Store) Backup(ctx context.Context, w io.ReadWriteSeeker) (BackupInfo, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BackupInfo{}, err
	}
	defer tx.Rollback()
	return snapshot(ctx, tx)(w)
}

func BackupHeader(r io.Reader) (BackupInfo, error) {
	var b BackupInfo
	gz, err := gzip.NewReader(r)
	if err != nil {
		return b, ErrBackup
	}
	defer gz.Close()
	if json.NewDecoder(io.LimitReader(gz, 1<<20)).Decode(&b) != nil || (b.Format != archiveFormat && b.Format != legacyArchiveFormat) || b.Created.IsZero() || b.Readings < 0 || b.Devices < 0 {
		return b, ErrBackup
	}
	return b, nil
}

func decodeValues(line []byte, types []string) ([]any, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.UseNumber()
	var row []any
	if dec.Decode(&row) != nil || len(row) != len(types) || dec.Decode(new(any)) != io.EOF {
		return nil, ErrBackup
	}
	for i, v := range row {
		if v == nil {
			continue
		}
		switch types[i] {
		case "TEXT":
			if _, ok := v.(string); !ok {
				return nil, ErrBackup
			}
		case "REAL", "INTEGER":
			n, ok := v.(json.Number)
			if !ok {
				return nil, ErrBackup
			}
			if types[i] == "INTEGER" {
				x, err := n.Int64()
				if err != nil {
					return nil, ErrBackup
				}
				row[i] = x
			} else {
				x, err := n.Float64()
				if err != nil || math.IsInf(x, 0) {
					return nil, ErrBackup
				}
				row[i] = x
			}
		default:
			return nil, ErrBackup
		}
	}
	return row, nil
}

func loadSection(ctx context.Context, tx *sql.Tx, scan *bufio.Scanner, table string, apply bool, b BackupInfo) error {
	cols, types, err := layout(ctx, tx, table)
	if err != nil {
		return err
	}
	var head section
	if !scan.Scan() || json.Unmarshal(scan.Bytes(), &head) != nil || head.Table != table || head.Count < 0 || !slices.Equal(cols, head.Columns) {
		return ErrBackup
	}
	if (table == "readings" && head.Count != int64(b.Readings)) ||
		(table == "devices" && head.Count < int64(b.Devices)) ||
		((table == "farm_settings" || table == "alert_settings" || table == "crop_profiles" || table == "sensor_types") && head.Count == 0) {
		return ErrBackup
	}
	var stmt *sql.Stmt
	if apply {
		stmt, err = tx.PrepareContext(ctx, "INSERT INTO "+table+"("+columnList(cols)+") VALUES (?"+strings.Repeat(",?", len(cols)-1)+")")
		if err != nil {
			return err
		}
		defer stmt.Close()
	}
	for i := int64(0); i < head.Count; i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !scan.Scan() {
			return ErrBackup
		}
		row, err := decodeValues(scan.Bytes(), types)
		if err != nil {
			return err
		}
		if table == "sensor_configs" {
			var roster SoilRoster
			for i, name := range cols {
				if name == "roster_json" {
					text, ok := row[i].(string)
					if !ok || json.Unmarshal([]byte(text), &roster) != nil || roster == nil {
						return ErrBackup
					}
				}
			}
		}
		if apply {
			if _, err = stmt.ExecContext(ctx, row...); err != nil {
				return fmt.Errorf("%w: %w", ErrBackup, err)
			}
		}
	}
	return nil
}

func readArchive(ctx context.Context, tx *sql.Tx, r io.Reader, apply bool) (BackupInfo, error) {
	var b BackupInfo
	gz, err := gzip.NewReader(r)
	if err != nil {
		return b, ErrBackup
	}
	defer gz.Close()
	limit := &io.LimitedReader{R: gz, N: 1 << 30}
	scan := bufio.NewScanner(limit)
	scan.Buffer(make([]byte, 65536), 8<<20)
	if !scan.Scan() || json.Unmarshal(scan.Bytes(), &b) != nil || (b.Format != archiveFormat && b.Format != legacyArchiveFormat) || b.Created.IsZero() ||
		b.Devices < 0 || b.Readings < 0 || (b.Readings == 0) != (b.Latest == nil) {
		return b, ErrBackup
	}
	if apply {
		for i := len(backupTables) - 1; i >= 0; i-- {
			if _, err = tx.ExecContext(ctx, "DELETE FROM "+backupTables[i]); err != nil {
				return b, err
			}
		}
	}
	for _, table := range backupTables {
		if table == "sensor_configs" && b.Format == legacyArchiveFormat {
			continue
		}
		if err = loadSection(ctx, tx, scan, table, apply, b); err != nil {
			return b, err
		}
	}
	// Reading to EOF checks the gzip checksum as well as rejecting trailing records.
	if scan.Scan() || scan.Err() != nil || limit.N == 0 {
		return b, ErrBackup
	}
	if apply {
		if err = baselineConfigs(ctx, tx); err != nil {
			return b, err
		}
		actual, err := summary(ctx, tx)
		if err != nil {
			return b, err
		}
		if actual.Readings != b.Readings || actual.Devices != b.Devices || actual.Farm != b.Farm || !sameTime(actual.Latest, b.Latest) {
			return b, ErrBackup
		}
	}
	return b, nil
}

func sameTime(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// Preview never modifies the live DB. Bind confirmation to the exact bytes inspected.
func (s *Store) InspectBackup(ctx context.Context, r io.Reader) (BackupInfo, [32]byte, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BackupInfo{}, [32]byte{}, err
	}
	defer tx.Rollback()
	hash := sha256.New()
	b, err := readArchive(ctx, tx, io.TeeReader(r, hash), false)
	return b, [32]byte(hash.Sum(nil)), err
}

// Reserve the SQLite writer before taking the safety copy. No reading can be
// committed between that snapshot and the replacement. Closing the connection
// or hitting any error rolls back all deletes and inserts together.
func (s *Store) RestoreBackup(ctx context.Context, r io.Reader, expected [32]byte, save func(Snapshot) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "UPDATE farm_settings SET profile=profile WHERE 0"); err != nil {
		return err
	}
	if err = save(snapshot(ctx, tx)); err != nil {
		return ErrSafety
	}
	hash := sha256.New()
	if _, err = readArchive(ctx, tx, io.TeeReader(r, hash), true); err != nil {
		return err
	}
	if [32]byte(hash.Sum(nil)) != expected {
		return ErrBackup
	}
	return tx.Commit()
}
