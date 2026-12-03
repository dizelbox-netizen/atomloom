package main

import (
	"fmt"
	"math"
	"sort"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/moex"
)

var optMSK = time.FixedZone("MSK", 3*60*60)

// Windows are inclusive Moscow session dates. Complete candle observations,
// not their opening labels, must be available before the exclusive end.
func optWindowSlice(stocks []backtest.BasketStock, start, end string, warmup int) ([]backtest.BasketStock, error) {
	first, err := time.ParseInLocation("2006-01-02", start, optMSK)
	last, e := time.ParseInLocation("2006-01-02", end, optMSK)
	if err != nil || e != nil || last.Before(first) || warmup < 0 || len(stocks) == 0 {
		return nil, fmt.Errorf("invalid or empty optimizer window")
	}
	until := last.AddDate(0, 0, 1)
	out := make([]backtest.BasketStock, 0, len(stocks))
	for _, s := range stocks {
		if s.IntervalMinutes <= 0 || s.IntervalMinutes > 1440 {
			return nil, fmt.Errorf("%s: observation interval required", s.Ticker)
		}
		duration := time.Duration(s.IntervalMinutes) * time.Minute
		lo, hi := len(s.Candles), 0
		for i, c := range s.Candles {
			if !c.Begin.Before(until) {
				break
			}
			if i > 0 && !c.Begin.After(s.Candles[i-1].Begin) {
				return nil, fmt.Errorf("%s: unordered window", s.Ticker)
			}
			if c.Begin.Before(first) {
				if c.Begin.Add(duration).After(first) {
					return nil, fmt.Errorf("%s: warmup overlaps evaluation boundary", s.Ticker)
				}
				continue
			}
			if !c.Begin.Add(duration).Before(until) {
				return nil, fmt.Errorf("%s: outcome unavailable within window", s.Ticker)
			}
			if lo == len(s.Candles) {
				lo = i
			}
			hi = i + 1
		}
		if lo >= hi {
			return nil, fmt.Errorf("%s: missing evaluation window", s.Ticker)
		}
		if s.Candles[lo].Begin.In(optMSK).Format("2006-01-02") != start || s.Candles[hi-1].Begin.In(optMSK).Format("2006-01-02") != end {
			return nil, fmt.Errorf("%s: incomplete window boundaries", s.Ticker)
		}
		from := lo - warmup
		if from < 0 {
			from = 0
		}
		ns := s
		ns.Candles = append([]moex.Candle(nil), s.Candles[from:hi]...)
		ns.WarmupBars = lo - from
		ns.Metadata = append(ns.Metadata[:0:0], s.Metadata...)
		if s.AI != nil {
			if len(s.AI) < hi {
				return nil, fmt.Errorf("%s: incomplete AI tape", s.Ticker)
			}
			ns.AI = append([]float64(nil), s.AI[from:hi]...)
		}
		out = append(out, ns)
	}
	return out, nil
}

// Fixed development window followed by disjoint, chronological validation.
// Validation remains part of model selection, never an untouched final test.
func optForwardWindows(days []string, optDays, valDays, shift, folds int) ([]wfFold, error) {
	if optDays <= 0 || valDays <= 0 || folds <= 0 || shift < valDays {
		return nil, fmt.Errorf("positive windows and non-overlapping validation required")
	}
	for i, d := range days {
		if _, err := time.Parse("2006-01-02", d); err != nil || (i > 0 && d <= days[i-1]) {
			return nil, fmt.Errorf("invalid session date sequence")
		}
	}
	// Bounds also avoid integer overflow for malformed configurations.
	if optDays > len(days) || valDays > len(days)-optDays || folds-1 > (len(days)-optDays-valDays)/shift {
		return nil, fmt.Errorf("insufficient history for all %d declared forward windows", folds)
	}
	start := len(days) - (optDays + valDays + (folds-1)*shift)
	out := make([]wfFold, folds)
	for k := range out {
		v := start + optDays + k*shift
		out[k] = wfFold{OptStart: days[start], OptEnd: days[start+optDays-1], ValStart: days[v], ValEnd: days[v+valDays-1]}
	}
	return out, nil
}

func optCheckForwardWindows(folds []wfFold) error {
	if len(folds) == 0 {
		return fmt.Errorf("no declared forward windows")
	}
	for i, f := range folds {
		for _, d := range []string{f.OptStart, f.OptEnd, f.ValStart, f.ValEnd} {
			if _, e := time.Parse("2006-01-02", d); e != nil {
				return fmt.Errorf("invalid forward boundary")
			}
		}
		if f.OptStart > f.OptEnd || f.OptEnd >= f.ValStart || f.ValStart > f.ValEnd || f.OptStart != folds[0].OptStart || f.OptEnd != folds[0].OptEnd || (i > 0 && folds[i-1].ValEnd >= f.ValStart) {
			return fmt.Errorf("forward windows overlap development or each other")
		}
	}
	return nil
}

// Recompute selection on development only, even if loading saw later tapes.
func optSelectUniverse(uni []optLoaded, f wfFold, top int) ([]optLoaded, error) {
	if top <= 0 {
		return nil, fmt.Errorf("positive universe size required")
	}
	selected := make([]optLoaded, 0, len(uni))
	for _, u := range uni {
		train, e := optWindowSlice([]backtest.BasketStock{{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, IntervalMinutes: optimizerCandleMinutes}}, f.OptStart, f.OptEnd, 0)
		if e != nil {
			return nil, e
		}
		u.volume = 0
		for _, c := range train[0].Candles {
			u.volume += float64(c.Volume) * c.Close
		}
		if math.IsNaN(u.volume) || math.IsInf(u.volume, 0) || u.volume <= 0 {
			return nil, fmt.Errorf("%s: invalid development turnover", u.ticker)
		}
		selected = append(selected, u)
	}
	sort.Slice(selected, func(i, j int) bool {
		if selected[i].volume != selected[j].volume {
			return selected[i].volume > selected[j].volume
		}
		return selected[i].ticker < selected[j].ticker
	})
	if len(selected) > top {
		selected = selected[:top]
	}
	return selected, nil
}
