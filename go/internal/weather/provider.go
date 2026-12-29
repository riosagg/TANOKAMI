// Package weather keeps regional weather separate from node measurements.
package weather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const Open = "open-meteo"
const Regional = "weatherapi"

type Provider struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Commercial bool   `json:"commercial"`
	NeedsKey   bool   `json:"needs_key"`
	Kind       string `json:"kind"`
	TimeKind   string `json:"time_kind"`
}

var providers = []Provider{
	{Open, "Open-Meteo", false, false, "model", "valid"},
	{Regional, "WeatherAPI.com", true, true, "regional", "updated"},
}

type Values struct {
	Condition *string  `json:"condition"`
	Day       *bool    `json:"is_day"`
	Temp      *float64 `json:"temperature_c"`
	Humidity  *float64 `json:"humidity_pct"`
	Wind      *float64 `json:"wind_ms"`
	Rain      *float64 `json:"precipitation_mm"`
	Interval  *int     `json:"interval_seconds"`
}

type Sample struct {
	Valid   time.Time `json:"valid_at"`
	Fetched time.Time `json:"fetched_at"`
	Values  Values    `json:"values"`
}

type Point struct {
	Lat, Lon      float64
	Source, Label string
}

func point(lat, lon *float64, source, label string) (Point, bool) {
	if lat == nil || lon == nil || math.Abs(*lat) > 90 || math.Abs(*lon) > 180 || label == "" {
		return Point{}, false
	}
	return Point{math.Round(*lat*100) / 100, math.Round(*lon*100) / 100, source, label}, true
}
func (p Point) coordinates() (string, string) {
	return fmt.Sprintf("%.2f", p.Lat), fmt.Sprintf("%.2f", p.Lon)
}

type remoteError struct {
	code  int
	retry time.Duration
}

func (*remoteError) Error() string { return "weather service unavailable" }

type client struct{ http *http.Client }

// Never propagate request URLs, provider error bodies or transport errors to callers.
func (c client) get(ctx context.Context, endpoint string, q url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint+"?"+q.Encode(), nil)
	if err != nil {
		return &remoteError{}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return &remoteError{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		code := resp.StatusCode
		retry := time.Duration(0)
		if code == 429 {
			retry = 30 * time.Minute
			h := resp.Header.Get("Retry-After")
			if n, e := strconv.ParseUint(h, 10, 32); e == nil {
				retry = time.Duration(n) * time.Second
			} else if date, e := http.ParseTime(h); e == nil {
				retry = time.Until(date)
			}
		}
		return &remoteError{code, retry}
	}
	const limit = 256 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, out) != nil {
		return &remoteError{}
	}
	return nil
}

type city struct {
	Name, Admin1, Region, Country string
	Code                          string `json:"country_code"`
	Latitude, Longitude, Lat, Lon *float64
}

func (c client) search(ctx context.Context, id, key, name string) ([]Point, error) {
	var cities []city
	switch id {
	case Open:
		var data struct{ Results []city }
		q := url.Values{"name": {name}, "language": {"ja"}, "countryCode": {"JP"}, "count": {"5"}}
		if err := c.get(ctx, "https://geocoding-api.open-meteo.com/v1/search", q, &data); err != nil {
			return nil, err
		}
		cities = data.Results
	case Regional:
		if err := c.get(ctx, "https://api.weatherapi.com/v1/search.json", url.Values{"key": {key}, "q": {name}}, &cities); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("unknown provider")
	}
	var result []Point
	for _, item := range cities {
		region, lat, lon := item.Admin1, item.Latitude, item.Longitude
		if id == Regional {
			if !strings.EqualFold(item.Country, "Japan") {
				continue
			}
			region, lat, lon = item.Region, item.Lat, item.Lon
		} else if item.Code != "JP" {
			continue
		}
		label := strings.TrimSpace(region + " " + item.Name)
		if item.Name == "" || len([]rune(label)) > 80 {
			continue
		}
		if p, ok := point(lat, lon, "city", label); ok {
			result = append(result, p)
		}
		if len(result) == 5 {
			break
		}
	}
	return result, nil
}

func inRange(v *float64, lo, hi float64) *float64 {
	if v != nil && *v >= lo && *v <= hi {
		return v
	}
	return nil
}

// Numeric codes are provider-specific. An unknown code never implies clear skies.
var conditions = map[string]map[string][]int{
	Open: {
		"clear": {0}, "partly_cloudy": {1, 2}, "cloudy": {3}, "fog": {45, 48},
		"rain": {51, 53, 55, 56, 57, 61, 63, 65, 66, 67, 80, 81, 82},
		"snow": {71, 73, 75, 77, 85, 86}, "thunder": {95, 96, 99}},
	Regional: {
		"clear": {1000}, "partly_cloudy": {1003}, "cloudy": {1006, 1009}, "fog": {1030, 1135, 1147},
		"rain":    {1063, 1072, 1150, 1153, 1168, 1171, 1180, 1183, 1186, 1189, 1192, 1195, 1198, 1201, 1240, 1243, 1246},
		"snow":    {1066, 1114, 1117, 1210, 1213, 1216, 1219, 1222, 1225, 1255, 1258},
		"sleet":   {1069, 1204, 1207, 1237, 1249, 1252, 1261, 1264},
		"thunder": {1087, 1273, 1276, 1279, 1282}},
}

func normalize(id string, code, day *int, v Values) Values {
	if code != nil {
		for label, codes := range conditions[id] {
			for _, n := range codes {
				if n == *code {
					v.Condition = &label
				}
			}
		}
	}
	if day != nil && (*day == 0 || *day == 1) {
		d := *day == 1
		v.Day = &d
	}
	v.Temp = inRange(v.Temp, -100, 70)
	v.Humidity = inRange(v.Humidity, 0, 100)
	v.Wind = inRange(v.Wind, 0, 150)
	v.Rain = inRange(v.Rain, 0, 2000)
	if v.Rain == nil || v.Interval == nil || *v.Interval <= 0 || *v.Interval > 86400 || *v.Interval%60 != 0 {
		v.Rain = nil
		v.Interval = nil
	}
	return v
}

func (c client) current(ctx context.Context, cfg config, now func() time.Time) (Sample, error) {
	lat, lon := cfg.Place.coordinates()
	var unix int64
	var v Values
	switch cfg.Provider {
	case Open:
		var data struct {
			Current struct {
				Time     int64
				Interval *int
				Code     *int     `json:"weather_code"`
				Day      *int     `json:"is_day"`
				Temp     *float64 `json:"temperature_2m"`
				Humidity *float64 `json:"relative_humidity_2m"`
				Wind     *float64 `json:"wind_speed_10m"`
				Rain     *float64 `json:"precipitation"`
			}
			Units map[string]string `json:"current_units"`
		}
		q := url.Values{"latitude": {lat}, "longitude": {lon}, "timezone": {"GMT"}, "timeformat": {"unixtime"},
			"temperature_unit": {"celsius"}, "precipitation_unit": {"mm"}, "wind_speed_unit": {"ms"},
			"current": {"weather_code,is_day,temperature_2m,relative_humidity_2m,wind_speed_10m,precipitation"}}
		if err := c.get(ctx, "https://api.open-meteo.com/v1/forecast", q, &data); err != nil {
			return Sample{}, err
		}
		x, u := data.Current, data.Units
		unix = x.Time
		if u["temperature_2m"] == "°C" {
			v.Temp = x.Temp
		}
		if u["relative_humidity_2m"] == "%" {
			v.Humidity = x.Humidity
		}
		if u["wind_speed_10m"] == "m/s" {
			v.Wind = x.Wind
		}
		if u["precipitation"] == "mm" && u["interval"] == "seconds" {
			v.Rain = x.Rain
			v.Interval = x.Interval
		}
		v = normalize(Open, x.Code, x.Day, v)
	case Regional:
		var data struct {
			Current struct {
				Time      int64 `json:"last_updated_epoch"`
				Condition struct{ Code *int }
				Day       *int     `json:"is_day"`
				Temp      *float64 `json:"temp_c"`
				Humidity  *float64
				Wind      *float64 `json:"wind_kph"`
			}
		}
		q := url.Values{"key": {cfg.Key}, "q": {lat + "," + lon}, "aqi": {"no"}}
		if err := c.get(ctx, "https://api.weatherapi.com/v1/current.json", q, &data); err != nil {
			return Sample{}, err
		}
		x := data.Current
		unix = x.Time
		if x.Wind != nil {
			*x.Wind /= 3.6
		}
		// precip_mm has no defined accumulation period in the realtime API.
		v = normalize(Regional, x.Condition.Code, x.Day, Values{Temp: x.Temp, Humidity: x.Humidity, Wind: x.Wind})
	default:
		return Sample{}, errors.New("unknown provider")
	}
	t, at := time.Unix(unix, 0).UTC(), now().UTC()
	if t.After(at.Add(5*time.Minute)) || at.Sub(t) > time.Hour || (v.Condition == nil && v.Temp == nil && v.Humidity == nil && v.Wind == nil && v.Rain == nil) {
		return Sample{}, &remoteError{}
	}
	return Sample{t, at, v}, nil
}
