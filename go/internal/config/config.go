// Package config は定数・パス・バージョンを持つ。
//
// Python 版 config.py のうち、P0 で必要な範囲だけを移植している。
// 値は API_CONTRACT.md と Python 実装に一致させること（差分が出ると P5 で落ちる）。
package config

import (
	"os"
	"path/filepath"

	"tanokami/internal/platform"
)

// AppVersion は API が返すバージョン（Python 版 config.APP_VERSION）。
const AppVersion = "1.0.0"

// FarmName は圃場名の既定値（DB に無いとき）。
const FarmName = "第一圃場"

// SchemaVersion は計測値ペイロードのスキーマ版（API_CONTRACT.md §4.1）。
const SchemaVersion = 1

// DefaultIntervalMinutes は子機の既定周期（分）。
const DefaultIntervalMinutes = 5

// MaxBatchReadings は 1 回の受信で受け付ける最大件数。
const MaxBatchReadings = 500

// MonitorIntervalSeconds は監視ループの周期（秒）。
const MonitorIntervalSeconds = 60

// MaxHistoryPoints は履歴応答の点数上限（巨大応答の防止）。
const MaxHistoryPoints = 5000

// OfflineIntervalFactor / OfflineMinMinutes は通信停止判定。
const (
	OfflineIntervalFactor = 3
	OfflineMinMinutes     = 15
)

// テキスト項目の上限（Python 版 main.TEXT_FIELD_LIMITS）。
const (
	BedLimit   = 40
	BlockLimit = 20
	NoteLimit  = 300
)

// TextFieldLimits はテキスト項目ごとの上限。
var TextFieldLimits = map[string]int{
	"bed":   BedLimit,
	"block": BlockLimit,
	"note":  NoteLimit,
}

// Root はリポジトリのルート。Go 版は go/ 配下から2階層上。
func Root() string {
	// 実行ファイル基準ではなく、起動時のカレントディレクトリを優先する。
	// 配布時は tanokami と同じ場所に mockup/ と DB を置く想定なので、
	// "動いている場所" が正になる。
	if dir, err := os.Getwd(); err == nil {
		return dir
	}
	return "."
}

// DataDir は DB の置き場所（判定は platform パッケージに一本化する）。
func DataDir() string {
	return platform.DataDir()
}

// DBPath は SQLite の実体（判定は platform パッケージに一本化する）。
func DBPath() string {
	return platform.DBPath()
}

// MockupDir は静的配信の元ディレクトリ（配布時は埋め込みを使うので参照されない）。
func MockupDir() string {
	return filepath.Join(Root(), "mockup")
}

// AllowBackfill は過去時刻の受理（デモ投入用）。既定は無効。
func AllowBackfill() bool {
	v := os.Getenv("TANOKAMI_ALLOW_BACKFILL")
	return v == "1" || v == "true" || v == "TRUE" || v == "yes"
}

// BackfillMaxDays は過去に遡れる最大日数。
const BackfillMaxDays = 31

// センサー（RS485 / Modbus RTU）の仕様（API_CONTRACT.md §3）。
const (
	SensorBaud          = 9600
	SensorSlaveAddr     = 2
	SensorRegisterStart = 0
	SensorRegisterCount = 8
)

// SensorWorkModes はワークモードの説明（/meta に載せる）。
var SensorWorkModes = map[string]string{
	"0": "2秒ごとに自動収集。1台接続・低消費不要向け",
	"1": "読取り時のみ収集。読取りタイムアウト 500ms 超。多層計測向け",
	"2": "未読取り時は停止。1回目で起床、2回目で結果。超低消費向け",
}
