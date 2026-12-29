package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"tanokami/internal/config"
	"tanokami/internal/store"
	"testing"
)

func TestProbeLifecycle(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "1")
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-admin")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", fmt.Sprintf(`{"soil-node-01":"%x","soil-node-02":"%x"}`, sha256.Sum256([]byte("node")), sha256.Sum256([]byte("other"))))
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "probes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	srv := New(db, nil)
	now := srv.now()
	srv.Now = func() int64 { return now }
	h := srv.Routes()
	const path = "/api/v1/devices/node-01/probe"
	const readings = "/api/v1/readings"
	call := func(method, url, key, body, header string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, url, bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Api-Key", key)
		r.Header.Set("X-Tanokami-Sensor-Config", "2")
		r.Header.Set(probeHeader, header)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %d: %s", url, w.Code, w.Body.String())
		}
		return w
	}
	admin := func(body string, status int) probeSession {
		t.Helper()
		var p probeSession
		err = json.Unmarshal(call("POST", path, "test-admin", body, "", status).Body.Bytes(), &p)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	seq := 0
	measure := func(header string) *httptest.ResponseRecorder {
		t.Helper()
		seq++
		return call("POST", readings, "node", fmt.Sprintf(`{"device_id":"soil-node-01","sequence":%d,"boot_id":"demo-01","soil_temperature_c":23}`, seq), header, 200)
	}
	count := func(table string) int {
		rows, e := db.QueryRows(ctx, "SELECT * FROM "+table)
		if e != nil {
			t.Fatal(e)
		}
		return len(rows)
	}
	const start = `{"action":"start","metric":"illuminance"}`
	call("POST", path, "node", start, "", 403)
	admin(`{"action":"start","metric":"unknown-key"}`, 422)
	admin(`{"action":"start","metric":"water-level","manual":{"metric":"water-level","method":"s16","address":0,"gain":1}}`, 422)
	p := admin(start, 200)
	if p.State != "waiting" || len(p.Choices) != 2 {
		t.Fatal(p)
	}
	admin(start, 409)
	confirm := fmt.Sprintf(`{"action":"confirm","id":"%s","choice":0}`, p.ID)
	admin(confirm, 409)
	first := measure("1")
	if cmd := first.Header().Get(probeHeader); cmd != p.ID+"|r~illuminance~lux~35~0~1~0|r~illuminance~lux~92~0~1~0" {
		t.Fatal(cmd)
	}
	report := fmt.Sprintf(`{"probe_id":"%s","values":[0,null]}`, p.ID)
	n, m := count("readings"), count("sensor_parts")
	call("POST", readings, "other", report, "result", 409)
	call("POST", readings, "test-admin", report, "result", 403)
	call("POST", readings, "node", report, "result", 200)
	call("POST", readings, "node", report, "result", 409)
	p = admin(`{"action":"status"}`, 200)
	if p.State != "ready" || p.Choices[0].Value == nil || *p.Choices[0].Value != 0 || p.Choices[1].Value != nil {
		t.Fatal(p)
	}
	if n != count("readings") || m != count("sensor_parts") {
		t.Fatal("preview created a measurement or installed a sensor")
	}
	admin(strings.Replace(confirm, "choice\":0", "choice\":1", 1), 409)
	admin(confirm, 200)
	admin(confirm, 409)
	manifest := measure("1").Header().Get("X-Tanokami-Sensor-Config")
	if !strings.Contains(manifest, "|r~illuminance~lux~35~0~1~0@") {
		t.Fatal(manifest)
	}
	call("POST", readings, "node", fmt.Sprintf(`{"device_id":"soil-node-01","model_config":"%s","sensor_values":{"illuminance":0}}`, manifest), "1", 200)
	call("PUT", "/api/v1/devices/node-01/models/bh1750", "test-admin", `{"slot":0,"params":[]}`, "", 409)
	call("DELETE", "/api/v1/devices/node-01/sensors/illuminance", "test-admin", "", "", 200)
	manual := `{"action":"start","metric":"water-level","manual":{"metric":"water-level","method":"s16","address":7,"register":12,"gain":0.1,"offset":-3}}`
	p = admin(manual, 200)
	if cmd := measure("1").Header().Get(probeHeader); cmd != p.ID+"|r~water-level~s16~7~12~0.1~-3" {
		t.Fatal(cmd)
	}
	call("POST", readings, "node", fmt.Sprintf(`{"probe_id":"%s","values":[1.75]}`, p.ID), "result", 200)
	if _, err = db.AddSensorPart(ctx, "soil-node-01", "water-temp", nil, nil, ""); err != nil {
		t.Fatal(err)
	}
	admin(fmt.Sprintf(`{"action":"confirm","id":"%s","choice":0}`, p.ID), 409)
	p = admin(manual, 200)
	admin(fmt.Sprintf(`{"action":"cancel","id":"%s"}`, p.ID), 200)
	if measure("1").Header().Get(probeHeader) != "" {
		t.Fatal("canceled preview sent")
	}
	p = admin(start, 200)
	now += 901000
	admin(fmt.Sprintf(`{"action":"status","id":"%s"}`, p.ID), 409)
	measure("")
	admin(start, 409)
}

func TestGroupedProbe(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "admin")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	const device = "soil-node-group"
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", fmt.Sprintf(`{"%s":"%x"}`, device, sha256.Sum256([]byte("node"))))
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "group.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	s := New(db, nil)
	now := s.now()
	s.Now = func() int64 { return now }
	h := s.Routes()
	const path = "/api/v1/devices/" + device + "/probe"
	const ingest = "/api/v1/readings"
	wide := true
	send := func(url, key, header, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", url, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Api-Key", key)
		r.Header.Set("X-Tanokami-Sensor-Config", "2")
		r.Header.Set(probeHeader, header)
		if wide {
			r.Header.Set("X-Tanokami-Probe-Limit", "16")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("want %d, got %d: %s", status, w.Code, w.Body.String())
		}
		return w
	}
	seq := 0
	firmware := "0.5.3"
	tick := func() *httptest.ResponseRecorder {
		seq++
		now += 300000
		return send(ingest, "node", "1", fmt.Sprintf(`{"device_id":"%s","boot_id":"live","sequence":%d,"sensor_ok":true,"firmware_version":"%s"}`, device, seq, firmware), 200)
	}
	admin := func(body string, status int) probeSession {
		t.Helper()
		var out probeSession
		if e := json.Unmarshal(send(path, "admin", "", body, status).Body.Bytes(), &out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	check := func() probeSession { return admin(`{"action":"status"}`, 200) }
	reply := func(id, values string, status int) {
		t.Helper()
		send(ingest, "node", "result", fmt.Sprintf(`{"probe_id":"%s","values":%s}`, id, values), status)
	}
	confirm := func(id, indices string, status int) *httptest.ResponseRecorder {
		t.Helper()
		return send(path, "admin", "", fmt.Sprintf(`{"action":"confirm","id":"%s","choices":%s}`, id, indices), status)
	}
	parts := func(count int) {
		t.Helper()
		rows, e := db.SensorPartsFor(ctx, device)
		if e != nil || len(rows) != count {
			t.Fatalf("parts=%v %v", rows, e)
		}
	}
	tick()
	// Start with a newly paired node, with no soil sensor assigned.
	initial, _ := db.SensorPartsFor(ctx, device)
	for _, r := range initial {
		if _, e := db.RemoveSensorPart(ctx, device, strVal(r, "sensor_type")); e != nil {
			t.Fatal(e)
		}
	}
	parts(0)
	const start = `{"action":"start","metric":"moist","group":true}`
	admin(`{"action":"start","metric":"illuminance","group":true}`, 422)
	cancel := func(id string) { admin(fmt.Sprintf(`{"action":"cancel","id":"%s"}`, id), 200) }
	remove := func(key string) {
		t.Helper()
		if removed, e := db.RemoveSensorPart(ctx, device, key); e != nil || !removed {
			t.Fatalf("remove %s: %v", key, e)
		}
	}
	salt := admin(`{"action":"start","metric":"salt","group":true}`, 200)
	if len(salt.Choices) != 16 || salt.Choices[7].Metric != "salt" {
		t.Fatal("explicit salinity probe")
	}
	cancel(salt.ID)
	// A single existing output belongs to its own endpoint only. Grouped
	// discovery must never treat it as installed on another sensor.
	if _, e := db.AddSensorPart(ctx, device, "moist", nil, nil, ""); e != nil {
		t.Fatal(e)
	}
	legacy := admin(start, 200)
	if len(legacy.Choices) != 7 || !legacy.Choices[0].Installed || legacy.Choices[0].Address != 2 {
		t.Fatalf("fixed soil probe returned %d outputs", len(legacy.Choices))
	}
	cancel(legacy.ID)
	remove("moist")
	const air = `{"action":"start","metric":"air-temp","group":true}`
	sht := admin(air, 200)
	tick()
	reply(sht.ID, "[null,null,22,44]", 200)
	confirm(sht.ID, "[2]", 200)
	sht = admin(air, 200)
	if len(sht.Choices) != 3 || sht.Choices[0].Installed || !sht.Choices[1].Installed || sht.Choices[1].Address != 0x45 {
		t.Fatal("temperature must only be installed at 0x45")
	}
	cancel(sht.ID)
	remove("air-temp")
	parts(0)
	p := admin(start, 200)
	cmd := tick().Header().Get(probeHeader)
	if !p.Group || len(p.Choices) != 14 || strings.Contains(cmd, "salt") || strings.Count(cmd, "|") != 14 || len(cmd) > 512 {
		t.Fatal(cmd)
	}
	confirm(p.ID, "[0]", 409)
	reply(p.ID, "[1]", 422)
	reply(p.ID, "[24.1,22.3,0,6,45,61,null,31,25,680,6.1,50,70,172]", 200)
	for _, v := range []string{"[]", "[0,0]", "[0,8]", "[6]", "[-1]", "[null]", "[14]"} {
		confirm(p.ID, v, 409)
	}
	admin(fmt.Sprintf(`{"action":"confirm","id":"%s","choice":0}`, p.ID), 409)
	parts(0)
	out := confirm(p.ID, "[0,2,3]", 200)
	var result struct {
		Parts []struct{ Metric, Config, Source string }
	}
	if json.Unmarshal(out.Body.Bytes(), &result) != nil || len(result.Parts) != 3 {
		t.Fatal(out.Body.String())
	}
	for _, part := range result.Parts {
		link, e := config.ParseReader(part.Config)
		if e != nil || link.Address != 2 || part.Source != "rs485:2" || part.Metric != link.Metric {
			t.Fatal(part)
		}
	}
	confirm(p.ID, "[1]", 409)
	parts(3)
	manifest := tick().Header().Get("X-Tanokami-Sensor-Config")
	tags, e := config.FrameModels(manifest)
	if e != nil || len(tags) != 3 || tags["moist"] == "" || tags["ec"] == "" || tags["ph"] == "" {
		t.Fatal(manifest)
	}
	// Older boards read three channels per cycle. No stale or replayed
	// result may populate the next round. Already installed parts stay put.
	wide = false
	p = admin(start, 200)
	if len(p.Choices) != 7 || !p.Choices[0].Installed || p.Choices[1].Installed {
		t.Fatal(p)
	}
	// A split trial can lose a single Modbus reply. Use spare space in
	// the last transmission to re-read EC, without an extra five minutes.
	for i, v := range []string{"[24.1,22.3,null]", "[6,45,61]", "[153,634]"} {
		msg := strings.Split(tick().Header().Get(probeHeader), "|")
		if len(msg) != []int{4, 4, 3}[i] || i == 2 && !strings.HasPrefix(msg[2], "r~ec~soil8~2~") {
			t.Fatal(msg)
		}
		if i > 0 {
			reply(p.ID, "[20,21,22]", 409)
		}
		reply(msg[0], v, 200)
		if i < 2 && check().State != "waiting" {
			t.Fatal("premature confirmation")
		}
	}
	q := check()
	if ec := q.Choices[2]; ec.Value == nil || *ec.Value != 634 || ec.Received != q.Choices[6].Received {
		t.Fatal("EC requires a fresh response")
	}
	if q.State != "ready" || q.Completed != 7 || q.Choices[0].Received >= q.Choices[6].Received {
		t.Fatal(q)
	}
	confirm(p.ID, "[0,1]", 409)
	confirm(p.ID, "[1,4,5,6]", 200)
	parts(7)
	next := tick().Header().Get("X-Tanokami-Sensor-Config")
	nowTags, e := config.FrameModels(next)
	if e != nil || len(nowTags) != 7 || nowTags["salt"] != "" || nowTags["ec"] != tags["ec"] {
		t.Fatal(next)
	}
	// Only one free slot. Two checked outputs must not partially commit.
	wide = true
	p = admin(`{"action":"start","metric":"air-temp","group":true}`, 200)
	if p.Free != 1 || len(p.Choices) != 4 {
		t.Fatal(p)
	}
	tick()
	reply(p.ID, "[19,68,null,null]", 200)
	confirm(p.ID, "[0,1]", 409)
	parts(7)
	// Exercise transaction rollback on a late capacity conflict too.
	snapshot, _ := db.Wiring(ctx, device)
	if _, e = db.SaveReaders(ctx, device, snapshot, []config.Reader{p.Choices[0].Reader, p.Choices[1].Reader}, true); e == nil {
		t.Fatal("capacity")
	}
	parts(7)
	if _, e = db.AddSensorPart(ctx, device, "water-temp", nil, nil, ""); e != nil {
		t.Fatal(e)
	}
	confirm(p.ID, "[0]", 409)
	parts(8)
	// A fresh reading from the updated board unlocks 16 slots. Mix
	// one soil meter, two SHT outputs and seven model profiles.
	remove("water-temp")
	firmware = legacyTarget
	tick()
	p = admin(air, 200)
	if p.Limit != 16 || p.Free != 9 {
		t.Fatal("expected nine free slots", p.Free)
	}
	tick()
	reply(p.ID, "[19,68,null,null]", 200)
	confirm(p.ID, "[0,1]", 200)
	for _, model := range []string{"bh1750", "scd41", "ltr390", "mlx90614", "sps30", "ezo-ph", "ezo-ec"} {
		if _, err := db.SetSensorModel(ctx, device, config.ModelSetup{ID: model}, false); err != nil {
			t.Fatal(model, err)
		}
	}
	parts(16)
	big := tick().Header().Get("X-Tanokami-Sensor-Config")
	if tags, err := config.FrameModels(big); err != nil || len(tags) != 16 || tags["air-rh"] == "" {
		t.Fatalf("16 channels %v", err)
	}
	extra := config.ModelSetup{ID: "ina219"}
	if _, err := db.SetSensorModel(ctx, device, extra, false); err == nil {
		t.Fatal("accepted seventeenth model")
	}
	if _, err := config.FrameModels(big + "|ina219,0"); err == nil {
		t.Fatal("accepted seventeenth token")
	}
	p = admin(start, 200)
	if p.Free != 0 || len(p.Choices) != 7 {
		t.Fatal("review at capacity")
	}
	cancel(p.ID)
	firmware = "0.5.3"
	if tick().Header().Get("X-Tanokami-Sensor-Config") != "" {
		t.Fatal("sent oversized configuration to old board")
	}
	parts(16)
	firmware = commonTarget
	if tick().Header().Get("X-Tanokami-Sensor-Config") != big {
		t.Fatal("lost assignments after upgrade")
	}
	remove("air-rh")
	if _, err := db.SetSensorModel(ctx, device, extra, false); err != nil {
		t.Fatal(err)
	}
	parts(16)
}
