package main

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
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

// The personal installer commits by moving its unique marker into the
// retained backup directory. Disappearance alone must not enable reception.
func pendingUpdate(root string) (string, string, error) {
	pending := filepath.Join(root, ".db-pending")
	info, err := os.Lstat(pending)
	if os.IsNotExist(err) {
		return "", "", nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() != 24 {
		return "", "", errors.New("invalid pending update")
	}
	b, err := os.ReadFile(pending)
	if err != nil || !regexp.MustCompile(`^receiver-backup\.[a-zA-Z0-9]{8}$`).Match(b) {
		return "", "", errors.New("invalid update directory")
	}
	return string(b), filepath.Join(root, string(b), "committed"), nil
}

func awaitApproval(file, probe string, activated chan<- struct{}) {
	for {
		if marker, err := os.ReadFile(file); err == nil && string(marker) == probe {
			close(activated)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}
