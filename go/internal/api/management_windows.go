//go:build windows && (amd64 || arm64)

package api

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"tanokami/internal/winsecret"
)

const pauseFile = "windows-auto-login.off"
const seedFile = "radio-seed.dpapi"

func autoLoginPaused(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, pauseFile))
	return !errors.Is(err, os.ErrNotExist)
}

func newDesktopControls() *desktopControls {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return controlsIn(filepath.Dir(exe))
}

func controlsIn(dir string) *desktopControls {
	key := os.Getenv("TANOKAMI_ADMIN_KEY")
	if key == "" {
		return nil
	}
	// Only the two known per-user Windows launch formats are writable.
	path := filepath.Join(dir, "admin.dpapi")
	legacy := false
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		path = filepath.Join(dir, "admin-key.dpapi")
		legacy = true
	}
	matches := func(value string) bool {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
			return false
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		if legacy {
			data, err = hex.DecodeString(strings.TrimSpace(string(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))))
			if err != nil {
				return false
			}
		}
		raw, err := winsecret.Crypt(data, false)
		if err != nil {
			return false
		}
		defer clear(raw)
		if legacy {
			return bytes.Equal(raw, secureStringBytes(value))
		}
		return len(raw) == 32 && base64.StdEncoding.EncodeToString(raw) == value
	}
	if !matches(key) {
		return nil
	}
	passwordPath := filepath.Join(dir, "management-password.dpapi")
	record, readErr := winsecret.Read(passwordPath)
	return &desktopControls{
		passwords: newPasswordStore(record, readErr, func(data []byte) error {
			return winsecret.Write(passwordPath, data)
		}),
		owner:  windowsOwner,
		paused: func() bool { return autoLoginPaused(dir) },
		setPaused: func(off bool) error {
			marker := filepath.Join(dir, pauseFile)
			if off {
				return winsecret.Replace(marker, []byte("off\n"))
			}
			return os.Remove(marker)
		},
		confirm: func(question string) bool {
			msg, _ := windows.UTF16PtrFromString(question)
			title, _ := windows.UTF16PtrFromString("TANOKAMI  |  管理認証")
			result, err := windows.MessageBox(0, msg, title, windows.MB_YESNO|windows.MB_DEFBUTTON2|windows.MB_SETFOREGROUND|windows.MB_ICONWARNING)
			return err == nil && result == 6 // IDYES
		},
		copyKey: func() error {
			value := os.Getenv("TANOKAMI_ADMIN_KEY")
			if !matches(value) {
				return os.ErrInvalid
			}
			return copyAdminKey(value)
		},
		rotate: func() (string, error) {
			old := os.Getenv("TANOKAMI_ADMIN_KEY")
			if !matches(old) {
				return "", os.ErrInvalid
			}
			if err := preserveRadioSeed(dir, old); err != nil {
				return "", err
			}
			raw := make([]byte, 32)
			defer clear(raw)
			if _, err := rand.Read(raw); err != nil {
				return "", err
			}
			value := base64.StdEncoding.EncodeToString(raw)
			if legacy {
				plain := secureStringBytes(value)
				defer clear(plain)
				encrypted, err := winsecret.Crypt(plain, true)
				if err != nil {
					return "", err
				}
				if err = winsecret.Replace(path, []byte(hex.EncodeToString(encrypted))); err != nil {
					return "", err
				}
			} else if err := winsecret.Write(path, raw); err != nil {
				return "", err
			}
			// Auth is switched in the handler even if the launcher environment
			// cannot be refreshed. The encrypted file is authoritative on restart.
			_ = os.Setenv("TANOKAMI_ADMIN_KEY", value)
			return value, nil
		},
	}
}

// ConvertFrom-SecureString on Windows uses hex-encoded DPAPI bytes over UTF-16LE.
func secureStringBytes(key string) []byte {
	text, _ := windows.UTF16FromString(key)
	defer clear(text)
	if len(text) == 0 {
		return nil
	}
	b := make([]byte, (len(text)-1)*2)
	for i, v := range text[:len(text)-1] {
		binary.LittleEndian.PutUint16(b[2*i:], v)
	}
	return b
}

func loadRadioSeed(dir string) error {
	seed, err := winsecret.Read(filepath.Join(dir, seedFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || len(seed) == 0 {
		return os.ErrInvalid
	}
	defer clear(seed)
	value := string(seed)
	radioSeed.Store(&value)
	return nil
}

// Existing E220 pairs were provisioned from the original admin key. Keep their
// root only when needed, under DPAPI, and never accept it for management.
func preserveRadioSeed(dir, key string) error {
	path := filepath.Join(dir, seedFile)
	if seed := radioSeed.Load(); seed != nil {
		value, err := winsecret.Read(path)
		defer clear(value)
		if err != nil || string(value) != *seed {
			return os.ErrInvalid
		}
		return nil
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return os.ErrInvalid
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		if strings.HasPrefix(name, "bridge-soil-") || strings.HasPrefix(name, "pending-soil-") {
			if err := winsecret.Write(path, []byte(key)); err != nil {
				return err
			}
			radioSeed.Store(&key)
			break
		}
	}
	return nil
}
