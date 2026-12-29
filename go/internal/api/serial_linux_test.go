package api

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// Real Linux pseudo-terminal, no USB device and no access to user serial ports.
func TestUSBPlainTerminal(t *testing.T) {
	master, e := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if e != nil {
		t.Fatal(e)
	}
	file := os.NewFile(uintptr(master), "test-master")
	defer file.Close()
	if e = unix.IoctlSetPointerInt(master, unix.TIOCSPTLCK, 0); e != nil {
		t.Fatal(e)
	}
	n, e := unix.IoctlGetInt(master, unix.TIOCGPTN)
	if e != nil {
		t.Fatal(e)
	}
	fd, e := unix.Open(fmt.Sprintf("/dev/pts/%d", n), unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer unix.Close(fd)
	if e = configurePort(fd); e != nil {
		t.Fatal(e)
	}
	link := serialLink{fd: fd}
	const mac = "02:00:00:00:00:01"
	got := make(chan []byte, 1)
	go func() {
		lines := bufio.NewScanner(file)
		for lines.Scan() {
			s := lines.Text()
			switch s {
			case "TANOKAMI_HISTORY_STATUS":
				fmt.Fprintln(file, "[history] version=0.8.2 count=0")
			case "TANOKAMI_BOARD_HELLO":
				fmt.Fprintln(file, "TANOKAMI_BOARD_READY "+mac+" new C3-usb-4")
			default:
				data, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, "TANOKAMI_BOARD_SET "+mac+" "))
				got <- data
				fmt.Fprintln(file, "TANOKAMI_WIFI_SAVED")
				return
			}
		}
	}()
	board, address, owner := link.hello("test", "usb")
	if board.Fingerprint != fmt.Sprintf("%X", sha256.Sum256([]byte(mac))) || board.Firmware != "0.8.2" || address != mac || owner != "new" {
		t.Fatal("handshake")
	}
	req := usbRequest{SSID: "試験", Password: "example-test"}
	key := strings.Repeat("b", 64)
	id := "soil-node-0123456789"
	record, e := commonRecord(req, key, id, "192.168.1.10", "test-ca", "v2|8")
	if e != nil || !link.save(address, record) {
		t.Fatal("send")
	}
	data := <-got
	if len(data) != 3456 {
		t.Fatal("length")
	}
	for i, s := range map[int]string{0: req.SSID, 33: req.Password, 98: key, 355: id, 376: "192.168.1.10", 632: "8443", 638: "test-ca", 2687: "v2|8"} {
		if !bytes.HasPrefix(data[i:], []byte(s+"\x00")) {
			t.Fatalf("field %d", i)
		}
	}
	if _, e = commonRecord(req, key, id, "192.168.1.10", strings.Repeat("x", 2049), "v2|8"); e == nil {
		t.Fatal("oversize CA")
	}
}
