package weather

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type roundTrip func(*http.Request) *http.Response

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

const openFixture = `{"current_units":{"temperature_2m":"°C","relative_humidity_2m":"%","wind_speed_10m":"m/s","precipitation":"mm","interval":"seconds"},"current":{"time":1800000000,"interval":900,"temperature_2m":0,"relative_humidity_2m":null,"wind_speed_10m":1,"precipitation":0,"weather_code":2,"is_day":1}}`
const regionalFixture = `{"current":{"last_updated_epoch":1800000000,"temp_c":8,"humidity":45,"wind_kph":3.6,"condition":{"code":1003},"is_day":0,"precip_mm":1}}`

func clock() time.Time { return time.Unix(1800000000, 0) }
func invoke(t *testing.T, s *Service, action string, r Request) map[string]any {
	t.Helper()
	result, err := s.Do(context.Background(), action, r)
	if err != nil {
		t.Fatal(action, err)
	}
	data, _ := json.Marshal(result)
	if strings.Contains(string(data), "test-only-key") || strings.Contains(string(data), "36.24") {
		t.Fatal("private setting in response")
	}
	return result.(map[string]any)
}
func TestWeatherSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "weather.dpapi")
	var calls int
	code := 403
	transport := roundTrip(func(r *http.Request) *http.Response {
		calls++
		q := r.URL.Query()
		switch r.URL.Host {
		case "geocoding-api.open-meteo.com":
			if q.Get("name") != "松本" || q.Has("key") {
				t.Fatal("search query")
			}
			return response(200, `{"results":[{"name":"松本市","admin1":"長野県","country_code":"JP","latitude":36.2431,"longitude":137.971},{"name":"other","country_code":"US","latitude":1,"longitude":1}]}`)
		case "api.open-meteo.com":
			if q.Get("latitude") != "36.24" || q.Has("key") {
				t.Fatal("open request")
			}
			return response(200, openFixture)
		case "api.weatherapi.com":
			if q.Get("key") != "test-only-key" || q.Get("q") != "36.24,137.97" {
				t.Fatal("regional request")
			}
			return response(code, regionalFixture)
		}
		t.Fatal("unexpected provider")
		return nil
	})
	newService := func() *Service { s := New(path, transport); s.now = clock; return s }
	s := newService()
	bad := Request{Provider: Open, Usage: "commercial", Consent: true, Name: "松本"}
	for _, r := range []Request{bad, {Provider: Open, Usage: "noncommercial", Name: "松本"}, {Provider: Open, Usage: "noncommercial", Name: "松本", Consent: true, Key: "test-only-key"}} {
		if _, e := s.Do(t.Context(), "search", r); e != invalid {
			t.Fatal(e)
		}
	}
	if invoke(t, s, "current", Request{})["state"] != "off" || calls != 0 {
		t.Fatal("unexpected contact")
	}
	r := Request{Provider: Open, Usage: "noncommercial", Name: "松本", Consent: true}
	items := invoke(t, s, "search", r)["choices"].([]candidate)
	if len(items) != 1 || items[0].Label != "長野県 松本市" {
		t.Fatal("city")
	}
	r.Name = ""
	r.Source = "city"
	r.Candidate = items[0].ID
	v := invoke(t, s, "save", r)["current"].(map[string]any)["values"].(Values)
	if *v.Temp != 0 || *v.Rain != 0 || *v.Interval != 900 || v.Humidity != nil || *v.Condition != "partly_cloudy" {
		t.Fatal("normalization")
	}
	if _, e := s.Do(t.Context(), "save", r); e != conflict {
		t.Fatal("stale version")
	}
	invoke(t, s, "current", Request{})
	if calls != 2 {
		t.Fatal("cache")
	}
	change := Request{Version: 1, Provider: Regional, Usage: "commercial", Source: "saved", Consent: true, Key: "test-only-key"}
	if _, e := s.Do(t.Context(), "save", change); e == nil || e.Status != 422 {
		t.Fatal("expected key rejection")
	}
	s = newService()
	if invoke(t, s, "current", Request{})["paused"] != true || calls != 3 {
		t.Fatal("old provider resumed")
	}
	code = 200
	v = invoke(t, s, "save", change)["current"].(map[string]any)["values"].(Values)
	if *v.Wind != 1 || *v.Condition != "partly_cloudy" || *v.Day || v.Rain != nil || v.Interval != nil {
		t.Fatal("unit or period")
	}
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), "test-only-key") || strings.Contains(string(raw), "松本") {
		t.Fatal("storage")
	}
	s = newService()
	if invoke(t, s, "status", Request{})["has_key"] != true {
		t.Fatal("missing key")
	}
	change.Key = ""
	change.Reuse = true
	change.Version = 2
	invoke(t, s, "save", change)
	invoke(t, s, "disable", Request{Version: 3})
	s = newService()
	if invoke(t, s, "status", Request{})["has_key"] != false || invoke(t, s, "current", Request{})["state"] != "off" || calls != 5 {
		t.Fatal("disable")
	}
}

func TestWeatherFreshness(t *testing.T) {
	calls := 0
	s := New("", roundTrip(func(*http.Request) *http.Response {
		calls++
		if calls == 1 {
			return response(200, openFixture)
		}
		r := response(429, "")
		r.Header.Set("Retry-After", "3600")
		return r
	}))
	now := clock()
	s.now = func() time.Time { return now }
	s.loaded = true
	s.cfg = config{Provider: Open}
	get := func(after time.Duration) map[string]any {
		now = clock().Add(after)
		return invoke(t, s, "current", Request{})
	}
	if get(0)["state"] != "fresh" || get(14 * time.Minute)["state"] != "fresh" || calls != 1 {
		t.Fatal("cache")
	}
	if get(15 * time.Minute)["state"] != "stale" || get(time.Hour)["values"] == nil || get(time.Hour + time.Second)["values"] != nil || calls != 2 {
		t.Fatal("retry or expiry")
	}
	s.failures = 0
	if get(30 * time.Minute)["state"] != "fresh" || get(30*time.Minute + time.Second)["state"] != "stale" {
		t.Fatal("boundary")
	}
}
func TestWeatherConcurrent(t *testing.T) {
	var calls atomic.Int32
	start := make(chan struct{})
	s := New(filepath.Join(t.TempDir(), "weather.dpapi"), roundTrip(func(r *http.Request) *http.Response {
		if calls.Add(1) == 1 {
			close(start)
		}
		<-r.Context().Done()
		return response(200, openFixture)
	}))
	s.loaded = true
	s.cfg = config{Provider: Open}
	s.now = clock
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			result, problem := s.Do(t.Context(), "current", Request{})
			if problem != nil || result.(map[string]any)["values"] != nil {
				t.Error("obsolete response")
			}
		})
	}
	<-start
	invoke(t, s, "disable", Request{})
	wg.Wait()
	if calls.Load() != 1 || s.cache != nil {
		t.Fatal("unexpected cache or requests")
	}
}
func TestWeatherUnitsAndTime(t *testing.T) {
	for _, test := range []struct {
		body  string
		valid bool
	}{
		{strings.Replace(openFixture, "1800000000", "1800000301", 1), false},
		{strings.Replace(openFixture, "1800000000", "1799996399", 1), false},
		{strings.NewReplacer("m/s", "km/h", "900", "0", "code\":2", "code\":999").Replace(openFixture), true},
		{strings.Repeat(" ", 256<<10) + openFixture, false},
	} {
		s := New("", roundTrip(func(*http.Request) *http.Response { return response(200, test.body) }))
		sample, err := s.client.current(t.Context(), config{Provider: Open}, clock)
		if (err == nil) != test.valid || sample.Values.Wind != nil || sample.Values.Condition != nil || sample.Values.Rain != nil {
			t.Fatal("invalid sample")
		}
	}
}
