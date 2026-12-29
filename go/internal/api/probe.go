package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"tanokami/internal/config"
	"tanokami/internal/store"
	"time"
)

const probeHeader = "X-Tanokami-Probe"

type probeChoice struct {
	config.Reader
	Source    string   `json:"source"`
	Value     *float64 `json:"value"`
	Installed bool     `json:"installed,omitempty"`
	Received  int64    `json:"received,omitempty"`
}
type probeSession struct {
	ID        string        `json:"id"`
	Metric    string        `json:"metric"`
	State     string        `json:"state"`
	Expires   int64         `json:"expires"`
	Received  int64         `json:"received,omitempty"`
	Choices   []probeChoice `json:"choices"`
	Group     bool          `json:"group,omitempty"`
	Free      int           `json:"free"`
	Limit     int           `json:"limit"`
	Completed int           `json:"completed,omitempty"`
	// The dashboard keeps the original ID. Each USB firmware 0.5.2 / 0.8.0
	// round gets a distinct on-wire ID so a delayed reply cannot fill another slot.
	roundID string
	batch   []int
	wiring  store.Wiring
}
type probeManager struct {
	sync.Mutex
	jobs     map[string]*probeSession
	firmware map[string]bool
}

func (m *probeManager) current(device string, now int64) *probeSession {
	if m.jobs == nil {
		m.jobs = map[string]*probeSession{}
		m.firmware = map[string]bool{}
	}
	for k, j := range m.jobs {
		if j.Expires <= now {
			delete(m.jobs, k)
		}
	}
	return m.jobs[device]
}
func readProbeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil && dec.Decode(new(any)) == io.EOF
}

// Only an authenticated UI can request a trial, view its samples or confirm.
// The browser selects indices; it cannot submit samples or change the tested method.
func (s *Server) handleProbe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		Action  string         `json:"action"`
		ID      string         `json:"id"`
		Metric  string         `json:"metric"`
		Manual  *config.Reader `json:"manual"`
		Choice  *int           `json:"choice"`
		Group   bool           `json:"group"`
		Choices []*int         `json:"choices"`
	}
	if !readProbeJSON(w, r, &req) {
		s.writeDetailString(w, 422, "試し読みの指定を確認してください。")
		return
	}
	dev, err := s.resolveDevice(r.Context(), r.PathValue("device_id"))
	if err != nil {
		s.writeServerError(w, "子機を取得できません", err)
		return
	}
	if dev == nil {
		s.writeDeviceNotFoundOrDeleted(w, r)
		return
	}
	device := strVal(dev, "device_id")
	if req.Action == "start" {
		if _, err = s.checkSensorType(r.Context(), req.Metric); err != nil {
			s.writeValidation(w, err)
			return
		}
	}
	m := &s.probes
	m.Lock()
	defer m.Unlock()
	now := s.now()
	job := m.current(device, now)
	if req.Action == "status" && req.ID == "" {
		if job != nil {
			writeJSON(w, 200, job)
			return
		}
		state := "idle"
		if supported, known := m.firmware[device]; known && !supported {
			state = "unsupported"
		}
		writeJSON(w, 200, map[string]string{"state": state})
		return
	}
	if req.Action == "start" {
		if job != nil {
			s.writeDetailString(w, 409, "この子機は試し読み中です。画面を開き直してください。")
			return
		}
		if supported, known := m.firmware[device]; known && !supported {
			s.writeDetailString(w, 409, "子機のWi-Fiファームを更新してから、初回の受信をお待ちください。")
			return
		}
		wiring, e := s.Store.Wiring(r.Context(), device)
		if e != nil {
			s.writeServerError(w, "接続先を確認できません", e)
			return
		}
		plans := config.AutoReaders(req.Metric)
		if req.Manual != nil {
			if req.Manual.Metric != req.Metric || !req.Manual.Valid() {
				s.writeDetailString(w, 422, "読み取り方式・アドレス・換算値を確認してください。")
				return
			}
			plans = []config.Reader{*req.Manual}
		}
		if len(plans) == 0 {
			s.writeDetailString(w, 422, "この項目は手動で読み取り方法を指定してください。")
			return
		}
		if req.Group && (req.Manual != nil || len(plans[0].Outputs(false)) == 1) {
			s.writeDetailString(w, 422, "この読み取り方法は1項目ずつ確認してください。")
			return
		}
		var nonce [8]byte
		if _, e = rand.Read(nonce[:]); e != nil {
			s.writeServerError(w, "試し読みを準備できません", e)
			return
		}
		job = &probeSession{ID: hex.EncodeToString(nonce[:]), Metric: req.Metric, State: "waiting", wiring: wiring, Expires: now + (15 * time.Minute).Milliseconds()}
		job.Group, job.Free = req.Group, wiring.FreeReaderSlots()
		job.Limit = wiring.ReaderLimit()
		var conflict error
		for _, p := range plans {
			outputs := []config.Reader{p}
			if job.Group {
				outputs = p.Outputs(wiring.Installed("salt"))
			}
			for _, output := range outputs {
				if e = wiring.Check(output, job.Group); e != nil {
					conflict = e
					continue
				}
				job.Choices = append(job.Choices, probeChoice{Reader: output, Source: output.Source(), Installed: job.Group && wiring.Installed(output.Metric)})
			}
		}
		if len(job.Choices) == 0 {
			s.writeDetailString(w, 409, conflict.Error())
			return
		}
		m.jobs[device] = job
		writeJSON(w, 200, job)
		return
	}
	if job == nil || job.ID != req.ID {
		s.writeDetailString(w, 409, "試し読みが終了しました。もう一度お試しください。")
		return
	}
	switch req.Action {
	case "status":
		writeJSON(w, 200, job)
	case "cancel":
		delete(m.jobs, device)
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "confirm":
		links := job.selection(req.Choice, req.Choices)
		if len(links) == 0 {
			s.writeDetailString(w, 409, "試し読みで値を確認した接続先を選んでください。")
			return
		}
		tokens, e := s.Store.SaveReaders(r.Context(), device, job.wiring, links, job.Group)
		if errors.Is(e, store.ErrModelConflict) {
			delete(m.jobs, device)
			s.writeDetailString(w, 409, e.Error())
			return
		}
		if e != nil {
			s.writeServerError(w, "読み取り設定を保存できません", e)
			return
		}
		delete(m.jobs, device)
		parts := make([]map[string]any, len(links))
		for i, link := range links {
			parts[i] = map[string]any{"config": tokens[i], "metric": link.Metric, "reader": link, "source": link.Source()}
		}
		if job.Group {
			writeJSON(w, 200, map[string]any{"ok": true, "parts": parts})
		} else {
			parts[0]["ok"] = true
			writeJSON(w, 200, parts[0])
		}
	default:
		s.writeDetailString(w, 422, "試し読みの操作を確認してください。")
	}
}

func (j *probeSession) selection(single *int, many []*int) []config.Reader {
	if j.State != "ready" {
		return nil
	}
	if j.Group {
		if single != nil || len(many) == 0 || len(many) > j.Free {
			return nil
		}
	} else {
		if single == nil || many != nil {
			return nil
		}
		many = []*int{single}
	}
	links := make([]config.Reader, 0, len(many))
	seen := map[string]bool{}
	for _, n := range many {
		if n == nil || *n < 0 || *n >= len(j.Choices) {
			return nil
		}
		c := j.Choices[*n]
		if c.Value == nil || c.Installed || seen[c.Metric] || (len(links) > 0 && (c.Source != links[0].Source() || c.Method != links[0].Method)) {
			return nil
		}
		seen[c.Metric] = true
		links = append(links, c.Reader)
	}
	return links
}

// On older firmware probe each address before spending further cycles on
// additional outputs. New firmware keeps adjacent outputs in one bus frame.
func (j *probeSession) nextBatch(limit int) []int {
	var batch []int
	if j.Completed == 0 && len(j.Choices) > limit {
		seen := map[string]bool{}
		for i, c := range j.Choices {
			if !seen[c.Source] && c.Metric == j.Metric {
				batch = append(batch, i)
				seen[c.Source] = true
			}
		}
	}
	for i, c := range j.Choices {
		if len(batch) >= limit {
			break
		}
		if c.Received != 0 || slices.Contains(batch, i) {
			continue
		}
		batch = append(batch, i)
	}
	// Legacy firmware reads each output separately. Retry a missed reply
	// only in spare slots of the final batch, on a responding endpoint.
	// No extra cycle, and no substitution from the regular readings.
	if j.Group && j.Completed > 0 && len(batch) < limit {
		responded := map[string]bool{}
		for _, c := range j.Choices {
			if c.Value != nil {
				responded[c.Source] = true
			}
		}
		for i, c := range j.Choices {
			if len(batch) == limit {
				break
			}
			if c.Received != 0 && c.Value == nil && responded[c.Source] {
				batch = append(batch, i)
			}
		}
	}
	return batch
}

// A fresh scoped single reading is the only channel for a pending command.
func (s *Server) syncProbe(w http.ResponseWriter, r *http.Request, id string) {
	owner, _ := r.Context().Value(deviceKeyScope{}).(string)
	if owner != id || owner == "" {
		return
	}
	m := &s.probes
	m.Lock()
	defer m.Unlock()
	now := s.now()
	job := m.current(id, now)
	m.firmware[id] = r.Header.Get(probeHeader) == "1" && r.Header.Get("X-Tanokami-Sensor-Config") == "2"
	if job == nil || job.State != "waiting" {
		return
	}
	if !m.firmware[id] {
		job.State = "unsupported"
		return
	}
	wiring, err := s.Store.Wiring(r.Context(), id)
	if err != nil || !job.wiring.Same(wiring) || w.Header().Get(pinHeader) != "" {
		job.State = "changed"
		return
	}
	limit := 3
	if r.Header.Get("X-Tanokami-Probe-Limit") == "16" {
		limit = 16
	}
	job.batch = job.nextBatch(limit)
	job.roundID = job.ID
	if job.Completed > 0 {
		var nonce [8]byte
		if _, err = rand.Read(nonce[:]); err != nil {
			return
		}
		job.roundID = hex.EncodeToString(nonce[:])
	}
	parts := []string{job.roundID}
	for _, i := range job.batch {
		parts = append(parts, job.Choices[i].Token())
	}
	w.Header().Set(probeHeader, strings.Join(parts, "|"))
	job.State = "reading"
	job.Expires = now + (90 * time.Second).Milliseconds()
}

// Preview packets terminate here, before readings, replay, alerts and history.
func (s *Server) acceptProbe(w http.ResponseWriter, r *http.Request) {
	owner, _ := r.Context().Value(deviceKeyScope{}).(string)
	if owner == "" {
		s.writeDetailString(w, 403, "対象の子機鍵が必要です。")
		return
	}
	var result struct {
		ID     string     `json:"probe_id"`
		Values []*float64 `json:"values"`
	}
	if !readProbeJSON(w, r, &result) {
		s.writeDetailString(w, 422, "試し読みの応答が不正です。")
		return
	}
	m := &s.probes
	m.Lock()
	defer m.Unlock()
	now := s.now()
	j := m.current(owner, now)
	if j == nil || j.roundID != result.ID || j.State != "reading" {
		s.writeDetailString(w, 409, "有効な試し読みがありません。")
		return
	}
	if len(result.Values) != len(j.batch) {
		s.writeDetailString(w, 422, "試し読みの件数が一致しません。")
		return
	}
	responded := map[string]bool{}
	for i, v := range result.Values {
		c := &j.Choices[j.batch[i]]
		c.Received = now
		if v != nil && math.Abs(*v) <= 1e12 {
			c.Value = v
			responded[c.Source] = true
		}
	}
	if j.Completed == 0 && len(j.batch) < len(j.Choices) {
		// A failed frame has no usable channels at this address.
		checked := map[string]bool{}
		for _, i := range j.batch {
			checked[j.Choices[i].Source] = true
		}
		for i, c := range j.Choices {
			if checked[c.Source] && !responded[c.Source] {
				j.Choices[i].Received = now
			}
		}
	}
	j.Completed = 0
	j.State = "empty"
	for _, c := range j.Choices {
		if c.Received != 0 {
			j.Completed++
		}
		if c.Value != nil {
			j.State = "ready"
		}
	}
	if j.Completed < len(j.Choices) {
		j.State = "waiting"
		j.Expires = now + (15 * time.Minute).Milliseconds()
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	j.Received = now
	j.Expires = now + (10 * time.Minute).Milliseconds()
	writeJSON(w, 200, map[string]bool{"ok": true})
}
