package store

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
)

// A manual update never chooses a source or replaces a destination implicitly.
// SQLite makes the copy rather than copying the main file of an active WAL DB.
func MigrateDatabaseCopy(ctx context.Context, source, dest string) error {
	if source == "" || dest == "" {
		return errors.New("source and destination are required")
	}
	info, err := os.Lstat(source)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("invalid database source")
	}
	for _, path := range []string{source, dest} {
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			if _, e := os.Lstat(path + suffix); !os.IsNotExist(e) {
				return errors.New("database has SQLite sidecars")
			}
		}
	}
	filename := url.URL{Path: source}
	db, err := sql.Open("sqlite", "file:"+filename.EscapedPath()+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	// Keep the same connection for data_version checks.
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var start, end int64
	if err = conn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&start); err != nil {
		return err
	}
	state, err := inspectSchema(ctx, conn)
	if err != nil || state == emptyDB {
		return errors.New("invalid source schema")
	}
	before, err := verifyDesktopDB(ctx, conn, state)
	if err != nil {
		return err
	}
	path, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	created, statErr := f.Stat()
	kept := false
	defer func() {
		if !kept && created != nil {
			if now, e := os.Lstat(path); e == nil && os.SameFile(now, created) {
				_ = os.Remove(path)
			}
		}
	}()
	if err = f.Close(); err != nil {
		return err
	}
	if statErr != nil {
		return statErr
	}
	if _, err = conn.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return err
	}
	candidate, err := Open(path)
	if err != nil {
		return err
	}
	defer candidate.Close()
	if err = candidate.PrepareDesktopCopy(ctx); err != nil {
		return err
	}
	after, err := verifyDesktopDB(ctx, candidate.db, state)
	if err != nil || before != after {
		return errors.New("database copy differs from original")
	}
	if err = candidate.Close(); err != nil {
		return err
	}
	if err = conn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&end); err != nil || start != end {
		return errors.New("source changed while migrating")
	}
	now, err := os.Lstat(source)
	if err != nil || !os.SameFile(now, info) || now.Size() != info.Size() || !now.ModTime().Equal(info.ModTime()) {
		return errors.New("source replaced while migrating")
	}
	if err = syncCopy(path, created); err != nil {
		return err
	}
	kept = true
	return nil
}

func syncCopy(path string, created os.FileInfo) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	if info, e := f.Stat(); e != nil || !os.SameFile(info, created) {
		return errors.New("database copy replaced")
	}
	return f.Sync()
}
