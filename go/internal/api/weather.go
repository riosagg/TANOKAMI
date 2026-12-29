package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"

	"tanokami/internal/config"
	"tanokami/internal/weather"
)

func newWeatherService() *weather.Service {
	// This transport must not forward location or credentials to a proxy.
	return weather.New(filepath.Join(config.DataDir(), "weather.dpapi"), &http.Transport{DialContext: dialDocument})
}

func (s *Server) handleWeather(w http.ResponseWriter, r *http.Request) {
	if r.Context().Value(desktopGrant{}) != true {
		s.writeDetailString(w, 403, "受信機を設定したWindowsユーザーで、このPCから開いてください。")
		return
	}
	maxBody := int64(4096)
	if r.PathValue("action") == "preview" {
		maxBody = 2 << 20
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if int64(len(data)) > maxBody {
		s.writeDetailString(w, 413, "設定が大きすぎます。")
		return
	}
	var req *weather.Request
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err != nil || r.URL.RawQuery != "" || d.Decode(&req) != nil || req == nil || (len(req.Consultation) > 0 && r.PathValue("action") != "preview") || d.Decode(new(any)) != io.EOF {
		s.writeDetailString(w, 400, "天気の設定内容を確認してください。")
		return
	}
	switch r.PathValue("action") {
	case "preview":
		s.dataGate.RLock()
		defer s.dataGate.RUnlock()
		s.weatherPreview(w, r, *req)
		return
	case "discard":
		s.weather.Discard(req.PreviewID)
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	value, problem := s.weather.Do(r.Context(), r.PathValue("action"), *req)
	if problem == nil && r.PathValue("action") == "status" && s.Store != nil {
		if t, ok := weatherTarget(s.loadLLMSettings(r.Context())); ok {
			value.(map[string]any)["target"] = t
		}
	}
	if problem != nil {
		s.writeDetailString(w, problem.Status, problem.Detail)
		return
	}
	writeJSON(w, 200, value)
}
