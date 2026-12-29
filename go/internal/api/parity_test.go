// P1 の差分検証を Go のテストとして固定する。
//
// Python 版サーバが起動していれば、その応答と Go 版の応答を比較する。
// 起動していない環境（CI）では skip する。
//
// 実行方法:
//
//	# 別ターミナルで Python 版を起動しておく（:8000）
//	python -m uvicorn backend.app.main:app --port 8000
//	cd go && go test ./internal/api -run TestAgainstPython
package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"tanokami/internal/config"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

// pythonBase は比較対象の Python 版サーバ。
func pythonBase() string {
	if v := os.Getenv("TANOKAMI_PY_URL"); v != "" {
		return v
	}
	return "http://127.0.0.1:8000"
}

// realStore は実 DB（backend/data/tanokami.db）を開く。無ければ skip。
func realStore(t *testing.T) *store.Store {
	t.Helper()
	// セキュリティレビュー指摘16: 本番 DB を暗黙に開かない。
	// 実データでの比較をしたい場合だけ TANOKAMI_TEST_DB で明示する。
	path := os.Getenv("TANOKAMI_TEST_DB")
	if path == "" {
		t.Skip("実 DB での比較は TANOKAMI_TEST_DB を設定したときだけ実行します")
	}
	if _, err := os.Stat(path); err != nil {
		t.Skipf("実 DB が無いため skip: %v", err)
	}
	st, err := store.Open(path)
	if err != nil {
		t.Skipf("実 DB を開けないため skip: %v", err)
	}
	return st
}

// TestAgainstPython は Python 版と Go 版の応答を比較する（MIGRATION_GO P5 の縮小版）。
//
// **環境変数を揃えてから実行すること**。`/meta` の `backfill_allowed` などは
// 環境変数由来なので、Python 版と Go 版で同じ値にならないと差分が出る。
// **テスト自身で環境を揃える**（実行者の環境に依存させない）。
func TestAgainstPython(t *testing.T) {
	if testing.Short() {
		t.Skip("short モードでは実行しない")
	}
	// Python 版は TANOKAMI_ALLOW_BACKFILL=1 で起動されている前提（README の手順）。
	// Go 側も同じ値にしないと /meta の backfill_allowed が食い違う。
	t.Setenv("TANOKAMI_ALLOW_BACKFILL", "1")

	st := realStore(t)
	defer st.Close()

	base := pythonBase()
	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Get(base + "/api/v1/health")
	if err != nil {
		t.Skipf("Python 版が起動していないため skip: %v", err)
	}
	res.Body.Close()

	server := New(st, nil)
	server.Now = timeutil.NowMS

	paths := []string{
		"/api/v1/health",
		"/api/v1/meta",
		"/api/v1/nodes",
		"/api/v1/nodes/soil-node-01",
		"/api/v1/devices",
		"/api/v1/alerts",
		"/api/v1/alerts?state=open",
		"/api/v1/readings?limit=3",
		"/api/v1/readings/latest",
		"/api/v1/sensor-types",
		"/api/v1/calibrations?limit=5",
		"/api/v1/settings",
		"/api/v1/data.js",
		"/api/v1/history?hours=6&interval=30",
		"/api/v1/history.csv?hours=1",
		"/api/v1/calibrations.csv?limit=3",
	}

	for _, path := range paths {
		pyRes, err := client.Get(base + path)
		if err != nil {
			t.Fatalf("%s: Python 版へ接続できません: %v", path, err)
		}
		pyBody := make([]byte, 0, 1024)
		buf := make([]byte, 32*1024)
		for {
			n, readErr := pyRes.Body.Read(buf)
			if n > 0 {
				pyBody = append(pyBody, buf[:n]...)
			}
			if readErr != nil {
				break
			}
		}
		pyRes.Body.Close()

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		server.Routes().ServeHTTP(rec, req)
		goBody := rec.Body.Bytes()

		if pyRes.StatusCode != rec.Code {
			t.Fatalf("%s: status %d vs %d", path, pyRes.StatusCode, rec.Code)
		}

		// 比較は「JSON を構文的に解析して構造で比べる」方式にする。
		//
		// バイト比較は不可: Go の encoding/json は map のキーを**アルファベット順**に
		// 並べるが、Python は挿入順で出す（キー順は JSON としては等価）。
		// 一方で数値の表記（40 vs 40.0）は Python と合わせる必要があるため、
		// json.Number（UseNumber）で生の表記を保ったまま比べる。
		pyValue, err := decodeJSON(pyBody)
		if err != nil {
			// data.js は `window.TANOKAMI_DATA = {...};` の形なので、
			// 中の JSON 部分だけ取り出して構造比較する。
			if strings.HasSuffix(path, ".js") {
				pyValue, err = decodeEmbeddedJSON(pyBody)
				if err == nil {
					goValue, err := decodeEmbeddedJSON(goBody)
					if err != nil {
						t.Fatalf("%s: Go の応答から JSON を取り出せません: %v", path, err)
					}
					if !equalJSON(normalizeValue(pyValue), normalizeValue(goValue)) {
						t.Fatalf("%s: 応答が一致しません\n最初の差分: %s", path,
							firstDiff(normalizeValue(pyValue), normalizeValue(goValue), ""))
					}
					continue
				}
			}
			// CSV などは時刻を正規化した文字列で比べる
			if normalizeTimes(string(pyBody)) != normalizeTimes(string(goBody)) {
				t.Fatalf("%s: 応答が一致しません", path)
			}
			continue
		}
		goValue, err := decodeJSON(goBody)
		if err != nil {
			t.Fatalf("%s: Go の応答が JSON として読めません: %v", path, err)
		}
		pyValue = normalizeValue(pyValue)
		goValue = normalizeValue(goValue)
		if !equalJSON(pyValue, goValue) {
			// 計測値をログに残さない（指摘16）。差分の位置だけを示す。
			t.Fatalf("%s: 応答が一致しません\n最初の差分: %s",
				path, firstDiff(pyValue, goValue, ""))
		}
	}
}

// decodeEmbeddedJSON は `window.X = {...};` の形から JSON 部分を取り出す。
func decodeEmbeddedJSON(body []byte) (any, error) {
	text := string(body)
	start := strings.Index(text, "= {")
	if start < 0 {
		return nil, fmt.Errorf("JSON の開始が見つかりません")
	}
	text = text[start+2:]
	end := strings.LastIndex(text, "};")
	if end < 0 {
		return nil, fmt.Errorf("JSON の終了が見つかりません")
	}
	return decodeJSON([]byte(text[:end+1]))
}

// decodeJSON は UseNumber で生の数値表記を保って解析する。
func decodeJSON(body []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var out any
	if err := decoder.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// 時刻を含むキーは値が変わるので比較対象から外す。
var timeKeys = map[string]bool{
	"server_time": true, "updated": true, "today": true, "last_seen": true,
	"measured_at": true, "received_at": true, "detected_at": true,
	"acknowledged_at": true, "resolved_at": true, "recorded_at": true,
	"reported_interval_at": true, "registered_at": true, "ts": true,
	"start": true, "end": true,
	// DB のパスはテストがどう開いたかで変わる（絶対 vs 相対）
	"db": true,
}

// normalizeValue は時刻の値を無効化する。
func normalizeValue(v any) any {
	switch value := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			if timeKeys[key] {
				out[key] = "<time>"
				continue
			}
			out[key] = normalizeValue(item)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = normalizeValue(item)
		}
		return out
	}
	return v
}

// equalJSON は json.Number の表記も含めて構造比較する。
func equalJSON(a, b any) bool {
	switch left := a.(type) {
	case map[string]any:
		right, ok := b.(map[string]any)
		if !ok || len(left) != len(right) {
			return false
		}
		for key, item := range left {
			other, ok := right[key]
			if !ok || !equalJSON(item, other) {
				return false
			}
		}
		return true
	case []any:
		right, ok := b.([]any)
		if !ok || len(left) != len(right) {
			return false
		}
		for i := range left {
			if !equalJSON(left[i], right[i]) {
				return false
			}
		}
		return true
	case json.Number:
		right, ok := b.(json.Number)
		if !ok {
			return false
		}
		return left.String() == right.String()
	default:
		return fmt.Sprint(a) == fmt.Sprint(b)
	}
}

var (
	isoPattern   = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\+09:00`)
	clockPattern = regexp.MustCompile(`"(\d{2}):(\d{2}):(\d{2})"`)
	// DB のパスはテストがどう開いたかで変わる（絶対/相対）ので比較から外す
	dbPathPattern = regexp.MustCompile(`"db":"[^"]*"`)
)

func normalizeTimes(text string) string {
	text = dbPathPattern.ReplaceAllString(text, `"db":"<DB>"`)
	text = isoPattern.ReplaceAllString(text, "<ISO>")
	text = clockPattern.ReplaceAllString(text, `"<CLOCK>"`)
	return text
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "..."
}

// firstDiff は最初の差分を「場所: 値」の形で返す（原因特定用）。
func firstDiff(a, b any, path string) string {
	switch left := a.(type) {
	case map[string]any:
		right, ok := b.(map[string]any)
		if !ok {
			return path + ": 型が違う (map vs " + fmt.Sprintf("%T", b) + ")"
		}
		for key, item := range left {
			other, ok := right[key]
			if !ok {
				return path + "." + key + ": Go 側に無い"
			}
			if diff := firstDiff(item, other, path+"."+key); diff != "" {
				return diff
			}
		}
		for key := range right {
			if _, ok := left[key]; !ok {
				return path + "." + key + ": Python 側に無い"
			}
		}
		return ""
	case []any:
		right, ok := b.([]any)
		if !ok {
			return path + ": 型が違う (slice vs " + fmt.Sprintf("%T", b) + ")"
		}
		if len(left) != len(right) {
			return fmt.Sprintf("%s: 要素数 %d vs %d", path, len(left), len(right))
		}
		for i := range left {
			if diff := firstDiff(left[i], right[i], fmt.Sprintf("%s[%d]", path, i)); diff != "" {
				return diff
			}
		}
		return ""
	default:
		if fmt.Sprint(a) != fmt.Sprint(b) {
			return path + ": 値が異なります"
		}
		return ""
	}
}

// TestMetaShape は /meta の主要キーが揃っていることを確認する（Python 非依存）。
func TestMetaShape(t *testing.T) {
	st := realStore(t)
	defer st.Close()
	server := New(st, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil)
	server.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON として読めない: %v", err)
	}
	keys := []string{
		"version", "schema_version", "measurements", "crops", "quality_flags",
		"quality_flag_labels", "alert_types", "thresholds", "sensor",
		"backfill_allowed", "backfill_max_days",
	}
	for _, key := range keys {
		if _, ok := body[key]; !ok {
			t.Fatalf("キー %q が無い", key)
		}
	}
	// measurements は8項目（契約 §3）
	measurements, _ := body["measurements"].([]any)
	if len(measurements) != len(config.Measurements) {
		t.Fatalf("measurements = %d, want %d", len(measurements), len(config.Measurements))
	}
	// crops はオブジェクト（キー -> プロファイル）。配列ではない
	if _, ok := body["crops"].(map[string]any); !ok {
		t.Fatalf("crops が map でない: %T", body["crops"])
	}
}
