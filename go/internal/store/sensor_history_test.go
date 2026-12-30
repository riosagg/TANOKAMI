package store

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"maps"
	"os"
	"testing"
)

func TestSensorHistoryRestore(t *testing.T) {
	ctx := t.Context()
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	src := openFresh(t)
	if err := src.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	const id = "unit1"
	if _, err := src.EnsureDevice(ctx, id, "", 5); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"temp", "ph", "ec", "moist", "n", "k", "p", "salt", "salt"} {
		if _, err := src.AddSensorPart(ctx, id, key, nil, nil, "new note"); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := src.RemoveSensorPart(ctx, id, "salt"); !ok || err != nil {
		t.Fatal(err)
	}
	if err := src.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	history, err := src.SensorTimeline(ctx, id)
	if err != nil || len(history) != 9 || !history[6].blocked["salt_est_raw"] || history[7].blocked["salt_est_raw"] || !history[8].blocked["salt_est_raw"] {
		t.Fatalf("history %v %v", history, err)
	}
	if _, err = src.db.Exec("CREATE TRIGGER fail_config BEFORE INSERT ON sensor_configs BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err = src.AddSensorPart(ctx, id, "salt", nil, nil, nil); err == nil {
		t.Fatal("partial write")
	}
	parts, err := src.SensorPartsFor(ctx, id)
	if err != nil || len(parts) != 7 {
		t.Fatal("part update escaped rollback")
	}

	dst := openFresh(t)
	if err = dst.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	restore := func(data []byte) SensorTimeline {
		t.Helper()
		_, hash, e := dst.InspectBackup(ctx, bytes.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		if e = dst.RestoreBackup(ctx, bytes.NewReader(data), hash, func(Snapshot) error { return nil }); e != nil {
			t.Fatal(e)
		}
		timeline, e := dst.SensorTimeline(ctx, id)
		if e != nil {
			t.Fatal(e)
		}
		return timeline
	}
	f, err := os.CreateTemp(t.TempDir(), "backup")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = src.Backup(ctx, f); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	h := restore(raw)
	if len(h) != len(history) {
		t.Fatal(h)
	}
	for i, v := range h {
		if v.at != history[i].at || !maps.Equal(v.roster, history[i].roster) {
			t.Fatal(v)
		}
	}
	// Build the exact pre-history section sequence with the legacy header.
	tx, err := src.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	b, err := summary(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	b.Format = legacyArchiveFormat
	var legacy bytes.Buffer
	gz := gzip.NewWriter(&legacy)
	enc := json.NewEncoder(gz)
	if err = enc.Encode(b); err != nil {
		t.Fatal(err)
	}
	for _, table := range backupTables {
		if table != "sensor_configs" {
			if err = writeSection(ctx, tx, enc, table); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = gz.Close(); err != nil {
		t.Fatal(err)
	}
	h = restore(legacy.Bytes())
	if len(h) != 1 || h[0].at != 0 || !h.UnsupportedAt(1)["salt_est_raw"] {
		t.Fatal(h)
	}
}
