package api

import (
	"golang.org/x/sys/unix"
	"strings"
)

func setBaud(t *unix.Termios) {} // Speed is set via Ispeed/Ospeed on Darwin.
const setSerial = unix.TIOCSETA

func gatewayPort(b usbBoard) string { return b.Port }
func portKind(name string) string {
	if strings.HasPrefix(name, "cu.usbmodem") {
		return "usb"
	}
	for _, prefix := range []string{"cu.usbserial", "cu.wchusbserial", "cu.SLAB_USBtoUART", "cu.usbUART"} {
		if strings.HasPrefix(name, prefix) {
			return "uart"
		}
	}
	return ""
}
