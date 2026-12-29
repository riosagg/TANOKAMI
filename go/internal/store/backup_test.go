package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// 7 days at five-minute intervals. Never use a configured or preexisting DB.
func TestPortableSnapshot(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	ctx := context.Background()
	dir := t.TempDir()
	fixture := func(name string) *Store {
		db, err := Open(filepath.Join(dir, name+".db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		if err = db.InitSchema(ctx); err != nil {
			t.Fatal(err)
		}
		return db
	}
	src, dst := fixture("source"), fixture("target")
	_, err := src.db.Exec(`
 INSERT INTO devices(device_id,display_id,registered_at) VALUES('soil','soil',1);
 WITH RECURSIVE ids(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM ids WHERE i<2016)
 INSERT INTO readings(device_id,measured_at,received_at,soil_temperature_c,soil_moisture_pct,salt_est_raw,boot_id,sequence)
 SELECT 'soil',i*300000,i*300000+1,-3.5,CASE WHEN i%2=0 THEN NULL ELSE 0 END,NULL,'fixture',i FROM ids;
 INSERT INTO documents(name,kind,content,added_at) VALUES('doc','txt','excluded-sample-document',1);
 INSERT INTO llm_settings(profile,mode,provider,model,timeout_sec,max_tokens,temperature,updated_at)
 VALUES('default','local','local','excluded-model',30,512,0,1);
 `)
	if err != nil {
		t.Fatal(err)
	}
	tmp := func() *os.File {
		f, e := os.CreateTemp(dir, "backup-*")
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	f := tmp()
	b, err := src.Backup(ctx, f)
	if err != nil || b.Readings != 2016 {
		t.Fatal(b, err)
	}
	rewind := func() {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
	}
	rewind()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(gz)
	gz.Close()
	if err != nil || bytes.Contains(raw, []byte("excluded-")) {
		t.Fatal("unexpected export", err)
	}
	rewind()
	_, hash, err := dst.InspectBackup(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	rewind()
	err = dst.RestoreBackup(ctx, f, hash, func(Snapshot) error { return io.ErrShortWrite })
	if !errors.Is(err, ErrSafety) {
		t.Fatal(err)
	}
	now, err := dst.BackupInfo(ctx)
	if err != nil || now.Readings != 0 || now.Devices != 0 {
		t.Fatal("failed safety copy changed data", now, err)
	}
	rewind()
	err = dst.RestoreBackup(ctx, f, hash, func(save Snapshot) error {
		before, e := save(tmp())
		if before.Readings != 0 {
			t.Fatal("wrong safety copy")
		}
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	var total, missing, zero int
	err = dst.db.QueryRow(`SELECT count(*),sum(soil_moisture_pct IS NULL),sum(soil_moisture_pct=0)
 FROM readings WHERE salt_est_raw IS NULL AND soil_temperature_c=-3.5 AND measured_at=sequence*300000`).Scan(&total, &missing, &zero)
	if err != nil || total != 2016 || missing != 1008 || zero != 1008 {
		t.Fatal(total, missing, zero, err)
	}
}
