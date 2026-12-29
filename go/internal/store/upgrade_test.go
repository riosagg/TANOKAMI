package store

import (
	"context"
	"testing"
)

func TestUpgradeCopy(t *testing.T) {
	s := openFresh(t)
	ctx := context.Background()
	if err := s.PrepareDesktopCopy(ctx); err == nil {
		t.Fatal("initialized an empty file")
	}
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	if err := s.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TANOKAMI_SEED_DEMO", "1")
	if err := s.PrepareDesktopCopy(ctx); err != nil {
		t.Fatal(err)
	}
	if stats, err := s.Stats(ctx); err != nil || stats.Devices != 0 {
		t.Fatal("seeded demo devices", stats, err)
	}
	if _, err := s.db.Exec("PRAGMA user_version=999"); err != nil {
		t.Fatal(err)
	}
	if err := s.PrepareDesktopCopy(ctx); err == nil {
		t.Fatal("accepted a newer database")
	}
}

func TestUpgradeChecksNormalStartupSQL(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	ctx := context.Background()
	s := openFresh(t)
	if err := s.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("ALTER TABLE sensor_types RENAME COLUMN units_json TO prior_units_json"); err != nil {
		t.Fatal(err)
	}
	if err := s.PrepareDesktopCopy(ctx); err == nil {
		t.Fatal("incompatible sensor catalog passed migration")
	}
	var v int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 0 {
		t.Fatal("failed migration marked complete", v, err)
	}
}

func TestRemovedSensorStaysRemoved(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	s := openFresh(t)
	ctx := context.Background()
	if err := s.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	const id = "soil-node-01"
	if err := s.AddUSBNode(ctx, id, "test", "spinach", map[string]string{"moist": "r~test"}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.RemoveSensorPart(ctx, id, "moist"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	for _, fn := range []func(context.Context) error{s.InitSchema, s.PrepareDesktopCopy, s.InitSchema} {
		if err := fn(ctx); err != nil {
			t.Fatal(err)
		}
		if parts, err := s.SensorPartsFor(ctx, id); err != nil || len(parts) != 0 {
			t.Fatal("removed parts returned", parts, err)
		}
		t.Setenv("TANOKAMI_SEED_DEMO", "1")
	}
}
