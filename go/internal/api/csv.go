package api

// CSV の組み立て（Python 版と同じ書式）。
//
// **encoding/csv は使わない**: Python 版は `_csv_cell` で
// 「`,"\r\n` を含むときだけ引用符を付ける」方式なので、
// encoding/csv の既定（カンマを含めば引用）だとバイト列が一致しない。
// また Python は types を `|` で連結する（カンマではない）。

import (
	"encoding/json"
	"strconv"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

// formatInt は int64 を10進表記にする。
func formatInt(v int64) string { return strconv.FormatInt(v, 10) }

// formatFloat3 は小数3桁固定で表記する（Python の f"{x:.3f}" 相当）。
func formatFloat3(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }

// calibrationTypes は types_json を文字列スライスに戻す。
func calibrationTypes(row store.Row) []string {
	raw := strVal(row, "types_json")
	if raw == "" {
		return nil
	}
	var parsed []any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil
	}
	out := make([]string, 0, len(parsed))
	for _, item := range parsed {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// csvCell は Python 版 _csv_cell と同じ（必要なときだけ引用）。
//
// ただし表計算ソフトの数式インジェクション（CWE-1236）を防ぐため、
// 先頭が数式として評価され得る文字なら先頭に単一引用符を付ける。
// セキュリティレビュー指摘9。
func csvCell(value string) string {
	value = neutraliseFormula(value)
	if strings.ContainsAny(value, ",\"\r\n") {
		return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
	}
	return value
}

// neutraliseFormula は表計算ソフトが数式として解釈する先頭文字を無害化する。
//
// 対象: = + - @ タブ 改行（先頭のみ）。
// 数値として意味を持つ値（例 "-3.5"）は数値のままにするため、数値として
// 解釈できるなら手を加えない（負の計測値を壊さない）。
func neutraliseFormula(value string) string {
	if value == "" {
		return value
	}
	first := value[0]
	if first != '=' && first != '+' && first != '-' && first != '\n' && first != '@' && first != '\t' && first != '\r' {
		return value
	}
	// "-3.5" のような数値は数式ではないので、そのまま返す
	if _, err := strconv.ParseFloat(value, 64); err == nil {
		return value
	}
	return "'" + value
}

// numCSV は Python 版 _num_csv と同じ書式。
//
//	None       -> ""
//	整数値     -> "42"
//	それ以外   -> "47.562"（小数3桁で丸め、末尾の0と小数点を落とす）
func numCSV(v any) string {
	number, ok := store.AsFloat(v)
	if !ok {
		return ""
	}
	if number != number || number > 1e308 || number < -1e308 {
		return ""
	}
	if number == float64(int64(number)) {
		return formatInt(int64(number))
	}
	text := formatFloat3(number)
	text = strings.TrimRight(text, "0")
	text = strings.TrimRight(text, ".")
	return text
}

// csvLines はヘッダと行から Python と同じ CSV 本文（BOM + CRLF）を作る。
func csvLines(header []string, rows [][]string) []byte {
	var b strings.Builder
	b.WriteString("\ufeff")
	b.WriteString(strings.Join(csvCells(header), ","))
	b.WriteString("\r\n")
	for _, row := range rows {
		b.WriteString(strings.Join(csvCells(row), ","))
		b.WriteString("\r\n")
	}
	return []byte(b.String())
}

func csvCells(cells []string) []string {
	out := make([]string, len(cells))
	for i, cell := range cells {
		out[i] = csvCell(cell)
	}
	return out
}

func historyCSVRow(row store.Row) []string {
	ms, _ := nsInt64(row, "measured_at")
	cells := []string{timeutil.ISO(ms), strVal(row, "device_id")}
	for _, m := range config.Measurements {
		cells = append(cells, numCSV(row[m.Key]))
	}
	return append(cells, quality.BucketQualityOrdered(quality.FlagsOrdered(row["quality_json"])))
}

func measurementCSVRow(row store.Row, fields []config.Measurement) []string {
	ms, _ := nsInt64(row, "measured_at")
	cells := []string{timeutil.ISO(ms), strVal(row, "device_id"), "missing"}
	flags := quality.FlagsFromJSON(row["quality_json"])
	worst := ""
	for _, m := range fields {
		flag := "missing"
		if quality.Numeric(row[m.Key]) != nil {
			flag = measurementFlag(m, flags, row)
			worst = worseFlag(worst, flag)
		}
		cells = append(cells, numCSV(row[m.Key]), flag)
	}
	if worst != "" {
		cells[2] = worst
	}
	return cells
}

// calibrationCSV は GET /api/v1/calibrations.csv の本文を作る。
func calibrationCSV(rows []store.Row, displayIDs map[string]string) []byte {
	header := []string{"device_id", "display_id", "performed_at", "types", "performed_by", "note", "recorded_at"}
	lines := make([][]string, 0, len(rows))
	for _, row := range rows {
		deviceID := strVal(row, "device_id")
		display := displayIDs[deviceID]
		if display == "" {
			display = config.DisplayID(deviceID)
		}
		types := strings.Join(calibrationTypes(row), "|") // Python は `|` で連結する
		recordedMS, _ := nsInt64(row, "recorded_at")
		lines = append(lines, []string{
			deviceID,
			display,
			strVal(row, "performed_at"),
			types,
			strVal(row, "performed_by"),
			strVal(row, "note"),
			timeutil.ISO(recordedMS),
		})
	}
	return csvLines(header, lines)
}
