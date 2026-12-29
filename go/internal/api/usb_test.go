package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"tanokami/internal/config"
	"tanokami/internal/store"
	"testing"
)

func TestUSBEnrollment(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-admin")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", "")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "usb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err = db.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	s := New(db, nil)
	h := s.Routes()
	for _, op := range []string{"begin", "detect", "start", "status", "update-info", "update-image",
		"radio-images", "radio-retry", "gateway-list", "gateway-pause", "gateway-image", "gateway-resume"} {
		if code, _ := doRequest(t, h, "POST", "/api/v1/usb/"+op, "{}", map[string]string{"X-Api-Key": "test-admin"}); code != 403 {
			t.Fatalf("remote %s: %d", op, code)
		}
	}
	crops, err := s.Settings.Crops(ctx)
	if err != nil || len(crops) == 0 {
		t.Fatal("crops")
	}
	s.usb.child = usbBoard{Identity: "old-port", Chip: "C3", Protocol: "RADIO-child", Common: true, Firmware: commonTarget}
	gateway := usbBoard{Identity: "new-port", Protocol: "RADIO-gateway"}
	radio := usbRequest{Transport: "lora", Bed: "test", Crop: crops[0].Crop, Models: []config.ModelSetup{{ID: "soil-kit"}}}
	if plan, e := s.usbPlanWithGateway(ctx, radio, gateway); e != nil || plan.Gateway != gateway || s.usb.gateway != (usbBoard{}) {
		t.Fatal("selected gateway leaked into the detection session", e)
	}
	gateway.Identity = s.usb.child.Identity
	if _, e := s.usbPlanWithGateway(ctx, radio, gateway); e == nil {
		t.Fatal("same port for gateway and child")
	}
	s.usb.child = usbBoard{Identity: "test", Chip: "C3"}
	s.usb.profiles = map[string]string{"paired": "saved"}
	req := usbRequest{Profile: "paired", Transport: "wifi", Bed: "窓辺", Crop: crops[0].Crop, Models: []config.ModelSetup{{ID: "soil-kit"}}}
	empty := req
	empty.Models = nil
	if _, e := s.usbPlan(ctx, empty); e == nil {
		t.Fatal("empty plan without preview intent")
	}
	empty.ProbeMetric = "air-temp"
	if preview, e := s.usbPlan(ctx, empty); e != nil || preview.Manifest != "v2|8" || len(preview.Parts) != 0 || preview.ProbeMetric != "air-temp" {
		t.Fatalf("preview plan: %v %v", preview, e)
	}
	empty.Models = req.Models
	if _, e := s.usbPlan(ctx, empty); e == nil {
		t.Fatal("mixed plan")
	}
	plan, err := s.usbPlan(ctx, req)
	if err != nil || len(plan.Parts) != 7 || plan.Parts["salt"] != "" {
		t.Fatalf("7 channels %v", err)
	}
	s.usb.child.Common = true
	if common, err := s.usbPlan(ctx, req); err != nil || !common.Child.Common || common.Manifest == "" {
		t.Fatal("common Wi-Fi configuration")
	}
	large := req
	large.Models = []config.ModelSetup{
		{ID: "bh1750"}, {ID: "sht3x"}, {ID: "scd41"}, {ID: "ltr390"}, {ID: "mlx90614"}, {ID: "sps30"},
		{ID: "mb7040-tank", Params: []float64{100, 50}}, {ID: "ezo-ph"}, {ID: "ezo-do"}, {ID: "ina219"},
		{ID: "reed375"}, {ID: "teros21"}, {ID: "so431", Slot: 1}, {ID: "sq110"}, {ID: "sp110", Slot: 1}, {ID: "sen0257", Slot: 2},
	}
	s.usb.child.Firmware = "0.8.1"
	if _, e := s.usbPlan(ctx, large); e == nil {
		t.Fatal("old board accepted 16 slots")
	}
	s.usb.child.Firmware = commonTarget
	if wide, e := s.usbPlan(ctx, large); e != nil || len(wide.Parts) <= 16 {
		t.Fatalf("16 slots should support multiple outputs: %v", e)
	}
	large.Models = append(large.Models, config.ModelSetup{ID: "ezo-ec"})
	if _, e := s.usbPlan(ctx, large); e == nil {
		t.Fatal("accepted 17 slots")
	}
	s.usb.gateway = usbBoard{Identity: "other", Chip: "C3"}
	req.Transport = "lora"
	if _, err = s.usbPlan(ctx, req); err == nil {
		t.Fatal("accepted LoRa with common Wi-Fi board")
	}
	req.Transport = "wifi"
	s.usb.child.Common = false
	req.Models = append(req.Models, req.Models[0])
	if _, err = s.usbPlan(ctx, req); err == nil {
		t.Fatal("duplicate model accepted")
	}
	path := filepath.Join(root, "device-hashes.json")
	old := fmt.Sprintf(`{"soil-node-01":"%x"}`, sha256.Sum256([]byte("existing")))
	if err = os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.bindUSB(root, plan, "fresh"); err != nil {
		t.Fatal(err)
	}
	if err = s.bindUSB(root, plan, "overwrite"); err == nil {
		t.Fatal("replaced active node")
	}
	data, _ := os.ReadFile(path)
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", string(data))
	if _, err = config.LoadAccessKeys(); err != nil {
		t.Fatal(err)
	}

	hdr := map[string]string{"X-Api-Key": "fresh"}
	for _, handler := range []http.Handler{h, New(db, nil).Routes()} {
		if code, _ := doRequest(t, handler, "POST", "/api/v1/readings", `{"device_id":"soil-node-01"}`, hdr); code != 403 {
			t.Fatalf("wrong device %d", code)
		}
	}
	if code, _ := doRequest(t, New(db, nil).Routes(), "POST", "/api/v1/readings", `{"device_id":"soil-node-01"}`, map[string]string{"X-Api-Key": "existing"}); code != 200 {
		t.Fatalf("old key %d", code)
	}
	s.usb.plan = plan
	s.usb.stage = "waiting"
	for _, ok := range []bool{false, true} {
		payload := map[string]any{"device_id": plan.ID, "model_config": plan.Manifest, "sensor_ok": ok}
		if ok {
			for long := range config.LongToShort {
				payload[long] = 0
			}
		}
		raw, _ := json.Marshal(payload)
		if code, res := doRequest(t, h, "POST", "/api/v1/readings", string(raw), hdr); code != 200 {
			t.Fatalf("code=%d %s", code, res)
		}
		rec := httptest.NewRecorder()
		s.usbStatus(rec, httptest.NewRequest("POST", "/", nil))
		var out struct {
			Stage  string
			Values map[string]float64
		}
		if err = json.Unmarshal(rec.Body.Bytes(), &out); err != nil || (ok && (out.Stage != "complete" || len(out.Values) != 7)) || (!ok && out.Stage != "sensor") {
			t.Fatalf("status %v %s", err, rec.Body.String())
		}
	}
}

func TestRegisteredUpdate(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "1")
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "update.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err = db.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	s := New(db, nil)
	const id = "soil-node-01"
	fp := fmt.Sprintf("%X", sha256.Sum256([]byte("test board")))
	keyFile := filepath.Join(root, "device-hashes.json")
	registry := fmt.Sprintf(`{"%s":"%x"}`, id, sha256.Sum256([]byte("test key")))
	if err = os.WriteFile(keyFile, []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", registry)
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-admin")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	s = New(db, nil)
	if code, _ := doRequest(t, s.Routes(), "POST", "/api/v1/readings", `{"device_id":"soil-node-01"}`, map[string]string{"X-Api-Key": "test key"}); code != 200 {
		t.Fatal(code)
	}
	req := usbRequest{Device: "node-01", Fingerprint: fp, Firmware: "0.5.0", BoardProfile: "C3-usb-4"}
	check := func(prepare bool, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		s.usbUpdate(w, httptest.NewRequest("POST", "/", nil), usbTools{Root: root}, req, prepare)
		if w.Code != want {
			t.Fatalf("want %d, got %d: %s", want, w.Code, w.Body.String())
		}
		if w.Code == 200 {
			var out map[string]string
			if json.Unmarshal(w.Body.Bytes(), &out) != nil || out["device"] != id || out["app"] != "" {
				t.Fatal("unexpected response")
			}
		}
	}
	check(false, 200)
	if !updateBoardOK(root, id, req) {
		t.Fatal("old USB build")
	}
	req.Device = id
	req.Firmware = "0.5.3"
	if !updateBoardOK(root, id, req) || config.ModelLimit(legacyTarget) != 16 || config.ModelLimit(commonTarget) != 16 {
		t.Fatal("previous USB image or new slot limits")
	}
	req.Common = true
	req.Firmware = "0.7.0"
	check(true, 409)
	if err = os.WriteFile(filepath.Join(root, "board-"+fp+".id"), []byte(id), 0600); err != nil {
		t.Fatal(err)
	}
	check(true, 200)
	req.Firmware = "0.7.1"
	check(true, 200)
	req.Firmware = "0.8.0"
	check(true, 200)
	req.Firmware = "0.8.1"
	check(true, 200)
	req.Firmware = "0.8.2"
	check(true, 200)
	if config.ModelLimit(req.Firmware) != 16 {
		t.Fatal("previous 16-slot firmware")
	}
	req.Firmware = commonTarget
	check(true, 200)
	req.Firmware = "0.8.5"
	check(true, 409)
	req.Firmware = "0.7.0"
	req.Fingerprint = fmt.Sprintf("%064x", 2)
	check(true, 409)
	req.Fingerprint = fp
	const pins = "21,20,4,6,7,3,10"
	if _, err = db.ReportPins(ctx, id, "C3-usb-4", pins, pins); err != nil {
		t.Fatal(err)
	}
	check(true, 200)
	req.BoardProfile = "S3-usb-4"
	check(true, 409)
	req.BoardProfile = "C3-usb-4"
	if _, err = db.ReportPins(ctx, id, "C3-usb-4", pins, "5,20,4,6,7,3,10"); err != nil {
		t.Fatal(err)
	}
	check(false, 409)
	if b, err := os.ReadFile(keyFile); err != nil || string(b) != registry {
		t.Fatal("key registry modified")
	}
}
