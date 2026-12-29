// Package platform は OS ごとに値が変わる処理をまとめる。
//
// **設計方針**（PLATFORM_SURVEY.md の結論）:
//   - OS 別コードは書かない。Go 標準ライブラリが吸収する
//   - サービス登録・解除は配布物（スクリプト）で行い、このパッケージには入れない
//
// ここに入れるのは「起動時にどこを基準にするか」だけ。
package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// EnvDataDir はデータ保存先を上書きする環境変数（Python 版と同じ名前）。
const EnvDataDir = "TANOKAMI_DATA_DIR"

// EnvDB は DB のフルパスを上書きする環境変数（Python 版と同じ名前）。
const EnvDB = "TANOKAMI_DB"

// Root は基準ディレクトリを返す。
//
// **実行ファイルの場所を基準にする**（Python 版のカレントディレクトリ基準からの変更）。
//
// 理由: Windows のショートカットは「作業ディレクトリ」を別に指定できるため、
// カレントディレクトリ基準だと DB が意図しない場所に作られる。
// 実行ファイル基準なら3OSで同じ挙動になり、USB メモリに入れて持ち運んでも正しく動く。
//
// `go run` のように一時ディレクトリで動く場合は、カレントディレクトリの方が
// 開発時の期待に合うため、実行ファイルが一時領域にあるときはカレントを使う。
func Root() string {
	exe, err := os.Executable()
	if err != nil {
		return currentDir()
	}
	// シンボリックリンクを解決（macOS の .app などで必要）
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir := filepath.Dir(exe)

	// `go run` は os.TempDir() 配下で動く。開発時はカレントを優先する。
	if isTempDir(dir) {
		return currentDir()
	}
	return dir
}

func currentDir() string {
	if dir, err := os.Getwd(); err == nil {
		return dir
	}
	return "."
}

// isTempDir は「go run の一時ディレクトリか」を判定する。
func isTempDir(dir string) bool {
	temp := os.TempDir()
	if temp == "" {
		return false
	}
	cleanedDir := filepath.Clean(dir)
	cleanedTemp := filepath.Clean(temp)
	return cleanedDir == cleanedTemp || strings.HasPrefix(cleanedDir, cleanedTemp+string(os.PathSeparator))
}

// DataDir はデータ（DB）の置き場所を返す。
//
// 優先順位:
//  1. 環境変数 TANOKAMI_DATA_DIR
//  2. 実行ファイルと同じ場所の `data/`（ポータブル配置）
//  3. OS のユーザー設定ディレクトリ配下 `tanokami/`（書き込めない場所に置かれた場合）
//
// **2 を既定にする理由**: USB メモリや任意のフォルダに展開して動かせるようにするため。
// `C:\Program Files\` のような書き込めない場所では 3 にフォールバックする。
func DataDir() string {
	if dir := strings.TrimSpace(os.Getenv(EnvDataDir)); dir != "" {
		return dir
	}
	portable := filepath.Join(Root(), "data")
	if writable(portable) {
		return portable
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, "tanokami")
	}
	return "data"
}

// DBPath は SQLite の実体パスを返す。
func DBPath() string {
	if path := strings.TrimSpace(os.Getenv(EnvDB)); path != "" {
		return path
	}
	return filepath.Join(DataDir(), "tanokami.db")
}

// MockupDir は開発時に画面を配信するディレクトリ（配布時は埋め込みを使う）。
func MockupDir() string {
	return filepath.Join(Root(), "mockup")
}

// EnsureDataDir はデータディレクトリを作る（初回起動時）。
func EnsureDataDir() error {
	return os.MkdirAll(filepath.Dir(DBPath()), 0o755)
}

// writable はディレクトリを作れる（または既に書き込める）かを確かめる。
//
// 判定のために一時ファイルを作る。失敗したら false。
func writable(dir string) bool {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	// 固定名で開くと、他利用者が同名のリンクを置いていた場合に
	// そのファイルを切り詰めて消してしまう（CWE-59。セキュリティレビュー指摘14）。
	// 排他的に生成し、自分が作ったファイルだけを片付ける。
	file, err := os.CreateTemp(dir, ".write-test-*")
	if err != nil {
		return false
	}
	probe := file.Name()
	_ = file.Close()
	_ = os.Remove(probe)
	return true
}
