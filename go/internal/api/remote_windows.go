//go:build windows && (amd64 || arm64)

package api

import (
	"context"
	"encoding/json"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

type windowsServeCLI struct{ path string }

func systemServeCLI() serveCLI {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return windowsServeCLI{}
	}
	return windowsServeCLI{filepath.Join(dir, "Tailscale", "tailscale.exe")}
}
func (c windowsServeCLI) command(ctx context.Context, args ...string) (*exec.Cmd, error) {
	if c.path == "" {
		return nil, os.ErrNotExist
	}
	if _, err := os.Stat(c.path); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, c.path, args...)
	cmd.Dir = filepath.Dir(c.path)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	// Never pass the receiver's credentials or user-supplied CLI overrides.
	cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "LOCALAPPDATA=" + os.Getenv("LOCALAPPDATA"), "USERPROFILE=" + os.Getenv("USERPROFILE"), "TEMP=" + os.TempDir()}
	return cmd, nil
}
func (c windowsServeCLI) read(ctx context.Context, v any, args ...string) error {
	cmd, err := c.command(ctx, args...)
	if err != nil {
		return err
	}
	data, err := cmd.Output()
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}
func (c windowsServeCLI) start(ctx context.Context, target string) (<-chan struct{}, error) {
	cmd, err := c.command(ctx, "serve", "--https="+servePort, target)
	if err != nil {
		return nil, err
	}
	// Keep the foreground Serve process tied to this receiver even on abrupt exit.
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, handle)
		windows.CloseHandle(handle)
	}
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		windows.CloseHandle(job)
		return nil, err
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); windows.CloseHandle(job); close(done) }()
	return done, nil
}
