package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"tanokami/internal/llm"
)

func TestTrendSummary(t *testing.T) {
	const hour = consultHour
	for _, tc := range []struct {
		name, unit string
		scale      float64
		points     []trendPoint
		want       []string
		avoid      string
	}{
		{"night low", "°C", .1, []trendPoint{{0, 22.9}, {hour, 15.6}, {2 * hour, 15.6}, {3 * hour, 23.2}},
			[]string{"0.3°C上昇", "主な転換点 1970-01-01 10:00 15.6°C（低下後に上昇）", "各2枠の平均 19.25°C → 19.4°C"}, "横ばい"},
		{"net loss after peak", "%", .1, []trendPoint{{0, 20.5}, {hour, 20.733}, {2 * hour, 19}},
			[]string{"1.5ポイント低下", "上昇後に低下"}, "1.5%"},
		{"equal ends", "mS/cm", .001, []trendPoint{{0, .32}, {hour, .277}, {2 * hour, .32}},
			[]string{"始点と終点は同値", "0.277mS/cm（低下後に上昇）"}, "横ばい"},
		{"gap", "°C", .1, []trendPoint{{0, 20}, {hour, 15}, {3 * hour, 21}, {4 * hour, 22}},
			[]string{"途中に欠測", "2°C上昇"}, "転換点"},
		{"real zero", "%", .1, []trendPoint{{0, 0}, {hour, 0}}, []string{"横ばい"}, "欠測"},
		{"single", "", .01, []trendPoint{{0, 6}}, []string{"6の1枠のみ", "推移は不明"}, "横ばい"},
		{"below one increment", "°C", .1, []trendPoint{{0, 20}, {hour, 20.01}, {2 * hour, 20}}, []string{"最大"}, "転換点"},
		{"strongest turn after gap", "°F", .18, []trendPoint{{0, 70}, {hour, 71}, {2 * hour, 70}, {5 * hour, 71}, {6 * hour, 65}, {7 * hour, 73}},
			[]string{"欠測", "65°F（低下後に上昇）"}, "上昇後に低下"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := describeTrend(tc.points, hour, tc.unit, tc.scale)
			got := report.change + report.detail
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Fatalf("missing %q in %q", want, got)
				}
			}
			if strings.Contains(got, tc.avoid) {
				t.Fatal(got)
			}
		})
	}
}

func TestChartTrendUsesDisplayedUnits(t *testing.T) {
	s, db := newWriteServer(t)
	defer db.Close()
	const end = 2 * consultHour
	s.Now = func() int64 { return end }
	for i, x := range []int{20, 10, 15} {
		_, err := db.Exec("INSERT INTO readings(device_id,measured_at,received_at,soil_temperature_c,soil_ec_us_cm,soil_ph,sensor_ok) VALUES('node',?,?,?,?,6,1)", int64(i)*consultHour, end, x, 20*x)
		if err != nil {
			t.Fatal(err)
		}
	}
	chart := map[string]any{
		"end_ms": end, "hours": int64(2), "interval_minutes": int64(60),
		"series": map[string]any{"temp": []any{20.0, 10.0, 15.0}, "ec": []any{400.0, 200.0, 300.0}},
		"units":  map[string]any{"temp": "°F", "ec": "mS/cm"},
	}
	var report chartReport
	got, status := s.chartContext(context.Background(), chart, "", []string{"temp", "ec"}, &report)
	if status != 200 || strings.Contains(got, "pH") {
		t.Fatal(status, got)
	}
	for _, want := range []string{"68°F → 最後 59°F（9°F低下）", "50°F（低下後に上昇）", "0.4mS/cm → 最後 0.3mS/cm（0.1mS/cm低下）", "0.2mS/cm（低下後に上昇）"} {
		if !strings.Contains(got, want) || !strings.Contains(report.facts(), want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	en := chartReport{english: true}
	_, status = s.chartContext(context.Background(), chart, "", []string{"temp", "ec"}, &en)
	if status != 200 {
		t.Fatal(status)
	}
	for _, want := range []string{"### Measurements (60-minute averages)", "Soil temperature", "68°F → last 59°F (down 9°F)", "0.2mS/cm (fell then rose)", "### AI interpretation"} {
		if !strings.Contains(en.render(""), want) {
			t.Fatalf("missing %q in %q", want, en.render(""))
		}
	}
}

func TestChartReportOwnsNumbers(t *testing.T) {
	report := chartReport{interval: 15, rows: []string{"地温 15°C", "EC 300µS/cm"}}
	const facts = "### 測定結果（15分平均）\n- 地温 15°C\n- EC 300µS/cm\n\n### AIの考察\n"
	const advice = "地温とECが一緒に変化しました。一方、養分は参考値です。"
	for _, reply := range []string{advice, "<think>不正な値 91°C</think>\n" + advice, "内部文</think>" + advice} {
		if got := report.render(chartComment(reply, "")); got != facts+advice {
			t.Errorf("unexpected analysis: %q", got)
		}
	}
	for _, reply := range []string{
		"", "  ", "@ec\n@temp", "温度は91です。", "地温が九十度", "朝７時", "水分は①", "ECは٣٠٠", "twenty degrees",
		"<think>未完", "### 測定結果", "地温は低下。\n土壌水分 20.622% → 最後 18.95%</think>- @moist: 20.6%",
	} {
		if got := report.render(chartComment(reply, "")); got != facts+noChartComment {
			t.Errorf("unexpected model text for %q: %q", reply, got)
		}
	}
}

func TestChartInterpretationRetry(t *testing.T) {
	s, db := newWriteServer(t)
	defer db.Close()
	const good = "途中で持ち直しても、始点より低いままです。"
	const raw = "地温 999°C"
	const pattern = "始点より終点が低い。途中で低下後に上昇"
	report := chartReport{interval: 15, rows: []string{"地温 15°C", "EC 300µS/cm"}}
	report.addPattern(pattern)
	report.addPattern(pattern)
	calls := 0
	reply := good
	s.LLM.HTTP.Transport = chatTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var body struct{ Messages []llm.Message }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Messages) != 2 {
			t.Fatal(len(body.Messages))
		}
		input := body.Messages[1].Content
		if strings.Contains(input, "private") || strings.ContainsAny(input, "0123456789") || strings.Contains(input, "地温") || strings.Count(input, pattern) != 1 {
			t.Fatal("retry must use only grouped qualitative trends")
		}
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": reply}}}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})
	opts := llm.ChatOptions{Provider: "lmstudio", Model: "test", Endpoint: "http://127.0.0.1:1234/v1", Messages: []llm.Message{{Role: "user", Content: "private"}}}
	for _, tc := range []struct {
		local               bool
		first, second, want string
		requests            int
	}{
		{false, raw, good, noChartComment, 0},
		{true, good, raw, good, 0},
		{true, raw, good, good, 1},
		{true, raw, report.patternText(), noChartComment, 1},
		{true, raw, "### 読み方\n\n" + good, good, 1},
		{true, raw, "<think>\n" + good, noChartComment, 1},
		{true, raw, report.patternText() + "\n" + good, good, 1},
		{true, raw, good + "\n\n- 地温 99°C", good, 1},
		{true, raw, "途中の文\n- 地温が上がりました。", noChartComment, 1},
		{true, raw, raw, noChartComment, 1},
	} {
		calls = 0
		reply = tc.second
		hidden := "private"
		result := llm.ChatResult{Content: tc.first, Reasoning: &hidden}
		s.finishChart(context.Background(), report, opts, &result, tc.local)
		if calls != tc.requests || result.Reasoning != nil || result.Content != report.render(tc.want) {
			t.Fatalf("calls=%d answer=%s", calls, result.Content)
		}
	}
}
