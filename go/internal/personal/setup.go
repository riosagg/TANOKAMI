// Package personal supports the per-user Linux and macOS installer.
package personal

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func Root() string {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return ""
	}
	root := os.Getenv("TANOKAMI_PERSONAL")
	if !filepath.IsAbs(root) {
		return ""
	}
	return root
}

// Setup is called by install.sh in a private directory, never via HTTP.
func Setup(action, ip string) error {
	switch action {
	case "pc":
		return issue("pc", netip.MustParsePrefix("127.0.0.1/32"))
	case "networks":
		networks, err := availableNetworks("")
		if err != nil {
			return err
		}
		if len(networks) == 0 {
			return errors.New("利用できるプライベートLANがありません")
		}
		for _, network := range networks {
			fmt.Println(network.Addr())
		}
		return nil
	case "lan":
		if old, err := Network("."); err == nil && ip == "" {
			ip = old.Addr().String()
		}
		p, err := selectNetwork(ip)
		if err != nil {
			return err
		}
		if old, err := Network("."); err == nil {
			if old != p {
				return errors.New("登録したLANのIPとネットマスクを確認してください。子機の接続先は変更していません。")
			}
		} else if err = issue("lan", p); err != nil {
			return err
		}
		fmt.Println(p.Addr())
	case "usb", "lora", "update":
		ticket := make([]byte, 32)
		rand.Read(ticket)
		token := hex.EncodeToString(ticket)
		sum := sha256.Sum256([]byte(token))
		if err := privateFile("usb-session", sum[:]); err != nil {
			return err
		}
		// Only the local launch file contains the short-lived USB capability.
		// Do not put a secret in the URL passed to an external process.
		pagePath := "usb-setup.html?first=1"
		if action == "lora" {
			pagePath += "&transport=lora"
		}
		if action == "update" {
			pagePath = "sensors.html"
		}
		page := "<!doctype html><meta name=referrer content=no-referrer><script>location.replace('https://127.0.0.1:8443/" + pagePath + "#usb=" + token + "')</script>"
		return privateFile("usb-launch.html", []byte(page))
	default:
		return errors.New("不明なセットアップ操作です")
	}
	return nil
}

func privateFile(name string, data []byte) error {
	f, err := os.CreateTemp(".", ".personal-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}

func CheckUSB(root, token string) bool {
	if len(token) != 64 {
		return false
	}
	file, err := os.Open(filepath.Join(root, "usb-session"))
	if err != nil {
		return false
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || stat.Size() != 32 || stat.Mode().Perm()&0077 != 0 {
		return false
	}
	age := time.Since(stat.ModTime())
	var digest [32]byte
	n, err := file.Read(digest[:])
	hash := sha256.Sum256([]byte(token))
	return age >= 0 && age < 30*time.Minute && err == nil && n == 32 && subtle.ConstantTimeCompare(hash[:], digest[:]) == 1
}

func allowed(p netip.Prefix) bool {
	return p.IsValid() && p.Addr().Is4() && p.Addr().IsPrivate() && p.Bits() >= 8 &&
		p.Bits() <= 30 && p.Masked().Addr().IsPrivate() &&
		(p.Addr().As4()[0] == 10 || (p.Addr().As4()[0] == 172 && p.Bits() >= 12) || p.Bits() >= 16)
}
func availableNetworks(ip string) ([]netip.Prefix, error) {
	var list []netip.Prefix
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagBroadcast == 0 || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addresses, _ := iface.Addrs()
		for _, addr := range addresses {
			p, err := netip.ParsePrefix(addr.String())
			if err == nil && allowed(p) && (ip == "" || p.Addr().String() == ip) {
				list = append(list, p)
			}
		}
	}
	return list, nil
}
func selectNetwork(ip string) (netip.Prefix, error) {
	list, err := availableNetworks(ip)
	if err != nil {
		return netip.Prefix{}, err
	}
	if len(list) != 1 {
		return netip.Prefix{}, fmt.Errorf("自宅・農場のLANのIPv4を ./install.sh --lan IPアドレス で指定してください。候補 %v", list)
	}
	return list[0], nil
}
func Network(root string) (netip.Prefix, error) {
	data, err := os.ReadFile(filepath.Join(root, "lan", "network"))
	if err != nil {
		return netip.Prefix{}, err
	}
	p, err := netip.ParsePrefix(strings.TrimSpace(string(data)))
	if err != nil || !allowed(p) {
		return netip.Prefix{}, errors.New("LAN設定を確認してください")
	}
	return p, nil
}

// Issue one certificate per private CA. The issuer key never leaves memory.
func issue(dir string, p netip.Prefix) error {
	tmp, err := os.MkdirTemp(".", ".https-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	now := time.Now().Add(-time.Hour)
	serial := func() *big.Int { var b [16]byte; rand.Read(b[:]); return new(big.Int).SetBytes(b[:]) }
	ca := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "TANOKAMI " + dir + " " + rand.Text()[:12]},
		NotBefore: now, NotAfter: now.AddDate(6, 0, 0), IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	issuer, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	root, err := x509.CreateCertificate(rand.Reader, ca, ca, &issuer.PublicKey, issuer)
	if err != nil {
		return err
	}
	// Use the generated Subject Key Identifier as the leaf's authority key ID.
	ca, err = x509.ParseCertificate(root)
	if err != nil {
		return err
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	leaf := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: p.Addr().String()}, IPAddresses: []net.IP{p.Addr().AsSlice()},
		NotBefore: now, NotAfter: now.AddDate(5, 0, 0), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	cert, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, issuer)
	if err != nil {
		return err
	}
	for name, block := range map[string]*pem.Block{"ca.pem": {Type: "CERTIFICATE", Bytes: root}, "server.pem": {Type: "CERTIFICATE", Bytes: cert}, "server.key": {Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}} {
		if err = os.WriteFile(filepath.Join(tmp, name), pem.EncodeToMemory(block), 0600); err != nil {
			return err
		}
	}
	if err = os.WriteFile(filepath.Join(tmp, "network"), []byte(p.String()), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
}
