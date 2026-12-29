package api

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Reproduce the installer's FileShare.None while an asynchronous helper is
// still running, after the HTTP handler has released its own shared handle.
func TestUSBUpdateLease(t *testing.T) {
	shell, err := exec.LookPath("pwsh.exe")
	if err != nil {
		t.Skip("PowerShell required for Windows setup")
	}
	for _, reconnect := range []bool{false, true} {
		root := t.TempDir()
		marker := filepath.Join(root, "setup-v1.json")
		script := filepath.Join(root, "usb_dashboard.ps1")
		if err := os.WriteFile(marker, nil, 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TANOKAMI_UPDATE_LOCK", marker)
		name, err := windows.UTF16PtrFromString(marker)
		if err != nil {
			t.Fatal(err)
		}
		exclusive := func() error {
			h, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
			if err == nil {
				windows.CloseHandle(h)
			}
			return err
		}
		if err := exclusive(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(script, []byte("[void][Console]::ReadLine()\n[IO.File]::WriteAllText((Join-Path $PSScriptRoot 'active'),'1')\nfor($i=0;$i -lt 200 -and !(Test-Path (Join-Path $PSScriptRoot 'finish'));$i++){Start-Sleep -Milliseconds 50}\n'flash_error'\n"), 0600); err != nil {
			t.Fatal(err)
		}
		s := &Server{}
		s.usb.op.Lock()
		lease, err := desktopUpdateLease()
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.runUSB(usbTools{root, script, shell}, usbPlan{}, usbRequest{}, reconnect, lease)
		}()
		deadline := time.Now().Add(20 * time.Second)
		for {
			if _, err := os.Stat(filepath.Join(root, "active")); err == nil {
				break
			}
			select {
			case <-done:
				t.Fatal("helper ended before synchronization")
			case <-time.After(50 * time.Millisecond):
			}
			if time.Now().After(deadline) {
				t.Fatal("USB helper timed out")
			}
		}
		busy := exclusive()
		if err := os.WriteFile(filepath.Join(root, "finish"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("USB cleanup timeout")
		}
		if !errors.Is(busy, windows.ERROR_SHARING_VIOLATION) {
			t.Fatal("update not blocked", busy)
		}
		if err := exclusive(); err != nil {
			t.Fatal("lease leaked", err)
		}
	}
}
