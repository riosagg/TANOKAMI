package api

import (
	"context"
	"fmt"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

// 直近24時間の時間別・7日の日別・30日の全体を1回の走査で集計する。
// 連続した測定を仮定しない。欠測項目は分母にも含めない。
type metricStats struct {
	count          int
	sum, low, high float64
	first, last    int64
}

func (v *metricStats) add(ms int64, x float64) {
	if v.count == 0 {
		v.low, v.high, v.first = x, x, ms
	}
	v.low, v.high = min(v.low, x), max(v.high, x)
	v.sum += x
	v.count++
	v.last = ms
}

// 表示するのは最初と最後の有効値の時間差。欠測中も連続測定したとはみなさない。
func observedSpan(first, last int64) string {
	minutes := (last - first) / 60000
	switch {
	case minutes < 1:
		return "1分未満"
	case minutes < 60:
		return fmt.Sprintf("%d分", minutes)
	case minutes < 1440:
		return fmt.Sprintf("%d時間%d分", minutes/60, minutes%60)
	default:
		return fmt.Sprintf("%d日%d時間%d分", minutes/1440, minutes%1440/60, minutes%60)
	}
}

func observationRange(stats []metricStats, fields []config.Measurement) (string, bool) {
	var first, last int64
	found, comparable := false, false
	for _, v := range stats {
		if v.count == 0 {
			continue
		}
		if !found || v.first < first {
			first = v.first
		}
		if !found || v.last > last {
			last = v.last
		}
		found = true
		comparable = comparable || v.last > v.first
	}
	if !found {
		return "有効な計測なし。比較できる履歴がありません。", false
	}
	var out strings.Builder
	if last == first {
		fmt.Fprintf(&out, "実測は%sの1時点のみ。", timeutil.DateTimeText(first))
	} else {
		fmt.Fprintf(&out, "実測範囲 %s〜%s（最初から最後まで%s）", timeutil.DateTimeText(first), timeutil.DateTimeText(last), observedSpan(first, last))
	}
	for i, v := range stats {
		if v.count == 0 || (v.first == first && v.last == last) {
			continue
		}
		if v.first == v.last {
			fmt.Fprintf(&out, "\n%sは%sの1時点のみ。推移は不明。", fields[i].Label, timeutil.DateTimeText(v.first))
		} else {
			fmt.Fprintf(&out, "\n%sの実測範囲 %s〜%s（%s）", fields[i].Label, timeutil.DateTimeText(v.first), timeutil.DateTimeText(v.last), observedSpan(v.first, v.last))
		}
	}
	if !comparable {
		out.WriteString("比較できる履歴がありません。")
	}
	return out.String(), comparable
}

type trendBucket struct {
	at    int64
	stats []metricStats
}

func (b trendBucket) line(fields []config.Measurement, hourly bool) string {
	cells := make([]string, len(fields))
	for i, v := range b.stats {
		cells[i] = "欠測"
		if v.count == 0 {
			continue
		}
		format := func(x float64) string { return formatDecimals(x, fields[i].Decimals) }
		cell := format(v.sum / float64(v.count))
		if !hourly {
			cell += "/" + format(v.low) + "/" + format(v.high)
		}
		cells[i] = fmt.Sprintf("%s(%d)", cell, v.count)
	}
	return strings.Join(cells, " | ")
}

type trendBuckets []trendBucket

func (b *trendBuckets) bucket(at int64, n int) []metricStats {
	if len(*b) == 0 || (*b)[len(*b)-1].at != at {
		*b = append(*b, trendBucket{at, make([]metricStats, n)})
	}
	return (*b)[len(*b)-1].stats
}

func (s *Server) sensorTrends(ctx context.Context, nodes []map[string]any, fields []config.Measurement) (string, bool, error) {
	if len(nodes) == 0 || len(fields) == 0 {
		return "", false, nil
	}
	const hour int64 = 3600000
	const day = 24 * hour
	end := s.now()
	var out strings.Builder
	fmt.Fprintf(&out, "\n\n## 測定履歴（日本時間、%sまで）\n括弧内は有効件数。空白期間は未観測。\n", timeutil.DateTimeText(end))
	used := false
	for _, node := range nodes {
		fields, selectErr := s.historicalFields(ctx, node, fields, end-30*day, end)
		if selectErr != nil {
			return "", false, selectErr
		}
		if len(fields) == 0 {
			continue
		}
		labels := make([]string, len(fields))
		for i, m := range fields {
			labels[i] = m.Label + "[" + m.Unit + "]"
		}
		var hours, days trendBuckets
		overall := trendBucket{stats: make([]metricStats, len(fields))}
		var last, gapStart, gapEnd int64
		id := strVal(node, "device_id")
		if id == "" {
			continue
		}
		err := s.Store.VisitMeasurements(ctx, end-30*day, end+1, id, extendedFields(fields), func(row store.Row) error {
			ms, ok := nsInt64(row, "measured_at")
			if !ok {
				return nil
			}
			valid := false
			for i, m := range fields {
				x := quality.Numeric(row[m.Key])
				if x == nil {
					continue
				}
				valid = true
				overall.stats[i].add(ms, *x)
				if ms >= end-7*day {
					at := (ms+9*hour)/day*day - 9*hour
					days.bucket(at, len(fields))[i].add(ms, *x)
				}
				if ms >= end-day {
					hours.bucket(ms/hour*hour, len(fields))[i].add(ms, *x)
				}
			}
			if valid {
				if last != 0 && ms-last > gapEnd-gapStart {
					gapStart, gapEnd = last, ms
				}
				last = ms
			}
			return nil
		})
		if err != nil {
			return "", false, err
		}
		coverage, comparable := observationRange(overall.stats, fields)
		fmt.Fprintf(&out, "\n%s %s\n列順: %s\n", strVal(node, "display_id"), coverage, strings.Join(labels, " | "))
		if !comparable {
			continue
		}
		used = true
		minutes, _ := node["interval_minutes"].(int)
		if minutes < 1 {
			minutes = 5
		}
		interval := int64(minutes) * 60000
		if gapEnd-gapStart > 2*interval {
			fmt.Fprintf(&out, "最も長い測定の空白 %s〜%s。この間の変化は不明。\n", timeutil.DateTimeText(gapStart), timeutil.DateTimeText(gapEnd))
		}
		fmt.Fprintf(&out, "上記の実測分のみ 平均/最低/最高(件数): %s\n", overall.line(fields, false))
		if len(days) > 0 {
			out.WriteString("日付別の実測分（途中の時間帯を含む） 平均/最低/最高(件数)\n")
			for _, b := range days {
				fmt.Fprintf(&out, "%s %s\n", timeutil.DateText(b.at), b.line(fields, false))
			}
			out.WriteString("受信機の計算結果（日別平均）\n")
			writeBucketChanges(&out, days, fields, day)
		}
		if len(hours) > 0 {
			out.WriteString("時間別の実測分 平均(件数)、時刻は区間の始まり\n")
			for _, b := range hours {
				fmt.Fprintf(&out, "%s %s\n", timeutil.DateTimeText(b.at), b.line(fields, true))
			}
			out.WriteString("受信機の計算結果（時間別平均）\n")
			writeBucketChanges(&out, hours, fields, hour)
		}
	}
	return out.String(), used, nil
}
