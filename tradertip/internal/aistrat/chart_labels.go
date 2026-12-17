package aistrat

import (
	"sort"
	"time"
)

// ChartLabels derives retrospective annotations from one displayed instrument.
// It never records observations, changes a model or publishes recommendations.
// Native analysis bars and minute bars are validated independently. A bucket
// always comes from a single source, with complete minute coverage preferred.
func (s *AIStrategy) ChartLabels(day time.Time, ticker string, rows []BarRecord, asOf time.Time) ([]LabeledBar, []NoBuyPeriod, string) {
	const invalid = "Не удалось сверить свечи для разметки. Проверьте интервал и данные выбранной акции."
	step := s.cfg.AnalysisIntervalMin
	if ticker == "" || day.IsZero() || asOf.IsZero() || step <= 0 {
		return nil, nil, invalid
	}
	var minute, native []Bar
	for _, r := range rows {
		b := r.Bar
		if r.Ticker != ticker || dayKeyOf(b.Time) != dayKeyOf(day) {
			return nil, nil, invalid
		}
		if b.DurationMinutes == 0 {
			b.DurationMinutes = r.Observation.IntervalMinutes
		}
		if r.Observation.IntervalMinutes > 0 && b.DurationMinutes != r.Observation.IntervalMinutes {
			return nil, nil, invalid
		}
		switch b.DurationMinutes {
		case 1:
			minute = append(minute, b)
		case step:
			native = append(native, b)
		default:
			return nil, nil, invalid
		}
	}
	frames := make(map[int64]Bar)
	for _, src := range []struct {
		data    []Bar
		minutes int
	}{{native, step}, {minute, 1}} {
		if len(src.data) == 0 {
			continue
		}
		closed, _, err := ResampleClosed(src.data, src.minutes, step, asOf)
		if err != nil {
			return nil, nil, invalid
		}
		for _, b := range closed {
			key := b.Time.UnixNano()
			if old, ok := frames[key]; ok && old.Close != b.Close {
				return nil, nil, invalid
			}
			frames[key] = b
		}
	}
	if len(frames) < 2 {
		return nil, nil, "Для разметки нужно хотя бы две полные закрытые свечи выбранного интервала."
	}
	records := make([]BarRecord, 0, len(frames))
	for _, b := range frames {
		records = append(records, BarRecord{Ticker: ticker, Bar: b})
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Bar.Time.Before(records[j].Bar.Time) })
	labels := s.anl.LabelBars(records)
	attachExits(records, labels, len(records), s.cfg.Labeling.MinProfitPct)
	return labels, s.anl.NoBuyPeriods(records), ""
}
