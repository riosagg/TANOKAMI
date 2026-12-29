package api

// 認証（API_CONTRACT.md §1）。
//
// 管理鍵は全書き込み、子機鍵は自機の計測送信に使用する。GET は公開する。
// 鍵なしの待ち受け制限は起動時に検査する。
//
// Go版にはWindows管理画面専用の操作も含む。
// 新しい書き込みルートを足すときは、ここにも登録すること（LESSON 3）。

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"

	"tanokami/internal/config"
	"tanokami/internal/personal"
	"tanokami/internal/settings"
)

// protectedWrites は書き込み認証を要求するルート（method + pattern）。
var protectedWrites = map[string]bool{
	"POST /api/v1/auth/{action}":                               true,
	"POST /api/v1/management/{action}":                         true,
	"POST /api/v1/ota/{action}":                                true,
	"POST /api/v1/weather/{action}":                            true,
	"POST /api/v1/backups/{action}":                            true,
	"POST /api/v1/devices/{device_id}/probe":                   true,
	"POST /api/v1/usb/{action}":                                true,
	"POST /api/v1/readings":                                    true,
	"POST /api/v1/devices":                                     true,
	"PATCH /api/v1/devices/{device_id}":                        true,
	"DELETE /api/v1/devices/{device_id}":                       true,
	"PUT /api/v1/devices/{device_id}/pins":                     true,
	"POST /api/v1/devices/{device_id}/sensors":                 true,
	"PATCH /api/v1/devices/{device_id}/sensors/{sensor_type}":  true,
	"DELETE /api/v1/devices/{device_id}/sensors/{sensor_type}": true,
	"POST /api/v1/devices/{device_id}/calibrations":            true,
	"POST /api/v1/alerts/{alert_id}/ack":                       true,
	"POST /api/v1/sensor-types":                                true,
	"DELETE /api/v1/sensor-types/{key}":                        true,
	"PATCH /api/v1/settings/farm":                              true,
	"POST /api/v1/settings/crops":                              true,
	"DELETE /api/v1/settings/crops/{crop}":                     true,
	"PATCH /api/v1/settings/thresholds":                        true,
	"POST /api/v1/admin/run-monitor":                           true,
	// レジスタマップ（D-20 / D-21）。書き込み系なので保護対象（LESSON 3）
	"POST /api/v1/devices/{device_id}/register-map":        true,
	"DELETE /api/v1/devices/{device_id}/register-map":      true,
	"POST /api/v1/devices/{device_id}/register-map/verify": true,
	"POST /api/v1/llm/config":                              true,
	"POST /api/v1/llm/test":                                true,
	"POST /api/v1/llm/chat":                                true,
	"POST /api/v1/llm/reindex":                             true,
	"POST /api/v1/llm/documents":                           true,
	"PATCH /api/v1/llm/documents/{doc_id}":                 true,
	"DELETE /api/v1/llm/documents/{doc_id}":                true,
}

// ProtectedWriteCount は保護対象の本数（テスト・ドキュメント用）。
func ProtectedWriteCount() int { return len(protectedWrites) }

// AuthHandler は ミドルウェアを外から適用するための公開ラッパー。
func (s *Server) AuthHandler(next http.Handler) http.Handler {
	return s.authMiddleware(next)
}

// RequestScope はリクエスト内キャッシュを用意するミドルウェア。
//
// Python 版の `settings_cache_scope` ミドルウェアと同じ役割。
// 1リクエストの中で設定（しきい値・作物・圃場）を何度読んでも DB 接続は1回で済む。
// 書き込み系ハンドラは保存後に settings.Invalidate を呼び、同じリクエストでも新しい値を返す。
func (s *Server) RequestScope(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Restore must not split a multi-step update or an incoming measurement.
		if r.Method != "GET" && r.Method != "HEAD" && !strings.HasPrefix(r.URL.Path, "/api/v1/backups/") && !strings.HasPrefix(r.URL.Path, "/api/v1/weather/") && !strings.HasPrefix(r.URL.Path, "/api/v1/management/") {
			s.dataGate.RLock()
			defer s.dataGate.RUnlock()
		}
		ctx := settings.RequestScope(r.Context())
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// authMiddleware は書き込み系の認証を行う。
//
// Python 版は FastAPI の `Depends(require_api_key)` を個別ルートに付けているが、
// Go では**ミドルウェアで一括**にする。ルートごとに付け忘れる余地を減らすため。
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return s.authWithDesktop(next, windowsBrowser)
}

// Windows の本人確認と同一オリジンの検査は別々に行う。転送ヘッダーは信用しない。
type desktopCheck func(client, server netip.AddrPort) bool

func sameSiteUI(r *http.Request) bool {
	if (r.TLS == nil && remoteScope(r) == "") || len(r.Header.Values("Sec-Fetch-Site")) != 1 ||
		len(r.Header.Values("X-Tanokami-UI")) != 1 || len(r.Header.Values("Origin")) > 1 ||
		r.Header.Get("Sec-Fetch-Site") != "same-origin" ||
		r.Header.Get("X-Tanokami-UI") != "1" || len(r.Header.Values("X-Api-Key")) != 0 {
		return false
	}
	for name := range r.Header {
		if name == "Forwarded" || strings.HasPrefix(name, "X-Forwarded-") || name == "X-Real-Ip" {
			return false
		}
	}
	return true
}

func desktopRequest(r *http.Request, check desktopCheck) bool {
	if remoteScope(r) != "" || !sameSiteUI(r) {
		return false
	}
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if !ok || err != nil || !peer.Addr().Is4() || local.AddrPort().Addr().Unmap() != peer.Addr() {
		return false
	}
	server := netip.AddrPortFrom(peer.Addr(), local.AddrPort().Port())
	host := server.String()
	if server.Port() == 443 {
		host = server.Addr().String()
	}
	origin := r.Header.Get("Origin")
	if r.Host != host || ((r.Method != http.MethodGet || origin != "") && origin != "https://"+host) {
		return false
	}
	return check(peer, server)
}

type usbGrant struct{}

func personalRequest(r *http.Request) bool {
	root := personal.Root()
	return root != "" && r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/api/v1/usb/") && len(r.Header.Values("X-Tanokami-USB")) == 1 &&
		desktopRequest(r, func(client, server netip.AddrPort) bool { return client.Addr().IsLoopback() && server.Port() == 8443 }) &&
		personal.CheckUSB(root, r.Header.Get("X-Tanokami-USB"))
}

func (s *Server) authWithDesktop(next http.Handler, check desktopCheck) http.Handler {
	keys, configErr := config.LoadAccessKeys()
	var current atomic.Pointer[config.AccessKeys]
	current.Store(&keys)
	var passwords *passwordStore
	if s.management != nil {
		passwords = s.management.passwords
	}
	protected := http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys := current.Load()
		if r.Method == http.MethodGet && (r.URL.Path == "/api/v1/settings" || (r.URL.Path == "/api/v1/data.js" && r.Header.Get("X-Tanokami-UI") == "1")) {
			mode := "disabled"
			if configErr != nil {
				mode = "error"
			} else if keys.Enabled() {
				mode = "api-key"
				if passwords != nil && passwordRequest(r) {
					w.Header().Set("X-Tanokami-Password", passwords.state())
					if passwords.session(r) {
						mode = "session"
					}
				}
				if desktopRequest(r, check) {
					mode = "windows"
				}
				if m := s.management; m != nil && desktopRequest(r, m.owner) {
					if mode == "windows" {
						w.Header().Set("X-Tanokami-Controls", "active")
					} else if m.paused() {
						w.Header().Set("X-Tanokami-Controls", "paused")
					}
				}
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Tanokami-Management", mode)
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		if configErr != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"detail": "認証設定を確認してください。"})
			return
		}
		if r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/api/v1/auth/") {
			if !keys.Enabled() || passwords == nil || !passwordRequest(r) {
				s.writeDetailString(w, 403, "受信PCのHTTPS画面から操作してください。")
				return
			}
			owner := desktopRequest(r, check) && desktopRequest(r, s.management.owner)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), passwordGrant{}, owner)))
			return
		}
		// Restricted to the local Windows owner, even with a valid remote admin key.
		// Only re-enabling via a native confirmation is allowed while paused.
		if r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/api/v1/management/") {
			m := s.management
			if !keys.Enabled() || m == nil || !desktopRequest(r, m.owner) ||
				(r.URL.Path != "/api/v1/management/enable" && !desktopRequest(r, check)) {
				writeJSON(w, 403, map[string]string{"detail": "受信PCで許可したWindowsユーザーから操作してください。"})
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), managementGrant{}, &current)))
			return
		}
		if !keys.Enabled() {
			next.ServeHTTP(w, r)
			return
		}
		if personalRequest(r) {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), usbGrant{}, true)))
			return
		}
		admin, device := keys.Identify(r.Header.Get("X-Api-Key"), time.Now())
		poll := r.Method == http.MethodPost && r.URL.Path == "/api/v1/ota/poll"
		if !admin && device == "" && r.Method == http.MethodPost && (r.URL.Path == "/api/v1/readings" || poll) {
			device = s.usb.identify(r.Header.Get("X-Api-Key"))
		}
		if !admin && device == "" && r.URL.Path != "/api/v1/readings" && desktopRequest(r, check) {
			admin = true
			r = r.WithContext(context.WithValue(r.Context(), desktopGrant{}, true))
		}
		if !admin && device == "" && passwords != nil && !poll && r.URL.Path != "/api/v1/readings" &&
			!strings.HasPrefix(r.URL.Path, "/api/v1/usb/") && passwordRequest(r) && passwords.session(r) {
			admin = true
		}
		if !admin && device == "" {
			if passwords != nil && (r.TLS != nil || remoteScope(r) != "") && passwords.state() == "set" {
				w.Header().Set("X-Tanokami-Password", "set")
				s.writeDetailString(w, 401, "管理パスワードでログインしてください。")
				return
			}
			writeJSON(w, http.StatusUnauthorized, map[string]any{"detail": "API キーが一致しません。"})
			return
		}
		if admin && strings.HasPrefix(r.URL.Path, "/api/v1/ota/") {
			r = r.WithContext(context.WithValue(r.Context(), otaAdmin{}, true))
		}
		if !admin {
			if r.Method != http.MethodPost || (r.URL.Path != "/api/v1/readings" && !poll) {
				writeJSON(w, http.StatusForbidden, map[string]any{"detail": "この子機鍵には管理権限がありません。"})
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), deviceKeyScope{}, device))
		}
		next.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 互換用の data.js を含め、測定結果を他サイトの埋め込みやキャッシュに渡さない。
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		protected.ServeHTTP(w, r)
	})
}

type deviceKeyScope struct{}
