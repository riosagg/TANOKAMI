package api

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
)

const pinHeader = "X-Tanokami-Pins"

// Order: RS485 TX, RX, DE/RE, I2C SDA, SCL, 1-Wire/SDI-12, pulse/contact.
// Mirrors the firmware's independent allowlist in sensor_pins.h.
func pinChoices(profile string) (allowed, defaults []int) {
	switch profile {
	case "C3-usb-4", "C3-usb-8":
		return []int{0, 1, 3, 4, 5, 6, 7, 10, 20, 21}, []int{21, 20, 4, 6, 7, 3, 10}
	case "C3-uart-4", "C3-uart-8":
		return []int{0, 1, 3, 4, 5, 6, 7, 10}, []int{0, 1, 4, 6, 7, 3, 10}
	case "S3-usb-4", "S3-usb-8", "S3-usb-16", "S3-uart-4", "S3-uart-8", "S3-uart-16":
		return []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 21, 39, 40, 41, 42}, []int{17, 18, 4, 8, 9, 6, 7}
	}
	return nil, nil
}
func decodePins(allowed []int, wire string) []int {
	if len(wire) > 20 {
		return nil
	}
	fields := strings.Split(wire, ",")
	if len(fields) != 7 {
		return nil
	}
	var pins []int
	for _, s := range fields {
		p, err := strconv.Atoi(s)
		if err != nil || strconv.Itoa(p) != s || !slices.Contains(allowed, p) || slices.Contains(pins, p) {
			return nil
		}
		pins = append(pins, p)
	}
	return pins
}

// A key scoped to this device is required to report hardware capabilities.
// Ignoring an invalid extension must never turn a saved measurement into an error.
func (s *Server) syncPins(w http.ResponseWriter, r *http.Request, id string) {
	wire := r.Header.Get(pinHeader)
	owner, _ := r.Context().Value(deviceKeyScope{}).(string)
	if wire == "" || owner != id || len(wire) > 60 {
		return
	}
	fields := strings.Split(wire, ";")
	if len(fields) != 3 {
		return
	}
	allowed, _ := pinChoices(fields[0])
	if decodePins(allowed, fields[1]) == nil || decodePins(allowed, fields[2]) == nil {
		return
	}
	desired, err := s.Store.ReportPins(r.Context(), id, fields[0], fields[1], fields[2])
	if err == nil && desired != fields[2] && decodePins(allowed, desired) != nil {
		w.Header().Set(pinHeader, fields[0]+";"+desired)
	}
}
func (s *Server) handlePins(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	dev, err := s.resolveDevice(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を読み込めません", err)
		return
	}
	if dev == nil {
		s.writeDeviceNotFoundOrDeleted(w, r)
		return
	}
	id := strVal(dev, "device_id")
	rows, err := s.Store.QueryRows(r.Context(), "SELECT * FROM device_pins WHERE device_id=?", id)
	if err != nil {
		s.writeServerError(w, "ピン設定を取得できません", err)
		return
	}
	if len(rows) == 0 {
		if r.Method == http.MethodPut {
			s.writeDetailString(w, 409, "対応する子機からの受信を確認してください。")
			return
		}
		writeJSON(w, 200, map[string]bool{"supported": false})
		return
	}
	row := rows[0]
	profile := strVal(row, "profile")
	allowed, defaults := pinChoices(profile)
	if r.Method == http.MethodPut {
		if os.Getenv("TANOKAMI_ADMIN_KEY") == "" {
			s.writeDetailString(w, 403, "管理認証を設定してください。")
			return
		}
		var req struct {
			Profile  string
			Revision int64
			Pins     []*int
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || len(req.Pins) != 7 {
			s.writeDetailString(w, 422, "7つの接続先を指定してください。")
			return
		}
		var fields []string
		for _, p := range req.Pins {
			if p != nil {
				fields = append(fields, strconv.Itoa(*p))
			}
		}
		value := strings.Join(fields, ",")
		if req.Profile != profile {
			s.writeDetailString(w, 409, "基板の情報が変わりました。開き直してください。")
			return
		}
		if decodePins(allowed, value) == nil {
			s.writeDetailString(w, 422, "使用できないGPIOか、重複したGPIOがあります。")
			return
		}
		ok, err := s.Store.SetPins(r.Context(), id, profile, value, req.Revision)
		if err != nil {
			s.writeServerError(w, "ピン設定を保存できません", err)
			return
		}
		if !ok {
			s.writeDetailString(w, 409, "設定が更新されました。開き直してください。")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	writeJSON(w, 200, map[string]any{"supported": true, "profile": profile, "revision": row["revision"],
		"allowed": allowed, "defaults": defaults, "desired": decodePins(allowed, strVal(row, "desired")),
		"applied": decodePins(allowed, strVal(row, "applied")), "staged": decodePins(allowed, strVal(row, "staged"))})
}
