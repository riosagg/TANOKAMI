package api

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"tanokami/internal/config"
	"tanokami/internal/personal"
	"tanokami/internal/store"
)

type usbBoard struct {
	Port, Identity, Chip, Fingerprint, Profile, Protocol string
	Firmware, RadioVersion                               string
	Common                                               bool
}

func (board usbBoard) validCommon() bool {
	if board.Profile == "" {
		return board.Chip == "C3" && board.Protocol == ""
	} // v0.6 helper
	allowed, _ := pinChoices(board.Profile)
	return len(allowed) > 0 && strings.HasPrefix(board.Profile, board.Chip+"-") &&
		(board.Protocol == "BOARD" || (board.Protocol == "C3" && board.Profile == "C3-usb-4"))
}

type usbEvent struct {
	Universal bool
	CommonC3  bool
	Stage     string
	Board     usbBoard
	Occupied  []string
	Profiles  map[string]string
}
type usbRequest struct {
	GatewayID, Lease                                                     string
	ProbeMetric                                                          string
	BoardProfile, Firmware                                               string
	Common                                                               bool
	Fingerprint                                                          string
	Session, Role, Transport, Profile, SSID, Password, Bed, Crop, Device string
	Models                                                               []config.ModelSetup
	Salt                                                                 bool
}
type usbPlan struct {
	Parent                             string
	Address                            int
	ProbeMetric                        string
	ID, Manifest, Transport, Bed, Crop string
	Child, Gateway                     usbBoard
	Parts                              map[string]string
}
type usbManager struct {
	op             sync.Mutex // exactly one probe or write at a time
	mu             sync.Mutex
	session, stage string
	expires        time.Time
	occupied       []string
	child, gateway usbBoard
	profiles       map[string]string
	plan           usbPlan
	paired         sync.Map
	gateways       sync.Map
	radioOccupied  []string
	retryKey       string // memory only, protected by op
}

func (u *usbManager) identify(token string) string {
	if token != "" {
		if id, ok := u.paired.Load(sha256.Sum256([]byte(token))); ok {
			return id.(string)
		}
	}
	return ""
}
func randomHex(n int) string                { b := make([]byte, n); rand.Read(b); return hex.EncodeToString(b) }
func (u *usbManager) setStage(stage string) { u.mu.Lock(); u.stage = stage; u.mu.Unlock() }

type usbTools struct{ Root, Script, Shell string }

// Local serial enumeration. Never use browser-supplied port names.
var nativeInventory func() []string
var nativeDetect func(string, []string, string) (usbEvent, error)
var radioDetect func(string, []string, usbRequest) (usbEvent, error)
var radioUpdate func(string, string) bool
var radioStart func(*Server, string)

// PrepareRadio verifies the credentials, but opens serial ports only after
// the installer has committed the database and executable together.
func (s *Server) PrepareRadio(root string) (func(), error) {
	if runtime.GOOS == "windows" && os.Getenv("TANOKAMI_ADMIN_KEY") != "" {
		if tools, e := localUSB(); e == nil {
			root = tools.Root
			if err := loadRadioSeed(root); err != nil {
				return nil, err
			}
		}
	}
	return func() {
		if root != "" && radioStart != nil {
			radioStart(s, root)
		}
	}, nil
}

var nativeWrite func(*Server, string, usbPlan, usbRequest, bool) string

func localUSB() (usbTools, error) {
	exe, err := os.Executable()
	if err != nil || runtime.GOOS != "windows" {
		return usbTools{}, errors.New("windows")
	}
	root := filepath.Dir(exe)
	var cfg usbTools
	data, err := os.ReadFile(filepath.Join(root, "usb-tools.json"))
	if err != nil || json.Unmarshal(data, &cfg) != nil || !filepath.IsAbs(cfg.Script) || !filepath.IsAbs(cfg.Shell) ||
		!strings.EqualFold(filepath.Base(cfg.Script), "usb_dashboard.ps1") || !strings.EqualFold(filepath.Base(cfg.Shell), "pwsh.exe") {
		return usbTools{}, errors.New("tools")
	}
	cfg.Root = root
	return cfg, nil
}

// The browser can never supply an executable, a command line, a COM port,
// a device ID, a compiler flag or a receiver address. Pipe private input once.
func (tools usbTools) command(ctx context.Context) *exec.Cmd {
	cmd := exec.CommandContext(ctx, tools.Shell, "-NoLogo", "-NonInteractive", "-NoProfile", "-File", tools.Script)
	hideUSBWindow(cmd)
	cmd.Dir = tools.Root
	cmd.Env = []string{}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(v), "TANOKAMI_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	return cmd
}
func (tools usbTools) query(ctx context.Context, request any) (usbEvent, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	cmd := tools.command(ctx)
	b, err := json.Marshal(request)
	if err != nil {
		return usbEvent{}, err
	}
	cmd.Stdin = strings.NewReader(string(b) + "\n")
	raw, err := cmd.Output()
	var result usbEvent
	if err != nil || json.Unmarshal(raw, &result) != nil || result.Stage == "" {
		return result, errors.New("probe")
	}
	return result, nil
}
func (s *Server) handleUSB(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, msg string) { s.writeDetailString(w, status, msg) }
	// Independently enforce desktop identity even if general write auth is disabled.
	native := r.Context().Value(usbGrant{}) == true
	if (!native && !desktopRequest(r, windowsBrowser)) || os.Getenv("TANOKAMI_ADMIN_KEY") == "" {
		fail(403, "受信機のあるWindows PCで、管理を許可したブラウザーから開いてください。")
		return
	}
	if os.Getenv("TANOKAMI_PC_ONLY") == "1" {
		fail(503, "Windowsのスタートメニューで［TANOKAMI 子機の接続設定］を開いてください。")
		return
	}
	var tools usbTools
	var err error
	if native {
		if nativeInventory == nil || personal.Root() == "" {
			fail(503, "LAN受信を確認してください。")
			return
		}
		tools.Root = personal.Root()
	} else {
		tools, err = localUSB()
	}
	if err != nil {
		fail(503, "このPCでUSBセットアップの登録を確認してください。")
		return
	}
	var req usbRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		fail(422, "入力内容を確認してください。")
		return
	}
	u := &s.usb
	action := r.PathValue("action")
	if action == "radio-images" {
		if req.Role != "child" && req.Role != "gateway" {
			fail(422, "基板の役割を選んでください。")
			return
		}
		image := radioChild
		if req.Role == "gateway" {
			image = radioGateway
		}
		if len(image) == 0 {
			fail(503, "この受信機にはLoRaの書き込み用ファームが含まれていません。")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(image)
		return
	}
	radio := req.Transport == "lora" && (native || req.Common)
	if (native || radio) && (req.Profile != "" || (action == "update-image" && !req.Common) ||
		(action == "detect" && (!req.Common || (!radio && req.Role != "child"))) ||
		(action == "start" && !radio && req.Transport != "wifi") ||
		(radio && (req.SSID != "" || req.Password != "" || req.ProbeMetric != ""))) {
		fail(422, "共通ファームと通信方式を確認してください。")
		return
	}
	if native && !personal.Ready() && !radio && (action == "detect" || action == "start" || action == "reconnect") {
		fail(503, "Wi-Fiの子機は ./install.sh --lan で受信を有効にしてください。")
		return
	}
	if action == "status" {
		s.usbStatus(w, r)
		return
	}
	// Reloading the setup screen needs both status and the gateway list while
	// runUSB still owns the serial port. Neither query opens a port or writes.
	if action == "gateway-list" {
		s.handleGateway(w, tools.Root, action, req)
		return
	}
	if !u.op.TryLock() {
		fail(409, "別のUSB操作が進行中です。")
		return
	}
	async := false
	defer func() {
		if !async {
			u.op.Unlock()
		}
	}()
	// The HTTP lease ends at the 202 response. Acquire the background
	// lease synchronously, before handing ownership of u.op to runUSB.
	var lease *os.File
	if action == "start" || action == "reconnect" || action == "radio-retry" {
		if lease, err = desktopUpdateLease(); err != nil {
			fail(503, "アプリの更新が終わってから再試行してください。")
			return
		}
		defer func() {
			if !async && lease != nil {
				lease.Close()
			}
		}()
	}
	if strings.HasPrefix(action, "gateway-") {
		s.handleGateway(w, tools.Root, action, req)
		return
	}
	if action == "radio-retry" {
		u.mu.Lock()
		p, stage := u.plan, u.stage
		if stage != "radio_retry" || req.Device != p.ID || p.Transport != "lora" {
			u.mu.Unlock()
			fail(409, "再試行する基板を確認してください。")
			return
		}
		u.stage = "connecting"
		u.mu.Unlock()
		async = true
		go s.runUSB(tools, p, req, true, lease)
		writeJSON(w, 202, map[string]bool{"started": true})
		return
	}
	if action == "update-info" || action == "update-image" {
		s.usbUpdate(w, r, tools, req, action == "update-image")
		return
	}
	if action == "begin" {
		{
			u.mu.Lock()
			retry := u.stage == "radio_retry"
			u.mu.Unlock()
			if retry {
				fail(409, "先に中断したLoRa設定を再開してください。")
				return
			}
		}
		var event usbEvent
		var e error
		if native {
			event = usbEvent{Stage: "inventory", Occupied: nativeInventory(), Universal: true}
		} else {
			event, e = tools.query(r.Context(), map[string]any{"Action": "inventory"})
		}
		if e != nil || event.Stage != "inventory" {
			fail(503, "USBの準備ができません。このPCでセットアップの登録を確認してください。")
			return
		}
		u.retryKey = ""
		u.session = randomHex(16)
		u.expires = time.Now().Add(30 * time.Minute)
		u.occupied = event.Occupied
		u.radioOccupied = nativeInventory()
		u.profiles = event.Profiles
		u.child = usbBoard{}
		u.gateway = usbBoard{}
		u.mu.Lock()
		u.stage = ""
		u.plan = usbPlan{}
		u.mu.Unlock()
		writeJSON(w, 200, map[string]any{"session": u.session, "profiles": event.Profiles, "commonC3": event.CommonC3, "universal": event.Universal, "radioUSB": true})
		return
	}
	if action == "reconnect" {
		u.mu.Lock()
		plan, stage := u.plan, u.stage
		u.mu.Unlock()
		if req.Device == "" || req.Device != plan.ID || plan.Transport != "wifi" || (stage != "waiting" && stage != "wifi_error") {
			fail(409, "接続確認の対象が変わりました。")
			return
		}
		latest, e := s.Store.LatestReadings(r.Context(), []string{plan.ID})
		if e != nil || latest[plan.ID] != nil {
			fail(409, "受信状況を再確認してください。")
			return
		}
		if !networkValid(req) || req.Profile != "" {
			fail(422, "Wi-Fi名とパスワードを確認してください。")
			return
		}
		u.setStage("connecting")
		async = true
		go s.runUSB(tools, plan, req, true, lease)
		writeJSON(w, 202, map[string]any{"started": true})
		return
	}
	if req.Session == "" || req.Session != u.session || time.Now().After(u.expires) {
		fail(409, "接続をもう一度確認してください。")
		return
	}
	if action == "detect" {
		occupied := append([]string{}, u.occupied...)
		if radio {
			occupied = append([]string{}, u.radioOccupied...)
		}
		if req.Role == "gateway" && u.child.Identity != "" {
			occupied = append(occupied, u.child.Identity)
		} else if req.Role != "child" {
			fail(422, "先に子機を接続してください。")
			return
		}
		probe := "detect"
		if req.Common {
			_, err := hex.DecodeString(req.Fingerprint)
			if (!radio && req.Role != "child") || (req.Fingerprint != "" && (len(req.Fingerprint) != 64 || err != nil)) {
				fail(422, "書き込み先を確認してください。")
				return
			}
			probe = "common"
		}
		var event usbEvent
		var e error
		if radio {
			event, e = radioDetect(tools.Root, occupied, req)
		} else if native {
			event, e = nativeDetect(tools.Root, occupied, req.Fingerprint)
		} else {
			event, e = tools.query(r.Context(), map[string]any{"Action": probe, "Occupied": occupied})
		}
		if e != nil {
			fail(503, "基板を確認できません。データ通信対応のUSBケーブルを使用してください。")
			return
		}
		if event.Stage != "detected" {
			message := map[string]string{"permission": "USBポートを開けません。シリアル接続の権限と、他のアプリが使用中でないか確認してください。", "none": "新しい基板が見つかりません。新しい子機だけを抜き、接続確認をやり直してください。", "many": "新しくつないだ基板を1台だけにしてください。", "paired": "設定済みの子機です。新しい基板を接続してください。"}[event.Stage]
			if req.Common && event.Stage == "unknown" {
				message = "共通ファームの起動を確認できません。USBを差し直し、書き込み済みを選んでください。"
			}
			if message == "" {
				message = "対応する基板のUSB端子とケーブルを確認してください。"
			}
			fail(409, message)
			return
		}
		if event.Board.Common != req.Common || (req.Common && ((!radio && !event.Board.validCommon()) ||
			(req.Fingerprint != "" && !strings.EqualFold(event.Board.Fingerprint, req.Fingerprint)))) {
			fail(409, "書き込んだESP32を接続してください。")
			return
		}
		if req.Role == "child" {
			u.child = event.Board
			u.gateway = usbBoard{}
		} else {
			u.gateway = event.Board
		}
		writeJSON(w, 200, map[string]any{"chip": event.Board.Chip, "profile": event.Board.Profile})
		return
	}
	if action != "start" {
		fail(404, "操作を確認してください。")
		return
	}
	var parent usbPlan
	gateway := u.gateway
	var address int
	if radio && req.GatewayID != "" {
		var ok bool
		parent, address, ok = availableGateway(tools.Root, req.GatewayID)
		if !ok || !multiRadio(u.child.RadioVersion) || u.child.Protocol != "RADIO-child" {
			fail(409, "追加できません。中継機の登録台数と子機のファームを確認してください。")
			return
		}
		// Keep the session unchanged if validation fails. Linux can reassign
		// the original USB port to the new child after a restart.
		gateway = parent.Gateway
		gateway.Port = gatewayPort(gateway)
		gateway.Identity = gateway.Port
	}
	if radio && (u.child.Protocol != "RADIO-child" || gateway.Protocol != "RADIO-gateway" || u.child.Fingerprint == gateway.Fingerprint) {
		fail(409, "子機と中継機をそれぞれ確認してください。")
		return
	}
	plan, e := s.usbPlanWithGateway(r.Context(), req, gateway)
	if e != nil {
		fail(422, e.Error())
		return
	}
	if parent.ID != "" {
		plan.Parent = parent.ID
		plan.Address = address
	}
	u.session = ""
	u.mu.Lock()
	u.plan = plan
	u.stage = "building"
	if plan.Child.Common {
		u.stage = "connecting"
	}
	u.mu.Unlock()
	async = true
	go s.runUSB(tools, plan, req, false, lease)
	writeJSON(w, 202, map[string]any{"started": true})
}

func (s *Server) usbPlan(ctx context.Context, req usbRequest) (usbPlan, error) {
	return s.usbPlanWithGateway(ctx, req, s.usb.gateway)
}

func (s *Server) usbPlanWithGateway(ctx context.Context, req usbRequest, gateway usbBoard) (usbPlan, error) {
	u := &s.usb
	p := usbPlan{Child: u.child, Gateway: gateway, Transport: req.Transport, Bed: strings.TrimSpace(req.Bed), Crop: req.Crop, Parts: map[string]string{}}
	radio := p.Transport == "lora" && p.Child.Protocol == "RADIO-child" && p.Gateway.Protocol == "RADIO-gateway"
	if (p.Child.Common && !radio && (req.Transport != "wifi" || !p.Child.validCommon())) || p.Child.Identity == "" || (req.Transport != "wifi" && req.Transport != "lora") {
		return p, errors.New("新しい子機を確認してください。")
	}
	if req.Transport == "lora" {
		if p.Gateway.Identity == "" || p.Gateway.Identity == p.Child.Identity {
			return p, errors.New("中継機を別のUSB端子に接続してください。")
		}
	} else if req.Profile != "" {
		if u.profiles[req.Profile] == "" || req.Password != "" || req.SSID != "" {
			return p, errors.New("保存したWi-Fiを選び直してください。")
		}
	} else if !networkValid(req) {
		return p, errors.New("Wi-Fi名とパスワードを確認してください。")
	}
	problems := &errorList{}
	p.Bed = cleanText(p.Bed, "bed", problems)
	if p.Bed == "" || len(problems.messages) > 0 {
		return p, errors.New("設置場所を確認してください。")
	}
	crops, err := s.Settings.Crops(ctx)
	known := false
	for _, c := range crops {
		if c.Crop == p.Crop {
			known = true
			break
		}
	}
	if err != nil || !known {
		return p, errors.New("作物を選んでください。")
	}
	if req.ProbeMetric != "" {
		if req.Transport != "wifi" || len(req.Models) != 0 || req.Salt {
			return p, errors.New("試し読みはWi-Fiで、型番を選択せずに開始してください。")
		}
		if _, e := s.checkSensorType(ctx, req.ProbeMetric); e != nil {
			return p, errors.New("測定項目を確認してください。")
		}
		p.ProbeMetric = req.ProbeMetric
	} else if len(req.Models) == 0 || len(req.Models) > config.ModelCatalog.MaxPerDevice {
		return p, fmt.Errorf("センサーを1〜%d台選んでください。", config.ModelCatalog.MaxPerDevice)
	} else if p.Child.Common && len(req.Models) > config.ModelLimit(p.Child.Firmware) {
		return p, errors.New("先に最新版の共通ファームを書き込んでから、もう一度USBで確認してください。")
	}
	var parts []store.Row
	for i, m := range req.Models {
		if err := m.Validate(); err != nil {
			return p, err
		}
		def := config.ModelsByID[m.ID]
		if p.Transport == "lora" && p.Child.Chip == "C3" && (def.Port == "pulse" || def.Port == "contact") {
			return p, errors.New("子機の端子がLoRaと重なります。Wi-FiまたはS3を選んでください。")
		}
		for _, other := range req.Models[:i] {
			if other.ID == m.ID || config.SetupsConflict(m, other) {
				return p, errors.New("選んだセンサーの測定項目か端子が重複しています。")
			}
		}
		token := m.Token() + "@" + randomHex(8)
		for _, key := range def.Metrics {
			if key == "salt" && m.ID == "soil-kit" && !req.Salt {
				continue
			}
			p.Parts[key] = token
			parts = append(parts, map[string]any{"sensor_type": key, "model_config": token})
		}
	}
	p.Manifest = sensorConfigHeader(parts, "2", true)
	if _, err := config.FrameModels(p.Manifest); err != nil {
		return p, err
	}
	p.ID = "soil-node-" + randomHex(5)
	return p, nil
}

func (s *Server) bindUSB(root string, p usbPlan, key string) error {
	path := filepath.Join(root, "device-hashes.json")
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var entries map[string]string
	if json.Unmarshal(old, &entries) != nil || entries == nil || entries[p.ID] != "" {
		return errors.New("invalid registry")
	}
	digest := sha256.Sum256([]byte(key))
	entries[p.ID] = hex.EncodeToString(digest[:])
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	replace := func(b []byte) error {
		tmp, err := os.CreateTemp(root, ".usb-*.tmp")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		_, err = tmp.Write(b)
		if err == nil {
			err = tmp.Sync()
		}
		if closeErr := tmp.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		return os.Rename(tmp.Name(), path)
	}
	published := false
	err = s.Store.AddUSBNode(context.Background(), p.ID, p.Bed, p.Crop, p.Parts, func() error {
		if err := replace(data); err != nil {
			return err
		}
		published = true
		return nil
	})
	if err != nil {
		if published {
			_ = replace(old)
		}
		return err
	}
	s.usb.paired.Store(digest, p.ID)
	return nil
}

func networkValid(req usbRequest) bool {
	if len(req.SSID) < 1 || len(req.SSID) > 32 || strings.ContainsAny(req.SSID+req.Password, "\x00\r\n") || len(req.Password) < 8 || len(req.Password) > 64 {
		return false
	}
	if len(req.Password) == 64 {
		_, err := hex.DecodeString(req.Password)
		return err == nil
	}
	return true
}

func desktopUpdateLease() (*os.File, error) {
	if path := os.Getenv("TANOKAMI_UPDATE_LOCK"); path != "" {
		return os.Open(path)
	}
	return nil, nil
}

func (s *Server) runUSB(tools usbTools, p usbPlan, req usbRequest, reconnect bool, lease *os.File) {
	if lease != nil {
		defer lease.Close()
	}
	u := &s.usb
	defer u.op.Unlock()
	if p.Transport == "lora" && p.Child.Protocol == "RADIO-child" {
		u.setStage(finishPair(s, tools.Root, p, reconnect))
		return
	}
	if tools.Shell == "" && nativeWrite != nil {
		u.setStage(nativeWrite(s, tools.Root, p, req, reconnect))
		return
	}
	success := false
	defer func() {
		if !success {
			u.setStage("failed")
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	cmd := tools.command(ctx)
	input, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if cmd.Start() != nil {
		return
	}
	defer func() { input.Close(); cancel(); cmd.Wait() }()
	action, key := "write", randomHex(32)
	if reconnect {
		action, key = "reconnect", ""
	}
	network := map[string]string{"Profile": req.Profile, "Ssid": req.SSID, "Password": req.Password, "Expected": u.profiles[req.Profile]}
	if json.NewEncoder(input).Encode(map[string]any{"Action": action, "Plan": p, "Network": network, "Key": key}) != nil {
		return
	}
	bound := reconnect
	lines := bufio.NewScanner(output)
	for lines.Scan() {
		switch stage := lines.Text(); stage {
		case "building", "gateway", "writing", "connecting":
			u.setStage(stage)
		case "bind":
			if bound || s.bindUSB(tools.Root, p, key) != nil {
				return
			}
			bound = true
			if _, err = io.WriteString(input, "ok\n"); err != nil {
				return
			}
		case "done":
			if !bound {
				return
			}
			u.setStage("waiting")
			if p.Transport == "lora" && !u.startBridge(tools, p) {
				u.setStage("bridge_error")
				success = true
				return
			}
			success = true
			return
		case "changed", "protected", "wifi_error", "tool_error", "flash_error", "bridge_error":
			u.setStage(stage)
			success = true
			return
		}
	}
}

func (u *usbManager) startBridge(tools usbTools, p usbPlan) bool {
	cmd := tools.command(context.Background())
	data, _ := json.Marshal(map[string]any{"Action": "bridge", "Plan": p, "Parent": os.Getpid()})
	cmd.Stdin = strings.NewReader(string(data) + "\n")
	if cmd.Start() != nil {
		return false
	}
	go func() {
		_ = cmd.Wait()
		u.mu.Lock()
		defer u.mu.Unlock()
		if u.plan.ID == p.ID {
			u.stage = "bridge_error"
		}
	}()
	return true
}

func (s *Server) usbStatus(w http.ResponseWriter, r *http.Request) {
	u := &s.usb
	u.mu.Lock()
	stage, p := u.stage, u.plan
	u.mu.Unlock()
	result := map[string]any{"stage": stage}
	if p.ID != "" {
		result["device"] = p.ID
		result["bed"] = p.Bed
		result["transport"] = p.Transport
		if p.ProbeMetric != "" {
			result["probe_metric"] = p.ProbeMetric
		}
	}
	if stage == "waiting" || stage == "wifi_error" || stage == "bridge_error" {
		latest, err := s.Store.LatestReadings(r.Context(), []string{p.ID})
		if err != nil {
			s.writeDetailString(w, 503, "受信を確認できません。")
			return
		}
		if row := latest[p.ID]; row != nil && stage != "bridge_error" {
			observations, err := s.Store.QueryRows(r.Context(), "SELECT sensor_type,value,model_config FROM sensor_reading_values WHERE reading_id=? AND device_id=?", row["id"], p.ID)
			if err != nil {
				s.writeDetailString(w, 503, "測定値を確認できません。")
				return
			}
			values := map[string]any{}
			for _, v := range observations {
				k := strVal(v, "sensor_type")
				if p.Parts[k] != "" && p.Parts[k] == strVal(v, "model_config") && v["value"] != nil {
					values[k] = v["value"]
				}
			}
			result["values"] = values
			result["received"] = row["received_at"]
			result["stage"] = "sensor"
			if len(values) == len(p.Parts) && boolVal(row, "sensor_ok") {
				result["stage"] = "complete"
			}
		}
	}
	writeJSON(w, 200, result)
}
