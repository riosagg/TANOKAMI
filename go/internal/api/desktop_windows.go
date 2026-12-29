//go:build windows && (amd64 || arm64)

package api

import (
	"encoding/binary"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var tcpTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// MIB_TCPTABLE_OWNER_MODULE (Win64): 8 バイト境界の行に接続元 PID と
// 作成時刻がある。受信側ではなく、ブラウザー側のソケットを完全一致で探す。
func clientSocket(client, server netip.AddrPort) (uint32, uint64) {
	const (
		ownerModuleConnections = 7 // TCP_TABLE_OWNER_MODULE_CONNECTIONS
		established            = 5
		rowSize                = 32 + 16*8
	)
	if tcpTable.Find() != nil {
		return 0, 0
	}
	size := uint32(16384)
	for attempt := 0; attempt < 4 && size > 0 && size <= 16<<20; attempt++ {
		data := make([]byte, size)
		code, _, _ := tcpTable.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)),
			0, windows.AF_INET, ownerModuleConnections, 0)
		if code == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if code != 0 || len(data) < 8 {
			return 0, 0
		}
		count := int(binary.LittleEndian.Uint32(data))
		if count > (len(data)-8)/rowSize {
			return 0, 0
		}
		for i := 0; i < count; i++ {
			row := data[8+i*rowSize:][:rowSize]
			if binary.LittleEndian.Uint32(row) == established &&
				[4]byte(row[4:8]) == client.Addr().As4() && binary.BigEndian.Uint16(row[8:10]) == client.Port() &&
				[4]byte(row[12:16]) == server.Addr().As4() && binary.BigEndian.Uint16(row[16:18]) == server.Port() {
				return binary.LittleEndian.Uint32(row[20:24]), binary.LittleEndian.Uint64(row[24:32])
			}
		}
		break
	}
	return 0, 0
}

func logonSID(t windows.Token) string {
	groups, err := t.GetTokenGroups()
	if err != nil {
		return ""
	}
	for _, group := range groups.AllGroups() {
		if group.Attributes&windows.SE_GROUP_LOGON_ID == windows.SE_GROUP_LOGON_ID {
			return group.Sid.String()
		}
	}
	return ""
}

func windowsBrowser(client, server netip.AddrPort) bool {
	exe, err := os.Executable()
	return err == nil && !autoLoginPaused(filepath.Dir(exe)) && windowsOwner(client, server)
}

func windowsOwner(client, server netip.AddrPort) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	// 受信機フォルダーで明示的に許可された Windows ユーザーに限定する。
	allowed, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "windows-admin.sid"))
	if err != nil {
		return false
	}
	self := windows.GetCurrentProcessToken()
	owner, err := self.GetTokenUser()
	if err != nil || owner.User.Sid.String() != strings.TrimSpace(string(allowed)) {
		return false
	}
	pid, opened := clientSocket(client, server)
	if pid == 0 || opened == 0 {
		return false
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(process)
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(process, &created, &exited, &kernel, &user) != nil ||
		uint64(created.HighDateTime)<<32|uint64(created.LowDateTime) > opened {
		return false
	}
	// ローカルの中継サービスや CLI を管理ブラウザーとして扱わない。
	var image [1024]uint16
	n := uint32(len(image))
	if windows.QueryFullProcessImageName(process, 0, &image[0], &n) != nil {
		return false
	}
	switch strings.ToLower(filepath.Base(windows.UTF16ToString(image[:n]))) {
	case "chrome.exe", "msedge.exe", "firefox.exe", "brave.exe":
	default:
		return false
	}
	var token windows.Token
	if windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	peer, err := token.GetTokenUser()
	if err != nil || !peer.User.Sid.Equals(owner.User.Sid) {
		return false
	}
	logon := logonSID(self)
	if logon == "" || logonSID(token) != logon {
		return false
	}
	// プロセス照合中の切断・ポート再利用を拒否する。
	again, when := clientSocket(client, server)
	return pid == again && opened == when
}
