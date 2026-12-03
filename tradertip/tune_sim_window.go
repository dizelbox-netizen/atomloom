package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/moex"
)

const tuneSimWarmupDays = 40

var tuneSimAsOf string

func init() {
	flag.StringVar(&tuneSimAsOf, "tune-sim-asof", "", "RFC3339 cutoff date for historical simulation; --tune-sim-days evaluates N completed MSK calendar days before this date; default captures current time once")
}

type tuneSimulationWindow struct {
	AsOf               time.Time                       `json:"asOf"`
	DataFrom           time.Time                       `json:"dataFrom"`
	RequestedDays      int                             `json:"requestedDays"`
	WarmupCalendarDays int                             `json:"warmupCalendarDays"`
	Evaluation         backtest.BasketEvaluationWindow `json:"evaluation"`
}

func makeTuneSimulationWindow(set *flag.FlagSet, days int, captured time.Time) (tuneSimulationWindow, error) {
	var window tuneSimulationWindow
	if days <= 0 || days > 3660 || captured.IsZero() {
		return window, fmt.Errorf("tune-sim: explicit completed window within1..3660 days required")
	}
	asOf := captured
	if set != nil && set.Lookup("tune-sim-asof") != nil {
		if text := set.Lookup("tune-sim-asof").Value.String(); text != "" {
			parsed, err := time.Parse(time.RFC3339Nano, text)
			if err != nil || parsed.After(captured) {
				return window, fmt.Errorf("tune-sim: --tune-sim-asof must be a valid non-future RFC3339 time")
			}
			asOf = parsed
		}
	}
	local := asOf.In(rawMSK)
	until := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, rawMSK)
	from := until.AddDate(0, 0, -days)
	return tuneSimulationWindow{AsOf: asOf, DataFrom: from.AddDate(0, 0, -tuneSimWarmupDays), RequestedDays: days, WarmupCalendarDays: tuneSimWarmupDays,
		Evaluation: backtest.BasketEvaluationWindow{From: from, Until: until}}, nil
}

func loadTuneSimulationCandles(ctx context.Context, root, ticker string, window tuneSimulationWindow) ([]moex.Candle, error) {
	// Avoid even loading the next MSK date. The source's generic upper bound
	// is inclusive, whereas evaluation is a set of completed calendar days.
	cs, err := (&rawSource{root: root}).Candles(ctx, ticker, 5, window.DataFrom, window.Evaluation.Until.Add(-time.Nanosecond))
	if err != nil {
		return nil, err
	}
	complete := cs[:0]
	for _, c := range cs {
		if !c.Begin.Add(5 * time.Minute).After(window.Evaluation.Until) {
			complete = append(complete, c)
		}
	}
	return complete, nil
}
