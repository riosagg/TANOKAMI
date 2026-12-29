package api

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

//go:embed ota/public.txt
var otaPublic []byte

type otaRelease struct {
	Version    string
	App        []byte
	Signatures map[string]string
}

var otaProfile = regexp.MustCompile("^(C3-(usb|uart)-(4|8)|S3-(usb|uart)-(4|8|16))$")

func otaTarget(family string) string {
	switch family {
	case "legacy":
		return legacyTarget
	case "common":
		return commonTarget
	}
	return ""
}
func otaImageName(family, profile string) string {
	if !otaProfile.MatchString(profile) {
		return ""
	}
	if family == "legacy" && strings.HasSuffix(profile, "-usb-4") {
		return profile[:2] + "-legacy"
	}
	if family == "common" {
		return profile[:strings.LastIndexByte(profile, '-')]
	}
	return ""
}
func verifyOTA(pub *ecdsa.PublicKey, family, profile string, entry *otaRelease) bool {
	chip := byte(5)
	if strings.HasPrefix(profile, "S3-") {
		chip = 9
	}
	if entry == nil || otaImageName(family, profile) == "" || entry.Version != otaTarget(family) ||
		len(entry.App) < 1024 || len(entry.App) > 0x140000 || entry.App[0] != 233 || entry.App[12] != chip || entry.App[13] != 0 {
		return false
	}
	sig, err := hex.DecodeString(entry.Signatures[profile])
	if err != nil {
		return false
	}
	h := sha256.New()
	fmt.Fprintf(h, "TANOKAMI-OTA-1\n%s\n%s\n%s\n", family, profile, entry.Version)
	h.Write(entry.App)
	return ecdsa.VerifyASN1(pub, h.Sum(nil), sig)
}

var otaCatalog = sync.OnceValue(func() map[string]*otaRelease {
	block, _ := pem.Decode(otaPublic)
	if block == nil {
		return nil
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil
	}
	pub, ok := key.(*ecdsa.PublicKey)
	var entries map[string]*otaRelease
	if !ok || json.Unmarshal(otaBundle, &entries) != nil || len(entries) != 6 {
		return nil
	}
	count := 0
	for name, entry := range entries {
		family := "common"
		if strings.HasSuffix(name, "-legacy") {
			family = "legacy"
		}
		if entry == nil {
			return nil
		}
		for profile := range entry.Signatures {
			if name != otaImageName(family, profile) || !verifyOTA(pub, family, profile, entry) {
				return nil
			}
			count++
		}
	}
	if count != 12 {
		return nil
	}
	return entries
})
