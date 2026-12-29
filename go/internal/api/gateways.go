package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const gatewayVersion = "0.9.1"

func multiRadio(version string) bool {
	return version == "0.9.0" || version == gatewayVersion
}

const maxRadioNodes = 8

// The original child is the durable pairing identity of a gateway. Never
// derive a port or a file name directly from an unvalidated browser field.
func primaryGateway(root, id string) (usbPlan, bool) {
	if !updateID.MatchString(id) {
		return usbPlan{}, false
	}
	p, ok := readPair(root, filepath.Join(root, "bridge-"+id+".json"))
	if !ok || p.ID != id || p.Parent != "" || len(p.Gateway.Fingerprint) != 64 {
		return usbPlan{}, false
	}
	name, err := os.ReadFile(filepath.Join(root, "gateway-"+p.Gateway.Fingerprint+".id"))
	return p, err == nil && string(name) == id
}

func radioMembers(root string, p usbPlan) (map[int]string, bool) {
	return collectRadioMembers(root, p, false)
}

// A damaged record must not free a possibly occupied address. Keep the
// healthy nodes receiving, but block new allocations until it is repaired.
func collectRadioMembers(root string, p usbPlan, allocating bool) (map[int]string, bool) {
	nodes := map[int]string{2: p.ID}
	files, e := os.ReadDir(root)
	if e != nil {
		return nil, false
	}
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), "bridge-soil-") || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		var peer usbPlan
		var valid bool
		if f.Type().IsRegular() {
			peer, valid = readPair(root, filepath.Join(root, f.Name()))
		}
		if !valid || f.Name() != "bridge-"+peer.ID+".json" {
			if allocating {
				return nil, false
			}
			continue
		}
		if peer.Parent != p.ID {
			continue
		}
		if peer.Address < 3 || peer.Address > maxRadioNodes+1 || nodes[peer.Address] != "" || peer.Gateway.Fingerprint != p.Gateway.Fingerprint {
			return nil, false
		}
		nodes[peer.Address] = peer.ID
	}
	return nodes, true
}

func availableGateway(root, id string) (usbPlan, int, bool) {
	p, ok := primaryGateway(root, id)
	if !ok {
		return usbPlan{}, 0, false
	}
	members, ok := collectRadioMembers(root, p, true)
	if ok {
		for addr := 3; addr <= maxRadioNodes+1; addr++ {
			if members[addr] == "" {
				return p, addr, true
			}
		}
	}
	return usbPlan{}, 0, false
}

type gatewayState struct {
	port    sync.Mutex
	mu      sync.Mutex
	lease   string
	until   time.Time
	online  bool
	version string
	count   int
}

func (u *usbManager) gatewayState(id string) *gatewayState {
	v, _ := u.gateways.LoadOrStore(id, &gatewayState{})
	return v.(*gatewayState)
}
func (g *gatewayState) paused() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return time.Now().Before(g.until)
}
func (g *gatewayState) mark(online bool, version string, n int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.online = online
	if online {
		g.version = version
	}
	g.count = n
}

// The USB operation lock prevents a second enrollment from allocating the
// same address. Taking the port lock waits for the reader to leave the port.
func joinRadio(s *Server, root string, p usbPlan, child radioEnd, retry bool) string {
	failure := "gateway_unavailable"
	if retry {
		failure = "radio_retry"
	}
	parent, addr, ok := availableGateway(root, p.Parent)
	if !ok || addr != p.Address || parent.Gateway.Fingerprint != p.Gateway.Fingerprint {
		return failure
	}
	state := s.usb.gatewayState(p.Parent)
	if state.paused() {
		return failure
	}
	state.mu.Lock()
	state.until = time.Now().Add(time.Minute)
	state.mu.Unlock()
	defer func() { state.mu.Lock(); state.until = time.Time{}; state.mu.Unlock() }()
	state.port.Lock()
	defer state.port.Unlock()
	b := parent.Gateway
	b.Port = gatewayPort(b)
	gateway, e := checkEnd(b, "gateway", parent.ID)
	if e != nil {
		return failure
	}
	defer gateway.close()
	if gateway.owner != parent.ID || !multiRadio(gateway.version) || !bridgeConnected(gateway.serialLink, parent.ID) {
		return failure
	}
	if !retry && (child.owner != "new" || stagePair(s, root, p) != nil) {
		return "failed"
	}
	s.usb.setStage("gateway")
	if !registerPeer(gateway.serialLink, parent.ID, p.Address, p.ID) {
		return "radio_retry"
	}
	s.usb.setStage("connecting")
	if !child.provision(p) {
		return "radio_retry"
	}
	if os.Rename(filepath.Join(root, "pending-"+p.ID+".json"), filepath.Join(root, "bridge-"+p.ID+".json")) != nil {
		return "radio_retry"
	}
	return "waiting"
}

func registerPeer(l *serialLink, primary string, addr int, id string) bool {
	if addr < 3 || addr > maxRadioNodes+1 || len(id) != 20 || id == primary || !updateID.MatchString(id) {
		return false
	}
	line := fmt.Sprintf("TANOKAMI_PEER %d %s %s", addr, id, pairSecret(id, "radio"))
	h := hmac.New(sha256.New, []byte(pairSecret(primary, "radio")))
	h.Write([]byte(line))
	if !l.send(fmt.Sprintf("%s %x\n", line, h.Sum(nil))) {
		return false
	}
	until := time.Now().Add(3 * time.Second)
	for {
		reply, ok := l.read(until)
		if !ok {
			return false
		}
		if reply == fmt.Sprintf("TANOKAMI_PEER_OK %d %s", addr, id) {
			return true
		}
	}
}

func (s *Server) handleGateway(w http.ResponseWriter, root, action string, req usbRequest) {
	fail := func(msg string) { s.writeDetailString(w, 409, msg) }
	if action == "gateway-list" {
		var rows []map[string]any
		entries, _ := os.ReadDir(root)
		for _, entry := range entries {
			file := entry.Name()
			if !strings.HasPrefix(file, "bridge-soil-") || !strings.HasSuffix(file, ".json") {
				continue
			}
			id := strings.TrimSuffix(strings.TrimPrefix(file, "bridge-"), ".json")
			p, ok := primaryGateway(root, id)
			if !ok {
				continue
			}
			members, valid := radioMembers(root, p)
			if !valid {
				continue
			}
			g := s.usb.gatewayState(id)
			g.mu.Lock()
			rows = append(rows, map[string]any{"id": id, "name": p.Bed, "chip": p.Gateway.Chip, "count": len(members), "version": g.version, "online": g.online && g.count == len(members), "limit": maxRadioNodes})
			g.mu.Unlock()
		}
		writeJSON(w, 200, map[string]any{"gateways": rows})
		return
	}
	p, ok := primaryGateway(root, req.GatewayID)
	if !ok {
		fail("登録済みの中継機を選んでください。")
		return
	}
	g := s.usb.gatewayState(p.ID)
	if action == "gateway-pause" {
		g.mu.Lock()
		if time.Now().Before(g.until) {
			g.mu.Unlock()
			fail("この中継機は別の画面で更新中です。")
			return
		}
		token := randomHex(16)
		g.lease = token
		g.until = time.Now().Add(3 * time.Minute)
		g.mu.Unlock()
		g.port.Lock()
		g.port.Unlock()
		writeJSON(w, 200, map[string]any{"gateway": true, "target": gatewayVersion, "profile": p.Gateway.Profile, "device": p.ID, "lease": token})
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if req.Lease == "" || req.Lease != g.lease || !time.Now().Before(g.until) {
		fail("更新の有効時間が切れました。中継機を選び直してください。")
		return
	}
	switch action {
	case "gateway-image":
		if req.Device != p.ID || !req.Common || req.BoardProfile != p.Gateway.Profile || !strings.EqualFold(req.Fingerprint, p.Gateway.Fingerprint) ||
			(req.Firmware != "single" && !multiRadio(req.Firmware)) {
			fail("接続した基板と登録済みの中継機が一致しません。")
			return
		}
		g.until = time.Now().Add(5 * time.Minute)
		writeJSON(w, 200, map[string]string{"device": p.ID, "target": gatewayVersion})
	case "gateway-resume":
		g.until = time.Time{}
		g.lease = ""
		writeJSON(w, 200, map[string]bool{"started": true})
	default:
		s.writeDetailString(w, 404, "操作を確認してください。")
	}
}
