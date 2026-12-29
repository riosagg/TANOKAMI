package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

func init() {
	radioDetect = detectRadio
	radioStart = restoreRadios
	radioUpdate = isRadio
}

var radioSeed atomic.Pointer[string]

// Domain-separated provisioning keys. The receiver doesn't keep the plaintext
// pair key or the transport credential in any pairing file.
func pairSecret(id, purpose string) string {
	master := os.Getenv("TANOKAMI_ADMIN_KEY")
	if seed := radioSeed.Load(); seed != nil {
		master = *seed
	}
	h := hmac.New(sha256.New, []byte(master))
	fmt.Fprintf(h, "TANOKAMI/E220/1/%s/%s", purpose, id)
	return hex.EncodeToString(h.Sum(nil))
}
func isRadio(root, id string) bool {
	data, err := os.ReadFile(filepath.Join(root, "device-hashes.json"))
	var entries map[string]string
	return err == nil && json.Unmarshal(data, &entries) == nil && entries[id] == fmt.Sprintf("%x", sha256.Sum256([]byte(pairSecret(id, "ingest"))))
}

var radioHello = regexp.MustCompile("^TANOKAMI_RADIO_READY (child|gateway) ([0-9a-f]{2}(?::[0-9a-f]{2}){5}) (new|soil-node-[0-9a-f]{10}) (C3-usb-4|S3-usb-(4|8|16))( (0[.]9[.][01]))?$")

func (l *serialLink) radioInfo(role, port string) (usbBoard, string, string) {
	for attempt := 0; attempt < 12; attempt++ {
		if !l.send("TANOKAMI_RADIO_HELLO\n") {
			break
		}
		end := time.Now().Add(650 * time.Millisecond)
		for {
			line, ok := l.read(end)
			if !ok {
				break
			}
			m := radioHello.FindStringSubmatch(line)
			if m == nil || m[1] != role {
				continue
			}
			return usbBoard{Chip: m[4][:2], Profile: m[4], Port: port, Identity: port, Protocol: "RADIO-" + role, Common: true, RadioVersion: m[7], Firmware: radioChildTarget, Fingerprint: fmt.Sprintf("%X", sha256.Sum256([]byte(m[2])))}, m[2], m[3]
		}
	}
	return usbBoard{}, "", ""
}
func newPort(occupied []string) (string, string) {
	var target string
	for _, port := range nativeInventory() {
		if slices.Contains(occupied, port) {
			continue
		}
		if target != "" {
			return "", "many"
		}
		target = port
	}
	if target == "" {
		return "", "none"
	}
	return target, ""
}
func detectRadio(root string, occupied []string, req usbRequest) (usbEvent, error) {
	name, stage := newPort(occupied)
	if stage != "" {
		return usbEvent{Stage: stage}, nil
	}
	if portKind(name) != "usb" {
		return usbEvent{Stage: "unknown"}, nil
	}
	l, err := openBoard(name)
	if err != nil {
		return usbEvent{Stage: "permission"}, nil
	}
	defer l.close()
	b, _, owner := l.radioInfo(req.Role, name)
	if owner == "" || (req.Fingerprint != "" && !strings.EqualFold(req.Fingerprint, b.Fingerprint)) {
		return usbEvent{Stage: "unknown"}, nil
	}
	if owner != "new" {
		return usbEvent{Stage: "paired"}, nil
	}
	for _, prefix := range []string{"board-", "gateway-"} {
		if _, e := os.Lstat(filepath.Join(root, prefix+b.Fingerprint+".id")); !os.IsNotExist(e) {
			return usbEvent{Stage: "paired"}, nil
		}
	}
	return usbEvent{Stage: "detected", Board: b}, nil
}

type radioEnd struct {
	*serialLink
	role, mac, owner, version string
}

func checkEnd(b usbBoard, role, id string) (radioEnd, error) {
	var end radioEnd
	if portKind(b.Port) != "usb" {
		return end, errors.New("port")
	}
	l, err := openBoard(b.Port)
	if err != nil {
		return end, err
	}
	live, mac, owner := l.radioInfo(role, b.Port)
	if live.Fingerprint != b.Fingerprint || live.Profile != b.Profile || (owner != "new" && owner != id) {
		l.close()
		return end, errors.New("changed")
	}
	return radioEnd{l, role, mac, owner, live.RadioVersion}, nil
}
func (e radioEnd) provision(p usbPlan) bool {
	if e.owner == p.ID {
		return true
	}
	if e.owner != "new" {
		return false
	}
	manifest := p.Manifest
	if e.role == "child" && p.Parent != "" {
		manifest = fmt.Sprintf("%d:%s", p.Address, p.Manifest)
	}
	line := fmt.Sprintf("TANOKAMI_RADIO_SET %s %s %s %s %s\n", e.role, e.mac, p.ID, pairSecret(p.ID, "radio"), manifest)
	for len(line) > 0 {
		n := min(48, len(line))
		if !e.send(line[:n]) {
			return false
		}
		line = line[n:]
		time.Sleep(25 * time.Millisecond)
	}
	until := time.Now().Add(7 * time.Second)
	for {
		line, ok := e.read(until)
		if !ok {
			return false
		}
		if line == "TANOKAMI_RADIO_SAVED" {
			return true
		}
	}
}

func stagePair(s *Server, root string, p usbPlan) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	files := map[string][]byte{"board-" + p.Child.Fingerprint + ".id": []byte(p.ID), "gateway-" + p.Gateway.Fingerprint + ".id": []byte(p.ID), "pending-" + p.ID + ".json": data}
	if p.Parent != "" {
		delete(files, "gateway-"+p.Gateway.Fingerprint+".id")
	}
	var created []string
	committed := false
	defer func() {
		if !committed {
			for _, name := range created {
				os.Remove(name)
			}
		}
	}()
	for name, body := range files {
		path := filepath.Join(root, name)
		f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		created = append(created, path)
		_, e = f.Write(body)
		if e == nil {
			e = f.Sync()
		}
		if err = f.Close(); err != nil {
			return err
		}
		if e != nil {
			return e
		}
	}
	if err = s.bindUSB(root, p, pairSecret(p.ID, "ingest")); err != nil {
		return err
	}
	committed = true
	return nil
}
func pairRadio(s *Server, root string, p usbPlan) string {
	return finishPair(s, root, p, false)
}
func finishPair(s *Server, root string, p usbPlan, restore bool) string {
	failure := "changed"
	if restore {
		failure = "radio_retry"
	}
	child, err := checkEnd(p.Child, "child", p.ID)
	if err != nil {
		return failure
	}
	defer child.close()
	if p.Parent != "" {
		return joinRadio(s, root, p, child, restore)
	}
	gateway, err := checkEnd(p.Gateway, "gateway", p.ID)
	if err != nil {
		return failure
	}
	defer gateway.close()
	if !restore {
		if child.owner != "new" || gateway.owner != "new" || stagePair(s, root, p) != nil {
			return "failed"
		}
	}
	s.usb.setStage("gateway")
	if !gateway.provision(p) {
		return "radio_retry"
	}
	s.usb.setStage("connecting")
	if !child.provision(p) {
		return "radio_retry"
	}
	if os.Rename(filepath.Join(root, "pending-"+p.ID+".json"), filepath.Join(root, "bridge-"+p.ID+".json")) != nil {
		return "radio_retry"
	}
	go bridgeLoop(s, root, p)
	return "waiting"
}

var radioFingerprint = regexp.MustCompile("^[A-F0-9]{64}$")

func readPair(root, file string) (usbPlan, bool) {
	data, err := os.ReadFile(file)
	var p usbPlan
	if err != nil || json.Unmarshal(data, &p) != nil || !updateID.MatchString(p.ID) || p.Transport != "lora" ||
		!isRadio(root, p.ID) || p.Child.Protocol != "RADIO-child" || p.Gateway.Protocol != "RADIO-gateway" ||
		!radioFingerprint.MatchString(p.Child.Fingerprint) || !radioFingerprint.MatchString(p.Gateway.Fingerprint) ||
		p.Child.Fingerprint == p.Gateway.Fingerprint || p.Manifest == "" || strings.ContainsAny(p.Manifest, "\r\n") {
		return p, false
	}
	return p, true
}
func restoreRadios(s *Server, root string) {
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || (!strings.HasPrefix(name, "bridge-soil-") && !strings.HasPrefix(name, "pending-soil-")) {
			continue
		}
		p, ok := readPair(root, filepath.Join(root, name))
		if !ok {
			continue
		}
		if name == "bridge-"+p.ID+".json" && p.Parent == "" {
			go bridgeLoop(s, root, p)
		}
		if name == "pending-"+p.ID+".json" {
			s.usb.plan = p
			s.usb.stage = "radio_retry"
		}
	}
}
