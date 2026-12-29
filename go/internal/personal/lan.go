package personal

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

var active atomic.Bool

func Ready() bool { return active.Load() }

func ingress(p netip.Prefix, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !p.Contains(peer.Addr()) || r.TLS == nil || r.Host != p.Addr().String()+":8443" {
			http.Error(w, "Forbidden", 403)
			return
		}
		// Local readiness check for install.sh. Expose no dashboard or DB on LAN.
		if r.Method == "GET" && r.URL.Path == "/health" && peer.Addr() == p.Addr() {
			w.Write([]byte("ready"))
			return
		}
		if r.Method != "POST" || r.URL.Path != "/api/v1/readings" {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Watch changes to the private CLI flag without restarting the database or UI.
// Revalidate the configured address and prefix after suspend / network changes.
func Watch(root string, next http.Handler) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		var server *http.Server
		var current netip.Prefix
		stop := func() {
			if server != nil {
				active.Store(false)
				server.Close()
				server = nil
			}
		}
		defer stop()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			p, err := Network(root)
			_, disabled := os.Stat(filepath.Join(root, "lan", "enabled"))
			enabled := err == nil && disabled == nil
			if enabled {
				v, e := selectNetwork(p.Addr().String())
				enabled = e == nil && v == p
			}
			if server != nil && (!enabled || p != current || !Ready()) {
				stop()
			}
			if enabled && server == nil {
				pair, e := tls.LoadX509KeyPair(filepath.Join(root, "lan/server.pem"), filepath.Join(root, "lan/server.key"))
				if e == nil {
					addr := p.Addr().String() + ":8443"
					l, e := net.Listen("tcp4", addr)
					if e == nil {
						server = &http.Server{Addr: addr, Handler: ingress(p, next), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second}
						current = p
						active.Store(true)
						go func(s *http.Server, listener net.Listener) {
							if s.Serve(listener) != http.ErrServerClosed {
								active.Store(false)
							}
						}(server, tls.NewListener(l, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}))
					}
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}
