package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"tanokami/internal/weather"
	"testing"
	"time"
)

func TestWeatherAccess(t *testing.T) {
	t.Setenv("TANOKAMI_DATA_DIR", t.TempDir())
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-admin")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", "")
	t.Setenv("TANOKAMI_LEGACY_INGEST_UNTIL", "")
	s := New(nil, nil)
	h := s.authWithDesktop(s.RequestScope(s.Mux()), func(_, _ netip.AddrPort) bool { return true })
	for _, tc := range []struct {
		action, body, key, site string
		status                  int
	}{
		{"status", "{}", "", "same-origin", 200},
		{"current", "{}", "", "same-origin", 200},
		{"status", "{}", "test-admin", "same-origin", 403},
		{"forecast", "{}", "test-admin", "same-origin", 403},
		{"history", "{}", "test-admin", "same-origin", 403},
		{"preview", "{}", "test-admin", "same-origin", 403},
		{"status", "{}", "", "cross-site", 403},
		{"status", "{}", "", "", 401},
		{"status", strings.Repeat(" ", 4097), "", "same-origin", 413},
		{"status", "{}{}", "", "same-origin", 400},
		{"save", `{"url":"invalid"}`, "", "same-origin", 400},
		{"save", "{}", "", "same-origin", 422},
		{"other", "{}", "", "same-origin", 404},
	} {
		r := httptest.NewRequest("POST", "https://127.0.0.1:8443/api/v1/weather/"+tc.action, strings.NewReader(tc.body))
		r.RemoteAddr = "127.0.0.1:55000"
		if tc.site != "" {
			r.Header.Set("X-Tanokami-UI", "1")
			r.Header.Set("Sec-Fetch-Site", tc.site)
		}
		r.Header.Set("Origin", "https://127.0.0.1:8443")
		if tc.key != "" {
			r.Header.Set("X-Api-Key", tc.key)
		}
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8443}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s expected %d got %d", tc.action, tc.status, w.Code)
		}
	}
}

func TestWeatherChatOnce(t *testing.T) {
	t.Setenv("TANOKAMI_DATA_DIR", t.TempDir())
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	s, db := newEmptyServer(t)
	defer db.Close()
	if err := s.Store.InitSchema(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO devices(device_id,display_id,bed,active,interval_minutes,registered_at) VALUES ('soil-node-01','node-01','private-site',1,5,1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO readings(device_id,measured_at,received_at,soil_moisture_pct,soil_temperature_c) VALUES('soil-node-01',?,?,26,48.7)", s.now(), s.now()); err != nil {
		t.Fatal(err)
	}
	s.weather = weather.New(filepath.Join(t.TempDir(), "fixture.dpapi"), chatTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"current":{"time":%d,"temperature_2m":3,"relative_humidity_2m":72},"current_units":{"temperature_2m":"°C","relative_humidity_2m":"%%"}}`, time.Now().Unix())))}, nil
	}))
	calls := 0
	var content, language string
	s.LLM.HTTP.Transport = chatTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var body struct{ Messages []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Messages[1].Content != content {
			t.Fatal("preview changed")
		}
		if (language == "en") != strings.HasSuffix(body.Messages[0].Content, englishReply) {
			t.Fatal("weather reply language changed after consent")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"回答"}}]}`))}, nil
	})
	h := s.RequestScope(s.Mux())
	post := func(path, body string, desktop bool, status int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "https://127.0.0.1/api/v1/"+path, strings.NewReader(body))
		if path == "weather/preview" {
			r.Header.Set("X-Tanokami-Language", language)
		}
		if desktop {
			r = r.WithContext(context.WithValue(r.Context(), desktopGrant{}, true))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s status %d: %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	post("weather/save", `{"usage":"noncommercial","provider":"open-meteo","source":"browser","lat":36.25,"lon":139.87,"consent":true}`, true, 200)
	for _, env := range []string{"field", "indoor", "house", "unknown"} {
		language = "ja"
		if env == "indoor" {
			language = "en"
		}
		result := post("weather/preview", fmt.Sprintf(`{"version":1,"node":"node-01","metrics":["moist"],"analysis_days":30,"environment":"%s","periods":["current"],"weather_metrics":["temperature_c"],"consent":true,"question":"質問"}`, env), true, 200)
		var p weather.Preview
		if err := json.Unmarshal([]byte(result), &p); err != nil {
			t.Fatal(err)
		}
		content = p.Content
		if !strings.Contains(content, "指定30日間") || !strings.Contains(content, "土壌水分=26") || !strings.Contains(content, "気温℃ 3.0") {
			t.Fatal("missing selected data")
		}
		for _, private := range []string{"private-site", "36.25", "139.87", "48.7", "湿度%"} {
			if strings.Contains(content, private) {
				t.Fatal("unselected data")
			}
		}
		body := fmt.Sprintf(`{"weather_preview_id":"%s","weather_consent":true}`, p.ID)
		post("llm/chat", body, false, 403)
		post("llm/chat", strings.Replace(body, "true", "false", 1), true, 422)
		post("llm/chat", body, true, 200)
		post("llm/chat", body, true, 409)
	}
	if calls != 4 {
		t.Fatal(calls)
	}
}
