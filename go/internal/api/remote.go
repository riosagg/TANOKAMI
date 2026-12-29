package api

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"
)

const servePort = "10443"

var machineName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.ts\.net$`)

type serveCLI interface {
	read(context.Context, any, ...string) error
	start(context.Context, string) (<-chan struct{}, error)
}
type tailStatus struct {
	BackendState string
	Self         struct{ DNSName string }
	CertDomains  []string
}
type serveConfig struct {
	TCP map[string]struct{ HTTPS bool }
	Web map[string]struct {
		Handlers map[string]struct{ Proxy string }
	}
	AllowFunnel map[string]bool
	Foreground  map[string]*serveConfig
}

func (c *serveConfig) occupied() bool {
	if c == nil {
		return false
	}
	if _, ok := c.TCP[servePort]; ok {
		return true
	}
	for key := range c.Web {
		if strings.HasSuffix(key, ":"+servePort) {
			return true
		}
	}
	for key, v := range c.AllowFunnel {
		if v && strings.HasSuffix(key, ":"+servePort) {
			return true
		}
	}
	for _, fg := range c.Foreground {
		if fg.occupied() {
			return true
		}
	}
	return false
}

type remoteAccess struct {
	mu        sync.Mutex
	cli       serveCLI
	next      http.Handler
	passwords *passwordStore
	marker    string
	desired   string // pin to the originally approved DNS name, including tailnet
	active    *remoteRun
	closed    bool
}
type remoteRun struct {
	cancel   context.CancelFunc
	listener *http.Server
	done     <-chan struct{}
	target   string
}

func (a *remoteAccess) stop() {
	if a.active != nil {
		a.active.listener.Close()
		a.active.cancel()
		a.active = nil
	}
}

type remoteView struct {
	State   string `json:"state"`
	Enabled bool   `json:"enabled"`
	URL     string `json:"url,omitempty"`
	QR      string `json:"qr,omitempty"`
}

func (a *remoteAccess) view(state string) remoteView {
	v := remoteView{State: state, Enabled: a.desired != ""}
	if state == "connected" {
		v.URL = "https://" + a.desired + ":" + servePort + "/"
		code, err := qr.Encode(v.URL, qr.M)
		if err == nil {
			code.Scale = 6
			v.QR = base64.StdEncoding.EncodeToString(code.PNG())
		}
	}
	return v
}

func (s *Server) StartRemote(next http.Handler, ready <-chan struct{}) func() {
	m := s.management
	if m == nil || m.passwords == nil {
		return func() {}
	}
	exe, err := os.Executable()
	if err != nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &remoteAccess{cli: systemServeCLI(), passwords: m.passwords, next: next, marker: filepath.Join(filepath.Dir(exe), "tailscale-serve.host")}
	if raw, err := os.ReadFile(a.marker); err == nil && machineName.Match(raw) {
		a.desired = string(raw)
	}
	s.remote = a
	go func() {
		// An update probe must not enable any external listener until activation.
		if ready != nil {
			select {
			case <-ctx.Done():
				return
			case <-ready:
			}
		}
		ticker := time.NewTicker(45 * time.Second)
		defer ticker.Stop()
		for {
			a.mu.Lock()
			if a.desired != "" && !a.closed {
				a.sync(ctx, false)
			}
			a.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); a.mu.Lock(); defer a.mu.Unlock(); a.closed = true; a.stop() }
}

func (a *remoteAccess) status(ctx context.Context) remoteView {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sync(ctx, false)
}

func (a *remoteAccess) set(ctx context.Context, on bool) (remoteView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if on {
		v := a.sync(ctx, true)
		if v.State != "connected" {
			return v, errors.New(remoteProblem(v.State))
		}
		return v, nil
	}
	if err := os.Remove(a.marker); err != nil && !os.IsNotExist(err) {
		return remoteView{}, errors.New("設定を解除できません。受信PCの保存先を確認してください。")
	}
	a.desired = ""
	a.stop()
	return a.view("off"), nil
}

func remoteProblem(state string) string {
	switch state {
	case "password":
		return "先に管理パスワードを設定してください。"
	case "conflict":
		return "Tailscaleのポート10443は使用中です。既存の設定は変更していません。"
	case "https":
		return "Tailscaleの管理画面でMagicDNSとHTTPSを有効にしてください。"
	case "save":
		return "設定を保存できません。"
	default:
		return "接続できません。Tailscaleのログイン状態とHTTPS設定を確認して再確認してください。"
	}
}

// Never reset or edit a persistent Serve configuration. Foreground routes
// belong to this child process and disappear when its IPN session closes.
func (a *remoteAccess) sync(parent context.Context, enable bool) remoteView {
	if a.closed {
		return a.view("off")
	}
	if a.passwords.state() != "set" {
		a.stop()
		return a.view("password")
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	var info tailStatus
	err := a.cli.read(ctx, &info, "status", "--json")
	if errors.Is(err, os.ErrNotExist) {
		a.stop()
		return a.view("missing")
	}
	if err != nil || info.BackendState != "Running" {
		a.stop()
		return a.view("offline")
	}
	name := strings.TrimSuffix(info.Self.DNSName, ".")
	if a.desired != "" && name != a.desired {
		a.stop()
		return a.view("changed")
	}
	cert := false
	for _, domain := range info.CertDomains {
		if strings.TrimSuffix(domain, ".") == name {
			cert = true
		}
	}
	if !machineName.MatchString(name) || !cert {
		a.stop()
		return a.view("https")
	}
	if a.active != nil {
		select {
		case <-a.active.done:
			a.stop()
		default:
		}
	}
	host := name + ":" + servePort
	var cfg serveConfig
	if a.cli.read(ctx, &cfg, "serve", "status", "--json") != nil {
		a.stop()
		return a.view("failed")
	}
	if a.active != nil {
		if cfg.matches(host, a.active.target) {
			return a.view("connected")
		}
		a.stop()
	}
	if cfg.occupied() {
		return a.view("conflict")
	}
	if !enable && a.desired == "" {
		return a.view("off")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return a.view("failed")
	}
	target := "http://" + ln.Addr().String()
	runCtx, stop := context.WithCancel(context.Background())
	done, err := a.cli.start(runCtx, target)
	if err != nil {
		stop()
		ln.Close()
		return a.view("failed")
	}
	srv := &http.Server{Handler: remoteHandler(a.next, a.passwords, host), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 6 * time.Minute, IdleTimeout: 90 * time.Second}
	a.active = &remoteRun{stop, srv, done, target}
	go func() {
		select {
		case <-done:
		case <-runCtx.Done():
		}
		srv.Close()
	}()
	for {
		select {
		case <-ctx.Done():
			a.stop()
			ln.Close()
			return a.view("failed")
		case <-done:
			a.stop()
			ln.Close()
			return a.view("failed")
		case <-time.After(350 * time.Millisecond):
			var updated serveConfig
			if a.cli.read(ctx, &updated, "serve", "status", "--json") != nil || !updated.matches(host, target) {
				continue
			}
			if a.desired == "" {
				if err := saveRemoteHost(a.marker, name); err != nil {
					a.stop()
					ln.Close()
					return a.view("save")
				}
				a.desired = name
			}
			go func() { defer stop(); srv.Serve(ln) }()
			return a.view("connected")
		}
	}
}
func (c *serveConfig) matches(host, target string) bool {
	if c == nil || c.AllowFunnel[host] {
		return false
	}
	if _, exists := c.TCP[servePort]; exists {
		return false
	}
	found := false
	for _, fg := range c.Foreground {
		if !fg.occupied() {
			continue
		}
		if fg != nil && fg.TCP[servePort].HTTPS && !fg.AllowFunnel[host] && strings.TrimSuffix(fg.Web[host].Handlers["/"].Proxy, "/") == target {
			if found {
				return false
			}
			found = true
		} else {
			return false
		}
	}
	return found
}
func saveRemoteHost(path, name string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".remote-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(name)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
