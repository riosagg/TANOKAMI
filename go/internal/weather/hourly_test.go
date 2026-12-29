package weather

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func hourlyFixture(start time.Time, n int, missing bool) string {
	times := []int64{}
	rain := []any{}
	temps := []int{}
	prob := []int{}
	for i := 0; i <= n; i++ {
		times = append(times, start.Add(time.Duration(i)*time.Hour).Unix())
		temps = append(temps, 10+i%4)
		prob = append(prob, i%100)
		if i == 4 && missing {
			rain = append(rain, nil)
		} else {
			rain = append(rain, i%3)
		}
	}
	b, _ := json.Marshal(map[string]any{"hourly_units": map[string]string{"precipitation": "mm", "temperature_2m": "°C", "precipitation_probability": "%"},
		"hourly": map[string]any{"temperature_2m": temps, "time": times, "precipitation": rain, "precipitation_probability": prob}})
	return string(b)
}

type fixtureTransport func(*http.Request) *http.Response

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
func TestWeatherForecastWindows(t *testing.T) {
	now := time.Date(2026, 1, 31, 23, 50, 0, 0, japan)
	start := time.Date(2026, 2, 1, 0, 0, 0, 0, japan)
	var calls atomic.Int64
	s := New("", fixtureTransport(func(r *http.Request) *http.Response {
		calls.Add(1)
		if r.URL.Query().Get("forecast_hours") != "27" || r.URL.Query().Has("key") {
			t.Error("provider parameters")
		}
		return responseHourly(hourlyFixture(start, 24, false))
	}))
	s.now = func() time.Time { return now }
	s.loaded = true
	s.cfg = config{Provider: Open, Version: 1, Forecast: true}
	req := Request{Hours: 24, Version: 1, Consent: true}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			got, p := s.Do(t.Context(), "forecast", req)
			if p != nil {
				t.Error(p)
				return
			}
			d := got.(Series)
			if d.Count != 24 || !d.Start.Equal(start) || *d.Total != 24 || *d.Points[0].Rain != 1 || *d.Points[0].Probability != 1 || *d.Points[0].Temp != 10 || d.Issued != nil {
				t.Error("incorrect alignment")
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal("coalescing")
	}
	req.Consent = false
	if _, e := s.Do(t.Context(), "forecast", req); e != invalid {
		t.Fatal("without consent")
	}
	now = now.Add(4 * time.Hour)
	s.mu.Lock()
	s.scheduleExpiry()
	s.mu.Unlock()
	if s.series["forecast"].rows != nil {
		t.Fatal("expired data retained")
	}
}
func responseHourly(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
}
func TestWeatherHistoryAndPreview(t *testing.T) {
	now := time.Date(2026, 1, 31, 11, 45, 0, 0, japan)
	start := now.Truncate(time.Hour).Add(-24 * time.Hour)
	s := New("", fixtureTransport(func(r *http.Request) *http.Response {
		return responseHourly(hourlyFixture(start, 24, true))
	}))
	s.now = func() time.Time { return now }
	s.loaded = true
	s.cfg = config{Provider: Open, History: true, Since: start.Add(-time.Hour)}
	req := Request{Period: "7d", Consent: true}
	got, e := s.Do(t.Context(), "history", req)
	if e != nil {
		t.Fatal(e)
	}
	d := got.(Series)
	if d.State != "partial" || d.Total != nil || d.Count != 24 || len(d.Points) != 168 || d.Points[147].Rain != nil || d.Points[147].Probability != nil {
		t.Fatal("missing/coverage")
	}
	req.Selection = Selection{Environment: "field", Items: []string{"temperature_c"}, Periods: []string{"7d"}, Question: "いつ？"}
	target := Target{Model: "test", Local: true}
	makePreview := func() Preview {
		p, e := s.CreatePreview(req, target, "sys", "測定")
		if e != nil || strings.Contains(p.Content, "降水量") {
			t.Fatal(e)
		}
		return p
	}
	p := makePreview()
	if _, ok := s.Consume(p.ID, Target{}); ok {
		t.Fatal("destination changed")
	}
	p = makePreview()
	if _, ok := s.Consume(p.ID, target); !ok {
		t.Fatal("not usable")
	}
	if _, ok := s.Consume(p.ID, target); ok {
		t.Fatal("second use")
	}
	p = makePreview()
	now = now.Add(6 * time.Minute)
	if _, ok := s.Consume(p.ID, target); ok {
		t.Fatal("expired preview")
	}
}
func TestWeatherRegionalForecast(t *testing.T) {
	now := time.Date(2026, 1, 31, 11, 45, 0, 0, japan)
	s := New("", fixtureTransport(func(r *http.Request) *http.Response {
		if r.URL.Path != "/v1/forecast.json" || r.URL.Query().Get("key") != "fixture" {
			t.Error("request")
		}
		return responseHourly(fmt.Sprintf(`{"forecast":{"forecastday":[{"hour":[{"time_epoch":%d,"wind_kph":3.6,"precip_mm":2,"chance_of_rain":0}]}]}}`, window(now, true, 24).Unix()))
	}))
	s.now = func() time.Time { return now }
	s.loaded = true
	s.cfg = config{Provider: Regional, Forecast: true, Key: "fixture"}
	got, err := s.Do(t.Context(), "forecast", Request{Consent: true, Hours: 24})
	if err != nil {
		t.Fatal(err)
	}
	d := got.(Series)
	if d.ProbabilityKind != "rain" || d.Points[0].Rain != nil || *d.Points[0].Wind != 1 || *d.Points[0].Probability != 0 {
		t.Fatal("regional units")
	}
}
