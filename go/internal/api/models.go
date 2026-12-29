package api

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/store"
)

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"models": config.ModelCatalog.Models, "config_version": 2, "probe_version": 1, "probe_groups": true, "max_models_per_device": config.ModelCatalog.MaxPerDevice})
}
func (s *Server) handleDeviceModel(w http.ResponseWriter, r *http.Request) {
	dev, err := s.resolveDevice(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を読み込めません", err)
		return
	}
	if dev == nil {
		s.writeDeviceNotFoundOrDeleted(w, r)
		return
	}
	setup := config.ModelSetup{ID: r.PathValue("model")}
	if _, ok := config.ModelsByID[setup.ID]; !ok {
		s.writeDetailString(w, 404, "カタログにない型番です。")
		return
	}
	remove := r.Method == http.MethodDelete
	if !remove {
		raw, err := readJSONBody(r)
		if err != nil {
			s.writeValidation(w, err)
			return
		}
		d, err := asDict(raw)
		if err != nil {
			s.writeValidation(w, err)
			return
		}
		n, ok := d["slot"].(int64)
		if !ok || n < 0 || n > 9 {
			s.writeDetailString(w, 422, "端子・アドレスを確認してください。")
			return
		}
		setup.Slot = int(n)
		values, ok := d["params"].([]any)
		if !ok || len(values) > 2 {
			s.writeDetailString(w, 422, "設定値を配列で指定してください。")
			return
		}
		problems := &errorList{}
		for _, v := range values {
			val := number(v, "params", problems)
			if val == nil {
				s.writeDetailString(w, 422, "設定値は数値で指定してください。")
				return
			}
			setup.Params = append(setup.Params, *val)
		}
		if err := setup.Validate(); err != nil {
			s.writeDetailString(w, 422, err.Error())
			return
		}
	}
	token, err := s.Store.SetSensorModel(r.Context(), strVal(dev, "device_id"), setup, remove)
	if err != nil {
		if errors.Is(err, store.ErrModelConflict) {
			s.writeDetailString(w, 409, err.Error())
			return
		}
		s.writeServerError(w, "型番設定を保存できません", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "model": setup.ID, "config": token})
}

func sensorConfigHeader(parts []store.Row, version string, managed bool) string {
	mask := 0
	soil := false
	tokens := map[string]bool{}
	legacy := []string{"v1"}
	for _, p := range parts {
		key, token := strVal(p, "sensor_type"), strVal(p, "model_config")
		id, _, _ := strings.Cut(token, ",")
		if token != "" {
			tokens[token] = true
		}
		switch key {
		case "moist", "temp", "ph", "ec", "n", "p", "k", "salt":
			soil = true
		case "illuminance", "air-temp", "air-rh":
			if token != "" && (version == "2" || (id != "bh1750" && id != "sht3x")) {
				continue
			}
			legacy = append(legacy, key)
			switch key {
			case "illuminance":
				mask |= 1
			case "air-temp":
				mask |= 2
			case "air-rh":
				mask |= 4
			}
		}
	}
	if !soil && (mask != 0 || len(tokens) > 0 || managed) {
		mask |= 8
		legacy = append(legacy, "no-soil")
	}
	if version == "1" {
		return strings.Join(legacy, ",")
	}
	items := []string{"v2", strconv.Itoa(mask)}
	ordered := make([]string, 0, len(tokens))
	for t := range tokens {
		ordered = append(ordered, t)
	}
	sort.Strings(ordered)
	return strings.Join(append(items, ordered...), "|")
}
