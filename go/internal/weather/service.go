package weather

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
)

type Request struct {
	HasSources   bool            `json:"-"`
	Consultation json.RawMessage `json:"consultation,omitempty"`
	Selection
	AnalysisDays *int     `json:"analysis_days,omitempty"`
	PreviewID    string   `json:"preview_id"`
	Forecast     *bool    `json:"forecast_enabled"`
	History      *bool    `json:"history_enabled"`
	Since        string   `json:"place_since"`
	Hours        int      `json:"hours"`
	Period       string   `json:"period"`
	Version      int64    `json:"version"`
	Usage        string   `json:"usage"`
	Provider     string   `json:"provider"`
	Source       string   `json:"source"`
	Consent      bool     `json:"consent"`
	Key          string   `json:"api_key"`
	Reuse        bool     `json:"reuse_key"`
	Lat          *float64 `json:"lat"`
	Lon          *float64 `json:"lon"`
	Candidate    string   `json:"candidate_id"`
	Name         string   `json:"name"`
}
type Problem struct {
	Status int
	Detail string
}

var invalid = &Problem{422, "提供元、利用目的、地点と入力内容を確認してください。"}
var conflict = &Problem{409, "設定が変わったか候補が期限切れです。設定を開き直してください。"}
var storageError = &Problem{503, "このWindowsユーザーの天気設定を読み書きできません。"}
var limited = &Problem{429, "天気の取得回数が上限に達しました。時間をおいてお試しください。"}

type config struct {
	Forecast, History    bool
	Since                time.Time
	Version              int64
	Usage, Provider, Key string
	Place                Point
	Paused               bool
}

type candidate struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	point Point
}
type Service struct {
	series          map[string]*seriesSlot
	expiry          *time.Timer
	previews        map[string]Preview
	mu              sync.Mutex
	writer          sync.Mutex
	path            string
	now             func() time.Time
	client          client
	loaded          bool
	cfg             config
	choices         []candidate
	source          string
	expires         time.Time
	cache           *Sample
	next            time.Time
	failures        int
	blocked         bool
	editing         bool
	flight          chan struct{}
	cancel          context.CancelFunc
	calls, searches []time.Time
	cooldown        map[string]time.Time
}

func New(path string, transport http.RoundTripper) *Service {
	return &Service{path: path, now: time.Now, cooldown: make(map[string]time.Time),
		client: client{&http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}}
}
func validProvider(id, usage string) bool {
	for _, p := range providers {
		if p.ID == id {
			return usage == "noncommercial" || usage == "commercial" && p.Commercial
		}
	}
	return false
}
func (s *Service) load() bool {
	if s.loaded {
		return true
	}
	raw, err := readConfig(s.path)
	var cfg config
	if !errors.Is(err, os.ErrNotExist) {
		if err != nil || json.Unmarshal(raw, &cfg) != nil {
			return false
		}
		if cfg.Provider != "" && (!validProvider(cfg.Provider, cfg.Usage) || (cfg.Provider == Regional) != (cfg.Key != "")) {
			return false
		}
	}
	s.cfg = cfg
	s.loaded = true
	return true
}
func (s *Service) store(cfg config) bool {
	raw, err := json.Marshal(cfg)
	if err != nil || writeConfig(s.path, raw) != nil {
		return false
	}
	s.cfg = cfg
	return true
}
func (s *Service) status() map[string]any {
	c := s.cfg
	since := ""
	if !c.Since.IsZero() {
		since = c.Since.In(japan).Format(time.DateOnly)
	}
	return map[string]any{"forecast_enabled": c.Forecast, "history_enabled": c.History, "place_since": since,
		"capabilities": capabilities, "version": c.Version, "usage": c.Usage, "provider": c.Provider, "source": c.Place.Source,
		"label": c.Place.Label, "has_key": c.Key != "", "paused": c.Paused, "providers": providers}
}
func recent(calls []time.Time, start time.Time) []time.Time {
	for len(calls) > 0 && !calls[0].After(start) {
		calls = calls[1:]
	}
	return calls
}
func (s *Service) allow(id string, search bool) bool {
	now := s.now()
	s.calls = recent(s.calls, now.Add(-24*time.Hour))
	s.searches = recent(s.searches, now.Add(-time.Minute))
	if now.Before(s.cooldown[id]) || len(s.calls) >= 500 || len(recent(s.calls, now.Add(-time.Minute))) >= 10 || search && len(s.searches) >= 5 {
		return false
	}
	s.calls = append(s.calls, now)
	if search {
		s.searches = append(s.searches, now)
	}
	return true
}
func (s *Service) problem(id string, err error) *Problem {
	var re *remoteError
	if errors.As(err, &re) {
		switch re.code {
		case 401, 403:
			return &Problem{422, "天気APIのキーと利用枠を確認してください。"}
		case 429:
			s.cooldown[id] = s.now().Add(re.retry)
			return limited
		}
	}
	return &Problem{503, "天気サービスに接続できません。時間をおいてお試しください。"}
}
func (s *Service) credentials(r Request) (string, bool) {
	if !r.Consent || !validProvider(r.Provider, r.Usage) {
		return "", false
	}
	if r.Provider == Open {
		return "", !r.Reuse && r.Key == ""
	}
	if r.Reuse {
		return s.cfg.Key, r.Key == "" && r.Provider == s.cfg.Provider && s.cfg.Key != ""
	}
	return r.Key, len(r.Key) > 0 && len(r.Key) <= 256 && strings.IndexFunc(r.Key, func(c rune) bool { return c < 33 || c > 126 }) < 0
}
func (s *Service) place(r Request) (Point, bool) {
	switch r.Source {
	case "browser":
		return point(r.Lat, r.Lon, "browser", "登録した現在地")
	case "saved":
		return s.cfg.Place, s.cfg.Place.Label != ""
	case "city":
		if s.source == r.Provider && s.now().Before(s.expires) {
			for _, c := range s.choices {
				if c.ID == r.Candidate {
					return c.point, true
				}
			}
		}
	}
	return Point{}, false
}
func (s *Service) reset() {
	for _, slot := range s.series {
		if slot.cancel != nil {
			slot.cancel()
		}
	}
	s.series = nil
	s.previews = nil
	if s.expiry != nil {
		s.expiry.Stop()
	}
	s.choices = nil
	s.cache = nil
	s.next = time.Time{}
	s.failures = 0
	s.blocked = false
}

// Do serializes edits, never holding the shared state lock during provider I/O.
func (s *Service) Do(ctx context.Context, action string, r Request) (any, *Problem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.load() {
		return nil, storageError
	}
	switch action {
	case "status":
		return s.status(), nil
	case "current":
		return s.current(ctx)
	case "forecast", "history":
		return s.timeline(ctx, action, r)
	case "disable", "search", "save":
	default:
		return nil, &Problem{404, "天気の操作が見つかりません。"}
	}
	if !s.writer.TryLock() {
		return nil, conflict
	}
	defer s.writer.Unlock()
	if s.cfg.Version != r.Version {
		return nil, conflict
	}
	if action == "disable" {
		if !s.store(config{Version: r.Version + 1}) {
			return nil, storageError
		}
		if s.cancel != nil {
			s.cancel()
		}
		s.reset()
		return s.status(), nil
	}
	key, ok := s.credentials(r)
	if !ok {
		return nil, invalid
	}
	cfg := config{Version: r.Version + 1, Usage: r.Usage, Provider: r.Provider, Key: key}
	search := action == "search"
	if search {
		r.Name = strings.TrimSpace(r.Name)
		if len([]rune(r.Name)) < 2 || len([]rune(r.Name)) > 50 || strings.IndexFunc(r.Name, unicode.IsControl) >= 0 {
			return nil, invalid
		}
	} else {
		cfg.Place, ok = s.place(r)
		if !ok {
			if r.Source == "city" {
				return nil, conflict
			}
			return nil, invalid
		}
		if r.Source == "saved" {
			cfg.Since = s.cfg.Since
			if r.Provider == s.cfg.Provider && r.Usage == s.cfg.Usage {
				cfg.Forecast = s.cfg.Forecast
				cfg.History = s.cfg.History
			}
		}
		if r.Forecast != nil {
			cfg.Forecast = *r.Forecast
		}
		if r.History != nil {
			cfg.History = *r.History
		}
		if r.Since != "" {
			since, err := time.ParseInLocation(time.DateOnly, r.Since, japan)
			if !cfg.History || !cfg.Since.IsZero() || err != nil || since.After(s.now()) {
				return nil, invalid
			}
			cfg.Since = since.UTC()
		}
		if cfg.History && cfg.Since.IsZero() {
			cfg.Since = s.now().UTC()
		}
	}
	// Persist suspension before a commercial switch, including a failed lookup.
	if s.cfg.Provider == Open && r.Usage == "commercial" && !s.cfg.Paused {
		paused := s.cfg
		paused.Paused = true
		if !s.store(paused) {
			return nil, storageError
		}
		if s.cancel != nil {
			s.cancel()
		}
		s.reset()
	}
	if !s.allow(r.Provider, search) {
		return nil, limited
	}
	if search {
		s.mu.Unlock()
		points, err := s.client.search(ctx, r.Provider, key, r.Name)
		s.mu.Lock()
		if err != nil {
			return nil, s.problem(r.Provider, err)
		}
		s.choices = make([]candidate, 0, len(points))
		s.source = r.Provider
		s.expires = s.now().Add(5 * time.Minute)
		for _, p := range points {
			var b [16]byte
			rand.Read(b[:])
			s.choices = append(s.choices, candidate{hex.EncodeToString(b[:]), p.Label, p})
		}
		return map[string]any{"choices": s.choices}, nil
	}
	s.editing = true
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	sample, err := s.client.current(ctx, cfg, s.now)
	s.mu.Lock()
	s.editing = false
	if err != nil {
		return nil, s.problem(cfg.Provider, err)
	}
	if ctx.Err() != nil {
		return nil, conflict
	}
	if !s.store(cfg) {
		return nil, storageError
	}
	s.reset()
	s.cache = &sample
	s.scheduleExpiry()
	s.next = sample.Fetched.Add(15 * time.Minute)
	return map[string]any{"status": s.status(), "current": s.snapshot()}, nil
}

func (s *Service) snapshot() map[string]any {
	c := s.cfg
	result := map[string]any{"state": "off", "version": c.Version, "values": nil, "paused": c.Paused, "forecast_enabled": c.Forecast, "history_enabled": c.History}
	if c.Provider == "" || c.Paused {
		return result
	}
	result["state"] = "unavailable"
	result["provider"] = c.Provider
	result["label"] = c.Place.Label
	for _, p := range providers {
		if p.ID == c.Provider {
			result["kind"] = p.Kind
			result["time_kind"] = p.TimeKind
		}
	}
	if s.blocked {
		result["needs_attention"] = true
	} else if !s.next.IsZero() {
		result["next_attempt_at"] = s.next.UTC()
	}
	if s.cache == nil {
		return result
	}
	age := s.now().Sub(s.cache.Valid)
	if age > time.Hour || age < -5*time.Minute || s.now().Sub(s.cache.Fetched) > time.Hour {
		return result
	}
	result["state"] = "fresh"
	if age > 30*time.Minute || s.failures > 0 {
		result["state"] = "stale"
	}
	result["valid_at"] = s.cache.Valid
	result["fetched_at"] = s.cache.Fetched
	result["values"] = s.cache.Values
	return result
}

func (s *Service) current(ctx context.Context) (any, *Problem) {
	c := s.cfg
	if c.Provider == "" || c.Paused || s.blocked || s.editing || s.now().Before(s.next) {
		return s.snapshot(), nil
	}
	if done := s.flight; done != nil {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-done:
		}
		s.mu.Lock()
		return s.snapshot(), nil
	}
	var sample Sample
	var err error
	if s.allow(c.Provider, false) {
		done := make(chan struct{})
		call, cancel := context.WithCancel(ctx)
		s.flight = done
		s.cancel = cancel
		s.mu.Unlock()
		sample, err = s.client.current(call, c, s.now)
		s.mu.Lock()
		interrupted := call.Err() != nil
		cancel()
		close(done)
		s.flight = nil
		s.cancel = nil
		if interrupted || c.Version != s.cfg.Version || s.cfg.Paused || s.editing {
			return s.snapshot(), nil
		}
	} else {
		err = errors.New("limited")
	}
	if err == nil {
		s.cache = &sample
		s.scheduleExpiry()
		s.next = sample.Fetched.Add(15 * time.Minute)
		s.failures = 0
	} else {
		problem := s.problem(c.Provider, err)
		s.blocked = s.blocked || problem.Status == 422
		delays := []time.Duration{1, 5, 15, 30}
		s.next = s.now().Add(delays[min(s.failures, len(delays)-1)] * time.Minute)
		s.failures++
		if until := s.cooldown[c.Provider]; until.After(s.next) {
			s.next = until
		}
	}
	return s.snapshot(), nil
}
