package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tanokami/internal/timeutil"
)

func TestDashboardComparisonAndConsultation(t *testing.T) {
	s, db := newWriteServer(t)
	defer db.Close()
	const now int64 = 1798012800000
	s.Now = func() int64 { return now }
	_, err := db.Exec(`CREATE TABLE sensor_reading_values(reading_id INTEGER, device_id TEXT,sensor_type TEXT, value REAL, measured_at INTEGER,model_config TEXT);
 INSERT INTO devices(device_id,display_id,interval_minutes) VALUES('soil-node-01','node-01',5),('soil-node-02','node-02',5);
 INSERT INTO readings(device_id,schema_version,measured_at,received_at,soil_moisture_pct,soil_ph,sensor_ok) VALUES
 ('soil-node-01',1,?1-3600000,?1-3600000,88,7,1),
 ('soil-node-02',1,?1-7200000,?1-7200000,23,6,1),
 ('soil-node-02',1,?1-3600000,?1-3600000,22,6,1),
 ('soil-node-02',1,?1,?1,21,5.8,1),
 ('soil-node-02',2,?1-86400000-1000,?1,0,NULL,1);
 INSERT INTO sensor_parts(device_id,sensor_type,installed_at,model_config) VALUES('soil-node-02','lux',0,'x');
 INSERT INTO sensor_reading_values VALUES(5,'soil-node-02','lux',21,?1-86400000,'x'),(6,'soil-node-02','lux',77,?1-86400000,'other');`, now)
	if err != nil {
		t.Fatal(err)
	}
	h := s.Routes()
	path := "/api/v1/history?device=node-02&hours=24&interval=15"
	status, raw := doRequest(t, h, "GET", path, "", nil)
	if status != 200 || bytes.Contains(raw, []byte("comparison")) {
		t.Fatalf("normal history: %d", status)
	}
	status, raw = doRequest(t, h, "GET", path+"&dashboard=1", "", nil)
	var reply struct {
		Comparison struct {
			Previous map[string]any `json:"previous"`
		} `json:"comparison"`
	}
	if status != 200 || json.Unmarshal(raw, &reply) != nil {
		t.Fatalf("dashboard history %d: %.150s", status, raw)
	}
	previous := reply.Comparison.Previous
	if previous["moist"] != float64(0) || previous["ph"] != nil || previous["lux"] != float64(21) {
		t.Fatalf("comparison: %v", previous)
	}
	var sent, answer, language, system string
	s.LLM.HTTP.Transport = chatTransport(func(r *http.Request) (*http.Response, error) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		system, sent = req.Messages[0].Content, req.Messages[1].Content
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"回答"}}]}`))}, nil
	})
	target := dashboardTarget(llmDefaults)
	payload := map[string]any{"question": "test", "dashboard_node": "node-02", "metrics": []string{"moist"}, "dashboard_target": target, "use_rag": false, "use_sensors": true}
	post := func(want int) {
		t.Helper()
		sent = ""
		raw, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		request := httptest.NewRequest("POST", "/api/v1/llm/chat", bytes.NewReader(raw))
		if language != "" {
			request.Header.Set("X-Tanokami-Language", language)
		}
		s.handlePostLLMChat(w, request)
		if want == 200 {
			var response struct{ Answer string }
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			answer = response.Answer
		}
		if w.Code != want || want != 200 && sent != "" {
			t.Fatalf("chat %d: %.140s", w.Code, w.Body.String())
		}
	}
	post(200)
	if !strings.Contains(sent, "node-02") || !strings.Contains(sent, "測定履歴") || !strings.Contains(sent, "21.0") || strings.Contains(sent, "node-01") || strings.Contains(sent, "pH") {
		t.Fatal(sent)
	}
	defaultSystem := system
	for _, language = range []string{"en", "ja", "unsupported", ""} {
		post(200)
		if (language == "en") != strings.HasSuffix(system, englishReply) ||
			language == "ja" && !strings.HasSuffix(system, "日本語で回答してください。") ||
			(language == "unsupported" || language == "") && system != defaultSystem {
			t.Fatalf("unexpected instructions for language %q", language)
		}
	}
	nodes, err := s.nodesSnapshot(context.Background())
	if err != nil || len(nodes) != 2 {
		t.Fatal("cannot get dashboard snapshot", err)
	}
	for _, bad := range []any{0, -1, 91, "7", 1.5, true, nil} {
		payload["analysis_days"] = bad
		post(422)
	}
	payload["analysis_days"] = 90
	payload["analysis_end_ms"] = now + 1
	post(409)
	payload["analysis_end_ms"] = now - 16*60000
	post(409)
	payload["analysis_end_ms"] = now
	post(200)
	delete(payload, "analysis_end_ms")
	if !strings.Contains(sent, "指定90日間") || !strings.Contains(sent, "24時間ごと") || !strings.Contains(sent, "直近24時間") || strings.Contains(sent, "node-01") || strings.Contains(sent, "pH") {
		t.Fatal(sent)
	}
	payload["analysis_days"] = 1
	post(200)
	if strings.Contains(sent, "0.0(1)") || !strings.Contains(sent, "指定1日間") || !strings.Contains(sent, "受信機の計算結果") {
		t.Fatal(sent)
	}
	delete(payload, "analysis_days")
	for _, path := range []string{"/api/v1/history?analysis_days=7", "/api/v1/history?device=node-02&analysis_days=0", "/api/v1/history?device=node-02&analysis_days=91"} {
		if code, _ := doRequest(t, h, "GET", path, "", nil); code != 422 {
			t.Fatal(path, code)
		}
	}
	status, raw = doRequest(t, h, "GET", "/api/v1/history?device=node-02&analysis_days=90", "", nil)
	var report struct {
		Step   int `json:"step_hours"`
		Series map[string]struct {
			Values       []*float64
			Count, Hours int
		}
	}
	if status != 200 || json.Unmarshal(raw, &report) != nil {
		t.Fatalf("%d %.150s", status, raw)
	}
	water := report.Series["moist"]
	if report.Step != 24 || len(water.Values) != 90 || water.Values[0] != nil || water.Values[88] == nil || *water.Values[88] != 0 || *water.Values[89] != 22 || water.Count != 4 || report.Series["ph"].Count != 3 || report.Series["temp"].Count != 0 {
		t.Fatal("chart lost gaps, zero or sensor isolation", water)
	}
	for days, step := range map[int]int{1: 1, 2: 3, 3: 3, 7: 6, 10: 12, 14: 12, 15: 24, 30: 24, 90: 24} {
		if consultStep(days) != step {
			t.Fatal(days)
		}
	}
	seen := map[string]any{"moist": 21}
	sample := map[string]any{"time": timeutil.TimeOnly(now), "crop": strVal(nodes[1], "crop_label"), "values": seen}
	payload["dashboard_sample"] = sample
	post(200)
	seen["moist"] = 20
	post(409)
	seen["moist"] = 21
	sample["time"] = "00:00:01"
	post(409)
	delete(payload, "dashboard_sample")
	payload["dashboard_node"] = "all"
	post(422)
	payload["dashboard_node"] = "node-02"
	payload["metrics"] = []string{}
	post(422)
	payload["metrics"] = []string{"moist"}
	_, err = db.Exec(`CREATE TABLE documents(id INTEGER PRIMARY KEY,name TEXT,enabled INTEGER);
 CREATE TABLE rag_chunks(document_id INTEGER,seq INTEGER,text TEXT,embedding BLOB,model TEXT,dim INTEGER,pdf_page INTEGER);
 INSERT INTO documents VALUES(1,'水やり',1),(2,'肥料',1),(3,'非公開',0);
 INSERT INTO rag_chunks(document_id,seq,text) VALUES (1,0,'水やりの確認事項'),(2,0,'追肥の目安'),(3,0,'非公開の水やり');`)
	if err != nil {
		t.Fatal(err)
	}
	// History charts use the displayed buckets, not the latest dashboard sample.
	payload["consultation"] = map[string]any{"mode": "off"}
	series := []any{22, nil, 21}
	chart := map[string]any{"hours": 1, "interval_minutes": 30, "end_ms": now,
		"series": map[string]any{"moist": series}, "units": map[string]any{"moist": "%"}}
	payload["history_chart"] = chart
	post(200)
	if !strings.Contains(answer, "測定結果（30分平均）") || !strings.Contains(answer, "1ポイント低下") ||
		!strings.Contains(answer, "途中に欠測") || !strings.HasSuffix(answer, "AIの考察\n回答") || strings.Contains(sent, "@moist") {
		t.Fatal(answer)
	}
	if !strings.Contains(sent, "node-02") || !strings.Contains(sent, "22,—,21") || strings.Contains(sent, "pH") ||
		!strings.Contains(sent, "1ポイント低下") || !strings.Contains(sent, "途中に欠測") || strings.Contains(sent, "主な転換点") {
		t.Fatal(sent)
	}
	series[1] = 0
	post(409)
	series[1] = nil
	payload["dashboard_node"] = ""
	post(409)
	series[0] = 55
	post(200)
	if !strings.Contains(sent, "圃場全体") || !strings.Contains(sent, "55,—,21") || strings.Contains(sent, "node-02") {
		t.Fatal(sent)
	}
	chart["end_ms"] = now - 16*60000
	post(409)
	chart["interval_minutes"] = 0
	post(422)
	// The regular analysis dialog caps its input at 90 days. A graph can
	// span a year, or trim leading empty intervals in the five-minute view.
	for _, tc := range []struct {
		query, want string
		trim        int
	}{
		{"hours=8760&interval=1440", "過去8760時間、1440分ごと", 0},
		{"hours=6&interval=5", "有効3/25枠", 48},
	} {
		status, raw := doRequest(t, h, "GET", "/api/v1/history?chart=1&device=node-02&"+tc.query, "", nil)
		var response struct {
			End    int64            `json:"end_ms"`
			Step   int              `json:"interval_minutes"`
			Hours  int              `json:"hours"`
			Points []map[string]any `json:"points"`
		}
		if status != 200 || json.Unmarshal(raw, &response) != nil || response.End != now || len(response.Points) <= tc.trim {
			t.Fatal("bad chart response", status)
		}
		var shown []any
		for _, p := range response.Points[tc.trim:] {
			shown = append(shown, p["soil_moisture_pct"])
		}
		chart["end_ms"], chart["hours"], chart["interval_minutes"] = response.End, response.Hours, response.Step
		chart["series"] = map[string]any{"moist": shown}
		payload["dashboard_node"] = "node-02"
		post(200)
		if !strings.Contains(sent, tc.want) || strings.Contains(sent, "pH") {
			t.Fatal(sent)
		}
	}
	delete(payload, "history_chart")
	payload["dashboard_node"] = "node-02"
	c := map[string]any{"mode": "auto", "document_ids": []int{1, 2}}
	payload["consultation"] = c
	payload["question"] = "水やりはどうすればいい？"
	post(422) // use_rag must match the selection
	payload["use_rag"] = true
	post(200)
	if !strings.Contains(sent, "水やりの確認事項") || strings.Contains(sent, "追肥の目安") || strings.Contains(sent, "非公開") {
		t.Fatal(sent)
	}
	c["mode"] = "manual"
	c["document_ids"] = []int{2}
	c["turns"] = []map[string]string{{"question": "最初の質問", "answer": "以前の回答"}}
	c["attachments"] = []map[string]string{{"name": "管理.md", "text": "添付だけの記録"}}
	post(200)
	for _, part := range []string{"以前の回答", "添付だけの記録", "追肥の目安", "node-02"} {
		if !strings.Contains(sent, part) {
			t.Fatal(sent)
		}
	}
	if strings.Contains(sent, "水やりの確認事項") {
		t.Fatal(sent)
	}
	for _, invalid := range [][]int{{}, {2, 2}, {3}, {99}} {
		c["document_ids"] = invalid
		post(422)
	}
	c["mode"] = "off"
	post(422)
	delete(c, "document_ids")
	payload["metrics"] = []string{}
	payload["use_sensors"] = false
	post(422)
	payload["dashboard_node"] = ""
	post(200)
	if strings.Contains(sent, "node-02") || strings.Contains(sent, "追肥の目安") || !strings.Contains(sent, "添付だけの記録") {
		t.Fatal(sent)
	}
	c["attachments"] = []map[string]string{{"name": "a.pdf", "text": "test"}}
	post(422)
	c["attachments"] = []map[string]string{{"name": "a.md", "text": strings.Repeat("a", 262145)}}
	post(422)
	delete(c, "attachments")
	payload["use_rag"] = false
	post(200)
	if strings.Contains(sent, "添付だけの記録") {
		t.Fatal(sent)
	}
	target["model"] = "changed"
	post(409)
}

func TestDashboardCloudConsent(t *testing.T) {
	cfg := llmDefaults
	cfg.Provider, cfg.Model, cfg.Endpoint = "openai", "test", "https://api.openai.com/v1"
	target := dashboardTarget(cfg)
	if target == nil || target["local"] != false {
		t.Fatal("missing external provider")
	}
	req := map[string]any{"dashboard_target": target, "metrics": []any{"ph"}, "use_rag": false, "use_sensors": true}
	w := httptest.NewRecorder()
	if confirmDashboardTarget(w, req, cfg) || w.Code != http.StatusUnprocessableEntity {
		t.Fatal("cloud requires explicit consent")
	}
	req["cloud_consent"] = true
	if !confirmDashboardTarget(httptest.NewRecorder(), req, cfg) {
		t.Fatal("confirmation rejected")
	}
	target["local"] = true
	if confirmDashboardTarget(httptest.NewRecorder(), req, cfg) {
		t.Fatal("client cannot change locality")
	}
}

func TestLLMDiscoveryOnly(t *testing.T) {
	s, db := newWriteServer(t)
	defer db.Close()
	calls := 0
	status := 404
	body := "private upstream error"
	s.LLM.HTTP.Transport = chatTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Path != "/v1/models" {
			t.Fatalf("unexpected discovery request %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	run := func(flag string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/v1/llm/test", strings.NewReader(`{"provider":"lmstudio","endpoint":"http://127.0.0.1:1234/v1","models_only":`+flag+`}`))
		s.handlePostLLMTest(w, req)
		return w
	}
	if w := run("1"); w.Code != 422 || calls != 0 {
		t.Fatalf("invalid flag: %d, %d requests", w.Code, calls)
	}
	if w := run("true"); w.Code != 200 || calls != 1 || !strings.Contains(w.Body.String(), `"ok":false`) || strings.Contains(w.Body.String(), body) {
		t.Fatal(w.Body.String())
	}
	status = 200
	body = `{"data":[{"id":"local-fixture"}]}`
	if w := run("true"); calls != 2 || !strings.Contains(w.Body.String(), `"models":["local-fixture"]`) {
		t.Fatal(w.Body.String())
	}
	body = `{"data":[]}`
	if w := run("true"); calls != 3 || !strings.Contains(w.Body.String(), `"models":[]`) || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatal(w.Body.String())
	}
}

func TestLLMTestRejectsInvalidBodyBeforeConnecting(t *testing.T) {
	s, db := newWriteServer(t)
	defer db.Close()
	calls := 0
	s.LLM.HTTP.Transport = chatTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[]}`))}, nil
	})
	for _, tc := range []struct {
		body string
		want int
	}{
		{"{", 422}, {"   ", 422}, {"null", 422}, {"[]", 422}, {"{} {}", 422}, {strings.Repeat(" ", maxJSONBodyBytes+1), 413}, {"", 200},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/v1/llm/test", strings.NewReader(tc.body))
		if tc.body == "   " {
			req.ContentLength = -1
		}
		s.handlePostLLMTest(w, req)
		if w.Code != tc.want || (tc.want != 200 && calls != 0) {
			t.Fatalf("got %d, want %d. External calls %d", w.Code, tc.want, calls)
		}
	}
	if calls != 1 {
		t.Fatalf("expected a single model list request, got %d", calls)
	}
}
