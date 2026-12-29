package api

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Use only present native ESP32 USB Serial/JTAG interfaces. Never open an
// arbitrary COM port submitted by a browser or copied from an old plan.
var comName = regexp.MustCompile("^COM[1-9][0-9]{0,3}$")

func init() { nativeInventory = radioPorts }
func radioPorts() []string {
	ports, e := registry.OpenKey(registry.LOCAL_MACHINE, "HARDWARE\\DEVICEMAP\\SERIALCOMM", registry.QUERY_VALUE)
	if e != nil {
		return nil
	}
	defer ports.Close()
	present := map[string]bool{}
	names, _ := ports.ReadValueNames(-1)
	for _, name := range names {
		v, _, e := ports.GetStringValue(name)
		if e == nil && comName.MatchString(v) {
			present[v] = true
		}
	}
	usb, e := registry.OpenKey(registry.LOCAL_MACHINE, "SYSTEM\\CurrentControlSet\\Enum\\USB\\VID_303A&PID_1001", registry.ENUMERATE_SUB_KEYS)
	if e != nil {
		return nil
	}
	defer usb.Close()
	ids, _ := usb.ReadSubKeyNames(-1)
	var result []string
	for _, id := range ids {
		k, e := registry.OpenKey(usb, id+"\\Device Parameters", registry.QUERY_VALUE)
		if e != nil {
			continue
		}
		port, _, err := k.GetStringValue("PortName")
		k.Close()
		if err == nil && present[port] {
			result = append(result, port)
			delete(present, port)
		}
	}
	return result
}
func portKind(name string) string {
	if comName.MatchString(name) {
		for _, v := range radioPorts() {
			if v == name {
				return "usb"
			}
		}
	}
	return ""
}
func gatewayPort(b usbBoard) string { return b.Port }

type serialLink struct {
	handle  windows.Handle
	pending string
	dead    bool
}

func openBoard(name string) (*serialLink, error) {
	if portKind(name) != "usb" {
		return nil, errors.New("port")
	}
	path, _ := windows.UTF16PtrFromString("\\\\.\\" + name)
	h, err := windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, err
	}
	var d windows.DCB
	d.DCBlength = uint32(unsafe.Sizeof(d))
	if err = windows.GetCommState(h, &d); err == nil {
		d.BaudRate = 115200
		d.Flags = 0x11 // binary + DTR enabled
		d.ByteSize = 8
		d.Parity = 0
		d.StopBits = 0
		err = windows.SetCommState(h, &d)
	}
	if err == nil {
		err = windows.SetCommTimeouts(h, &windows.CommTimeouts{ReadIntervalTimeout: 10, ReadTotalTimeoutConstant: 50, WriteTotalTimeoutConstant: 2000})
	}
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	return &serialLink{handle: h}, nil
}
func (l *serialLink) close()             { windows.CloseHandle(l.handle) }
func (l *serialLink) disconnected() bool { return l.dead }
func (l *serialLink) send(text string) bool {
	var n uint32
	return windows.WriteFile(l.handle, []byte(text), &n, nil) == nil && int(n) == len(text)
}
func (l *serialLink) read(deadline time.Time) (string, bool) {
	var b [512]byte
	for !l.dead && time.Now().Before(deadline) {
		if line, rest, ok := strings.Cut(l.pending, "\n"); ok {
			l.pending = rest
			return strings.TrimSuffix(line, "\r"), true
		}
		var n uint32
		if windows.ReadFile(l.handle, b[:], &n, nil) != nil {
			l.dead = true
			break
		}
		l.pending += string(b[:n])
		if len(l.pending) > 4096 {
			l.dead = true
			break
		}
	}
	return "", false
}
