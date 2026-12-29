package api

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
)

// Only the private Serve listener creates this context. The LAN handler never
// infers a trusted origin or a Windows identity from forwarding headers.
type remoteKey struct{}

func remoteScope(r *http.Request) string {
	scope, _ := r.Context().Value(remoteKey{}).(string)
	return scope
}

const remoteLoginPage = `<!doctype html>
<html lang="ja" data-remote-login><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>TANOKAMI | ログイン</title>
<link rel="stylesheet" href="/pages.css"><link rel="stylesheet" href="/text-scale.css">
<script src="/i18n-en.js"></script><script src="/i18n.js"></script>
<script defer src="/api-request.js"></script></head>
<body><main style="padding:10vh 24px;text-align:center"><h1>TANOKAMI</h1>
<button type="button" class="btn-primary" id="remoteLogin">ログイン</button></main></body></html>`

var tailIPv4 = netip.MustParsePrefix("100.64.0.0/10")
var tailIPv6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")

func remoteHandler(next http.Handler, p *passwordStore, host string) http.Handler {
	scope := randomHex(32) + ":"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Tanokami-Remote", "1")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		src, srcErr := netip.ParseAddr(r.Header.Get("X-Forwarded-For"))
		exact := func(k, v string) bool { return len(r.Header.Values(k)) == 1 && r.Header.Get(k) == v }
		if err != nil || !peer.Addr().IsLoopback() || srcErr != nil || (!tailIPv4.Contains(src) && !tailIPv6.Contains(src)) ||
			!exact("X-Forwarded-Host", host) || !exact("X-Forwarded-Proto", "https") || len(r.Header.Values("X-Forwarded-For")) != 1 ||
			len(r.Header.Values("Tailscale-Funnel-Request")) != 0 || len(r.Header.Values("X-Api-Key")) != 0 || len(r.Header.Values("X-Tanokami-USB")) != 0 ||
			r.URL.IsAbs() || r.URL.RawPath != "" || p.state() != "set" {
			http.Error(w, "Forbidden", 403)
			return
		}
		r = r.Clone(context.WithValue(r.Context(), remoteKey{}, scope+src.String()+":"))
		r.Host = host
		r.RemoteAddr = netip.AddrPortFrom(src, peer.Port()).String()
		for k := range r.Header {
			if strings.HasPrefix(k, "X-Forwarded-") || strings.HasPrefix(k, "Tailscale-") || k == "Forwarded" || k == "X-Real-Ip" {
				r.Header.Del(k)
			}
		}
		path := r.URL.Path
		read := r.Method == "GET" || r.Method == "HEAD"
		login := path == "/api/v1/auth/login" && r.Method == "POST"
		public := read && (path == "/api-request.js" || path == "/i18n.js" || path == "/i18n-en.js" || path == "/pages.css" || path == "/text-scale.css" || path == "/favicon.ico")
		if !public && !login && !p.session(r) {
			if read && (path == "/" || strings.HasSuffix(path, ".html")) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
				w.Write([]byte(remoteLoginPage))
				return
			}
			w.Header().Set("X-Tanokami-Password", "set")
			writeJSON(w, 401, map[string]string{"detail": "管理パスワードでログインしてください。"})
			return
		}
		if strings.HasPrefix(path, "/api/v1/management/") || strings.HasPrefix(path, "/api/v1/usb/") ||
			strings.HasPrefix(path, "/api/v1/backups/") || path == "/api/v1/readings" && !read || path == "/api/v1/ota/poll" {
			http.Error(w, "Forbidden", 403)
			return
		}
		next.ServeHTTP(w, r)
	})
}
