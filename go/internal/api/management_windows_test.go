//go:build windows && (amd64 || arm64)

package api

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"tanokami/internal/winsecret"
)

func TestManagementWindowsStorage(t *testing.T) {
	for _, name := range []string{"admin.dpapi", "admin-key.dpapi"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, name)
			raw := bytes.Repeat([]byte{37}, 32)
			key := base64.StdEncoding.EncodeToString(raw)
			t.Setenv("TANOKAMI_ADMIN_KEY", key)
			original := radioSeed.Swap(nil)
			defer radioSeed.Store(original)
			if name == "admin.dpapi" {
				if err := winsecret.Write(path, raw); err != nil {
					t.Fatal(err)
				}
			} else {
				encrypted, err := winsecret.Crypt(secureStringBytes(key), true)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(path, []byte(hex.EncodeToString(encrypted)+"\r\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, "bridge-soil-node-01.json"), []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			before := pairSecret("soil-node-01", "radio")
			m := controlsIn(dir)
			if m == nil || m.paused() {
				t.Fatal("managed key not detected")
			}
			if m.setPaused(true) != nil || !controlsIn(dir).paused() || m.setPaused(false) != nil || m.paused() {
				t.Fatal("pause not persisted")
			}
			for range 2 {
				updated, err := m.rotate()
				if err != nil || updated == key || updated == "" || controlsIn(dir) == nil {
					t.Fatal("rotation failed")
				}
				blob, err := os.ReadFile(path)
				if err != nil || bytes.Contains(blob, []byte(updated)) {
					t.Fatal("key not encrypted")
				}
				key = updated
				radioSeed.Store(nil)
				if loadRadioSeed(dir) != nil || pairSecret("soil-node-01", "radio") != before {
					t.Fatal("LoRa lost")
				}
			}
			t.Setenv("TANOKAMI_ADMIN_KEY", "wrong-fixture")
			if controlsIn(dir) != nil {
				t.Fatal("accepted unrelated file")
			}
			if _, err := m.rotate(); err == nil {
				t.Fatal("overwrote unrelated key")
			}
		})
	}
}
