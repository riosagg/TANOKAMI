package api

import (
	"crypto/sha256"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strings"
)

func setBaud(t *unix.Termios) { t.Cflag |= unix.B115200 }

const setSerial = unix.TCSETS

// Native ESP USB Serial/JTAG reports the chip MAC as its USB serial.
func gatewayPort(b usbBoard) string {
	for _, name := range nativeInventory() {
		if portKind(name) != "usb" {
			continue
		}
		path, e := filepath.EvalSymlinks(filepath.Join("/sys/class/tty", name, "device"))
		if e != nil {
			continue
		}
		for ; path != "/" && path != "."; path = filepath.Dir(path) {
			if _, err := os.Stat(filepath.Join(path, "idVendor")); err != nil {
				continue
			}
			serial, _ := os.ReadFile(filepath.Join(path, "serial"))
			mac := strings.ToLower(strings.TrimSpace(string(serial)))
			if len(mac) == 12 {
				mac = mac[:2] + ":" + mac[2:4] + ":" + mac[4:6] + ":" + mac[6:8] + ":" + mac[8:10] + ":" + mac[10:]
			}
			if fmt.Sprintf("%X", sha256.Sum256([]byte(mac))) == b.Fingerprint {
				return name
			}
			break
		}
	}
	if portKind(b.Port) == "usb" {
		return b.Port
	}
	return ""
}
func portKind(name string) string {
	if !strings.HasPrefix(name, "ttyACM") && !strings.HasPrefix(name, "ttyUSB") {
		return ""
	}
	path, err := filepath.EvalSymlinks(filepath.Join("/sys/class/tty", name, "device"))
	if err != nil {
		return ""
	}
	for ; path != "/" && path != "."; path = filepath.Dir(path) {
		vendor, e := os.ReadFile(filepath.Join(path, "idVendor"))
		if e != nil {
			continue
		}
		product, _ := os.ReadFile(filepath.Join(path, "idProduct"))
		switch strings.TrimSpace(string(vendor)) + ":" + strings.TrimSpace(string(product)) {
		case "303a:1001":
			return "usb"
		case "10c4:ea60", "1a86:7523", "1a86:55d4", "1a86:55d3":
			return "uart"
		}
		break
	}
	return ""
}
