package api

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"tanokami/internal/config"
	"tanokami/internal/llm"
)

// Reconstruct the exact chart on the receiver. The browser's values are
// comparison data only. Replayed readings can change even an old bucket.
func (s *Server) chartContext(ctx context.Context, input any, node string, metrics []string, report *chartReport) (string, int) {
	const invalid = "測定履歴の表示項目と期間を確認してください。"
	const changed = "測定履歴が変わりました。グラフを再読み込みしてから相談してください。"
	chart, _ := input.(map[string]any)
	hours, _ := chart["hours"].(int64)
	step, _ := chart["interval_minutes"].(int64)
	end, _ := chart["end_ms"].(int64)
	shown, _ := chart["series"].(map[string]any)
	units, _ := chart["units"].(map[string]any)
	if hours < 1 || hours > 8760 || step < 1 || step > 4320 || hours*60/step+1 > config.MaxHistoryPoints ||
		len(metrics) < 1 || len(metrics) > 6 || len(shown) != len(metrics) || len(units) != len(metrics) {
		return invalid, 422
	}
	now := s.now()
	if end > now || end < now-15*60000 {
		return changed, 409
	}
	id, scope := "", "圃場全体（全子機の記録を時間枠ごとに平均）"
	if node != "" {
		device, err := s.resolveDeviceAnyState(ctx, node)
		if err != nil {
			return "子機を確認できません。", 500
		}
		if device == nil {
			return invalid, 422
		}
		id = strVal(device, "device_id")
		scope = "子機 " + strVal(device, "display_id")
	}
	fields, err := s.resolveMeasurements(ctx, metrics)
	if err != nil {
		return "測定項目を取得できません。", 500
	}
	if len(fields) != len(metrics) {
		return invalid, 422
	}
	data, err := s.aggregateHistory(ctx, int(hours), int(step), id, end, fields)
	if err != nil {
		return "測定履歴を取得できません。", 500
	}
	points := data["points"].([]map[string]any)
	// Same leading-empty trim as TrendView.visiblePoints for five-minute charts.
	if step == 5 && len(points) > 13 {
		for i, p := range points {
			if p["count"].(int) > 0 {
				points = points[min(i, len(points)-13):]
				break
			}
		}
	}
	stride := (len(points) + 47) / 48
	var out, facts strings.Builder
	fmt.Fprintf(&out, "測定履歴のグラフ　%s　過去%d時間、%d分ごとの平均。先頭枠 %s、集計終了 %s。\n", scope, hours, step, points[0]["ts"], data["end"])
	fmt.Fprintf(&out, "補足の数列は先頭から%d枠ずつの平均（末尾は残りの枠）。欠測を除外し、全欠測は—。\n", stride)
	stepMS := step * 60000
	firstBucket := end/stepMS*stepMS - int64(len(points)-1)*stepMS
	report.interval = step
	seen := map[string]bool{}
	for _, key := range metrics {
		var m config.Measurement
		for _, field := range fields {
			if field.Short == key {
				m = field
				break
			}
		}
		values, ok := shown[key].([]any)
		unit, valid := units[key].(string)
		if !ok || !valid || seen[key] || m.Key == "" || len(values) != len(points) {
			return invalid, 422
		}
		seen[key] = true
		factor, offset := 1.0, 0.0
		switch {
		case key == "temp" && unit == "°F":
			factor, offset = 1.8, 32
		case key == "ec" && unit == "mS/cm":
			factor = .001
		case key == "ph" && unit == "":
		case unit != m.Unit:
			return invalid, 422
		}
		worst := ""
		var samples []trendPoint
		var trend []string
		sum, n := 0.0, 0
		for i, p := range points {
			actual := p[m.Key]
			if actual == nil {
				if values[i] != nil {
					return changed, 409
				}
			} else {
				v, ok := toFloat64(values[i])
				if !ok || v != actual.(float64) {
					return changed, 409
				}
				worst = worseFlag(worst, p["quality_flags"].(map[string]string)[key])
				v = actual.(float64)*factor + offset
				samples = append(samples, trendPoint{firstBucket + int64(i)*stepMS, v})
				sum += v
				n++
			}
			if (i+1)%stride == 0 || i == len(points)-1 {
				value := "—"
				if n > 0 {
					value = fmt.Sprintf("%.5g", sum/float64(n))
				}
				trend = append(trend, value)
				sum, n = 0, 0
			}
		}
		if len(samples) == 0 {
			return changed, 409
		}
		fmt.Fprintf(&out, "%s %s %s\n", m.Label, unit, strings.Join(trend, ","))
		summary := describeTrendFor(samples, stepMS, unit, m.Scale*factor, report.english)
		note := measurementQuality(m)
		if config.QualitySeverity[worst] > 2 {
			note += "・" + config.QualityFlagLabels[worst]
		}
		label := m.Label + "（" + note + "） "
		if report.english {
			quality := "unverified"
			if m.ECDereived {
				quality = "estimated from EC"
			} else if m.ReferenceOK {
				quality = "reference only"
			}
			name := chartEnglishNames[m.Short]
			if name == "" {
				name = m.Label
			}
			if config.QualitySeverity[worst] > 2 {
				quality += ", " + strings.ReplaceAll(worst, "_", " ")
			}
			label = name + " (" + quality + ") "
		}
		line := label + summary.change
		report.addPattern(summary.pattern)
		report.rows = append(report.rows, line)
		fmt.Fprintf(&facts, "%s（有効%d/%d枠）%s\n", line, len(samples), len(points), summary.detail)
	}
	fmt.Fprintf(&out, "受信機の計算結果（%d分ごとのグラフの平均値。時刻は日本時間の枠の開始。末尾は集計途中のことがある）\n", step)
	out.WriteString(facts.String())
	return out.String(), 200
}

// Keep every verified row in selection order, independently of the model.
var chartEnglishNames = map[string]string{
	"moist": "Soil moisture", "temp": "Soil temperature", "ec": "EC", "ph": "pH",
	"n": "Nitrogen N", "p": "Phosphorus P", "k": "Potassium K", "salt": "Salinity",
}

type chartReport struct {
	english  bool
	interval int64
	rows     []string
	patterns []string
}

// Group equal patterns without identifying individual metrics in the retry.
func (report *chartReport) addPattern(pattern string) {
	if !slices.Contains(report.patterns, pattern) {
		report.patterns = append(report.patterns, pattern)
	}
}

func (report chartReport) patternText() string {
	if report.english {
		return strings.Join(report.patterns, ".\n") + ".\n"
	}
	return strings.Join(report.patterns, "。\n") + "。\n"
}

const chartInstructions = "測定結果は受信機が別に表示する。出典欄は作らない。あなたは変化の解釈だけを短い文章で答える。期間全体の傾向と途中の反転を区別し、関連があっても原因を断定しない。記録が足りなければ限界を伝える。数字、漢数字、日時、単位、資料番号、項目コード、見出し、箇条書き、思考過程は出力しない。"

const noChartComment = "考察を表示できませんでした。測定結果をご確認ください。"

// Ignore non-numeric compounds only while checking for written quantities.
var chartWords = strings.NewReplacer(
	"参考", "", "参照", "", "一方", "", "一緒", "", "一致", "", "一般", "",
	"一時的", "", "一部", "", "一定", "", "一貫", "", "同一", "", "均一", "",
	"一斉", "", "一概", "", "一律", "", "十分に", "", "十分な", "", "不十分", "",
)

var chartQuantity = regexp.MustCompile(`(?i)[零〇一二三四五六七八九十百千万億兆壱弐参拾廿％%°℃℉＠@<>＜＞#]` +
	`|\b(zero|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|thirteen|fourteen|fifteen|sixteen|` +
	`seventeen|eighteen|nineteen|twenty|thirty|forty|fifty|sixty|seventy|eighty|ninety|hundred|thousand|million|percent)\b`)

// Reject the whole passage rather than changing its meaning by removing numbers.
func validChartPassage(text string) bool {
	return text != "" && strings.IndexFunc(text, unicode.IsNumber) < 0 &&
		!chartQuantity.MatchString(chartWords.Replace(text))
}

func chartComment(reply, suppliedPatterns string) string {
	// Some local models return reasoning in content, even with reasoning off.
	if i := strings.LastIndex(reply, "</think>"); i >= 0 {
		reply = reply[i+len("</think>"):]
	}
	reply = strings.TrimSpace(reply)
	if strings.Contains(strings.ToLower(reply), "<think") {
		return ""
	}
	if suppliedPatterns == "" {
		if validChartPassage(reply) {
			return reply
		}
		return ""
	}
	// The retry asks for a standalone overview. Skip echoed input, headings
	// and lists. Never join fragments of a rejected sentence.
	for _, pattern := range strings.Split(strings.TrimSpace(suppliedPatterns), "\n") {
		reply = strings.TrimSpace(strings.TrimPrefix(reply, pattern))
	}
	var overview string
	for line := range strings.SplitSeq(reply, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasSuffix(line, "。") && !strings.HasSuffix(line, ".") {
			continue
		}
		if strings.HasPrefix(line, "-") || strings.HasPrefix(line, "*") || strings.HasPrefix(line, "・") {
			continue
		}
		if validChartPassage(line) && (overview == "" || strings.HasPrefix(line, "つまり")) {
			overview = line
		}
	}
	return overview
}

func (report chartReport) facts() string {
	var out strings.Builder
	if report.english {
		fmt.Fprintf(&out, "### Measurements (%d-minute averages)\n", report.interval)
	} else {
		fmt.Fprintf(&out, "### 測定結果（%d分平均）\n", report.interval)
	}
	for _, row := range report.rows {
		fmt.Fprintf(&out, "- %s\n", row)
	}
	return out.String()
}

func (report chartReport) render(comment string) string {
	if report.english {
		if comment == "" {
			comment = "No interpretation available. Review the measurements above."
		}
		return report.facts() + "\n### AI interpretation\n" + comment
	}
	if comment == "" {
		comment = noChartComment
	}
	return report.facts() + "\n### AIの考察\n" + comment
}

// A model that copies numbers gets one local-only attempt with the direction
// of change. Never repeat documents, conversation, IDs or measurement values.
func (s *Server) finishChart(ctx context.Context, report chartReport, opts llm.ChatOptions, result *llm.ChatResult, local bool) {
	comment := chartComment(result.Content, "")
	if comment == "" && local && ctx.Err() == nil {
		patterns := report.patternText()
		system := "グラフの読み方を教えてください。原因の推測や対策は不要です。日本語で短く、本文だけを返してください。"
		question := "期間全体の増減と途中の反転を混同しないよう、読み方のコツを短く説明してください。"
		if report.english {
			system = "Reply in English with a short paragraph interpreting the trends. No numbers, units, headings, causes or recommendations."
			question = "Distinguish the overall direction from any reversal within the period."
		}
		opts.Messages = []llm.Message{
			{Role: "system", Content: system},
			{Role: "user", Content: patterns + question},
		}
		opts.Temperature = 0
		opts.MaxTokens = min(opts.MaxTokens, 2048)
		opts.RetryOnLength = false
		opts.Timeout = min(opts.Timeout, 60)
		retry := s.LLM.Chat(ctx, opts)
		result.LatencyMS += retry.LatencyMS
		if retry.OK {
			comment = chartComment(retry.Content, patterns)
		}
	}
	result.Reasoning = nil
	result.Content = report.render(comment)
}
