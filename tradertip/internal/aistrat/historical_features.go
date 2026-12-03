package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"tradertip/internal/strategy"
)

const historicalFeatureWindow = 120
const historicalFeatureStateBytes = 1 << 20

type historicalSessionClose struct {
	Day   time.Time
	Close float64
}

type historicalSessionState struct {
	Day                             int
	Open, Low, High, Previous, Week float64
}

type historicalFeatureSnapshot struct {
	Schema, Configuration, Ticker string
	Bars                          []Bar
	Day                           time.Time
	LastClose                     float64
	Previous                      []historicalSessionClose
	Session                       historicalSessionState
}

// HistoricalFeatureStream computes features from a strictly advancing supplied
// sequence, using bounded state. It never reads raw archives, models or a broker.
// It is single-owner state, like an iterator. Inputs must already be closed,
// causally available analysis bars; this calculator itself grants no admission.
type HistoricalFeatureStream struct {
	cfg   Config
	set   *strategy.Set
	state historicalFeatureSnapshot
}

// NewHistoricalFeatureStream starts fresh for empty saved/hash, or verifies an
// exact persisted state. The expected hash must come from the caller's owned
// source/cursor receipt. Matching bytes alone do not authorize training.
func NewHistoricalFeatureStream(cfg Config, ticker string, saved []byte, expectedHash string) (*HistoricalFeatureStream, error) {
	if !trainingTicker(ticker) {
		return nil, fmt.Errorf("historical feature ticker required")
	}
	configuration, err := parameterConfigJSON(cfg)
	if err != nil {
		return nil, err
	}
	f := &HistoricalFeatureStream{cfg: cfg, set: strategy.NewSet(strategy.SetConfig{})}
	f.state = historicalFeatureSnapshot{Schema: "supplied-history-features-v2", Configuration: trainingHash(configuration), Ticker: ticker}
	if len(saved) == 0 && expectedHash == "" {
		return f, nil
	}
	if len(saved) > historicalFeatureStateBytes || !trainingDigest(expectedHash) || trainingHash(saved) != expectedHash {
		return nil, fmt.Errorf("historical feature checkpoint hash/size invalid")
	}
	var state historicalFeatureSnapshot
	if trainingJSON(saved, &state) != nil || state.Schema != f.state.Schema || state.Configuration != f.state.Configuration || state.Ticker != ticker || len(state.Bars) > historicalFeatureWindow || len(state.Previous) > 5 {
		return nil, fmt.Errorf("historical feature checkpoint binding invalid")
	}
	if len(state.Bars) == 0 {
		if !state.Day.IsZero() || state.LastClose != 0 || len(state.Previous) != 0 || state.Session != (historicalSessionState{}) {
			return nil, fmt.Errorf("invalid empty historical feature checkpoint")
		}
	} else {
		for i, b := range state.Bars {
			if !validObservationBar(b) || i > 0 && !b.Time.After(state.Bars[i-1].Time) {
				return nil, fmt.Errorf("invalid historical feature window")
			}
		}
		last := state.Bars[len(state.Bars)-1]
		if !state.Day.Equal(forecastDate(last.Time)) || state.LastClose != last.Close {
			return nil, fmt.Errorf("historical feature current session changed")
		}
		for i, p := range state.Previous {
			if !p.Day.Equal(forecastDate(p.Day)) || !p.Day.Before(state.Day) || p.Day.Before(state.Day.AddDate(0, 0, -sessAnchorScanBack)) || i > 0 && !p.Day.After(state.Previous[i-1].Day) || p.Close <= 0 || math.IsNaN(p.Close) || math.IsInf(p.Close, 0) {
				return nil, fmt.Errorf("invalid historical feature preceding close")
			}
		}
		for _, v := range []float64{state.Session.Open, state.Session.Low, state.Session.High, state.Session.Previous, state.Session.Week} {
			if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, fmt.Errorf("nonfinite historical feature session")
			}
		}
		if state.Session.Day != 0 && state.Session.Day != dayKeyOf(state.Day) || state.Session.Day == 0 && len(state.Bars) >= 60 || state.Session.Day != 0 && (state.Session.Open <= 0 || state.Session.Low <= 0 || state.Session.High < state.Session.Low) {
			return nil, fmt.Errorf("historical feature session is inconsistent")
		}
	}
	f.state = state
	return f, nil
}

// Checkpoint returns owned canonical bytes. Its size is independent of history
// length: at most120 bars, five preceding closes and one session accumulator.
func (f *HistoricalFeatureStream) Checkpoint() ([]byte, string, error) {
	if f == nil {
		return nil, "", fmt.Errorf("historical feature stream required")
	}
	raw, err := json.Marshal(f.state)
	if err != nil {
		return nil, "", err
	}
	if len(raw) > historicalFeatureStateBytes {
		return nil, "", ErrWorkBudget
	}
	return raw, trainingHash(raw), nil
}

func (f *HistoricalFeatureStream) Push(ctx context.Context, bar Bar) (BarRecord, bool, error) {
	if f == nil {
		return BarRecord{}, false, fmt.Errorf("historical feature stream required")
	}
	if err := workCheck(ctx); err != nil {
		return BarRecord{}, false, err
	}
	if !validObservationBar(bar) || len(f.state.Bars) > 0 && !bar.Time.After(f.state.Bars[len(f.state.Bars)-1].Time) {
		return BarRecord{}, false, fmt.Errorf("historical feature bar invalid or not advancing")
	}
	next := f.state
	next.Bars = append(append([]Bar(nil), f.state.Bars...), bar)
	if len(next.Bars) > historicalFeatureWindow {
		next.Bars = next.Bars[len(next.Bars)-historicalFeatureWindow:]
	}
	next.Previous = append([]historicalSessionClose(nil), f.state.Previous...)
	day := forecastDate(bar.Time)
	if !day.Equal(next.Day) {
		if !next.Day.IsZero() {
			next.Previous = append(next.Previous, historicalSessionClose{next.Day, next.LastClose})
		}
		cut := day.AddDate(0, 0, -sessAnchorScanBack)
		for len(next.Previous) > 0 && (len(next.Previous) > 5 || next.Previous[0].Day.Before(cut)) {
			next.Previous = next.Previous[1:]
		}
		next.Day = day
	}
	next.LastClose = bar.Close
	win := make([]strategy.Candle, len(next.Bars))
	for i, b := range next.Bars {
		win[i] = strategy.Candle{High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume}
	}
	var prior *Bar
	if len(next.Bars) > 1 {
		prior = &next.Bars[len(next.Bars)-2]
	}
	record, ready := featureWindowRecord(f.cfg, next.Ticker, bar, prior, win, f.set)
	{
		st := ctxState{dayKey: next.Session.Day, open: next.Session.Open, lo: next.Session.Low, hi: next.Session.High, prevClose: next.Session.Previous, weekClose: next.Session.Week}
		anchors := func(string, time.Time) (float64, float64) {
			var previous, week float64
			if len(next.Previous) > 0 {
				previous = next.Previous[len(next.Previous)-1].Close
			}
			if len(next.Previous) == 5 {
				week = next.Previous[0].Close
			}
			return previous, week
		}
		rets, gap, retDay, retWeek, posDay := fillFeatureContext(next.Ticker, &st, next.Bars, len(next.Bars)-1, anchors)
		if ready {
			record.CtxRets, record.GapPct, record.RetDayPct, record.RetWeekPct, record.PosDay = rets, gap, retDay, retWeek, posDay
		}
		next.Session = historicalSessionState{Day: st.dayKey, Open: st.open, Low: st.lo, High: st.hi, Previous: st.prevClose, Week: st.weekClose}
	}
	if err := workCheck(ctx); err != nil {
		return BarRecord{}, false, err
	}
	f.state = next
	return record, ready, nil
}

func historicalRecordsContext(ctx context.Context, cfg Config, ticker string, bars []Bar) ([]BarRecord, error) {
	f, err := NewHistoricalFeatureStream(cfg, ticker, nil, "")
	if err != nil {
		return nil, err
	}
	var out []BarRecord
	for _, bar := range bars {
		record, ready, err := f.Push(ctx, bar)
		if err != nil {
			return nil, err
		}
		if ready {
			out = append(out, record)
		}
	}
	return out, workCheck(ctx)
}
