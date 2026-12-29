package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"tanokami/internal/store"
	"testing"
)

func TestPinSync(t *testing.T) {
	t.Setenv("TANOKAMI_SEED_DEMO", "1")
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-admin")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", fmt.Sprintf(`{"soil-node-01":"%x"}`, sha256.Sum256([]byte("node"))))
	db, err := store.Open(filepath.Join(t.TempDir(), "pins.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InitSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := New(db, nil).Routes()
	path := "/api/v1/devices/node-01/pins"
	call := func(method, url, key, body, header string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, url, bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Api-Key", key)
		if header != "" {
			r.Header.Set(pinHeader, header)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s: %d %s", url, w.Code, w.Body.String())
		}
		return w
	}
	read := func() map[string]any {
		w := call("GET", path, "", "", "", 200)
		var v map[string]any
		if json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatal(w.Body.String())
		}
		return v
	}
	initial := "21,20,4,6,7,3,10"
	target := "21,20,5,6,7,3,10"
	profile := "C3-usb-4"
	seq := 0
	post := func(a, b string) string {
		seq++
		body := fmt.Sprintf(`{"device_id":"soil-node-01","sequence":%d,"boot_id":"demo-01","soil_temperature_c":23}`, seq)
		return call("POST", "/api/v1/readings", "node", body, profile+";"+a+";"+b, 200).Header().Get(pinHeader)
	}
	post("21,20,4,6,7,3,18", initial)
	if read()["supported"] != false {
		t.Fatal("invalid profile accepted")
	}
	if post(initial, initial) != "" || read()["supported"] != true {
		t.Fatal("report not recognized")
	}
	body := func(pins string) string { return fmt.Sprintf(`{"profile":"C3-usb-4","revision":1,"pins":[%s]}`, pins) }
	call("PUT", path, "node", body(target), "", 403)
	for _, bad := range []string{"21,20,4,6,6,3,10", "21,20,18,6,7,3,10", "null,20,4,6,7,3,10", "1,2"} {
		call("PUT", path, "test-admin", body(bad), "", 422)
	}
	call("PUT", path, "test-admin", body(target), "", 200)
	call("PUT", path, "test-admin", body(initial), "", 409)
	h = New(db, nil).Routes()
	if post(initial, initial) != profile+";"+target {
		t.Fatal("desired config not sent")
	}
	if post(initial, target) != "" {
		t.Fatal("unnecessary resend")
	}
	v := read()
	if v["applied"].([]any)[2] != float64(4) || v["staged"].([]any)[2] != float64(5) {
		t.Fatal("premature activation")
	}
	post(target, target)
	if read()["applied"].([]any)[2] != float64(5) {
		t.Fatal("applied state")
	}
	profile = "S3-uart-16"
	if post("17,18,4,8,9,6,7", "17,18,4,8,9,6,7") != "" {
		t.Fatal("old pins applied across boards")
	}
	if read()["profile"] != profile {
		t.Fatal("new profile")
	}
}
func TestPinProfiles(t *testing.T) {
	for _, chip := range []string{"C3", "S3"} {
		for _, link := range []string{"usb", "uart"} {
			for _, mb := range []string{"4", "8", "16"} {
				profile := chip + "-" + link + "-" + mb
				allowed, pins := pinChoices(profile)
				board := usbBoard{Chip: chip, Profile: profile, Protocol: "BOARD"}
				if board.validCommon() != (chip != "C3" || mb != "16") {
					t.Fatal(profile)
				}
				if len(allowed) == 0 {
					continue
				}
				v := ""
				for i, p := range pins {
					if i > 0 {
						v += ","
					}
					v += fmt.Sprint(p)
				}
				if decodePins(allowed, v) == nil {
					t.Fatal(profile)
				}
				if link == "uart" && decodePins(allowed, "21,20,4,6,7,3,10") != nil {
					t.Fatal("USB bridge conflict")
				}
			}
		}
	}
}
