package api

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const loginCookie = "__Host-tanokami-management"
const sessionLifetime = 8 * time.Hour
const saltBytes = 16

type passwordGrant struct{}
type passwordInput struct {
	Password string `json:"password"`
	Current  string `json:"current"`
}

// The record is version + salt + verifier, protected by the Windows user's DPAPI.
// Sessions and failed attempts live only in this receiver process.
type passwordStore struct {
	op       sync.Mutex // serialize expensive operations without blocking measurement requests
	mu       sync.Mutex
	status   string
	record   []byte
	save     func([]byte) error
	sessions map[[32]byte]time.Time
	failures []loginFailure
}
type loginFailure struct {
	ip netip.Addr
	at time.Time
}

func newPasswordStore(record []byte, err error, save func([]byte) error) *passwordStore {
	p := &passwordStore{status: "error", save: save}
	if errors.Is(err, os.ErrNotExist) {
		p.status = "unset"
	} else if err == nil && len(record) == 1+saltBytes+32 && record[0] == 1 {
		p.record = record
		p.status = "set"
	}
	return p
}
func (p *passwordStore) state() string { p.mu.Lock(); defer p.mu.Unlock(); return p.status }

// Like desktop authentication, require the receiver's actual HTTPS origin.
// Here the peer may be a different machine on the LAN.
func passwordRequest(r *http.Request) bool {
	if !sameSiteUI(r) {
		return false
	}
	if remoteScope(r) != "" {
		origin := r.Header.Get("Origin")
		return origin == "https://"+r.Host || (r.Method == "GET" && origin == "")
	}
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok {
		return false
	}
	addr := local.AddrPort()
	host := netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port()).String()
	if addr.Port() == 443 {
		host = net.JoinHostPort(addr.Addr().Unmap().String(), "")
		host = strings.TrimSuffix(host, ":")
	}
	origin := r.Header.Get("Origin")
	return r.Host == host && (origin == "https://"+host || r.Method == "GET" && origin == "")
}

func (s *Server) readPassword(w http.ResponseWriter, r *http.Request, in *passwordInput, newValue bool) bool {
	content, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if content != "application/json" || dec.Decode(in) != nil || dec.Decode(new(any)) != io.EOF {
		s.writeDetailString(w, 400, "パスワードの入力を確認してください。")
		return false
	}
	n := utf8.RuneCountInString(in.Password)
	if newValue && (n < 15 || n > 128 || strings.TrimSpace(in.Password) == "" || strings.IndexFunc(in.Password, unicode.IsControl) >= 0) {
		s.writeDetailString(w, 422, "空白だけの入力や制御文字を避け、15〜128文字で入力してください。")
		return false
	}
	return true
}

func (p *passwordStore) rotate(password string) error {
	salt := make([]byte, saltBytes)
	rand.Read(salt)
	hash, err := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
	if err != nil {
		return err
	}
	record := append(append([]byte{1}, salt...), hash...)
	if err = p.save(record); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status = "set"
	p.record = record
	p.failures = nil
	p.sessions = nil
	return nil
}
func (p *passwordStore) replace(password string) error {
	p.op.Lock()
	defer p.op.Unlock()
	return p.rotate(password)
}

func loginID(r *http.Request) [32]byte {
	cookie, err := r.Cookie(loginCookie)
	if err != nil {
		return [32]byte{}
	}
	return sha256.Sum256([]byte(remoteScope(r) + cookie.Value))
}
func (p *passwordStore) session(r *http.Request) bool {
	id := loginID(r)
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Now().Before(p.sessions[id])
}
func (p *passwordStore) logout(r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.sessions, loginID(r))
}
func setLogin(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: loginCookie, Value: value, MaxAge: age, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
}
func clearLogin(w http.ResponseWriter) { setLogin(w, "", -1) }

func (p *passwordStore) login(w http.ResponseWriter, r *http.Request) {
	token := make([]byte, 32)
	rand.Read(token)
	value := base64.RawURLEncoding.EncodeToString(token)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sessions == nil {
		p.sessions = make(map[[32]byte]time.Time)
	}
	delete(p.sessions, loginID(r))
	var oldest [32]byte
	now := time.Now()
	for id, expiry := range p.sessions {
		if !expiry.After(now) {
			delete(p.sessions, id)
			continue
		}
		if p.sessions[oldest].IsZero() || expiry.Before(p.sessions[oldest]) {
			oldest = id
		}
	}
	if len(p.sessions) >= 64 {
		delete(p.sessions, oldest)
	}
	p.sessions[sha256.Sum256([]byte(remoteScope(r)+value))] = now.Add(sessionLifetime)
	setLogin(w, value, int(sessionLifetime/time.Second))
}

// Caller holds op. Keep a bounded one-minute window across both login and change.
func (p *passwordStore) limited(ip netip.Addr, now time.Time) bool {
	recent := p.failures[:0]
	count := 0
	for _, f := range p.failures {
		if now.Sub(f.at) < time.Minute {
			recent = append(recent, f)
			if f.ip == ip {
				count++
			}
		}
	}
	p.failures = recent
	return count >= 5 || len(recent) >= 30
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	owner, ok := r.Context().Value(passwordGrant{}).(bool)
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if !ok || err != nil || s.management == nil || s.management.passwords == nil {
		s.writeDetailString(w, 403, "HTTPSでログインしてください。")
		return
	}
	p := s.management.passwords
	action := r.PathValue("action")
	if action == "logout" {
		p.logout(r)
		clearLogin(w)
		writeJSON(w, 200, map[string]bool{"applied": true})
		return
	}
	change := action == "change"
	if !change && action != "login" {
		s.writeDetailString(w, 404, "操作が見つかりません。")
		return
	}
	var in passwordInput
	if !s.readPassword(w, r, &in, change) {
		return
	}
	if !p.op.TryLock() {
		s.writeDetailString(w, 429, "認証中です。少し待ってからお試しください。")
		return
	}
	defer p.op.Unlock()
	if p.state() != "set" {
		s.writeDetailString(w, 409, "受信PCで管理パスワードを設定してください。")
		return
	}
	if change && !owner && !p.session(r) {
		s.writeDetailString(w, 401, "もう一度ログインしてください。")
		return
	}
	ip := peer.Addr().Unmap()
	if p.limited(ip, time.Now()) {
		w.Header().Set("Retry-After", "60")
		s.writeDetailString(w, 429, "1分待ってからもう一度お試しください。")
		return
	}
	candidate := in.Password
	if change {
		candidate = in.Current
	}
	hash, err := pbkdf2.Key(sha256.New, candidate, p.record[1:1+saltBytes], 600000, 32)
	if err != nil || subtle.ConstantTimeCompare(hash, p.record[1+saltBytes:]) != 1 {
		p.failures = append(p.failures, loginFailure{ip, time.Now()})
		s.writeDetailString(w, 401, "パスワードが違います。")
		return
	}
	if change {
		if in.Current == in.Password {
			s.writeDetailString(w, 422, "今と異なるパスワードを入力してください。")
			return
		}
		if p.rotate(in.Password) != nil {
			s.writeDetailString(w, 500, "変更できませんでした。元のパスワードが引き続き使えます。")
			return
		}
		clearLogin(w)
	} else {
		p.login(w, r)
	}
	writeJSON(w, 200, map[string]bool{"applied": true})
}
