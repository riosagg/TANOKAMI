//go:build linux || darwin

package api

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"strings"
	"time"

	"golang.org/x/sys/unix"
	"tanokami/internal/personal"
)

func init() {
	nativeInventory = func() []string {
		var names []string
		entries, _ := os.ReadDir("/dev")
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink == 0 && portKind(entry.Name()) != "" {
				names = append(names, entry.Name())
			}
		}
		return names
	}
	nativeDetect = detectBoard
	nativeWrite = writeBoard
}

type serialLink struct {
	fd      int
	pending string
}

func (l *serialLink) close() { unix.Close(l.fd) }
func (l *serialLink) disconnected() bool {
	fds := []unix.PollFd{{Fd: int32(l.fd), Events: unix.POLLIN}}
	_, err := unix.Poll(fds, 0)
	return err != nil || fds[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0
}
func openBoard(name string) (*serialLink, error) {
	if filepath.Base(name) != name || portKind(name) == "" {
		return nil, errors.New("port")
	}
	fd, e := unix.Open("/dev/"+name, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	if err := configurePort(fd); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return &serialLink{fd: fd}, nil
}
func configurePort(fd int) error {
	t := unix.Termios{Cflag: unix.CS8 | unix.CLOCAL | unix.CREAD, Ispeed: unix.B115200, Ospeed: unix.B115200}
	setBaud(&t)
	t.Cc[unix.VMIN] = 1
	if err := unix.IoctlSetTermios(fd, setSerial, &t); err != nil {
		return err
	}
	// USB CDC requires DTR. USB-UART adapters may not implement modem signals.
	_ = unix.IoctlSetPointerInt(fd, unix.TIOCMBIC, unix.TIOCM_RTS)
	_ = unix.IoctlSetPointerInt(fd, unix.TIOCMBIS, unix.TIOCM_DTR)
	return nil
}
func (l *serialLink) send(line string) bool {
	deadline := time.Now().Add(2 * time.Second)
	for len(line) > 0 {
		n, err := unix.Write(l.fd, []byte(line))
		if n > 0 {
			line = line[n:]
			continue
		}
		if err != unix.EAGAIN || time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}
func (l *serialLink) read(deadline time.Time) (string, bool) {
	var b [512]byte
	for time.Now().Before(deadline) {
		if s, rest, ok := strings.Cut(l.pending, "\n"); ok {
			l.pending = rest
			return strings.TrimSuffix(s, "\r"), true
		}
		n, err := unix.Read(l.fd, b[:])
		if n > 0 {
			l.pending += string(b[:n])
			if len(l.pending) > 4096 {
				return "", false
			}
			continue
		}
		if err != unix.EAGAIN {
			return "", false
		}
		time.Sleep(15 * time.Millisecond)
	}
	return "", false
}

var readyLine = regexp.MustCompile("^TANOKAMI_BOARD_READY ([0-9a-f]{2}(?::[0-9a-f]{2}){5}) (new|soil-node-[0-9a-f]{10}) ((C3|S3)-(usb|uart)-(4|8|16))$")
var historyLine = regexp.MustCompile("^\\[history\\] version=([0-9]+\\.[0-9]+\\.[0-9]+) ")

func (l *serialLink) hello(port, kind string) (usbBoard, string, string) {
	var board usbBoard
	end := time.Now().Add(13 * time.Second)
	for time.Now().Before(end) {
		if !l.send("TANOKAMI_HISTORY_STATUS\nTANOKAMI_BOARD_HELLO\n") {
			break
		}
		until := time.Now().Add(700 * time.Millisecond)
		for {
			line, ok := l.read(until)
			if !ok {
				break
			}
			if m := historyLine.FindStringSubmatch(line); m != nil {
				board.Firmware = m[1]
			}
			m := readyLine.FindStringSubmatch(line)
			if m == nil || m[5] != kind {
				continue
			}
			board.Profile = m[3]
			board.Chip = m[4]
			board.Protocol = "BOARD"
			board.Common = true
			board.Port = port
			board.Identity = port
			board.Fingerprint = fmt.Sprintf("%X", sha256.Sum256([]byte(m[1])))
			if board.validCommon() {
				return board, m[1], m[2]
			}
		}
	}
	return usbBoard{}, "", ""
}
func detectBoard(root string, occupied []string, fp string) (usbEvent, error) {
	target, stage := newPort(occupied)
	if stage != "" {
		return usbEvent{Stage: stage}, nil
	}
	link, err := openBoard(target)
	if err != nil {
		return usbEvent{Stage: "permission"}, nil
	}
	defer unix.Close(link.fd)
	b, _, owner := link.hello(target, portKind(target))
	if owner == "" || (fp != "" && !strings.EqualFold(fp, b.Fingerprint)) {
		return usbEvent{Stage: "unknown"}, nil
	}
	_, e := os.Lstat(filepath.Join(root, "board-"+b.Fingerprint+".id"))
	if owner != "new" || !os.IsNotExist(e) {
		return usbEvent{Stage: "paired"}, nil
	}
	return usbEvent{Stage: "detected", Board: b}, nil
}

// CommonRecord in firmware/soil_node/usb_wifi_setup.h, including the NUL padding.
func commonRecord(req usbRequest, key, id, host, ca, manifest string) ([]byte, error) {
	data := make([]byte, 3456)
	offset := 0
	for _, f := range []struct {
		value string
		width int
	}{
		{req.SSID, 33}, {req.Password, 65}, {key, 257}, {id, 21}, {host, 256}, {"8443", 6}, {ca, 2049}, {manifest, 769},
	} {
		if f.value == "" || len(f.value) >= f.width || strings.ContainsRune(f.value, 0) {
			return nil, errors.New("record")
		}
		copy(data[offset:], f.value)
		offset += f.width
	}
	return data, nil
}
func (l *serialLink) save(mac string, data []byte) bool {
	line := "TANOKAMI_BOARD_SET " + mac + " " + base64.StdEncoding.EncodeToString(data) + "\n"
	for len(line) > 0 {
		n := min(48, len(line))
		if !l.send(line[:n]) {
			return false
		}
		line = line[n:]
		time.Sleep(25 * time.Millisecond)
	}
	deadline := time.Now().Add(7 * time.Second)
	for {
		response, ok := l.read(deadline)
		if !ok || response == "TANOKAMI_WIFI_FAILED" {
			return false
		}
		if response == "TANOKAMI_WIFI_SAVED" {
			return true
		}
	}
}
func writeBoard(s *Server, root string, p usbPlan, req usbRequest, retry bool) string {
	if p.Transport == "lora" && !retry {
		return pairRadio(s, root, p)
	}
	if !personal.Ready() || !p.Child.Common || p.Transport != "wifi" || !networkValid(req) {
		return "changed"
	}
	link, err := openBoard(p.Child.Port)
	if err != nil {
		return "changed"
	}
	defer unix.Close(link.fd)
	b, mac, owner := link.hello(p.Child.Port, portKind(p.Child.Port))
	if b.Fingerprint != p.Child.Fingerprint || b.Profile != p.Child.Profile || (owner != "new" && (!retry || owner != p.ID)) {
		return "changed"
	}
	key := randomHex(32)
	if retry {
		key = s.usb.retryKey
		if key == "" || s.usb.identify(key) != p.ID {
			return "changed"
		}
	}
	prefix, err := personal.Network(root)
	if err != nil {
		return "failed"
	}
	ca, err := os.ReadFile(filepath.Join(root, "lan/ca.pem"))
	if err != nil {
		return "failed"
	}
	data, err := commonRecord(req, key, p.ID, prefix.Addr().String(), string(ca), p.Manifest)
	if err != nil {
		return "failed"
	}
	defer clear(data)
	if !retry {
		file := filepath.Join(root, "board-"+b.Fingerprint+".id")
		f, e := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return "changed"
		}
		_, e = f.WriteString(p.ID)
		if closeErr := f.Close(); e != nil || closeErr != nil || s.bindUSB(root, p, key) != nil {
			os.Remove(file)
			return "failed"
		}
		s.usb.retryKey = key
	}
	if !link.save(mac, data) {
		return "wifi_error"
	}
	return "waiting"
}
