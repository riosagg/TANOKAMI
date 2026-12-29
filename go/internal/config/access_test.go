package config

import (
	"testing"
	"time"
)

func TestLegacyIngestExpiresWithoutAdminRights(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "admin-fixture")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", "")
	t.Setenv("TANOKAMI_API_KEY", "ingest-fixture")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "2030-01-01T00:00:00Z")
	keys, err := LoadAccessKeys()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if admin, id := keys.Identify("ingest-fixture", deadline.Add(-time.Second)); admin || id != "*" {
		t.Fatal("legacy ingest scope")
	}
	if admin, id := keys.Identify("ingest-fixture", deadline); admin || id != "" {
		t.Fatal("expired legacy key")
	}
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	keys, err = LoadAccessKeys()
	if err != nil {
		t.Fatal(err)
	}
	if admin, id := keys.Identify("ingest-fixture", time.Now()); admin || id != "" {
		t.Fatal("legacy key enabled without an explicit deadline")
	}
	t.Setenv("TANOKAMI_ADMIN_KEY", "ingest-fixture")
	if _, err := LoadAccessKeys(); err == nil {
		t.Fatal("shared key became administrator")
	}
}
