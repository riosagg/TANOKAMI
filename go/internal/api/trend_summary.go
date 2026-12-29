package api

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/timeutil"
)

// One point is a displayed bucket mean, never a normalized screen coordinate.
type trendPoint struct {
	at    int64
	value float64
}

func trendNumber(v float64) string {
	return strconv.FormatFloat(math.Round(v*1e6)/1e6, 'f', -1, 64)
}

// Find the strongest two-sided reversal inside each uninterrupted run.
// Score a peak by the smaller rise/fall on its two sides (mirror for a trough).
// Equal scores keep the first occurrence, including a flat top or bottom.
func mainTurn(points []trendPoint, step int64, resolution float64) (trendPoint, string) {
	var turn trendPoint
	var direction string
	best := 0.0
	type bounds struct{ low, high float64 }
	right := make([]bounds, len(points))
	for i := len(points) - 1; i >= 0; i-- {
		p := points[i]
		right[i] = bounds{p.value, p.value}
		if i+1 < len(points) && points[i+1].at-p.at == step {
			right[i].low = min(p.value, right[i+1].low)
			right[i].high = max(p.value, right[i+1].high)
		}
	}
	var left bounds
	for i, p := range points {
		if i == 0 || p.at-points[i-1].at != step {
			left = bounds{p.value, p.value}
			continue
		}
		peak := p.value - max(left.low, right[i].low)
		dip := min(left.high, right[i].high) - p.value
		score := max(peak, dip)
		if score > best && score+1e-9 >= resolution {
			turn, best = p, score
			direction = "上昇後に低下"
			if dip > peak {
				direction = "低下後に上昇"
			}
		}
		left.low = min(left.low, p.value)
		left.high = max(left.high, p.value)
	}
	return turn, direction
}

// Only use the selected window. Missing buckets have no point and break a run.
type trendReport struct{ change, detail, pattern string }

func describeTrend(points []trendPoint, step int64, unit string, resolution float64) trendReport {
	return describeTrendFor(points, step, unit, resolution, false)
}

func describeTrendFor(points []trendPoint, step int64, unit string, resolution float64, english bool) trendReport {
	word := func(ja, en string) string {
		if english {
			return en
		}
		return ja
	}
	value := func(p trendPoint) string { return trendNumber(p.value) + unit }
	at := func(p trendPoint) string { return timeutil.DateTimeText(p.at) }
	if len(points) == 0 {
		empty := word("記録なし", "No readings")
		return trendReport{change: empty, pattern: empty}
	}
	if len(points) == 1 {
		return trendReport{change: at(points[0]) + " " + value(points[0]) + word("の1枠のみ。推移は不明", " (only one interval, no trend)"), pattern: word("記録が少なく推移は不明", "Insufficient data for a trend")}
	}
	first, last := points[0], points[len(points)-1]
	low, high := first, first
	continuous := true
	for i, p := range points {
		if p.value < low.value {
			low = p
		}
		if p.value > high.value {
			high = p
		}
		if i > 0 && p.at-points[i-1].at != step {
			continuous = false
		}
	}
	diffUnit := unit
	if unit == "%" {
		diffUnit = word("ポイント", " percentage points")
	}
	diff := math.Round((last.value-first.value)*1e6) / 1e6
	change := word("始点と終点は同値", "no net change")
	pattern := change
	switch {
	case diff > 0:
		pattern = word("期間全体では上昇", "Overall increase")
		change = word("", "up ") + trendNumber(diff) + diffUnit + word("上昇", "")
	case diff < 0:
		pattern = word("期間全体では低下", "Overall decrease")
		change = word("", "down ") + trendNumber(-diff) + diffUnit + word("低下", "")
	case high.value == low.value && continuous:
		change = word("横ばい", "steady")
		pattern = change
	}
	var out strings.Builder
	fmt.Fprintf(&out, word("%s〜%s。最初 %s → 最後 %s（%s）", "%s – %s JST. First %s → last %s (%s)"), at(first), at(last), value(first), value(last), change)
	if !continuous {
		pattern += word("。欠測中は不明", ". Unknown during gaps")
		out.WriteString(word("。途中に欠測あり。空白中の変化は不明", ". Gaps in readings. Changes during gaps are unknown"))
	}
	if high.value != low.value {
		if turn, direction := mainTurn(points, step, resolution); direction != "" {
			if english {
				direction = map[string]string{"上昇後に低下": "rose then fell", "低下後に上昇": "fell then rose"}[direction]
			}
			pattern += word("。途中で", ". Within the period, readings ") + direction
			if diff < 0 {
				pattern += word("。終点は始点を下回っています", ". Ended lower than it began")
			} else if diff > 0 {
				pattern += word("。終点は始点を上回っています", ". Ended higher than it began")
			}
			fmt.Fprintf(&out, word("。主な転換点 %s %s（%s）", ". Main turning point %s JST, %s (%s)"), at(turn), value(turn), direction)
		}
	}
	report := trendReport{change: out.String(), pattern: pattern}
	out.Reset()
	if high.value != low.value {
		fmt.Fprintf(&out, word("。最小 %s（%s）、最大 %s（%s）", ". Min %s (%s), max %s (%s)"), value(low), at(low), value(high), at(high))
		// Compare equal-length windows without reading beyond the user's selection.
		if n := len(points) / 2; continuous && n >= 2 {
			var early, late float64
			for i := 0; i < n; i++ {
				early += points[i].value
				late += points[len(points)-n+i].value
			}
			fmt.Fprintf(&out, word("。先頭と末尾の各%d枠の平均 %s%s → %s%s", ". First and last %d intervals, mean %s%s → %s%s"), n, trendNumber(early/float64(n)), unit, trendNumber(late/float64(n)), unit)
		}
	}
	report.detail = out.String()
	return report
}

func writeBucketChanges(out *strings.Builder, buckets trendBuckets, fields []config.Measurement, step int64) {
	for i, m := range fields {
		var points []trendPoint
		for _, b := range buckets {
			v := b.stats[i]
			if v.count > 0 {
				points = append(points, trendPoint{b.at, v.sum / float64(v.count)})
			}
		}
		if len(points) > 0 {
			report := describeTrend(points, step, m.Unit, m.Scale)
			fmt.Fprintf(out, "%s %s。%s%s\n", m.Label, measurementQuality(m), report.change, report.detail)
		}
	}
}

func measurementQuality(m config.Measurement) string {
	if m.ECDereived {
		return "EC由来の参考値"
	}
	if m.ReferenceOK {
		return "参考値"
	}
	return "未検証"
}
