package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSensorTrendWindows(t *testing.T) {
	s, db := newWriteServer(t)
	defer db.Close()
	now := time.Date(2026, 12, 19, 0, 30, 0, 0, time.UTC).UnixMilli()
	s.Now = func() int64 { return now }
	nodes := []map[string]any{{"device_id": "soil-node-01", "display_id": "node-01", "interval_minutes": 5}}
	add := func(id string, minutes int64, x any) {
		if _, err := db.Exec("INSERT INTO readings (device_id,measured_at,soil_moisture_pct,soil_temperature_c) VALUES(?,?,?,48.7)", id, now-60000*minutes, x); err != nil {
			t.Fatal(err)
		}
	}
	check := func(expect bool) string {
		result, used, err := s.sensorTrends(context.Background(), nodes, selectedMeasurements([]string{"moist", "ph"}))
		if err != nil || used != expect {
			t.Fatalf("used=%v err=%v", used, err)
		}
		return result
	}
	check(false)
	add("soil-node-01", 0, 0)
	add("soil-node-01", 1, nil)
	add("soil-node-02", 2, 92)
	add("soil-node-01", 30*1440+1, 93)
	add("soil-node-01", -1, 94)
	check(false)
	add("soil-node-01", 5, 10)
	add("soil-node-01", 1440, 20)
	add("soil-node-01", 7*1440, 30)
	add("soil-node-01", 30*1440, 40)
	block := check(true)
	for _, want := range []string{"20.0/0.0/40.0(5)", "2026-12-19 09:00 5.0(2) | 欠測", "2026-12-18 09:00 20.0(1)", "2026-12-12 30.0/30.0/30.0(1)", "最も長い測定の空白"} {
		if !strings.Contains(block, want) {
			t.Fatalf("missing %s: %s", want, block)
		}
	}
	for _, unexpected := range []string{"48.7", "92.0", "93.0", "94.0", "node-02", "土壌温度"} {
		if strings.Contains(block, unexpected) {
			t.Fatalf("unexpected field %s", unexpected)
		}
	}
}

func TestShortObservationRange(t *testing.T) {
	s, db := newWriteServer(t)
	defer db.Close()
	now := time.Date(2026, 12, 19, 1, 46, 0, 0, time.UTC).UnixMilli()
	s.Now = func() int64 { return now }
	nodes := []map[string]any{{"device_id": "soil-node-01", "display_id": "node-01", "interval_minutes": 5}}
	for _, sample := range []struct {
		minutes      int64
		moisture, ph any
	}{
		{1490, nil, nil}, {848, 26.1, nil}, {5, 24.2, nil}, {0, 23.9, 6.1},
	} {
		if _, err := db.Exec("INSERT INTO readings (device_id,measured_at,soil_moisture_pct,soil_ph) VALUES ('soil-node-01',?,?,?)", now-sample.minutes*60000, sample.moisture, sample.ph); err != nil {
			t.Fatal(err)
		}
	}
	block, used, err := s.sensorTrends(context.Background(), nodes, selectedMeasurements([]string{"moist", "ph"}))
	if err != nil || !used {
		t.Fatalf("used=%v err=%v", used, err)
	}
	for _, want := range []string{"2026-12-18 20:38〜2026-12-19 10:46", "14時間8分", "1時点のみ。推移は不明", "最も長い測定の空白", "23.9/26.1(3)"} {
		if !strings.Contains(block, want) {
			t.Fatalf("missing %s: %s", want, block)
		}
	}
	for _, wrong := range []string{"30日", "7日間", "24時間", "2026-12-18 09:56"} {
		if strings.Contains(block, wrong) {
			t.Fatalf("misleading window %s: %s", wrong, block)
		}
	}
}

func TestAdvicePrompt(t *testing.T) {
	for _, prior := range []string{"", legacyAdvicePrompt, legacyPagePrompt} {
		if advicePrompt(prior) != defaultAdvicePrompt || !strings.Contains(advicePrompt(prior), "記録期間は") {
			t.Error("default prompt was not refreshed")
		}
	}
	settings := llmDefaults
	settings.Prompt = "短く園芸初心者向けに"
	plain := chatInstructions(settings, "", false, "trend")
	for _, want := range []string{"短く園芸初心者向けに", "一般的な栽培知識", "実測範囲", "1日未満", "閾値判定", "現物を確認"} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(plain, "資料不足") || strings.Contains(plain, "末尾に示す") {
		t.Error("missing sources must not require a citation footer")
	}
	withDocs := chatInstructions(settings, "今回だけ", true, "latest")
	if !strings.HasPrefix(withDocs, "今回だけ") || !strings.Contains(withDocs, "根拠に使った資料だけ") || strings.Contains(withDocs, "今回は参照資料なし") {
		t.Error("document instructions or override lost")
	}
	settings.Citations = false
	if strings.Contains(chatInstructions(settings, "", true, ""), "末尾に示す") {
		t.Error("ignored citations setting")
	}
}

func TestTrendPromptAndOptOut(t *testing.T) {
	s, db := newEmptyServer(t)
	defer db.Close()
	t.Setenv("TANOKAMI_SEED_DEMO", "0")
	if err := s.Store.InitSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TANOKAMI_ADMIN_KEY", "")
	t.Setenv("TANOKAMI_API_KEY", "")
	t.Setenv("TANOKAMI_DEVICE_KEY_HASHES", "")
	post := func(path, payload string) {
		t.Helper()
		if status, _ := doRequest(t, s.Routes(), "POST", "/api/v1/"+path, payload, nil); status != 200 {
			t.Fatalf("%s: status %d", path, status)
		}
	}
	if _, err := db.Exec("INSERT INTO devices(device_id,display_id,active,interval_minutes,registered_at) VALUES ('soil-node-01','node-01',1,5,1)"); err != nil {
		t.Fatal(err)
	}
	earlier := s.now() - 3600000
	if _, err := db.Exec("INSERT INTO readings (device_id,measured_at,received_at,soil_moisture_pct) VALUES ('soil-node-01',?,?,26)", earlier, earlier); err != nil {
		t.Fatal(err)
	}
	post("readings", `{"device_id":"soil-node-01","soil_moisture_pct":21,"soil_temperature_c":48.7,"nitrogen_est_mg_kg":34}`)
	post("llm/config", `{"period":"trend","metrics":["moist","n"]}`)
	var prompt, instructions string
	s.LLM.HTTP.Transport = chatTransport(func(r *http.Request) (*http.Response, error) {
		var req struct{ Messages []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		prompt = req.Messages[1].Content
		instructions = req.Messages[0].Content
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"回答"}}]}`))}, nil
	})
	post("llm/chat", `{"question":"推移は？"}`)
	if !strings.Contains(instructions, "湿っている場合と乾いている場合") || !strings.Contains(instructions, "一般知識") || strings.Contains(instructions, "資料不足") {
		t.Fatal("missing practical advice guidance")
	}
	for _, want := range []string{"最新", "土壌水分=21.0%", "26.0", "窒素 N=34.0mg/kg（EC由来の参考値）", "プログラムが判定した逸脱", "時間別の実測分"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("missing %s: %s", want, prompt)
		}
	}
	if strings.Contains(prompt, "48.7") || strings.Contains(prompt, "土壌水分=21.0%（EC由来") {
		t.Fatal("selection/quality mismatch")
	}
	post("llm/chat", `{"question":"最新は？","period":"latest"}`)
	if strings.Contains(prompt, "測定履歴") || !strings.Contains(prompt, "最新") {
		t.Fatal("latest-only mismatch")
	}
	post("llm/chat", `{"question":"確認","use_sensors":false}`)
	if prompt != "確認" || strings.Contains(instructions, "実測が1日未満") {
		t.Fatal("unexpected sensor context")
	}
}
