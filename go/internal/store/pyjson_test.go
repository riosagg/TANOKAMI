package store

// pyJSON のテスト（Python の json.dumps と同じ表記になること）。

import "testing"

// TestPyJSONMatchesPython は区切り・float 表記が Python と同じであることを確認する。
func TestPyJSONMatchesPython(t *testing.T) {
	cases := []struct {
		name  string
		value any
		want  string
	}{
		{"文字列配列", []string{"moist", "temp", "ph"}, `["moist", "temp", "ph"]`},
		{"float配列", []float64{20.0, 46.0}, `[20.0, 46.0]`},
		{"int配列", []int64{1, 2}, `[1, 2]`},
		{"map", map[string]any{"a": 1, "b": "x"}, `{"a": 1, "b": "x"}`},
		{"入れ子", map[string]any{"moist": []float64{20.0, 46.0}},
			`{"moist": [20.0, 46.0]}`},
		{"文字列map", map[string]string{"z": "last", "a": "first"}, `{"a": "first", "z": "last"}`},
		{"複合map", map[string]any{"z": struct{ Count int }{2}, "a": map[string]string{"y": "2", "x": "1"}},
			`{"a": {"x": "1", "y": "2"}, "z": {"Count":2}}`},
		{"null", nil, `null`},
		{"bool", true, `true`},
		{"空配列", []string{}, `[]`},
		{"整数", int64(42), `42`},
		{"小数", 1.5, `1.5`},
	}
	for _, tc := range cases {
		if got := pyJSON(tc.value); got != tc.want {
			t.Fatalf("%s: pyJSON = %s, want %s", tc.name, got, tc.want)
		}
	}
}

// TestPyJSONTypedRanges は具名型（map[string][]float64）でも正しく書けることを確認する。
//
// **これが P3 で見つかったバグ**: 具名型の map は `encoding/json` に落ちて
// 区切りが詰まり `{"moist":[20,46]}` になっていた。
func TestPyJSONTypedRanges(t *testing.T) {
	value := map[string][]float64{"moist": {20.0, 46.0}}
	want := `{"moist": [20.0, 46.0]}`
	if got := pyJSON(value); got != want {
		t.Fatalf("pyJSON = %s, want %s", got, want)
	}
}

// TestPyJSONEscapes は制御文字と引用符のエスケープを確認する。
func TestPyJSONEscapes(t *testing.T) {
	cases := []struct {
		value any
		want  string
	}{
		{`a"b`, `"a\"b"`},
		{"a\nb", `"a\nb"`},
		{"a\tb", `"a\tb"`},
		{`a\b`, `"a\\b"`},
		// 日本語はエスケープしない（ensure_ascii=False 相当）
		{"圃場", `"圃場"`},
	}
	for _, tc := range cases {
		if got := pyJSON(tc.value); got != tc.want {
			t.Fatalf("pyJSON(%v) = %s, want %s", tc.value, got, tc.want)
		}
	}
}
