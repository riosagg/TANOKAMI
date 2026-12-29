package main

import (
	"io"
	"net/http"
	"os"
)

// Only the installer owns the write end of this pipe. EOF aborts the probe.
func activateDesktop(pipe io.Reader, activated chan<- struct{}) bool {
	var command [1]byte
	if _, err := io.ReadFull(pipe, command[:]); err != nil || command[0] != 1 {
		return false
	}
	close(activated)
	return true
}

// The normal desktop receiver holds a shared file handle for each request.
// Windows denies the installer's exclusive open until in-flight requests finish.
func desktopGate(next http.Handler, probe, lock string, activated <-chan struct{}) http.Handler {
	if probe == "" && lock == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		maintenance := probe != ""
		select {
		case <-activated:
			maintenance = false
		default:
		}
		if maintenance {
			if r.Method != http.MethodGet || r.URL.Path != "/api/v1/health" && r.URL.Path != "/" {
				http.Error(w, "maintenance", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("X-Tanokami-Probe", probe)
		} else if lock != "" {
			f, err := os.Open(lock)
			if err != nil {
				http.Error(w, "maintenance", http.StatusServiceUnavailable)
				return
			}
			defer f.Close()
		}
		next.ServeHTTP(w, r)
	})
}
