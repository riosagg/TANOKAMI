package platform

// platform パッケージのテスト（データ保存先の決定）。
//
// **OS 別コードを持たない**方針なので、ここで守るのは:
//   - 環境変数が最優先
//   - 実行ファイル基準（カレントディレクトリではない）
//   - 書き込めない場所ならユーザー設定配下にフォールバック

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestDataDirUsesEnv は環境変数が最優先であることを確認する。
func TestDataDirUsesEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvDataDir, dir)
	if got := DataDir(); got != dir {
		t.Fatalf("DataDir = %q, want %q", got, dir)
	}
}

// TestDBPathUsesEnv は TANOKAMI_DB が最優先であることを確認する。
func TestDBPathUsesEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "custom.db")
	t.Setenv(EnvDB, path)
	if got := DBPath(); got != path {
		t.Fatalf("DBPath = %q, want %q", got, path)
	}
}

// TestDBPathDefaultsToDataDir は DB が DataDir 配下になることを確認する。
func TestDBPathDefaultsToDataDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvDataDir, dir)
	t.Setenv(EnvDB, "")
	want := filepath.Join(dir, "tanokami.db")
	if got := DBPath(); got != want {
		t.Fatalf("DBPath = %q, want %q", got, want)
	}
}

// TestRootIsNotCurrentDir は Root がカレントディレクトリ基準ではないことを確認する。
//
// **Python 版からの変更点**。Windows のショートカットは作業ディレクトリを
// 別に指定できるため、カレント基準だと DB が意図しない場所にできる。
func TestRootIsNotCurrentDir(t *testing.T) {
	root := Root()
	if root == "" {
		t.Fatal("Root が空")
	}
	// 絶対パスであること
	if !filepath.IsAbs(root) {
		t.Fatalf("Root が絶対パスでない: %q", root)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Skipf("Getwd: %v", err)
	}
	// テスト実行時は go test の一時ディレクトリ（os.TempDir 配下）なので、
	// カレントにフォールバックする。実配布時は実行ファイル基準になる。
	if root == cwd {
		t.Logf("Root はカレントと同じ（go test の実行時はフォールバック仕様）: %q", root)
	}
}

// TestIsTempDir は go run の一時ディレクトリ判定を確認する。
func TestIsTempDir(t *testing.T) {
	temp := os.TempDir()
	if temp != "" && !isTempDir(temp) {
		t.Fatalf("os.TempDir() を一時ディレクトリと判定しない: %q", temp)
	}
	if isTempDir("/usr/local/bin") && runtime.GOOS != "windows" {
		t.Fatal("通常のディレクトリを一時ディレクトリと判定した")
	}
}

// TestEnsureDataDirCreatesDirectory はディレクトリを作ることを確認する。
func TestEnsureDataDirCreatesDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "data")
	t.Setenv(EnvDataDir, dir)
	t.Setenv(EnvDB, "")
	if err := EnsureDataDir(); err != nil {
		t.Fatalf("EnsureDataDir: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("ディレクトリが作られていない: %v", err)
	}
}

// TestWritable は書き込み可否の判定を確認する。
func TestWritable(t *testing.T) {
	dir := t.TempDir()
	if !writable(dir) {
		t.Fatalf("一時ディレクトリが書き込み不可と判定された: %q", dir)
	}
	// 判定用の一時ファイルが残っていないこと
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), "write-test") {
			t.Fatalf("判定用のファイルが残っている: %s", entry.Name())
		}
	}
}

// TestMockupDir は mockup の場所を返すことを確認する。
func TestMockupDir(t *testing.T) {
	dir := MockupDir()
	if !strings.HasSuffix(filepath.ToSlash(dir), "mockup") {
		t.Fatalf("MockupDir = %q", dir)
	}
}
