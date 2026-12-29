package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const commonTarget = "0.8.4"
const radioChildTarget = "0.8.3"
const legacyTarget = "0.5.7"

var updateID = regexp.MustCompile(`^soil-[a-z0-9][a-z0-9-]{0,57}$`)

func registeredForUpdate(root, id string) bool {
	if !updateID.MatchString(id) {
		return false
	}
	data, err := os.ReadFile(filepath.Join(root, "device-hashes.json"))
	var keys map[string]string
	if err != nil || json.Unmarshal(data, &keys) != nil {
		return false
	}
	b, err := hex.DecodeString(keys[id])
	return err == nil && len(b) == sha256.Size
}

// Early individual builds have no board mapping. The updater checks the
// live device ID on the same open serial connection as the ROM probe.
func updateBoardOK(root, id string, req usbRequest) bool {
	b, err := hex.DecodeString(req.Fingerprint)
	if err != nil || len(b) != sha256.Size {
		return false
	}
	fp := strings.ToUpper(req.Fingerprint)
	if req.Common {
		if req.Firmware != "0.6.0" && req.Firmware != "0.7.0" && req.Firmware != "0.7.1" && req.Firmware != "0.8.0" && req.Firmware != "0.8.1" && req.Firmware != "0.8.2" && req.Firmware != "0.8.3" && req.Firmware != commonTarget {
			return false
		}
		if req.Firmware == "0.6.0" && req.BoardProfile != "C3-usb-4" {
			return false
		}
		if a, _ := pinChoices(req.BoardProfile); len(a) == 0 {
			return false
		}
	} else if (req.Firmware != "0.5.0" && req.Firmware != "0.5.1" && req.Firmware != "0.5.2" && req.Firmware != "0.5.3" && req.Firmware != "0.5.4" && req.Firmware != "0.5.5" && req.Firmware != "0.5.6" && req.Firmware != legacyTarget) || (req.BoardProfile != "C3-usb-4" && req.BoardProfile != "S3-usb-4") {
		return false
	}
	files, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	matched := false
	for _, file := range files {
		name := strings.ToLower(file.Name())
		if !strings.HasPrefix(name, "board-") || !strings.HasSuffix(name, ".id") {
			continue
		}
		owner, err := os.ReadFile(filepath.Join(root, file.Name()))
		if err != nil {
			return false
		}
		same := strings.EqualFold(file.Name(), "board-"+fp+".id")
		if same != (strings.TrimSpace(string(owner)) == id) {
			return false
		}
		if same {
			matched = true
		}
	}
	return matched || !req.Common
}

// handleUSB checks local USB authorization and holds the USB lock.
// This path never enrolls devices, rewrites keys or opens a COM port.
func (s *Server) usbUpdate(w http.ResponseWriter, r *http.Request, tools usbTools, req usbRequest, prepare bool) {
	fail := func(code int, msg string) { s.writeDetailString(w, code, msg) }
	ctx := r.Context()
	dev, err := s.resolveDevice(ctx, req.Device)
	if err != nil {
		s.writeServerError(w, "登録情報を確認できません", err)
		return
	}
	if dev == nil {
		fail(404, "登録済みの子機を選択してください。")
		return
	}
	id := strVal(dev, "device_id")
	if !registeredForUpdate(tools.Root, id) {
		fail(409, "子機専用鍵の登録を確認できません。")
		return
	}
	rows, err := s.Store.QueryRows(ctx, "SELECT profile,applied,staged,desired FROM device_pins WHERE device_id=?", id)
	if err != nil {
		s.writeServerError(w, "ピン設定を確認できません", err)
		return
	}
	if len(rows) != 0 {
		row := rows[0]
		if strVal(row, "applied") != strVal(row, "staged") || strVal(row, "applied") != strVal(row, "desired") {
			fail(409, "先にセンサーの接続ピンの変更を完了してください。")
			return
		}
		if prepare && (!req.Common || strVal(row, "profile") != req.BoardProfile) {
			fail(409, "登録された基板と一致しません。")
			return
		}
	}
	transport := "wifi"
	if radioUpdate != nil {
		path := filepath.Join(tools.Root, "bridge-"+id+".json")
		if radioUpdate(tools.Root, id) {
			transport = "lora"
			// Radio enrollments must never fall through to the legacy Wi-Fi builder.
			plan, valid := readPair(tools.Root, path)
			if !valid || plan.ID != id ||
				(prepare && (!req.Common || !strings.EqualFold(plan.Child.Fingerprint, req.Fingerprint) || plan.Child.Profile != req.BoardProfile)) {
				fail(409, "LoRa子機を確認できません。ペア設定と接続した基板を確認してください。")
				return
			}
		} else if _, err := os.Lstat(path); !os.IsNotExist(err) {
			fail(409, "LoRaの登録情報を照合できません。")
			return
		}
	}
	target := commonTarget
	if transport == "lora" {
		target = radioChildTarget
	}
	if prepare && s.ota.busy(id, s.now()) {
		fail(409, "Wi-Fi更新が完了するか、予約を取り消してからお試しください。")
		return
	}
	if !prepare {
		info := map[string]any{"device": id, "common": target, "legacy": legacyTarget}
		if r.Context().Value(usbGrant{}) == true || transport == "lora" {
			info["transport"] = transport
		}
		writeJSON(w, 200, info)
		return
	}
	if ((r.Context().Value(usbGrant{}) == true || transport == "lora" || req.Transport == "lora") && req.Transport != transport) || req.Device != id || !updateBoardOK(tools.Root, id, req) {
		fail(409, "登録された基板と更新対象を照合できません。")
		return
	}
	if req.Common {
		writeJSON(w, 200, map[string]any{"device": id, "target": target})
		return
	}
	// Only the receiver's public CA, origin and canonical device ID are compiled.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(12 * time.Minute))
	buildCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := tools.command(buildCtx)
	chip := strings.Split(req.BoardProfile, "-")[0]
	packet, _ := json.Marshal(map[string]any{"Action": "legacyImage", "Plan": map[string]string{"ID": id, "Chip": chip}})
	cmd.Stdin = bytes.NewReader(append(packet, '\n'))
	raw, err := cmd.Output()
	var out struct {
		Stage, Table string
		App          []byte
	}
	expected := byte(5)
	if chip == "S3" {
		expected = 9
	}
	if err != nil || len(raw) > 2<<20 || json.Unmarshal(raw, &out) != nil || out.Stage != "image" ||
		len(out.App) < 1024 || len(out.App) > 0x140000 || out.App[0] != 0xe9 || out.App[12] != expected || out.App[13] != 0 ||
		!bytes.Contains(out.App, []byte("TANOKAMI_UPDATE_READY")) || !bytes.Contains(out.App, []byte("usbWifi1")) ||
		!bytes.Contains(out.App, []byte("X-Tanokami-Probe-Limit")) || !bytes.Contains(out.App, []byte(legacyTarget)) || !bytes.Contains(out.App, []byte(id)) || len(out.Table) != 64 {
		fail(503, "個別版の準備に失敗しました。Arduino CLI、ボード定義とUSB連携ツールを確認してください。")
		return
	}
	sum := sha256.Sum256(out.App)
	writeJSON(w, 200, map[string]any{"device": id, "target": legacyTarget, "app": out.App, "sha256": hex.EncodeToString(sum[:]), "table": strings.ToLower(out.Table)})
}
