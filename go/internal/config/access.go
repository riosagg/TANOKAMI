package config

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"
	"time"
)

// Device keys are provisioned outside the web API. Only their SHA-256 digests are needed on the receiver.
type AccessKeys struct {
	admin       string
	devices     map[[sha256.Size]byte]string
	legacy      string
	legacyUntil time.Time
}

var DeviceIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)

func LoadAccessKeys() (AccessKeys, error) {
	keys := AccessKeys{admin: os.Getenv("TANOKAMI_ADMIN_KEY"), devices: make(map[[sha256.Size]byte]string)}
	old := os.Getenv("TANOKAMI_API_KEY")
	raw := os.Getenv("TANOKAMI_DEVICE_KEY_HASHES")
	until := os.Getenv("TANOKAMI_LEGACY_INGEST_UNTIL")
	if keys.admin == "" && (old != "" || raw != "" || until != "") {
		return keys, errors.New("子機の鍵とは別に、新しい TANOKAMI_ADMIN_KEY を設定してください。")
	}
	if old != "" && old == keys.admin {
		return keys, errors.New("配布済みの TANOKAMI_API_KEY は管理鍵に再利用できません。")
	}
	if until != "" {
		expiry, err := time.Parse(time.RFC3339, until)
		if err != nil || old == "" {
			return keys, errors.New("旧送信鍵と RFC3339 形式の移行期限を設定してください。")
		}
		keys.legacy, keys.legacyUntil = old, expiry
	}
	if raw == "" {
		return keys, nil
	}
	var entries map[string]string
	if err := json.Unmarshal([]byte(raw), &entries); err != nil || entries == nil {
		return keys, errors.New("TANOKAMI_DEVICE_KEY_HASHES は子機 ID と SHA-256 の対応表を JSON で指定してください。")
	}
	for id, digest := range entries {
		data, err := hex.DecodeString(digest)
		if !DeviceIDPattern.MatchString(id) || err != nil || len(data) != sha256.Size {
			return keys, errors.New("子機 ID または SHA-256 の形式が正しくありません。")
		}
		hash := [sha256.Size]byte(data)
		if hash == sha256.Sum256(nil) || hash == sha256.Sum256([]byte(keys.admin)) || hash == sha256.Sum256([]byte(old)) || keys.devices[hash] != "" {
			return keys, errors.New("管理鍵、旧共通鍵、各子機の鍵には別々の値が必要です。")
		}
		keys.devices[hash] = id
	}
	return keys, nil
}

func (keys AccessKeys) Enabled() bool { return keys.admin != "" }

// WithAdmin keeps the existing ingest permissions when rotating the desktop key.
func (keys AccessKeys) WithAdmin(key string) AccessKeys {
	keys.admin = key
	return keys
}

func (keys AccessKeys) Identify(token string, now time.Time) (admin bool, device string) {
	if strings.TrimSpace(token) == "" {
		return false, ""
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(keys.admin)) == 1 {
		return true, ""
	}
	if now.Before(keys.legacyUntil) && subtle.ConstantTimeCompare([]byte(token), []byte(keys.legacy)) == 1 {
		return false, "*"
	}
	return false, keys.devices[sha256.Sum256([]byte(token))]
}
