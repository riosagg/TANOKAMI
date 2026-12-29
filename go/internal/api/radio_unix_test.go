//go:build linux || darwin

package api

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"tanokami/internal/config"
	"tanokami/internal/store"
)

func TestRadioPairReceiptUpdate(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-admin")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", "")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "usb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err = db.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	s := New(db, nil)
	crops, err := s.Settings.Crops(ctx)
	if err != nil || len(crops) == 0 {
		t.Fatal("crops")
	}
	s.usb.child = usbBoard{Identity: "port1", Port: "port1", Chip: "C3", Profile: "C3-usb-4", Protocol: "RADIO-child", Common: true, Firmware: radioChildTarget, Fingerprint: strings.Repeat("A", 64)}
	s.usb.gateway = usbBoard{Identity: "port2", Port: "port2", Chip: "S3", Profile: "S3-usb-8", Protocol: "RADIO-gateway", Common: true, Firmware: radioChildTarget, Fingerprint: strings.Repeat("B", 64)}
	p, err := s.usbPlan(ctx, usbRequest{Transport: "lora", Bed: "test", Crop: crops[0].Crop, Models: []config.ModelSetup{{ID: "soil-kit"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "device-hashes.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = stagePair(s, root, p); err != nil {
		t.Fatal(err)
	}
	key := pairSecret(p.ID, "ingest")
	if key == pairSecret(p.ID, "radio") {
		t.Fatal("credential separation")
	}
	pending := filepath.Join(root, "pending-"+p.ID+".json")
	raw, err := os.ReadFile(pending)
	if err != nil || strings.Contains(string(raw), key) || strings.Contains(string(raw), pairSecret(p.ID, "radio")) {
		t.Fatal("unexpected credentials")
	}
	if stored, ok := readPair(root, pending); !ok || stored.ID != p.ID {
		t.Fatal("restore")
	}
	req := usbRequest{Device: p.ID, Common: true, Firmware: radioChildTarget, Fingerprint: p.Child.Fingerprint, BoardProfile: p.Child.Profile, Transport: "lora"}
	check := func(status int) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", nil)
		s.usbUpdate(w, r.WithContext(context.WithValue(ctx, usbGrant{}, true)), usbTools{Root: root}, req, true)
		if w.Code != status {
			t.Fatalf("update: %d %s", w.Code, w.Body.String())
		}
	}
	check(409)
	if err = os.Rename(pending, filepath.Join(root, "bridge-"+p.ID+".json")); err != nil {
		t.Fatal(err)
	}
	check(200)
	req.Common, req.Firmware = false, legacyTarget
	check(409)
	req.Common, req.Firmware = true, radioChildTarget
	req.Transport = "wifi"
	check(409)
	req.Transport = "lora"
	req.Fingerprint = p.Gateway.Fingerprint
	check(409)
	req.Fingerprint = p.Child.Fingerprint
	req.BoardProfile = p.Gateway.Profile
	check(409)
	h := s.Routes()
	frame := fmt.Sprintf("DATA\t0002\t0000000000000001\t%s\t{\"device_id\":%q,\"boot_id\":\"abc\",\"sequence\":1,\"moist\":21.3,\"sensor_ok\":true}", p.ID, p.ID)
	if radioReceipt(h, p.ID, "wrong", frame) != "" || radioReceipt(h, p.ID, key, strings.Replace(frame, p.ID, "different", 1)) != "" {
		t.Fatal("unexpected ACK")
	}
	for i := 0; i < 2; i++ {
		got := radioReceipt(h, p.ID, key, frame)
		if !strings.HasPrefix(got, "ACK\t0002\t0000000000000001\tA\t") || !strings.Contains(got, "\tv2|") {
			t.Fatalf("receipt %d: %q", i, got)
		}
	}
	stamp := time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339)
	replay := fmt.Sprintf("DATA\t0002\t0000000000000002\t%s\t{\"schema_version\":2,\"device_id\":%q,\"boot_id\":\"earlier\",\"sequence\":2,\"timestamp\":%q,\"soil_temperature_c\":null,\"soil_moisture_pct\":0,\"interval_minutes\":5,\"sensor_ok\":false}", p.ID, p.ID, stamp)
	for i := 0; i < 2; i++ {
		if !strings.HasPrefix(radioReceipt(h, p.ID, key, replay), "ACK\t0002\t0000000000000002\tA\t") {
			t.Fatal("history ACK")
		}
	}
	rows, e := db.QueryRows(ctx, "SELECT * FROM readings WHERE device_id=?", p.ID)
	if e != nil || len(rows) != 2 {
		t.Fatalf("stored %d %v", len(rows), e)
	}
	// A damaged pairing must not turn an assigned address into a free slot.
	broken := filepath.Join(root, "bridge-soil-node-123456789a.json")
	if err := os.WriteFile(broken, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := availableGateway(root, p.ID); ok {
		t.Fatal("allocated despite an unreadable registration")
	}
	if members, ok := radioMembers(root, p); !ok || members[2] != p.ID {
		t.Fatal("lost existing route")
	}
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	// Assign every slot and exercise a full gateway restart over the USB wire.
	ids := map[int]string{2: p.ID}
	for i := 3; i <= 9; i++ {
		primary, address, ok := availableGateway(root, p.ID)
		if !ok || primary.ID != p.ID || address != i {
			t.Fatal("slot", i)
		}
		node := p
		node.ID = fmt.Sprintf("soil-node-%010d", i)
		node.Parent = p.ID
		node.Address = address
		node.Child.Fingerprint = fmt.Sprintf("%064X", i)
		if err = stagePair(s, root, node); err != nil {
			t.Fatal(err)
		}
		if err = os.Rename(filepath.Join(root, "pending-"+node.ID+".json"), filepath.Join(root, "bridge-"+node.ID+".json")); err != nil {
			t.Fatal(err)
		}
		ids[i] = node.ID
	}
	if _, _, ok := availableGateway(root, p.ID); ok {
		t.Fatal("accepted ninth child")
	}
	fd, e := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if e != nil {
		t.Fatal(e)
	}
	if e = unix.SetNonblock(fd[0], true); e != nil {
		t.Fatal(e)
	}
	defer unix.Close(fd[0])
	peer := os.NewFile(uintptr(fd[1]), "multi")
	defer peer.Close()
	receiver := s.usb.gatewayState(p.ID)
	done := make(chan bool, 1)
	go func() {
		serveBridge(h, receiver, root, p, radioEnd{&serialLink{fd: fd[0]}, "gateway", "", p.ID, gatewayVersion})
		done <- true
	}()
	in := bufio.NewScanner(peer)
	seen := map[string]bool{}
	for i := 3; i <= 9; i++ {
		if !in.Scan() {
			t.Fatal("missing route")
		}
		fields := strings.Fields(in.Text())
		if len(fields) != 5 || fields[0] != "TANOKAMI_PEER" || len(fields[1]) != 1 || seen[fields[2]] || ids[int(fields[1][0]-'0')] != fields[2] || fields[3] != pairSecret(fields[2], "radio") {
			t.Fatal("route mismatch")
		}
		seen[fields[2]] = true
		mac := hmac.New(sha256.New, []byte(pairSecret(p.ID, "radio")))
		mac.Write([]byte(strings.Join(fields[:4], " ")))
		if len(in.Text()) != 166 || hex.EncodeToString(mac.Sum(nil)) != fields[4] {
			t.Fatal("MAC mismatch")
		}
		fmt.Fprintln(peer, "TANOKAMI_PEER_OK "+fields[1]+" "+fields[2])
	}
	// A valid frame on a different address must not advance that node's cursor.
	fmt.Fprintln(peer, strings.Replace(frame, "0002\t", "0003\t", 1))
	for i := 3; i <= 9; i++ {
		next := strings.ReplaceAll(strings.Replace(frame, "0002\t", fmt.Sprintf("%04x\t", i), 1), p.ID, ids[i])
		fmt.Fprintln(peer, next)
		if !in.Scan() || !strings.HasPrefix(in.Text(), fmt.Sprintf("ACK\t%04x\t", i)) {
			t.Fatal("incorrect routing", i)
		}
	}
	rows, e = db.QueryRows(ctx, "SELECT DISTINCT device_id FROM readings")
	if e != nil || len(rows) != 8 {
		t.Fatal("missing readings")
	}
	t.Setenv("TANOKAMI_PERSONAL", root)
	t.Setenv("TANOKAMI_PC_ONLY", "")
	s.usb.op.Lock()
	for _, action := range []string{"gateway-list", "gateway-pause"} {
		r := httptest.NewRequest("POST", "/api/v1/usb/"+action, strings.NewReader("{}"))
		r.SetPathValue("action", action)
		w := httptest.NewRecorder()
		s.handleUSB(w, r.WithContext(context.WithValue(ctx, usbGrant{}, true)))
		if action == "gateway-list" && w.Code != 200 || action == "gateway-pause" && w.Code != 409 {
			t.Fatalf("busy %s: %d", action, w.Code)
		}
	}
	s.usb.op.Unlock()
	gatewayReq := usbRequest{GatewayID: p.ID}
	call := func(action string, code int) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		s.handleGateway(w, root, action, gatewayReq)
		if w.Code != code {
			t.Fatalf("%s %d", action, w.Code)
		}
		var result map[string]any
		json.Unmarshal(w.Body.Bytes(), &result)
		return result
	}
	call("gateway-list", 200)
	pause := call("gateway-pause", 200)
	call("gateway-pause", 409)
	call("gateway-image", 409)
	gatewayReq.Lease = pause["lease"].(string)
	gatewayReq.Device = p.ID
	gatewayReq.Common = true
	gatewayReq.Firmware = "single"
	gatewayReq.BoardProfile = p.Gateway.Profile
	gatewayReq.Fingerprint = p.Child.Fingerprint
	call("gateway-image", 409)
	gatewayReq.Fingerprint = p.Gateway.Fingerprint
	call("gateway-image", 200)
	gatewayReq.Firmware = "0.9.0"
	call("gateway-image", 200)
	gatewayReq.Firmware = gatewayVersion
	call("gateway-image", 200)
	gatewayReq.Firmware = "0.9.2"
	call("gateway-image", 409)
	gatewayReq.Firmware = gatewayVersion
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("reader did not release")
	}
	call("gateway-resume", 200)
	call("gateway-image", 409)
}

func TestRadioProvision(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-admin")
	p := usbPlan{ID: "soil-node-0123456789", Manifest: "v2|8"}
	for _, role := range []string{"child", "gateway"} {
		fds, e := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
		if e != nil {
			t.Fatal(e)
		}
		defer unix.Close(fds[0])
		if e = unix.SetNonblock(fds[0], true); e != nil {
			t.Fatal(e)
		}
		peer := os.NewFile(uintptr(fds[1]), "new")
		board := radioEnd{&serialLink{fd: fds[0]}, role, "01:23:45:67:89:ab", "new", gatewayVersion}
		manifest := p.Manifest
		if role == "child" {
			p.Parent = "soil-node-2222222222"
			p.Address = 3
			manifest = "3:" + manifest
		}
		expected := strings.Join([]string{"TANOKAMI_RADIO_SET", role, board.mac, p.ID, pairSecret(p.ID, "radio"), manifest}, " ")
		go func() {
			defer peer.Close()
			in := bufio.NewScanner(peer)
			if in.Scan() && in.Text() == expected {
				fmt.Fprintln(peer, "TANOKAMI_RADIO_SAVED")
			}
		}()
		if !board.provision(p) {
			t.Fatal("provision", role)
		}
		board.owner = p.ID
		if !board.provision(p) {
			t.Fatal("resume")
		}
		board.owner = "soil-node-1111111111"
		if board.provision(p) {
			t.Fatal("foreign owner")
		}
	}
}

func TestRadioGatewayProof(t *testing.T) {
	t.Setenv("TANOKAMI_ADMIN_KEY", "test-admin")
	for _, correct := range []bool{false, true} {
		fd, e := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
		if e != nil {
			t.Fatal(e)
		}
		if e = unix.SetNonblock(fd[0], true); e != nil {
			t.Fatal(e)
		}
		defer unix.Close(fd[0])
		peer := os.NewFile(uintptr(fd[1]), "gateway")
		go func() {
			defer peer.Close()
			in := bufio.NewScanner(peer)
			if !in.Scan() || in.Text() != "TANOKAMI_RADIO_HELLO" {
				return
			}
			version := ""
			if correct {
				version = " 0.9.0"
			}
			fmt.Fprintln(peer, "TANOKAMI_RADIO_READY gateway 01:23:45:67:89:ab soil-node-0123456789 S3-usb-8"+version)
			if !in.Scan() {
				return
			}
			challenge := strings.TrimPrefix(in.Text(), "TANOKAMI_BRIDGE ")
			if len(challenge) != 64 {
				return
			}
			if !correct {
				challenge = "other"
			}
			fmt.Fprintln(peer, "TANOKAMI_BRIDGE_OK "+hex.EncodeToString(bridgeProof("soil-node-0123456789", challenge)))
		}()
		l := &serialLink{fd: fd[0]}
		board, _, owner := l.radioInfo("gateway", "test")
		if owner != "soil-node-0123456789" || board.Profile != "S3-usb-8" || (multiRadio(board.RadioVersion)) != correct || bridgeConnected(l, owner) != correct {
			t.Fatal("unexpected handshake")
		}
		if _, ok := l.read(time.Now().Add(time.Millisecond)); ok {
			t.Fatal("trailing data")
		}
	}
}
