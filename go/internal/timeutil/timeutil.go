// Package timeutil は Asia/Tokyo 固定の時刻ユーティリティ。
//
// Python 版 timeutil.py と同じ出力を返すことが要件:
//
//	iso(ms)          -> "2026-11-28T11:30:26+09:00"
//	datetime_text(ms) -> "2026-11-28 11:30"
//	short_ts(ms)     -> "11/28 11:30"（0 なら "—"）
//	time_only(ms)    -> "11:30:26"（0 なら "—"）
//
// Windows にはタイムゾーンDBが無いため `time/tzdata` を埋め込み、3OS で同じ挙動にする。
package timeutil

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	_ "time/tzdata"
)

// TZName は契約上のタイムゾーン（API_CONTRACT.md §1）。
const TZName = "Asia/Tokyo"

// ISOLayout は API が返す ISO8601 の書式（Python 版の `%Y-%m-%dT%H:%M:%S%z` + コロン挿入と同じ）。
const ISOLayout = "2006-01-02T15:04:05-07:00"

var loc *time.Location

func init() {
	l, err := time.LoadLocation(TZName)
	if err != nil {
		// 埋め込み tzdata が読めない異常時だけ UTC+9 固定に落とす
		l = time.FixedZone(TZName, 9*60*60)
	}
	loc = l
}

// Location は Asia/Tokyo を返す。
func Location() *time.Location { return loc }

// NowMS は現在時刻を epoch ミリ秒で返す。
func NowMS() int64 { return time.Now().UnixMilli() }

// ISO は epoch ミリ秒を `+09:00` 付き ISO8601 にする。
func ISO(ms int64) string {
	return time.UnixMilli(ms).In(loc).Format(ISOLayout)
}

// DateTimeText は `2026-11-28 11:30`（モックアップの updated 形式）を返す。
func DateTimeText(ms int64) string {
	return time.UnixMilli(ms).In(loc).Format("2006-01-02 15:04")
}

// DateText は `2026-11-28` を返す（校正日など）。
func DateText(ms int64) string {
	return time.UnixMilli(ms).In(loc).Format("2006-01-02")
}

// ShortTS は `11/28 11:30` を返す。ms が 0 なら "—"（Python 版と同じ）。
func ShortTS(ms int64) string {
	if ms == 0 {
		return "—"
	}
	return time.UnixMilli(ms).In(loc).Format("01/02 15:04")
}

// TimeOnly は `11:30:26` を返す。ms が 0 なら "—"。
func TimeOnly(ms int64) string {
	if ms == 0 {
		return "—"
	}
	return time.UnixMilli(ms).In(loc).Format("15:04:05")
}

// MinuteOfDay は 0:00 からの分を返す。
func MinuteOfDay(ms int64) int {
	t := time.UnixMilli(ms).In(loc)
	return t.Hour()*60 + t.Minute()
}

// Parse は ISO8601 または数値を epoch ミリ秒に変換する。ok=false は解釈不能。
//
// Python 版 parse_ts と同じ受理:
//   - "2026-11-28T11:30:26+09:00"
//   - "2026-11-28 11:30:26"（スペース区切りも T として扱う）
//   - "2026-11-28T11:30:26"（オフセット無しは Asia/Tokyo）
//   - "2026-11-28"（日付のみ）
//   - "2026-11-28T02:30:26Z"（Z は +00:00）
//   - 数値は秒かミリ秒かを桁で判定（< 1e11 は秒）
func Parse(value any) (int64, bool) {
	switch v := value.(type) {
	case nil:
		return 0, false
	case int64:
		return numericToMS(float64(v)), true
	case int:
		return numericToMS(float64(v)), true
	case float64:
		if v != v || v > 1e308 || v < -1e308 {
			return 0, false
		}
		return numericToMS(v), true
	case string:
		return parseText(v)
	}
	return 0, false
}

func numericToMS(number float64) int64 {
	// 秒かミリ秒かを桁で判定する（Python 版と同じ閾値）
	if number < 1e11 {
		return int64(number * 1000)
	}
	return int64(number)
}

func parseText(raw string) (int64, bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, false
	}
	if strings.HasSuffix(text, "Z") {
		text = text[:len(text)-1] + "+00:00"
	}
	// Python は `text.replace(" ", "T", 1)` でスペース区切りも受理する
	text = strings.Replace(text, " ", "T", 1)

	withOffset := []string{
		ISOLayout,
		"2006-01-02T15:04:05-07:00",
		"2006-01-02T15:04:05.999999999-07:00",
	}
	for _, layout := range withOffset {
		if t, err := time.Parse(layout, text); err == nil {
			return t.UnixMilli(), true
		}
	}
	// オフセット無しは Asia/Tokyo とみなす
	noOffset := []string{
		"2006-01-02T15:04:05",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02",
	}
	for _, layout := range noOffset {
		if t, err := time.ParseInLocation(layout, text, loc); err == nil {
			return t.UnixMilli(), true
		}
	}
	return 0, false
}

// FormatISOOffset は Python 版 _iso_text の互換確認用（"+0900" -> "+09:00"）。
func FormatISOOffset(text string) string {
	if len(text) >= 5 && (text[len(text)-5] == '+' || text[len(text)-5] == '-') {
		if _, err := strconv.Atoi(text[len(text)-4:]); err == nil {
			return text[:len(text)-2] + ":" + text[len(text)-2:]
		}
	}
	return text
}

// MustParse はテスト補助。解釈できないと panic する。
func MustParse(text string) int64 {
	ms, ok := Parse(text)
	if !ok {
		panic(fmt.Sprintf("timeutil.Parse failed: %q", text))
	}
	return ms
}
