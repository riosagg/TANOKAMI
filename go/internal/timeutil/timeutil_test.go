package timeutil

import (
	"testing"
	"time"
)

// TestISOFormatMatchesPython は Python 版 iso() と同じ書式を返すことを確認する。
//
// Python 版は `2026-11-24T19:20:00+09:00` を返す（コロン付きオフセット）。
func TestISOFormatMatchesPython(t *testing.T) {
	// 2026-11-24T19:20:00+09:00 = 2026-11-24T10:20:00Z
	ms := time.Date(2026, 11, 24, 19, 20, 0, 0, Location()).UnixMilli()
	got := ISO(ms)
	want := "2026-11-24T19:20:00+09:00"
	if got != want {
		t.Fatalf("ISO = %q, want %q", got, want)
	}
}

func TestDateTimeText(t *testing.T) {
	ms := time.Date(2026, 11, 24, 19, 20, 0, 0, Location()).UnixMilli()
	if got := DateTimeText(ms); got != "2026-11-24 19:20" {
		t.Fatalf("DateTimeText = %q", got)
	}
}

func TestDateText(t *testing.T) {
	ms := time.Date(2026, 9, 12, 0, 0, 0, 0, Location()).UnixMilli()
	if got := DateText(ms); got != "2026-09-12" {
		t.Fatalf("DateText = %q", got)
	}
}

func TestShortAndTimeOnly(t *testing.T) {
	ms := time.Date(2026, 11, 24, 19, 20, 3, 0, Location()).UnixMilli()
	if got := ShortTS(ms); got != "11/24 19:20" {
		t.Fatalf("ShortTS = %q", got)
	}
	if got := TimeOnly(ms); got != "19:20:03" {
		t.Fatalf("TimeOnly = %q", got)
	}
	// 0 は「未受信」を意味するのでダッシュ
	if got := ShortTS(0); got != "—" {
		t.Fatalf("ShortTS(0) = %q", got)
	}
	if got := TimeOnly(0); got != "—" {
		t.Fatalf("TimeOnly(0) = %q", got)
	}
}

func TestParseVariants(t *testing.T) {
	cases := []struct {
		in   string
		want string // ISO() で戻したときの期待値
	}{
		{"2026-11-28T11:30:26+09:00", "2026-11-28T11:30:26+09:00"},
		{"2026-11-28 11:30:26", "2026-11-28T11:30:26+09:00"},  // スペース区切り
		{"2026-11-28T11:30:26", "2026-11-28T11:30:26+09:00"},  // オフセット無しは JST
		{"2026-11-28T02:30:26Z", "2026-11-28T11:30:26+09:00"}, // Z は UTC
		{"2026-11-28T02:30:26+00:00", "2026-11-28T11:30:26+09:00"},
		{"2026-11-28", "2026-11-28T00:00:00+09:00"}, // 日付のみ
	}
	for _, tc := range cases {
		ms, ok := Parse(tc.in)
		if !ok {
			t.Fatalf("Parse(%q) 失敗", tc.in)
		}
		if got := ISO(ms); got != tc.want {
			t.Fatalf("Parse(%q) -> ISO = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseRejects(t *testing.T) {
	for _, in := range []string{"", "   ", "not-a-date", "2026-13-01", "2026-11-32"} {
		if _, ok := Parse(in); ok {
			t.Fatalf("Parse(%q) を受理してしまった", in)
		}
	}
}

func TestParseNumbers(t *testing.T) {
	// 秒（10桁）は秒として解釈する
	ms, ok := Parse(int64(1764300000))
	if !ok {
		t.Fatal("秒の解釈に失敗")
	}
	if ms != 1764300000000 {
		t.Fatalf("秒の解釈 = %d", ms)
	}
	// ミリ秒（13桁）はそのまま
	ms, ok = Parse(int64(1764300000123))
	if !ok {
		t.Fatal("ミリ秒の解釈に失敗")
	}
	if ms != 1764300000123 {
		t.Fatalf("ミリ秒の解釈 = %d", ms)
	}
}

func TestMinuteOfDay(t *testing.T) {
	ms := time.Date(2026, 11, 24, 19, 20, 0, 0, Location()).UnixMilli()
	if got := MinuteOfDay(ms); got != 19*60+20 {
		t.Fatalf("MinuteOfDay = %d", got)
	}
}

// TestTimezoneIsTokyo は tzdata 埋め込みにより3OSで同じ結果になることを確認する。
func TestTimezoneIsTokyo(t *testing.T) {
	if Location().String() != TZName {
		t.Fatalf("Location = %q, want %q", Location().String(), TZName)
	}
	// 夏時間が無いこと（JST は通年 +09:00）
	jan := time.Date(2026, 1, 15, 12, 0, 0, 0, Location())
	jul := time.Date(2026, 7, 15, 12, 0, 0, 0, Location())
	_, janOff := jan.Zone()
	_, julOff := jul.Zone()
	if janOff != 9*3600 || julOff != 9*3600 {
		t.Fatalf("オフセットが +09:00 でない: jan=%d jul=%d", janOff, julOff)
	}
}
