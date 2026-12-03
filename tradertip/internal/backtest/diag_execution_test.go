package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func TestDiagnosisUsesNextOpenAndKeepsIntradayTargetsBeforeExit(t *testing.T) {
	at := time.Date(2026, 7, 22, 12, 56, 0, 0, msk)
	candles := []moex.Candle{
		entryCausalCandle(at, 100, 100),
		entryCausalCandle(at.Add(time.Minute), 100, 100),
		entryCausalCandle(at.Add(2*time.Minute), 103, 104),
		entryCausalCandle(at.Add(3*time.Minute), 104, 104),
		entryCausalCandle(at.Add(4*time.Minute), 104, 104),
		entryCausalCandle(at.AddDate(0, 0, 1), 160, 160),
	}
	stock := tickStockFixture(t, "A", candles, "0.5")
	stock.AI = []float64{-1, .8, -1, .8, .8, .8}
	p := entryCausalParams()
	p.AIScoreMin, p.Intraday, p.IntradayExitMin = .6, true, (22*60+45)-13*60
	p.RequireMetadataCoverage = true
	p.Cost = execution.CostModel{CommissionPct: .001, SpreadPct: .0001}
	ind := strategy.NewSet(strategy.SetConfig{})
	rep, points := DiagnoseFull(ind, []BasketStock{stock}, p, 1)
	if rep.InputError != "" || len(points) != 1 {
		t.Fatalf("expected just the first target before the deadline: %+v, %+v", rep, points)
	}
	if rep.Candidates != 4 || rep.Signals != 1 || rep.LabelIssues["target_after_intraday_exit"] != 1 ||
		rep.LabelIssues["entry_bar_unavailable"] != 1 || rep.LabelIssues["target_unavailable"] != 1 {
		t.Fatalf("candidate and target coverage differ: %+v", rep)
	}
	// Next open 103 rounds up to 103.50. Target close 104 rounds down to
	// 103.50. Commission is then charged on both executed prices.
	want := (103.5*.999/(103.5*1.001) - 1) * 100
	if got := points[0]; math.Abs(got.Fwd-want) > 1e-10 || got.Min != 12*60+58 ||
		!got.SignalAt.Equal(at.Add(2*time.Minute)) || !got.LabelAt.Equal(at.Add(3*time.Minute)) {
		t.Fatalf("wrong causal clock or net price calculation: %+v, want %.9f%%", got, want)
	}
}

func TestDiagnosisHonorsCalendarExitMargin(t *testing.T) {
	at := time.Date(2026, 7, 22, 10, 0, 0, 0, msk)
	var candles []moex.Candle
	for minute := 0; minute < 8; minute++ {
		candles = append(candles, entryCausalCandle(at.Add(time.Duration(minute)*time.Minute), 100, 100))
	}
	stock := BasketStock{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: candles,
		AI: []float64{-1, -1, -1, .8, .8, -1, -1, -1}}
	p := calendarParams(calendarFixture(t, calendarRecord(at, at.Add(10*time.Minute))))
	p.AIScoreMin = .6
	rep, points := DiagnoseFull(strategy.NewSet(strategy.SetConfig{}), []BasketStock{stock}, p, 1)
	if rep.InputError != "" || rep.Candidates != 2 || len(points) != 1 ||
		rep.LabelIssues["target_outside_continuous_phase"] != 1 || !points[0].LabelAt.Equal(at.Add(5*time.Minute)) {
		t.Fatalf("terminal calendar margin was ignored: %+v, %+v", rep, points)
	}
}
