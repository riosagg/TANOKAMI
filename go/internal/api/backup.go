package api

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tanokami/internal/store"
)

type desktopGrant struct{}
type backupManager struct {
	sync.Mutex
	pending *pendingBackup
}
type pendingBackup struct {
	updateLease *os.File
	token       string
	digest      [32]byte
	expires     time.Time
	file        *os.File
	uploaded    bool
	timer       *time.Timer
}

func (m *backupManager) clear() {
	if p := m.pending; p != nil {
		p.timer.Stop()
		if p.updateLease != nil {
			p.updateLease.Close()
		}
		p.file.Close()
		if p.uploaded {
			os.Remove(p.file.Name())
		}
		m.pending = nil
	}
}

type savedBackup struct {
	store.BackupInfo
	ID     string `json:"id"`
	Size   int64  `json:"size"`
	Safety bool   `json:"safety"`
}

var backupID = regexp.MustCompile(`^(manual|before)-[a-f0-9]{32}$`)

func openSaved(dir, id string) (*os.File, error) {
	if !backupID.MatchString(id) {
		return nil, store.ErrBackup
	}
	path := filepath.Join(dir, id+".tanokami")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > store.BackupLimit {
		return nil, store.ErrBackup
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		f.Close()
		return nil, store.ErrBackup
	}
	return f, nil
}
func history(dir string) ([]savedBackup, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	items := []savedBackup{}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".tanokami")
		if !ok || !backupID.MatchString(id) {
			continue
		}
		f, err := openSaved(dir, id)
		if err != nil {
			continue
		}
		b, err := store.BackupHeader(f)
		info, statErr := f.Stat()
		f.Close()
		if err == nil && statErr == nil {
			items = append(items, savedBackup{b, id, info.Size(), strings.HasPrefix(id, "before-")})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Created.After(items[j].Created) })
	return items, nil
}
func saveBackup(dir string, safety bool, write store.Snapshot) (savedBackup, error) {
	var item savedBackup
	f, err := os.CreateTemp(dir, ".writing-*")
	if err != nil {
		return item, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	item.BackupInfo, err = write(f)
	if err != nil {
		return item, err
	}
	if err = f.Sync(); err != nil {
		return item, err
	}
	info, err := f.Stat()
	if err != nil {
		return item, err
	}
	if err = f.Close(); err != nil {
		return item, err
	}
	item.ID = "manual-" + randomHex(16)
	if safety {
		item.ID = "before-" + randomHex(16)
	}
	item.Size = info.Size()
	item.Safety = safety
	return item, os.Rename(f.Name(), filepath.Join(dir, item.ID+".tanokami"))
}

func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, msg string) { s.writeDetailString(w, status, msg) }
	if r.Context().Value(desktopGrant{}) != true {
		fail(403, "受信機を設定したWindowsユーザーで、このPCから開いてください。")
		return
	}
	m := &s.backups
	if !m.TryLock() {
		fail(409, "ほかのバックアップ操作が終わってからお試しください。")
		return
	}
	defer m.Unlock()
	ctx := r.Context()
	action := r.PathValue("action")
	if action == "cancel" {
		if m.pending != nil && m.pending.token == r.Header.Get("X-Tanokami-Confirm") {
			m.clear()
		}
		w.WriteHeader(204)
		return
	}
	dir := filepath.Join(filepath.Dir(s.Store.Path()), "backups")
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		fail(500, "保存先を作れません。空き容量と権限を確認してください。")
		return
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		fail(500, "バックアップの保存先を確認してください。")
		return
	}
	id := r.Header.Get("X-Tanokami-Backup")
	switch action {
	case "list":
		current, err := s.Store.BackupInfo(ctx)
		if err != nil {
			fail(500, "現在のデータを読み取れません。")
			return
		}
		items, err := history(dir)
		if err != nil {
			fail(500, "バックアップの一覧を開けません。")
			return
		}
		writeJSON(w, 200, map[string]any{"current": current, "items": items})
	case "create":
		b, err := saveBackup(dir, false, func(f io.ReadWriteSeeker) (store.BackupInfo, error) { return s.Store.Backup(ctx, f) })
		if err != nil {
			fail(500, "保存と検証を完了できません。空き容量とデータのサイズを確認してください。")
			return
		}
		writeJSON(w, 201, b)
	case "download":
		f, err := openSaved(dir, id)
		if err != nil {
			fail(404, "保存したバックアップが見つかりません。")
			return
		}
		defer f.Close()
		b, _, err := s.Store.InspectBackup(ctx, f)
		if err != nil {
			fail(422, "ファイルを検証できません。新しくバックアップを作成してください。")
			return
		}
		info, err := f.Stat()
		if err != nil {
			fail(500, "ファイルを読み取れません。")
			return
		}
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			fail(500, "ファイルを読み取れません。")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="TANOKAMI-`+b.Created.Local().Format("20060102-150405")+`.tanokami"`)
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		_, _ = io.Copy(w, f)
	case "preview":
		s.previewBackup(w, r, dir, id)
	case "restore":
		s.applyBackup(w, r, dir)
	default:
		fail(404, "操作が見つかりません。")
	}
}

func (s *Server) previewBackup(w http.ResponseWriter, r *http.Request, dir, id string) {
	m := &s.backups
	p := &pendingBackup{token: randomHex(16), uploaded: id == ""}
	defer func() {
		if p.file != nil && m.pending != p {
			p.file.Close()
			if p.uploaded {
				os.Remove(p.file.Name())
			}
		}
	}()
	var err error
	if p.uploaded {
		p.file, err = os.CreateTemp(dir, ".preview-*")
		if err == nil {
			_, err = io.Copy(p.file, http.MaxBytesReader(w, r.Body, store.BackupLimit))
			if err == nil {
				_, err = p.file.Seek(0, io.SeekStart)
			}
		}
	} else {
		p.file, err = openSaved(dir, id)
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			s.writeDetailString(w, 413, "256 MiBまでのファイルを選んでください。")
			return
		}
		s.writeDetailString(w, 422, "バックアップを開けません。ファイルと空き容量を確認してください。")
		return
	}
	b, digest, err := s.Store.InspectBackup(r.Context(), p.file)
	if err != nil {
		s.writeDetailString(w, 422, "確認できないファイルです。設定画面で保存した正常な .tanokami ファイルを選んでください。")
		return
	}
	current, err := s.Store.BackupInfo(r.Context())
	if err != nil {
		s.writeDetailString(w, 500, "現在のデータを読み取れません。")
		return
	}
	if p.updateLease, err = desktopUpdateLease(); err != nil {
		s.writeDetailString(w, 503, "アプリの更新が終わってから再試行してください。")
		return
	}
	m.clear()
	p.digest = digest
	p.expires = time.Now().Add(10 * time.Minute)
	p.timer = time.AfterFunc(10*time.Minute, func() {
		m.Lock()
		defer m.Unlock()
		if m.pending == p {
			m.clear()
		}
	})
	m.pending = p
	writeJSON(w, 200, map[string]any{"backup": b, "current": current, "token": p.token})
}

func (s *Server) applyBackup(w http.ResponseWriter, r *http.Request, dir string) {
	m := &s.backups
	p := m.pending
	if p == nil || time.Now().After(p.expires) || r.Header.Get("X-Tanokami-Confirm") != p.token {
		s.writeDetailString(w, 409, "確認の有効期限が切れました。もう一度バックアップを選んでください。")
		return
	}
	if !s.dataGate.TryLock() {
		s.writeDetailString(w, 409, "受信や保存の処理中です。少し待ってから再試行してください。")
		return
	}
	defer s.dataGate.Unlock()
	if !s.usb.op.TryLock() {
		s.writeDetailString(w, 409, "USB操作の完了後にお試しください。")
		return
	}
	defer s.usb.op.Unlock()
	defer m.clear()
	if _, err := p.file.Seek(0, io.SeekStart); err != nil {
		s.writeDetailString(w, 422, "もう一度ファイルを選んでください。")
		return
	}
	var safety savedBackup
	err := s.Store.RestoreBackup(r.Context(), p.file, p.digest, func(write store.Snapshot) error {
		var e error
		safety, e = saveBackup(dir, true, write)
		return e
	})
	if err != nil {
		if errors.Is(err, store.ErrSafety) {
			s.writeDetailString(w, 500, "現在のデータを退避できないため復元を中止しました。空き容量を確認してください。")
			return
		}
		s.writeDetailString(w, 422, "復元できません。現在のデータは変更していません。別のバックアップを選んでください。")
		return
	}
	s.probes.Lock()
	s.probes.jobs = nil
	s.probes.firmware = nil
	s.probes.Unlock()
	writeJSON(w, 200, map[string]any{"safety": safety})
}
