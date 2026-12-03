package aistrat

import (
	"context"
	"math/rand"
	"sort"
	"time"
)

func forecastDate(at time.Time) time.Time {
	t := at.In(mskZone)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, mskZone)
}

// readForecastDays never uses current/future dates, silently drops malformed
// rows, fills a missing candle or connects a target across a data gap. Selected
// file errors reject the entire candidate, before any model is trained/saved.
// A date can contain several contiguous segments. Counts are series, not
// independent market observations or a certificate of MOEX session coverage.
func readForecastDays(rawRoot string, step int, cutBefore, asOf time.Time) ([]wfDay, error) {
	days, _, err := readForecastInputs(rawRoot, step, cutBefore, asOf)
	return days, err
}

func readForecastInputs(rawRoot string, step int, cutBefore, asOf time.Time) ([]wfDay, HistoricalInputReport, error) {
	return readForecastInputsContext(context.Background(), rawRoot, step, cutBefore, asOf)
}

func readForecastInputsContext(ctx context.Context, rawRoot string, step int, cutBefore, asOf time.Time) ([]wfDay, HistoricalInputReport, error) {
	var out []wfDay
	report, err := scanHistoricalDaysContext(ctx, rawRoot, step, cutBefore, asOf, func(day historicalDay) error {
		out = appendForecastDay(out, day, step)
		return nil
	})
	if err != nil {
		return nil, HistoricalInputReport{}, err
	}
	sortForecastDays(out)
	return out, report, nil
}

func appendForecastDay(out []wfDay, day historicalDay, step int) []wfDay {
	start := 0
	for end := 1; end <= len(day.bars); end++ {
		if end < len(day.bars) && day.bars[end].Time.Equal(day.bars[end-1].Time.Add(time.Duration(step)*time.Minute)) {
			continue
		}
		if end-start > fnetK+1 {
			part := day
			part.bars = day.bars[start:end]
			out = append(out, historyDaySeries(part))
		}
		start = end
	}
	return out
}

func sortForecastDays(out []wfDay) {
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].date.Equal(out[j].date) {
			return out[i].date.Before(out[j].date)
		}
		if out[i].ticker != out[j].ticker {
			return out[i].ticker < out[j].ticker
		}
		return out[i].mins[0] < out[j].mins[0]
	})
}

// splitForecastSeries assumes chronological series from readForecastDays.
// The fixed 85/15 ratio is applied to unique dates, never to assets within a day.
// A single available date provides training only and no OOS claim.
func splitForecastSeries(series []fSeries) ([]fSeries, []fSeries) {
	if len(series) == 0 {
		return nil, nil
	}
	starts := []int{0}
	for i := 1; i < len(series); i++ {
		if !forecastDate(series[i].date).Equal(forecastDate(series[i-1].date)) {
			starts = append(starts, i)
		}
	}
	cutDays := len(starts) * 85 / 100
	if cutDays < 1 {
		cutDays = 1
	}
	cut := len(series)
	if cutDays < len(starts) {
		cut = starts[cutDays]
	}
	return series[:cut], series[cut:]
}

// Extending the warmup minimum always consumes its final date in full.
func splitForecastWarmup(days []wfDay, warmupDays, minimum int) ([]fSeries, []wfDay) {
	if len(days) == 0 {
		return nil, nil
	}
	cutDate := days[0].date.AddDate(0, 0, warmupDays)
	cut := 0
	for cut < len(days) && days[cut].date.Before(cutDate) {
		cut++
	}
	for cut < len(days) && cut < minimum {
		date := days[cut].date
		for cut < len(days) && days[cut].date.Equal(date) {
			cut++
		}
	}
	train := make([]fSeries, 0, cut)
	for _, d := range days[:cut] {
		train = append(train, fSeries{closes: d.closes, mins: d.mins, date: d.date})
	}
	return train, days[cut:]
}

func forecastSampleCount(series []fSeries) int {
	n := 0
	for _, s := range series {
		if count := len(s.closes) - fnetK - 1; count > 0 {
			if count >= fnetSampleCap-n {
				return fnetSampleCap
			}
			n += count
		}
	}
	return n
}

type forecastSampleSpan struct {
	series, offset, count int
}

// Allocate the cap in proportion to the number of eligible anchors across
// chronological series. A single contiguous span per series keeps its input
// receipt compact. The seeded offset avoids always taking the earliest bars
// of each partially selected series.
func forecastSampleSpans(seriesCount int, points func(int) int, limit int, spread bool) []forecastSampleSpan {
	width := func(i int) int { return max(0, points(i)-fnetK-1) }
	var total int64
	if spread && limit > 0 {
		for i := 0; i < seriesCount; i++ {
			total += int64(width(i))
		}
	}
	spread = limit > 0 && total > int64(limit)
	var rng *rand.Rand
	if spread {
		rng = rand.New(rand.NewSource(fnetSeed))
	}
	var spans []forecastSampleSpan
	var seen int64
	selected := 0
	for i := 0; i < seriesCount && (limit <= 0 || selected < limit); i++ {
		available := width(i)
		count, offset := available, 0
		if spread {
			seen += int64(available)
			count = int(seen*int64(limit)/total) - selected
			if count > 0 && count < available {
				offset = rng.Intn(available - count + 1)
			}
		} else if limit > 0 {
			count = min(count, limit-selected)
		}
		if count > 0 {
			spans = append(spans, forecastSampleSpan{i, offset, count})
			selected += count
		}
	}
	return spans
}
