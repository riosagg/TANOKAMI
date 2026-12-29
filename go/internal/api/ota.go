package api

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"time"
)

type otaAdmin struct{}
type otaManager struct {
	mu    sync.Mutex
	nodes map[string]*otaNode
}
type otaNode struct {
	Device   string `json:"device"`
	Profile  string `json:"profile"`
	Family   string `json:"family"`
	Version  string `json:"version"`
	Target   string `json:"target"`
	State    string `json:"state"`
	Eligible bool   `json:"eligible"`
	Seen     int64  `json:"seen"`
	deadline int64
}
type otaAction struct {
	Devices []string `json:"devices"`
}

var otaVersion = regexp.MustCompile("^0[.][58][.](0|[1-9][0-9]{0,4})$")

func (n *otaNode) available() bool {
	if !otaVersion.MatchString(n.Version) || !otaVersion.MatchString(n.Target) || n.Version[:4] != n.Target[:4] {
		return false
	}
	a, _ := strconv.Atoi(n.Version[4:])
	b, _ := strconv.Atoi(n.Target[4:])
	return a < b
}
func (n *otaNode) expire(now int64) {
	if (n.State == "queued" || n.State == "installing") && now >= n.deadline {
		n.State = "timeout"
	}
}
func (n *otaNode) busy(now int64) bool {
	n.expire(now)
	return n.State == "queued" || n.State == "installing"
}
func (m *otaManager) busy(id string, now int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.nodes[id]
	return n != nil && n.busy(now)
}
func (n *otaNode) online(now int64) bool { return now >= n.Seen && now-n.Seen <= 180000 }
func (n *otaNode) eligible(now int64) bool {
	return n.online(now) && n.available() && (n.State == "ready" || n.State == "failed" || n.State == "rollback" || n.State == "timeout")
}

// Only per-device authenticated polls can claim an offer. No firmware, address
// or signing input comes from the browser. A receiver restart discards pending orders.
func (s *Server) handleOTA(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(code int, msg string) { s.writeDetailString(w, code, msg) }
	if r.TLS == nil {
		fail(403, "HTTPSで接続してください。")
		return
	}
	action := r.PathValue("action")
	if action == "poll" {
		s.otaPoll(w, r)
		return
	}
	if r.Context().Value(otaAdmin{}) != true {
		fail(403, "管理者認証が必要です。")
		return
	}
	if action != "status" && action != "start" && action != "cancel" {
		fail(404, "操作を確認してください。")
		return
	}
	var req otaAction
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || len(req.Devices) > 64 ||
		(action != "status" && len(req.Devices) == 0) {
		fail(422, "対象の子機を確認してください。")
		return
	}
	if action == "start" {
		if !s.usb.op.TryLock() {
			fail(409, "USB操作の終了を待ってください。")
			return
		}
		defer s.usb.op.Unlock()
	}
	now := s.now()
	m := &s.ota
	m.mu.Lock()
	selected := map[string]*otaNode{}
	for _, id := range req.Devices {
		n := m.nodes[id]
		if n != nil {
			n.expire(now)
		}
		if n == nil || selected[id] != nil || (action == "start" && !n.eligible(now)) || (action == "cancel" && n.State != "queued") {
			m.mu.Unlock()
			fail(409, "子機の状態が変わりました。最新の状態を確認してください。")
			return
		}
		selected[id] = n
	}
	for _, n := range selected {
		switch action {
		case "start":
			n.State = "queued"
			n.deadline = now + 900000
		case "cancel":
			n.State = "ready"
		}
	}
	list := make([]otaNode, 0, len(m.nodes))
	for _, n := range m.nodes {
		n.expire(now)
		row := *n
		row.Eligible = n.eligible(now)
		if !n.online(now) && !n.busy(now) && n.State != "timeout" {
			row.State = "offline"
		}
		list = append(list, row)
	}
	m.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].Device < list[j].Device })
	writeJSON(w, 200, map[string]any{"nodes": list})
}

func (s *Server) otaPoll(w http.ResponseWriter, r *http.Request) {
	fail := func(code int) { w.WriteHeader(code) }
	device, _ := r.Context().Value(deviceKeyScope{}).(string)
	if !updateID.MatchString(device) || r.Header.Get("X-Tanokami-Device") != device {
		fail(403)
		return
	}
	family, profile := r.Header.Get("X-Tanokami-Family"), r.Header.Get("X-Tanokami-Profile")
	version, state := r.Header.Get("X-Tanokami-Version"), r.Header.Get("X-Tanokami-State")
	name := otaImageName(family, profile)
	if name == "" || !otaVersion.MatchString(version) || version[:4] != otaTarget(family)[:4] ||
		(state != "ready" && state != "waiting" && state != "failed") || r.ContentLength != 0 {
		fail(422)
		return
	}
	release := otaCatalog()[name]
	if release == nil || release.Signatures[profile] == "" {
		fail(503)
		return
	}
	now := s.now()
	m := &s.ota
	m.mu.Lock()
	if m.nodes == nil {
		m.nodes = make(map[string]*otaNode)
	}
	n := m.nodes[device]
	if n == nil {
		n = &otaNode{Device: device}
		m.nodes[device] = n
	}
	n.expire(now)
	if n.Family != family || n.Profile != profile {
		*n = otaNode{Device: device, Family: family, Profile: profile, Target: release.Version}
	}
	n.Version = version
	n.Seen = now
	deliver := false
	switch {
	case !n.available():
		n.State = "current"
	case state == "failed":
		n.State = "failed"
	case n.State == "installing":
		// A normal old-version poll after the single download indicates a failed boot.
		n.State = "rollback"
	case n.State == "queued" && state == "ready":
		n.State = "installing"
		n.deadline = now + 360000
		deliver = true
	case n.State == "queued" || n.State == "failed" || n.State == "timeout" || n.State == "rollback":
	default:
		n.State = state
	}
	m.mu.Unlock()
	if !deliver {
		w.WriteHeader(204)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(110 * time.Second))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(release.App)))
	w.Header().Set("X-Tanokami-Version", release.Version)
	w.Header().Set("X-Tanokami-Signature", release.Signatures[profile])
	w.WriteHeader(200)
	_, _ = w.Write(release.App)
}
