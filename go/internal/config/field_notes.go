package config

// FieldNote は初期投入する子機の圃場情報（Python 版 config.FIELD_NOTE と同じ）。
//
// 操作見本用。TANOKAMI_SEED_DEMO=1 のときだけ投入する。
type FieldNote struct {
	Bed        string
	Block      string
	Crop       string
	Depth      float64
	CalDaysAgo int
	Text       string
}

// FieldNotes は12台分の初期データ（Python 版と同じ値）。
var FieldNotes = map[string]FieldNote{
	"node-01": {"A-1", "A", "spinach", 10, 25, "北区画。日当たり良好。"},
	"node-02": {"A-2", "A", "spinach", 10, 31, "北区画。"},
	"node-03": {"B-1", "B", "spinach", 10, 22, "中央区画。"},
	"node-04": {"B-2", "B", "spinach", 10, 95, "通信途絶。最終受信値を保持。"},
	"node-05": {"C-1", "C", "spinach", 12, 40, "南区画。電池交換を計画。"},
	"node-06": {"C-2", "C", "spinach", 12, 34, "pH・ECは未搭載。"},
	"node-07": {"A-3", "A", "komatsuna", 10, 18, "北区画。養分センサー搭載。"},
	"node-08": {"A-4", "A", "komatsuna", 10, 27, "北区画。"},
	"node-09": {"B-3", "B", "komatsuna", 10, 45, "中央区画。電波やや弱。"},
	"node-10": {"B-4", "B", "komatsuna", 12, 14, "pH・ECは未搭載。"},
	"node-11": {"C-3", "C", "lettuce", 18, 21, "南区画。深さ18cm。"},
	"node-12": {"C-4", "C", "lettuce", 18, 29, "南区画。養分センサー搭載。"},
}

// FieldNoteOrder は投入順（決定的にするため）。
var FieldNoteOrder = []string{
	"node-01", "node-02", "node-03", "node-04", "node-05", "node-06",
	"node-07", "node-08", "node-09", "node-10", "node-11", "node-12",
}
