package api

import (
	"net/http"
	"sync"
	"sync/atomic"
	"tanokami/internal/config"
	"time"
)

type managementGrant struct{}

type desktopControls struct {
	passwords *passwordStore
	op        sync.Mutex
	owner     desktopCheck
	paused    func() bool
	confirm   func(string) bool
	setPaused func(bool) error
	copyKey   func() error
	rotate    func() (string, error)
}

var managementQuestions = map[string]string{
	"remote-on":  "Tailscale経由で外出先からのアクセスを許可しますか？\n\n端末のDNS名が証明書の公開記録に残ります。接続には管理パスワードも必要です。受信機の再起動後も有効です。",
	"remote-off": "外出先からのアクセスを停止しますか？\n\nTANOKAMIの遠隔接続を切断します。LAN接続とほかのTailscaleサービスは継続します。",
	"setup":      "ほかのPCやスマホから管理操作に使うパスワードを設定しますか？\n\nご自身で入力した場合だけ許可してください。",
	"reset":      "管理パスワードを再設定しますか？\n\nすべての端末でパスワードによるログインが解除されます。ご自身で入力した場合だけ許可してください。",
	"copy":       "管理用APIキーをこのPCのクリップボードにコピーしますか？\n\nほかのアプリからも読み取れるため、貼り付け先を確認してください。",
	"rotate":     "管理用APIキーを再発行しますか？\n\n今のキーは使えなくなります。ほかの端末では新しいキーを入力してください。子機の設定は変わりません。",
	"disable":    "このPCでの自動認証をオフにしますか？\n\n管理操作にはパスワードまたは管理用APIキーが必要になります。バックアップや再設定には自動認証が必要です。この画面から再びオンにできます。",
	"enable":     "このWindowsユーザーの自動認証をオンにしますか？\n\nこのPCの対応ブラウザーでは管理用APIキーを入力せずに操作できます。",
}

func (s *Server) handleManagement(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	access, _ := r.Context().Value(managementGrant{}).(*atomic.Pointer[config.AccessKeys])
	m := s.management
	if access == nil || m == nil {
		s.writeDetailString(w, 403, "受信PCで操作してください。")
		return
	}
	action := r.PathValue("action")
	if action == "remote-status" || action == "remote-on" || action == "remote-off" {
		if s.remote == nil || m.paused() || m.passwords == nil {
			s.writeDetailString(w, 403, "受信PCでWindowsの自動認証を有効にしてください。")
			return
		}
		if action == "remote-status" {
			writeJSON(w, 200, s.remote.status(r.Context()))
			return
		}
	}
	question, known := managementQuestions[action]
	if !known {
		s.writeDetailString(w, 404, "操作が見つかりません。")
		return
	}
	if !m.op.TryLock() {
		s.writeDetailString(w, 409, "Windowsの確認画面を閉じてからやり直してください。")
		return
	}
	defer m.op.Unlock()
	if m.paused() != (action == "enable") {
		s.writeDetailString(w, 409, "認証状態が変わりました。画面を再読み込みしてください。")
		return
	}
	// Do not mutate credentials after the page closes or the confirmation expires.
	var input passwordInput
	if action == "setup" || action == "reset" {
		if m.passwords == nil || !passwordRequest(r) {
			s.writeDetailString(w, 403, "受信PCの設定画面から操作してください。")
			return
		}
		if !s.readPassword(w, r, &input, true) {
			return
		}
		if (m.passwords.state() == "unset") != (action == "setup") {
			s.writeDetailString(w, 409, "設定が変わりました。画面を再読み込みしてください。")
			return
		}
	}
	until := time.Now().Add(90 * time.Second)
	if !m.confirm(question) {
		writeJSON(w, 200, map[string]bool{"applied": false})
		return
	}
	if r.Context().Err() != nil || time.Now().After(until) || !desktopRequest(r, m.owner) || m.paused() != (action == "enable") {
		s.writeDetailString(w, 409, "確認をやり直してください。")
		return
	}
	var err error
	switch action {
	case "remote-on", "remote-off":
		view, err := s.remote.set(r.Context(), action == "remote-on")
		if err != nil {
			s.writeDetailString(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, view)
		return
	case "setup", "reset":
		err = m.passwords.replace(input.Password)
		if err == nil {
			clearLogin(w)
		}
	case "enable", "disable":
		err = m.setPaused(action == "disable")
		if err == nil {
			if m.passwords != nil {
				m.passwords.logout(r)
			}
			clearLogin(w)
		}
	case "copy":
		err = m.copyKey()
	case "rotate":
		if !s.usb.op.TryLock() {
			s.writeDetailString(w, 409, "USB操作の終了後にやり直してください。")
			return
		}
		defer s.usb.op.Unlock()
		var key string
		key, err = m.rotate()
		if err == nil {
			updated := access.Load().WithAdmin(key)
			access.Store(&updated)
		}
	}
	if err != nil {
		s.writeDetailString(w, 500, "操作を完了できませんでした。受信PCで設定を確認してください。")
		return
	}
	writeJSON(w, 200, map[string]bool{"applied": true})
}
