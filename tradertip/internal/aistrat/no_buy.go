package aistrat

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// NoBuyPeriod is a retrospective training annotation, not a live prediction.
// KnownAt is the end of the full label horizon: it may never be used as a
// trading veto before that time. Online vetoes are evaluated on later folds.
type NoBuyPeriod struct {
	Ticker      string    `json:"ticker"`
	From        time.Time `json:"from"`
	Through     time.Time `json:"through"`
	KnownAt     time.Time `json:"known_at"`
	Reason      string    `json:"reason"`
	Kind        string    `json:"kind"`
	HorizonBars int       `json:"horizon_bars"`
}

func (a *DayAnalyzer) noBuyLabels(data []BarRecord) []LabeledBar {
	h := a.cfg.Labeling.LookaheadBars
	if h < 1 {
		h = 12
	}
	cost := a.cfg.Labeling.NoBuyRoundTripPct
	if cost <= 0 {
		cost = .3
	}
	step := labelStep(a.cfg)
	by := map[string][]BarRecord{}
	for _, r := range data {
		by[r.Ticker] = append(by[r.Ticker], r)
	}
	var out []LabeledBar
	for _, bars := range by {
		sort.Slice(bars, func(i, j int) bool { return bars[i].Bar.Time.Before(bars[j].Bar.Time) })
		for i := 0; i+h < len(bars); i++ {
			entry := bars[i+1].Bar.Open // a close-time decision cannot buy its earlier open
			if entry <= 0 || math.IsNaN(entry) || math.IsInf(entry, 0) {
				continue
			}
			best := 0.
			valid := true
			for j := i + 1; j <= i+h; j++ {
				b := bars[j].Bar
				if b.High <= 0 || b.Low <= 0 || b.High < b.Low || math.IsNaN(b.High) || math.IsInf(b.High, 0) || !adjacentLabelBars(bars[j-1], bars[j], step) {
					valid = false
					break
				}
				best = math.Max(best, b.High)
			}
			if valid && (best/entry-1)*100 <= cost {
				out = append(out, LabeledBar{BarRecord: bars[i], Target: TargetHold, GainPct: (best/entry-1)*100 - cost,
					LabelKnownAt: bars[i+h].Bar.Time.Add(step), NoBuy: true})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Ticker == out[j].Ticker {
			return out[i].Bar.Time.Before(out[j].Bar.Time)
		}
		return out[i].Ticker < out[j].Ticker
	})
	return out
}

// TrainingBars adds mature negative examples to the formerly positive-only
// pivot dataset. Existing BUY/SELL labels have priority at the same timestamp.
func (a *DayAnalyzer) TrainingBars(data []BarRecord) []LabeledBar {
	out := a.LabelBars(data)
	seen := map[string]bool{}
	key := func(r BarRecord) string { return r.Ticker + "/" + r.Bar.Time.Format(time.RFC3339Nano) }
	for _, r := range out {
		seen[key(r.BarRecord)] = true
	}
	for _, r := range a.noBuyLabels(data) {
		if !seen[key(r.BarRecord)] {
			out = append(out, r)
		}
	}
	// Label selection itself can depend on the complete hindsight batch (the
	// optimal-pair selector and priority over HOLD labels). Retain that endpoint,
	// not only the shorter horizon of a negative example.
	step := labelStep(a.cfg)
	known := map[string]time.Time{}
	for _, rec := range data {
		at := rec.Bar.Time.Add(step)
		key := labelDayKey(rec)
		if at.After(known[key]) {
			known[key] = at
		}
	}
	for i := range out {
		if through := known[labelDayKey(out[i].BarRecord)]; through.After(out[i].LabelKnownAt) {
			out[i].LabelKnownAt = through
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Bar.Time.Before(out[j].Bar.Time) })
	return out
}

func (a *DayAnalyzer) NoBuyPeriods(data []BarRecord) []NoBuyPeriod {
	h := a.cfg.Labeling.LookaheadBars
	if h < 1 {
		h = 12
	}
	step := a.cfg.AnalysisIntervalMin
	if step < 1 {
		step = 5
	}
	var out []NoBuyPeriod
	for _, r := range a.noBuyLabels(data) {
		if len(out) > 0 {
			p := &out[len(out)-1]
			if p.Ticker == r.Ticker && r.Bar.Time.Sub(p.Through) <= time.Duration(step)*time.Minute {
				p.Through = r.Bar.Time
				p.KnownAt = r.LabelKnownAt
				continue
			}
		}
		out = append(out, NoBuyPeriod{Ticker: r.Ticker, From: r.Bar.Time, Through: r.Bar.Time, KnownAt: r.LabelKnownAt,
			Reason: fmt.Sprintf("Даже максимум следующих %d баров не покрывал заданные издержки", h), Kind: "retrospective_label", HorizonBars: h})
	}
	return out
}

// DayNoBuyPeriods exposes historical annotations independently of forecasts.
func (s *AIStrategy) DayNoBuyPeriods(day time.Time, ticker string) []NoBuyPeriod {
	data, err := s.rec.getDayData(day)
	if err != nil {
		return nil
	}
	var bars []Bar
	for _, r := range data {
		if r.Ticker == ticker {
			bars = append(bars, r.Bar)
		}
	}
	bars = resampleBarsToMin(bars, s.cfg.AnalysisIntervalMin)
	recs := make([]BarRecord, len(bars))
	for i, b := range bars {
		recs[i] = BarRecord{Ticker: ticker, Bar: b}
	}
	return s.anl.NoBuyPeriods(recs)
}
