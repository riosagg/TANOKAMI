package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A beta 3 database with at least one row in all 19 existing tables. No real
// device, user profile, key or uploaded document participates in this test.
func beta3Fixture(t *testing.T, version int) *Store {
	t.Helper()
	s := openFresh(t)
	ctx := t.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = s.createBase(ctx, tx, false); err != nil {
		t.Fatal(err)
	}
	_, err = tx.ExecContext(ctx, `
    UPDATE farm_settings SET farm_name='試験区',units='試験単位',interval_minutes=7,map_rows=9;
    UPDATE crop_profiles SET label='作物名を編集済み' WHERE crop='spinach';
    UPDATE alert_settings SET offline_min_minutes=88;
    INSERT INTO sensor_types VALUES('trial','独自測定','["unit"]','unit',37,0,3);
    INSERT INTO devices(device_id,display_id,registered_at,active,note) VALUES('n1','east',1,1,'メモ'),('n2','west',2,0,NULL);
    INSERT INTO device_pins VALUES('n1','c3','{}','{}','{}',2);
    INSERT INTO sensor_parts(device_id,sensor_type,installed_at,updated_at,model_config) VALUES('n1','trial',1,1,'local');
    INSERT INTO sensor_configs VALUES(1,'n1',0,'{"trial":"local"}'), (2,'n1',300000,'{"trial":"local","temp":""}');
    INSERT INTO calibrations(device_id,performed_at,types_json,recorded_at) VALUES('n1','2026-11-20','["trial"]',1);
    INSERT INTO register_map_presets VALUES(81,'sample',0,1,'[]',0,1);
    INSERT INTO register_maps(device_id,register,metric_key,scale,updated_at) VALUES('n1',0,'trial',0.01,1);
    INSERT INTO register_map_config VALUES('n1',0,1,81,1);
    INSERT INTO readings(device_id,measured_at,received_at,soil_moisture_pct,soil_temperature_c,salt_est_raw,sequence,boot_id,quality_json) VALUES
    ('n1',600000,600001,0,-4.25,NULL,9223372036854775806,'first','{"ph":"reference_only"}'),
    ('n1',300000,700001,NULL,15,0,1,'second','{"n":"ec_derived_reference_only"}');
    INSERT INTO sensor_reading_values VALUES(1,'n1','trial',600000,0,'local'),(2,'n1','trial',300000,NULL,'local');
    INSERT INTO alerts(device_id,type,severity,title,detected_at,updated_at) VALUES('n1','sample','low','title',1,2);
    INSERT INTO alert_events(alert_id,at,state) VALUES(1,1,'resolved');
    INSERT INTO llm_settings(profile,mode,provider,model,timeout_sec,max_tokens,temperature,updated_at,embedding_model)
        VALUES('default','local','sample','回答用',90,768,0.2,5,'検索用');
    INSERT INTO documents(name,kind,content,added_at) VALUES('資料','txt','検証用',10);
    INSERT INTO rag_chunks(document_id,seq,text,embedding,dim,model,pdf_page) VALUES(1,0,'本文',x'000000000000803F',2,'検索用',3);
    `+fmt.Sprintf("PRAGMA user_version=%d", version))
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return s
}

// Use an independent full row comparison, not the migration's digest function.
func collectRows(t *testing.T, s *Store, tables []string) map[string][]Row {
	t.Helper()
	result := map[string][]Row{}
	for _, table := range tables {
		rows, err := s.QueryRows(t.Context(), "SELECT * FROM "+table+" ORDER BY "+strings.Join(strings.Fields(layouts[table].key), ","))
		if err != nil {
			t.Fatal(err)
		}
		result[table] = rows
	}
	return result
}

// Check both older schemas and the previously shipped Beta 3 layout.
func TestEarlierDesktopCopies(t *testing.T) {
	ctx := t.Context()
	for _, state := range []dbState{legacyHTTPDB, beta2DB, currentDB} {
		t.Run(fmt.Sprint(state), func(t *testing.T) {
			var source *Store
			var ddl string
			if state == currentDB {
				source = beta3Fixture(t, 0)
				ddl = "PRAGMA user_version=0"
			} else {
				source = beta3Fixture(t, 0)
				ddl = "DROP TABLE sensor_configs;"
				if state == legacyHTTPDB {
					ddl += `ALTER TABLE llm_settings DROP COLUMN embedding_provider;
						ALTER TABLE llm_settings DROP COLUMN embedding_endpoint;
						ALTER TABLE llm_settings DROP COLUMN embedding_model;
						ALTER TABLE rag_chunks DROP COLUMN pdf_page;`
				}
			}
			if _, err := source.db.Exec(ddl); err != nil {
				t.Fatal(err)
			}
			if err := source.InitSchema(ctx); (state == currentDB && err != nil) || (state != currentDB && !errors.Is(err, ErrUpgradeRequired)) {
				t.Fatal("unsafe startup", err)
			}
			want := collectRows(t, source, state.tables())
			if err := source.Close(); err != nil {
				t.Fatal(err)
			}
			original, err := os.ReadFile(source.Path())
			if err != nil {
				t.Fatal(err)
			}
			dst := filepath.Join(t.TempDir(), "new.db")
			if err = MigrateDatabaseCopy(ctx, source.Path(), dst); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(source.Path())
			if err != nil || !bytes.Equal(raw, original) {
				t.Fatal("source changed", err)
			}
			out, err := Open(dst)
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			if err = out.RequireCurrentDB(ctx); err != nil {
				t.Fatal(err)
			}
			if err = out.InitSchema(ctx); err != nil {
				t.Fatal(err)
			}
			got := collectRows(t, out, state.tables())
			if state == legacyHTTPDB {
				for table, added := range map[string][]string{"llm_settings": {"embedding_provider", "embedding_endpoint", "embedding_model"}, "rag_chunks": {"pdf_page"}} {
					for _, col := range added {
						if v, ok := got[table][0][col]; !ok || v != nil {
							t.Fatal("invented metadata", table, col)
						}
						delete(got[table][0], col)
					}
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatal("changed data")
			}
			if state < currentDB {
				var count int
				if err = out.db.QueryRow(`SELECT count(*) FROM sensor_configs WHERE device_id='n1' AND effective_at=0 AND json_extract(roster_json,'$.trial')='local'`).Scan(&count); err != nil || count != 1 {
					t.Fatal(err, count)
				}
				if err = out.db.QueryRow("SELECT count(*) FROM sensor_configs").Scan(&count); err != nil || count != 1 {
					t.Fatal("invented history", count, err)
				}
			}
		})
	}
}

func TestRejectInvalidMigration(t *testing.T) {
	for name, stmt := range map[string]string{
		"unexpected-table":          "CREATE TABLE other_data(id TEXT)",
		"missing-core":              "DROP TABLE rag_chunks",
		"future-version":            "PRAGMA user_version=2",
		"partial-http":              "DROP TABLE sensor_configs; ALTER TABLE llm_settings DROP COLUMN embedding_model",
		"partial-beta2":             "DROP TABLE sensor_configs; ALTER TABLE rag_chunks DROP COLUMN pdf_page",
		"missing-versioned-history": "DROP TABLE sensor_configs; PRAGMA user_version=1",
	} {
		t.Run(name, func(t *testing.T) {
			s := beta3Fixture(t, 0)
			if _, err := s.db.Exec(stmt); err != nil {
				t.Fatal(err)
			}
			if s.InitSchema(t.Context()) == nil || s.PrepareDesktopCopy(t.Context()) == nil {
				t.Fatal("incomplete schema accepted")
			}
			var n int
			if err := s.db.QueryRow("SELECT count(*) FROM readings").Scan(&n); err != nil || n == 0 {
				t.Fatal("lost original data", err)
			}
		})
	}
}

func TestCopyRequiresStoppedDatabase(t *testing.T) {
	ctx := context.Background()
	s := beta3Fixture(t, 1)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "copy.db")
	if err := os.WriteFile(s.Path()+"-wal", []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if MigrateDatabaseCopy(ctx, s.Path(), dest) == nil {
		t.Fatal("ignored WAL")
	}
	broken := dest + ".broken"
	if err := os.WriteFile(broken, []byte("not sqlite"), 0600); err != nil {
		t.Fatal(err)
	}
	if MigrateDatabaseCopy(ctx, broken, dest) == nil || MigrateDatabaseCopy(ctx, broken+".missing", dest) == nil {
		t.Fatal("invalid source")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("unexpected destination")
	}
}

func TestRecordedTypeCannotBeRepurposed(t *testing.T) {
	s := beta3Fixture(t, 0)
	ctx := t.Context()
	if _, err := s.db.Exec(`DELETE FROM sensor_parts;
        DELETE FROM register_maps;
        DELETE FROM sensor_configs;
        DELETE FROM calibrations;
        DELETE FROM sensor_reading_values WHERE value IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if deleted, err := s.RemoveSensorType(ctx, "trial"); err != nil || deleted {
		t.Fatal("lost NULL-only history", err)
	}
	if _, err := s.db.Exec(`DELETE FROM sensor_types WHERE key='trial';
        INSERT INTO sensor_configs VALUES(1,'n1',0,'{"config-only":""}');
        INSERT INTO calibrations(device_id,performed_at,types_json,recorded_at) VALUES('n1','2026-11-20','["cal-only"]',1);
        INSERT INTO register_maps(device_id,register,metric_key,scale,updated_at) VALUES('n1',0,'map-only',0.01,1)`); err != nil {
		t.Fatal(err)
	}
	add := func(key string) error {
		_, err := s.AddSensorType(ctx, key, "New", []string{"g"}, "g", 30, false)
		return err
	}
	for _, key := range []string{"trial", "config-only", "cal-only", "map-only"} {
		if err := add(key); !errors.Is(err, ErrTypeReserved) {
			t.Fatalf("reused %s: %v", key, err)
		}
	}
	if err := add("unused"); err != nil {
		t.Fatal(err)
	}
	if deleted, err := s.RemoveSensorType(ctx, "unused"); err != nil || !deleted {
		t.Fatal("cannot delete unused type", err)
	}
}
