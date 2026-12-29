package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"time"
)

var exchangeID = regexp.MustCompile("^[a-f0-9]{16}$")
var replyModels = regexp.MustCompile("^v2\\|[0-9a-z.|,@+-]+$")

// Reuse the normal device authentication, validation, replay and transaction
// path. The internal request never goes over the network.
func radioReceipt(handler http.Handler, id, key, line string) string {
	return addressReceipt(handler, "0002", id, key, line)
}
func addressReceipt(handler http.Handler, addr, id, key, line string) string {
	f := strings.SplitN(line, "\t", 5)
	if len(f) != 5 || f[0] != "DATA" || f[1] != addr || !exchangeID.MatchString(f[2]) ||
		f[2] == "0000000000000000" || f[3] != id || len(f[4]) > 3799 {
		return ""
	}
	var body map[string]json.RawMessage
	if json.Unmarshal([]byte(f[4]), &body) != nil || body["readings"] != nil || body["received_at"] != nil {
		return ""
	}
	var device, boot string
	var seq int64
	if json.Unmarshal(body["device_id"], &device) != nil || device != id || json.Unmarshal(body["boot_id"], &boot) != nil ||
		strings.TrimSpace(boot) == "" || len(boot) > 64 || string(body["sequence"]) == "null" || json.Unmarshal(body["sequence"], &seq) != nil || seq < 0 {
		return ""
	}
	req := httptest.NewRequest("POST", "https://127.0.0.1:8443/api/v1/readings", strings.NewReader(f[4]))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("X-Tanokami-Sensor-Config", "2")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	prefix := "ACK\t" + addr + "\t" + f[2] + "\t"
	replay := rec.Header().Get("X-Tanokami-Replay")
	if string(body["schema_version"]) == "2" {
		if (rec.Code == 200 && replay != "stored") || rec.Code == 409 || (rec.Code == 422 && replay != "supported") {
			return ""
		}
	}
	if rec.Code == 409 || rec.Code == 422 {
		return prefix + "R\n"
	}
	var result struct {
		OK, Duplicate bool
		Accepted      int
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &result) != nil || !result.OK || (!result.Duplicate && result.Accepted != 1) {
		return ""
	}
	models := rec.Header().Get("X-Tanokami-Sensor-Config")
	if len(models) > 768 || !replyModels.MatchString(models) {
		models = ""
	}
	return fmt.Sprintf("%sA\t%d\t%s\n", prefix, time.Now().Unix(), models)
}

func bridgeProof(id, challenge string) []byte {
	h := hmac.New(sha256.New, []byte(pairSecret(id, "radio")))
	h.Write([]byte("TANOKAMI_BRIDGE " + challenge))
	return h.Sum(nil)
}
func bridgeConnected(l *serialLink, id string) bool {
	challenge := randomHex(32)
	if !l.send("TANOKAMI_BRIDGE " + challenge + "\n") {
		return false
	}
	end := time.Now().Add(3 * time.Second)
	for {
		line, ok := l.read(end)
		if !ok {
			return false
		}
		if proof, ok := strings.CutPrefix(line, "TANOKAMI_BRIDGE_OK "); ok {
			got, e := hex.DecodeString(proof)
			return e == nil && hmac.Equal(got, bridgeProof(id, challenge))
		}
	}
}

func bridgeLoop(s *Server, root string, p usbPlan) {
	handler := s.Routes()
	g := s.usb.gatewayState(p.ID)
	for {
		time.Sleep(2 * time.Second)
		if !isRadio(root, p.ID) {
			return
		}
		if !s.usb.op.TryLock() {
			continue
		}
		if g.paused() {
			s.usb.op.Unlock()
			continue
		}
		g.port.Lock()
		target := p.Gateway
		target.Port = gatewayPort(target)
		end, e := checkEnd(target, "gateway", p.ID)
		s.usb.op.Unlock()
		if e == nil {
			if end.owner == p.ID && bridgeConnected(end.serialLink, p.ID) {
				serveBridge(handler, g, root, p, end)
			}
			end.close()
		}
		g.mark(false, "", 0)
		g.port.Unlock()
	}
}
func serveBridge(handler http.Handler, g *gatewayState, root string, p usbPlan, end radioEnd) {
	members, ok := radioMembers(root, p)
	if !ok {
		return
	}
	routes := map[string]string{"0002": p.ID}
	for addr, id := range members {
		if addr == 2 {
			continue
		}
		if g.paused() {
			return
		}
		if multiRadio(end.version) && registerPeer(end.serialLink, p.ID, addr, id) {
			routes[fmt.Sprintf("%04x", addr)] = id
		} else {
			return
		}
	}
	g.mark(true, end.version, len(routes))
	nextCheck := time.Now().Add(15 * time.Second)
	for !g.paused() {
		if time.Now().After(nextCheck) {
			if !isRadio(root, p.ID) {
				return
			}
			nextCheck = time.Now().Add(15 * time.Second)
		}
		line, ok := end.read(time.Now().Add(350 * time.Millisecond))
		if !ok {
			if end.disconnected() {
				return
			}
			continue
		}
		if strings.HasPrefix(line, "# LoRa gateway ready") && len(routes) > 1 {
			return
		}
		if !strings.HasPrefix(line, "DATA\t") || len(line) < 10 {
			continue
		}
		addr := line[5:9]
		id := routes[addr]
		if id == "" {
			continue
		}
		reply := addressReceipt(handler, addr, id, pairSecret(id, "ingest"), line)
		if reply != "" && !end.send(reply) {
			return
		}
	}
}
