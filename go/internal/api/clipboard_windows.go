//go:build windows && (amd64 || arm64)

package api

import (
	"os"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32       = windows.NewLazySystemDLL("user32.dll")
	kernel32     = windows.NewLazySystemDLL("kernel32.dll")
	clipSequence = user32.NewProc("GetClipboardSequenceNumber")
	clipEmpty    = user32.NewProc("EmptyClipboard")
)

// EmptyClipboard and SetClipboardData require an owning window on the calling
// thread. Use a message-only window; no credential passes through HTTP or a CLI.
func withClipboard(fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, _ := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, ^uintptr(2), 0, 0, 0)
	if hwnd == 0 {
		return os.ErrInvalid
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	for i := 0; i < 5; i++ {
		if ok, _, _ := user32.NewProc("OpenClipboard").Call(hwnd); ok != 0 {
			defer user32.NewProc("CloseClipboard").Call()
			return fn()
		}
		time.Sleep(20 * time.Millisecond)
	}
	return os.ErrPermission
}

func setClipData(format uintptr, data []byte) error {
	size := uintptr(len(data))
	handle, _, _ := kernel32.NewProc("GlobalAlloc").Call(2, size) // GMEM_MOVEABLE
	if handle == 0 {
		return os.ErrInvalid
	}
	ptr, _, _ := kernel32.NewProc("GlobalLock").Call(handle)
	if ptr != 0 {
		kernel32.NewProc("RtlMoveMemory").Call(ptr, uintptr(unsafe.Pointer(&data[0])), size)
		kernel32.NewProc("GlobalUnlock").Call(handle)
		if result, _, _ := user32.NewProc("SetClipboardData").Call(format, handle); result != 0 {
			return nil
		}
	}
	kernel32.NewProc("GlobalFree").Call(handle)
	return os.ErrInvalid
}

func copyAdminKey(key string) error {
	name, _ := windows.UTF16PtrFromString("ExcludeClipboardContentFromMonitorProcessing")
	exclude, _, _ := user32.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(name)))
	if exclude == 0 {
		return os.ErrInvalid
	}
	var seq uintptr
	err := withClipboard(func() error {
		if ok, _, _ := clipEmpty.Call(); ok == 0 {
			return os.ErrInvalid
		}
		if err := setClipData(exclude, []byte{1, 0, 0, 0}); err != nil {
			return err
		}
		text := secureStringBytes(key)
		text = append(text, 0, 0)
		defer clear(text)
		if err := setClipData(13, text); err != nil {
			return err
		} // CF_UNICODETEXT
		seq, _, _ = clipSequence.Call()
		return nil
	})
	if err == nil && seq != 0 {
		time.AfterFunc(time.Minute, func() {
			_ = withClipboard(func() error {
				if now, _, _ := clipSequence.Call(); now == seq {
					clipEmpty.Call()
				}
				return nil
			})
		})
	}
	return err
}
