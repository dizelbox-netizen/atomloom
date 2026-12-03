package aistrat

import "time"

func forecastSourceMinutes(record BarRecord) int {
	if record.Bar.DurationMinutes != 0 {
		return record.Bar.DurationMinutes
	}
	if record.Observation.IntervalMinutes != 0 {
		return record.Observation.IntervalMinutes
	}
	return 1 // Legacy raw source contract, never inferred from gaps in timestamps.
}

func forecastClock(day, at time.Time) time.Time {
	if !at.IsZero() {
		return at
	}
	end := SessionEnd(day.In(mskZone))
	if now := time.Now(); now.Before(end) {
		return now
	}
	return end
}

// forecastInputAt uses the same complete-candle resampler as model observations.
// The clock bounds the availability of prices, not the training lineage of the
// currently attached forecast models. A historical cutoff alone is not OOS.
func (s *AIStrategy) forecastInputAt(day time.Time, records []BarRecord, at time.Time) []BarRecord {
	if len(records) == 0 {
		return nil
	}
	day = day.In(mskZone)
	at = forecastClock(day, at)
	year, month, date := day.Date()
	bars := make([]Bar, 0, len(records))
	source := forecastSourceMinutes(records[0])
	for _, record := range records {
		b := record.Bar
		by, bm, bd := b.Time.In(mskZone).Date()
		if by != year || bm != month || bd != date {
			return nil
		}
		if b.DurationMinutes == 0 {
			b.DurationMinutes = forecastSourceMinutes(record)
		}
		bars = append(bars, b)
	}
	closed, _, err := ResampleClosed(bars, source, s.cfg.AnalysisIntervalMin, at)
	if err != nil {
		return nil
	}
	out := make([]BarRecord, 0, len(closed))
	for _, b := range closed {
		out = append(out, BarRecord{Ticker: records[0].Ticker, Bar: b})
	}
	return out
}

func recommendationKnownAt(r Recommendation, day, at time.Time) bool {
	if at.IsZero() || r.Time.IsZero() || r.DataAvailableAt.IsZero() || r.BarBegin.IsZero() || r.Time.After(at) || r.DataAvailableAt.After(at) || r.Time.Before(r.DataAvailableAt) || !r.DataAvailableAt.After(r.BarBegin) {
		return false
	}
	return r.BarBegin.In(mskZone).Format("2006-01-02") == day.In(mskZone).Format("2006-01-02")
}
