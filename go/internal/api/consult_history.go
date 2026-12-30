package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/quality"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
)

const consultHour int64 = 3600000
const maxConsultDays = 90

func consultStep(days int) int {
	switch {
	case days == 1:
		return 1
	case days <= 3:
		return 3
	case days <= 7:
		return 6
	case days <= 14:
		return 12
	default:
		return 24
	}
}

// Keep at most 90 coarse buckets and 24 recent hours, regardless of sample rate.
// Both the chart and the prompt use the same rolling window and missing-value rules.
type consultHistory struct {
	days, step      int
	start, end      int64
	fields          []config.Measurement
	buckets, recent trendBuckets
	totals          []metricStats
	coverage        []hourCoverage
}

type hourCoverage struct {
	hours, lastHour  int
	gapStart, gapEnd int64
}

func (s *Server) consultHistory(ctx context.Context, id string, fields []config.Measurement, days int, end int64) (*consultHistory, error) {
	if id == "" || days < 1 || days > maxConsultDays || len(fields) == 0 {
		return nil, detailStringError{message: "子機と測定項目を選び、分析期間を1〜90日で指定してください。"}
	}
	h := &consultHistory{days: days, step: consultStep(days), end: end, fields: fields, totals: make([]metricStats, len(fields)), coverage: make([]hourCoverage, len(fields))}
	h.start = h.end - int64(days*24)*consultHour
	for at := h.start; at < h.end; at += int64(h.step) * consultHour {
		h.buckets.bucket(at, len(fields))
	}
	for at := h.end - 24*consultHour; at < h.end; at += consultHour {
		h.recent.bucket(at, len(fields))
	}
	err := s.Store.VisitMeasurements(ctx, h.start, h.end+1, id, extendedFields(fields), func(row store.Row) error {
		ms, ok := nsInt64(row, "measured_at")
		if !ok {
			return nil
		}
		hour := min(int((ms-h.start)/consultHour), days*24-1)
		for i, m := range fields {
			x := quality.Numeric(row[m.Key])
			if x == nil {
				continue
			}
			v, c := &h.totals[i], &h.coverage[i]
			if v.count == 0 || hour != c.lastHour {
				c.hours++
				c.lastHour = hour
			}
			if v.count > 0 && ms-v.last > c.gapEnd-c.gapStart {
				c.gapStart, c.gapEnd = v.last, ms
			}
			v.add(ms, *x)
			h.buckets[hour/h.step].stats[i].add(ms, *x)
			if j := hour - (days-1)*24; j >= 0 {
				h.recent[j].stats[i].add(ms, *x)
			}
		}
		return nil
	})
	return h, err
}

func (h *consultHistory) chart() map[string]any {
	series := map[string]any{}
	for i, m := range h.fields {
		v := h.totals[i]
		values := make([]any, len(h.buckets))
		for j, b := range h.buckets {
			cell := b.stats[i]
			if cell.count != 0 {
				values[j] = cell.sum / float64(cell.count)
			}
		}
		series[m.Short] = map[string]any{"values": values, "count": v.count, "hours": h.coverage[i].hours,
			"first": isoOrNil(v.first, v.count != 0), "last": isoOrNil(v.last, v.count != 0)}
	}
	return map[string]any{"analysis_days": h.days, "end_ms": h.end, "step_hours": h.step, "start": timeutil.ISO(h.start), "end": timeutil.ISO(h.end), "series": series}
}

func (h *consultHistory) prompt() (string, bool) {
	var out strings.Builder
	span, used := observationRange(h.totals, h.fields)
	fmt.Fprintf(&out, "\n測定履歴（日本時間、指定%d日間 %s〜%s）\n%s\n", h.days, timeutil.DateTimeText(h.start), timeutil.DateTimeText(h.end), span)
	out.WriteString("指定期間は実測期間とは限らない。記録のある1時間枠も一部欠測を含み得る。空白は補間せず、記録不足から周期・因果を断定しない。\n")
	for i, m := range h.fields {
		c := h.coverage[i]
		fmt.Fprintf(&out, "%s[%s] 記録あり%d/%d時間", m.Label, m.Unit, c.hours, 24*h.days)
		if c.gapEnd-c.gapStart > consultHour {
			fmt.Fprintf(&out, "、最大の実測間隔 %s〜%s", timeutil.DateTimeText(c.gapStart), timeutil.DateTimeText(c.gapEnd))
		}
		out.WriteByte('\n')
	}
	if !used {
		return out.String(), false
	}
	fmt.Fprintf(&out, "上記の列順、実測分の平均/最低/最高(件数) %s\n", trendBucket{stats: h.totals}.line(h.fields, false))
	write := func(buckets trendBuckets, title string) {
		fmt.Fprintf(&out, "%s 平均(件数)。区間開始時刻。記載のない区間は全項目が欠測。\n", title)
		for _, b := range buckets {
			for _, v := range b.stats {
				if v.count > 0 {
					fmt.Fprintf(&out, "%s %s\n", timeutil.DateTimeText(b.at), b.line(h.fields, true))
					break
				}
			}
		}
	}
	write(h.buckets, fmt.Sprintf("%d時間ごと", h.step))
	if h.days > 1 {
		write(h.recent, "内訳・直近24時間の1時間ごと")
	}
	fmt.Fprintf(&out, "受信機の計算結果（指定期間の%d時間ごとの平均、時刻は枠の開始）\n", h.step)
	writeBucketChanges(&out, h.buckets, h.fields, int64(h.step)*consultHour)
	if h.days > 1 {
		out.WriteString("直近24時間の計算結果（1時間ごとの平均）\n")
		writeBucketChanges(&out, h.recent, h.fields, consultHour)
	}
	return out.String(), true
}

func (s *Server) handleConsultHistory(w http.ResponseWriter, r *http.Request, id string) {
	days, err := intQuery(r, "analysis_days", 0, 1, maxConsultDays)
	if err != nil || days == 0 || id == "" || len(r.URL.Query()["analysis_days"]) != 1 {
		s.writeDetailString(w, 422, "子機と分析期間（1〜90日）を指定してください。")
		return
	}
	fields := config.Measurements
	if r.URL.Query().Get("catalog") == "1" {
		fields, err = s.measurementCatalog(r.Context())
		if err != nil {
			s.writeServerError(w, "測定項目を取得できません", err)
			return
		}
		if wanted := r.URL.Query()["metric"]; len(wanted) > 0 {
			fields = filterMeasurements(fields, wanted)
			if len(fields) != len(wanted) {
				s.writeDetailString(w, 422, "測定項目を確認してください。")
				return
			}
		}
	}
	history, err := s.consultHistory(r.Context(), id, fields, days, s.now())
	if err != nil {
		s.writeServerError(w, "測定履歴を集計できません", err)
		return
	}
	writeJSON(w, 200, history.chart())
}
