package main

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// Only the Windows installer opts in. Use the normal HTTP and SQLite shutdown
// path without exposing a network stop command or terminating another process.
func listenForDesktopStop(stop chan<- os.Signal) {
	if os.Getenv("TANOKAMI_DESKTOP") != "1" {
		return
	}
	name, err := windows.UTF16PtrFromString(fmt.Sprintf(`Local\TANOKAMI.Stop.%d`, os.Getpid()))
	if err != nil {
		return
	}
	event, err := windows.CreateEvent(nil, 0, 0, name)
	if err != nil {
		if event != 0 {
			windows.CloseHandle(event)
		}
		return
	}
	go func() {
		defer windows.CloseHandle(event)
		if result, err := windows.WaitForSingleObject(event, windows.INFINITE); err == nil && result == windows.WAIT_OBJECT_0 {
			stop <- os.Interrupt
		}
	}()
}
