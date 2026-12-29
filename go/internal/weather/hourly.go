package weather

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

var japan = time.FixedZone("JST", 9*3600)
var capabilities = map[string]map[string]any{
	Open:     {"forecast_hours": 24, "history_days": 7, "hourly_rain": true, "local_ai": true, "cloud_ai": true},
	Regional: {"forecast_hours": 24, "history_days": 1, "hourly_rain": false, "local_ai": true, "cloud_ai": false},
}

type Hour struct {
	Values
	At          time.Time `json:"valid_at"`
	Start       time.Time `json:"start_at"`
	End         time.Time `json:"end_at"`
	Probability *float64  `json:"probability_pct"`
	Available   bool      `json:"available"`
}
type Series struct {
	Version         int64      `json:"version"`
	Provider        string     `json:"provider"`
	Kind            string     `json:"kind"`
	State           string     `json:"state"`
	ProbabilityKind string     `json:"probability_kind"`
	Issued          *time.Time `json:"issued_at"`
	Fetched         *time.Time `json:"fetched_at"`
	Expires         *time.Time `json:"expires_at"`
	Start           time.Time  `json:"start_at"`
	End             time.Time  `json:"end_at"`
	Points          []Hour     `json:"points"`
	Total           *float64   `json:"total_mm"`
	Count           int        `json:"count"`
	Reason          string     `json:"reason,omitempty"`
}
type seriesSlot struct {
	rows                   map[int64]Hour
	fetched, expires, next time.Time
	failures               int
	done                   chan struct{}
	cancel                 context.CancelFunc
}

func (c client) hourly(ctx context.Context, cfg config, future bool, hours int, now time.Time) (map[int64]Hour, error) {
	lat, lon := cfg.Place.coordinates()
	rows := map[int64]Hour{}
	add := func(unix int64, v Values, prob *float64) error {
		if unix <= 0 || unix%3600 != 0 {
			return invalidData()
		}
		if _, dup := rows[unix]; dup {
			return invalidData()
		}
		at := time.Unix(unix, 0).UTC()
		if !future {
			prob = nil
		}
		prob = inRange(prob, 0, 100)
		rows[unix] = Hour{v, at, at, at.Add(time.Hour), prob, v.Temp != nil || v.Humidity != nil || v.Wind != nil || v.Condition != nil || v.Rain != nil || prob != nil}
		return nil
	}
	if cfg.Provider == Regional {
		var result struct {
			Forecast struct {
				Forecastday []struct {
					Hour []struct {
						Time      int64    `json:"time_epoch"`
						Temp      *float64 `json:"temp_c"`
						Humidity  *float64
						Wind      *float64 `json:"wind_kph"`
						Condition struct{ Code *int }
						Day       *int     `json:"is_day"`
						Rain      *float64 `json:"chance_of_rain"`
					}
				}
			}
		}
		q := url.Values{"key": {cfg.Key}, "q": {lat + "," + lon}, "aqi": {"no"}, "alerts": {"no"}}
		path := "forecast"
		if future {
			q.Set("days", "3")
		} else {
			path = "history"
			q.Set("dt", now.In(japan).AddDate(0, 0, -1).Format(time.DateOnly))
		}
		if err := c.get(ctx, "https://api.weatherapi.com/v1/"+path+".json", q, &result); err != nil {
			return nil, err
		}
		for _, day := range result.Forecast.Forecastday {
			for _, x := range day.Hour {
				if x.Wind != nil {
					*x.Wind /= 3.6
				}
				// precip_mm does not specify whether the hour starts or ends at time_epoch.
				if err := add(x.Time, normalize(Regional, x.Condition.Code, x.Day, Values{Temp: x.Temp, Humidity: x.Humidity, Wind: x.Wind}), x.Rain); err != nil {
					return nil, err
				}
			}
		}
	} else if cfg.Provider == Open {
		var result struct {
			Units  map[string]string `json:"hourly_units"`
			Hourly struct {
				Time     []int64
				Code     []*int     `json:"weather_code"`
				Day      []*int     `json:"is_day"`
				Temp     []*float64 `json:"temperature_2m"`
				Wind     []*float64 `json:"wind_speed_10m"`
				Humidity []*float64 `json:"relative_humidity_2m"`
				Rain     []*float64 `json:"precipitation"`
				Prob     []*float64 `json:"precipitation_probability"`
			}
		}
		fields := "weather_code,is_day,temperature_2m,relative_humidity_2m,wind_speed_10m,precipitation"
		q := url.Values{"latitude": {lat}, "longitude": {lon}, "timezone": {"GMT"}, "timeformat": {"unixtime"}, "temperature_unit": {"celsius"}, "precipitation_unit": {"mm"}, "wind_speed_unit": {"ms"}}
		if future {
			fields += ",precipitation_probability"
			q.Set("forecast_hours", "27")
		} else {
			q.Set("past_hours", strconv.Itoa(hours))
			q.Set("forecast_hours", "1")
		}
		q.Set("hourly", fields)
		if err := c.get(ctx, "https://api.open-meteo.com/v1/forecast", q, &result); err != nil {
			return nil, err
		}
		h, u := result.Hourly, result.Units
		n := len(h.Time)
		for _, size := range []int{len(h.Temp), len(h.Wind), len(h.Humidity), len(h.Code), len(h.Day), len(h.Rain), len(h.Prob)} {
			if size != 0 && size != n {
				return nil, invalidData()
			}
		}
		for i, at := range h.Time {
			var v Values
			var prob *float64
			if len(h.Temp) > 0 && u["temperature_2m"] == "°C" {
				v.Temp = h.Temp[i]
			}
			if len(h.Wind) > 0 && u["wind_speed_10m"] == "m/s" {
				v.Wind = h.Wind[i]
			}
			if len(h.Humidity) > 0 && u["relative_humidity_2m"] == "%" {
				v.Humidity = h.Humidity[i]
			}
			var code, day *int
			if len(h.Day) > 0 {
				day = h.Day[i]
			}
			if len(h.Code) > 0 {
				code = h.Code[i]
			}
			// Hourly precipitation is a preceding-hour sum. Never shift instantaneous values.
			if i+1 < n && h.Time[i+1] == at+3600 {
				if len(h.Rain) > 0 && u["precipitation"] == "mm" {
					interval := 3600
					v.Rain = h.Rain[i+1]
					v.Interval = &interval
				}
				if len(h.Prob) > 0 && u["precipitation_probability"] == "%" {
					prob = h.Prob[i+1]
				}
			}
			if err := add(at, normalize(Open, code, day, v), prob); err != nil {
				return nil, err
			}
		}
	}
	if len(rows) == 0 {
		return nil, invalidData()
	}
	return rows, nil
}
func invalidData() error { return &remoteError{} }

func window(now time.Time, future bool, hours int) time.Time {
	if future {
		return now.UTC().Truncate(time.Hour).Add(time.Hour)
	}
	return now.UTC().Truncate(time.Hour).Add(-time.Duration(hours) * time.Hour)
}

func (s *Service) view(slot *seriesSlot, future bool, hours int) Series {
	now, c := s.now(), s.cfg
	start := window(now, future, hours)
	d := Series{Version: c.Version, Provider: c.Provider, State: "unavailable", Start: start, End: start.Add(time.Duration(hours) * time.Hour), Kind: "past_model"}
	if future {
		d.Kind = "forecast"
		d.ProbabilityKind = "precipitation"
		if c.Provider == Regional {
			d.ProbabilityKind = "rain"
		}
	} else if c.Provider == Regional {
		d.Kind = "regional_history"
	}
	if slot == nil || !slot.expires.After(now) {
		return d
	}
	fetched, expires := slot.fetched, slot.expires
	d.Fetched = &fetched
	d.Expires = &expires
	total := 0.0
	complete := true
	for at := start; at.Before(d.End); at = at.Add(time.Hour) {
		row := slot.rows[at.Unix()]
		if !row.Available || (!future && (c.Since.IsZero() || at.Before(c.Since))) {
			row = Hour{Start: at, At: at, End: at.Add(time.Hour)}
		} else {
			d.Count++
		}
		if row.Rain == nil {
			complete = false
		} else {
			total += *row.Rain
		}
		d.Points = append(d.Points, row)
	}
	if complete {
		d.Total = &total
	}
	if d.Count > 0 {
		d.State = "fresh"
	}
	if d.Count < hours {
		if d.Count > 0 {
			d.State = "partial"
		}
		d.Reason = "取得できない時間帯があります。"
		if !future && start.Before(c.Since) {
			d.Reason = "登録した設置日以降を表示しています。"
		} else if !future && c.Provider == Regional {
			d.Reason = "前日分のうち表示期間に含まれる時間だけを取得します。"
		}
	}
	if slot.failures > 0 || future && now.Sub(fetched) > time.Hour {
		d.State = "stale"
		d.Reason = "前回取得したデータです。"
	}
	return d
}

// timeline enters and leaves with mu held. No receiver lock spans a provider call.
func (s *Service) timeline(ctx context.Context, action string, r Request) (any, *Problem) {
	future := action == "forecast"
	c := s.cfg
	if c.Version != r.Version || s.editing {
		return nil, conflict
	}
	if !r.Consent || future && r.Hours != 24 || !future && r.Period != "24h" && r.Period != "7d" {
		return nil, invalid
	}
	if c.Paused || c.Provider == "" || future && !c.Forecast || !future && !c.History {
		return nil, &Problem{403, "設定で天気の表示範囲を確認してください。"}
	}
	if s.blocked {
		return nil, &Problem{422, "天気APIのキーと利用枠を確認してください。"}
	}
	hours := 24
	if !future && r.Period == "7d" {
		hours = 168
	}
	key := action
	if !future {
		key += r.Period
	}
	if s.series == nil {
		s.series = make(map[string]*seriesSlot)
	}
	slot := s.series[key]
	if slot == nil {
		slot = &seriesSlot{}
		s.series[key] = slot
	}
	now := s.now()
	if done := slot.done; done != nil {
		s.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
		}
		s.mu.Lock()
		if slot != s.series[key] {
			return nil, conflict
		}
		return s.view(slot, future, hours), nil
	}
	if now.Before(slot.next) {
		return s.view(slot, future, hours), nil
	}
	if !future && (len(recent(s.calls, now.Add(-time.Minute))) >= 8 || len(recent(s.calls, now.Add(-24*time.Hour))) >= 480) || !s.allow(c.Provider, false) {
		if slot.expires.After(now) {
			slot.failures++
			return s.view(slot, future, hours), nil
		}
		return nil, limited
	}
	call, cancel := context.WithCancel(ctx)
	slot.cancel = cancel
	slot.done = make(chan struct{})
	s.mu.Unlock()
	rows, err := s.client.hourly(call, c, future, hours, now)
	s.mu.Lock()
	cancel()
	close(slot.done)
	slot.done = nil
	slot.cancel = nil
	if s.series[key] != slot || s.editing || ctx.Err() != nil {
		return nil, conflict
	}
	now = s.now().UTC()
	if err != nil {
		p := s.problem(c.Provider, err)
		if p.Status == 422 {
			s.blocked = true
			return nil, p
		}
		slot.next = now.Add([]time.Duration{1, 5, 15, 30}[min(slot.failures, 3)] * time.Minute)
		slot.failures++
		if slot.expires.After(now) {
			return s.view(slot, future, hours), nil
		}
		return nil, p
	}
	slot.rows = rows
	slot.fetched = now
	slot.failures = 0
	slot.next = now.Truncate(time.Hour).Add(time.Hour)
	slot.expires = now.Add(6 * time.Hour)
	if future {
		slot.next = now.Add(time.Hour)
		slot.expires = now.Add(3 * time.Hour)
	}
	s.scheduleExpiry()
	return s.view(slot, future, hours), nil
}

// Physically release expired responses even when no browser remains open.
func (s *Service) scheduleExpiry() {
	if s.expiry != nil {
		s.expiry.Stop()
	}
	now := s.now()
	var next time.Time
	consider := func(t time.Time) bool {
		if !t.After(now) {
			return false
		}
		if next.IsZero() || t.Before(next) {
			next = t
		}
		return true
	}
	if s.cache != nil && !consider(s.cache.Fetched.Add(time.Hour)) {
		s.cache = nil
	}
	for _, slot := range s.series {
		if slot.rows != nil && !consider(slot.expires) {
			slot.rows = nil
		}
	}
	for id, p := range s.previews {
		if !consider(p.Expires) {
			delete(s.previews, id)
		}
	}
	if !next.IsZero() {
		s.expiry = time.AfterFunc(next.Sub(now), func() { s.mu.Lock(); defer s.mu.Unlock(); s.scheduleExpiry() })
	}
}
