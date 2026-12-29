package weather

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

type Selection struct {
	CloudConsent bool     `json:"cloud_consent"`
	Node         string   `json:"node"`
	Metrics      []string `json:"metrics"`
	Environment  string   `json:"environment"`
	Items        []string `json:"weather_metrics"`
	Periods      []string `json:"periods"`
	Question     string   `json:"question"`
}

type Target struct {
	Provider string `json:"provider"`
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
	Local    bool   `json:"local"`
}
type Preview struct {
	UsedRAG     bool      `json:"used_rag,omitempty"`
	ID          string    `json:"preview_id"`
	Target      Target    `json:"target"`
	Version     int64     `json:"version"`
	Source      string    `json:"source"`
	Periods     []string  `json:"periods"`
	System      string    `json:"system"`
	Content     string    `json:"content"`
	Expires     time.Time `json:"expires_at"`
	RetainUntil time.Time `json:"retain_until"`
}

var environments = map[string]string{"field": "露地", "house": "ハウス", "indoor": "室内", "unknown": "不明"}
var labels = map[string]string{"temperature_c": "気温℃", "humidity_pct": "湿度%", "wind_ms": "風速m/s", "precipitation_mm": "降水量mm", "probability_pct": "確率%"}
var notReady = &Problem{422, "選択期間の新しい天気がありません。取得するか、期間の選択を外してください。"}

func stamp(t time.Time) string { return t.In(japan).Format("01/02 15:04") }
func valueOf(row Hour, k string) *float64 {
	switch k {
	case "temperature_c":
		return row.Temp
	case "humidity_pct":
		return row.Humidity
	case "wind_ms":
		return row.Wind
	case "precipitation_mm":
		return row.Rain
	case "probability_pct":
		return row.Probability
	}
	return nil
}

func summarize(rows []Hour, items []string, probability string, seen map[string]bool) string {
	var cells []string
	for _, k := range items {
		if k == "probability_pct" && probability == "" {
			continue
		}
		var low, high, sum float64
		n := 0
		for _, r := range rows {
			v := valueOf(r, k)
			if v == nil {
				continue
			}
			if n == 0 {
				low = *v
				high = *v
			}
			low = min(*v, low)
			high = max(*v, high)
			sum += *v
			n++
		}
		name := labels[k]
		if k == "probability_pct" {
			if probability == "rain" {
				name = "降雨" + name
			} else {
				name = "降水" + name
			}
		}
		x := "欠測"
		if n > 0 {
			x = fmt.Sprintf("%.1f", sum/float64(n))
			if len(rows) > 1 {
				switch k {
				case "temperature_c":
					x = fmt.Sprintf("%.1f〜%.1f", low, high)
				case "wind_ms", "probability_pct":
					x = fmt.Sprintf("最大%.1f", high)
				case "humidity_pct":
					x = "平均" + x
				case "precipitation_mm":
					if n == len(rows) {
						x = fmt.Sprintf("計%.1f", sum)
					} else {
						x = "合計不明"
					}
				}
			}
			if k != "precipitation_mm" || n == len(rows) {
				seen[k] = true
			}
		}
		cells = append(cells, fmt.Sprintf("%s %s(%d/%d)", name, x, n, len(rows)))
	}
	return strings.Join(cells, "、")
}

// CreatePreview uses only in-memory weather; the caller supplies a snapshot of the selected sensor.
func (s *Service) CreatePreview(r Request, target Target, system, sensor string) (Preview, *Problem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.load() {
		return Preview{}, storageError
	}
	c := s.cfg
	if c.Version != r.Version || c.Paused || s.editing || c.Provider == "" || s.blocked {
		return Preview{}, conflict
	}
	if !target.Local && (capabilities[c.Provider]["cloud_ai"] != true || !r.CloudConsent) {
		return Preview{}, &Problem{403, "この提供元の気象情報は、このPCのローカルモデルでのみ利用できます。"}
	}
	env := environments[r.Environment]
	if env == "" || len(r.Items) == 0 || len(r.Periods) == 0 || len(r.Periods) > 3 || !r.Consent || strings.TrimSpace(r.Question) == "" || len([]rune(r.Question)) > 2000 {
		return Preview{}, invalid
	}
	wanted := map[string]bool{}
	for _, k := range r.Items {
		if labels[k] == "" || wanted[k] {
			return Preview{}, invalid
		}
		wanted[k] = true
	}
	now := s.now().UTC()
	p := Preview{UsedRAG: r.HasSources, Target: target, Version: c.Version, Source: c.Provider, System: system, Periods: r.Periods, Expires: now.Add(5 * time.Minute), RetainUntil: now.Add(6 * time.Hour)}
	limit := func(until time.Time) {
		if until.Before(p.RetainUntil) {
			p.RetainUntil = until
		}
	}
	var text strings.Builder
	fmt.Fprintf(&text, "栽培環境 %s\n%s\n地域の気象（日本時間、括弧内は有効件数/対象件数）\n", env, sensor)
	seen := map[string]bool{}
	periods := map[string]bool{}
	for _, period := range r.Periods {
		if periods[period] {
			return Preview{}, invalid
		}
		periods[period] = true
		if period == "current" {
			if s.snapshot()["state"] != "fresh" {
				return Preview{}, notReady
			}
			v := s.cache
			limit(v.Valid.Add(30 * time.Minute))
			limit(v.Fetched.Add(time.Hour))
			kind := "モデル推定"
			if c.Provider == Regional {
				kind = "地域の現況"
			}
			desc := summarize([]Hour{{Values: v.Values}}, r.Items, "", seen)
			if desc == "" {
				return Preview{}, notReady
			}
			fmt.Fprintf(&text, "%s %s %s", kind, stamp(v.Valid), desc)
			if wanted["precipitation_mm"] && v.Values.Interval != nil {
				fmt.Fprintf(&text, "（直前%d分）", *v.Values.Interval/60)
			}
			text.WriteByte('\n')
			continue
		}
		future := period == "forecast"
		hours, key := 24, "forecast"
		if !future {
			if period != "24h" && period != "7d" || periods["7d"] && periods["24h"] {
				return Preview{}, invalid
			}
			key = "history" + period
			if period == "7d" {
				hours = 168
			}
		}
		d := s.view(s.series[key], future, hours)
		if d.State != "fresh" && d.State != "partial" {
			return Preview{}, notReady
		}
		limit(*d.Expires)
		title := "過去のモデル推定"
		if future {
			title = "予報"
			limit(d.Fetched.Add(time.Hour))
		} else if c.Provider == Regional {
			title = "地域の履歴"
		}
		fmt.Fprintf(&text, "%s（%s取得、有効%d/%d時間）\n", title, stamp(*d.Fetched), d.Count, hours)
		for i := 0; i < len(d.Points); {
			if d.Points[i].Available {
				i++
				continue
			}
			j := i + 1
			for j < len(d.Points) && !d.Points[j].Available {
				j++
			}
			fmt.Fprintf(&text, "欠測 %s〜%s\n", stamp(d.Points[i].Start), stamp(d.Points[j-1].End))
			i = j
		}
		for i := 0; i < len(d.Points); {
			j := i + 1
			if future {
				j = min(i+3, len(d.Points))
			} else if hours == 168 {
				for j < len(d.Points) && d.Points[j].Start.In(japan).Hour() != 0 {
					j++
				}
			}
			summary := summarize(d.Points[i:j], r.Items, d.ProbabilityKind, seen)
			if summary == "" {
				return Preview{}, notReady
			}
			fmt.Fprintf(&text, "%s〜%s %s\n", stamp(d.Points[i].Start), stamp(d.Points[j-1].End), summary)
			i = j
		}
	}
	if len(seen) != len(wanted) {
		return Preview{}, &Problem{422, "期間内に値がない項目があります。項目または期間を選び直してください。"}
	}
	if p.RetainUntil.Before(p.Expires) {
		p.Expires = p.RetainUntil
	}
	if !p.Expires.After(now) {
		return Preview{}, notReady
	}
	p.Content = text.String() + "\n質問\n" + r.Question
	var id [24]byte
	rand.Read(id[:])
	p.ID = hex.EncodeToString(id[:])
	if s.previews == nil {
		s.previews = map[string]Preview{}
	}
	if len(s.previews) >= 32 {
		return Preview{}, limited
	}
	s.previews[p.ID] = p
	s.scheduleExpiry()
	return p, nil
}

func (s *Service) Consume(id string, t Target) (Preview, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.previews[id]
	delete(s.previews, id)
	if !ok || s.editing || s.cfg.Version != p.Version || s.cfg.Paused || s.blocked || !s.now().Before(p.Expires) || t != p.Target {
		return Preview{}, false
	}
	for _, period := range p.Periods {
		if period == "current" {
			if s.snapshot()["state"] != "fresh" {
				return Preview{}, false
			}
			continue
		}
		key := "forecast"
		if period != "forecast" {
			key = "history" + period
		}
		if slot := s.series[key]; slot == nil || slot.failures > 0 || !s.now().Before(slot.expires) {
			return Preview{}, false
		}
	}
	return p, true
}
func (s *Service) Active(p Preview) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Version == p.Version && !s.cfg.Paused && s.now().Before(p.RetainUntil)
}
func (s *Service) Discard(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.previews, id)
}
