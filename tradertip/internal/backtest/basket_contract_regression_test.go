package backtest

import (
	"math"
	"testing"
	"time"
	"tradertip/internal/strategy"
)

type contractDrawdownControl struct{}

func (contractDrawdownControl) Signal(p []float64) (strategy.Signal, string) {
	if len(p) == 1 || len(p) == 4 {
		return strategy.Buy, "control"
	}
	if len(p) == 3 {
		return strategy.Sell, "control"
	}
	return strategy.Hold, ""
}

func contractDrawdownRun(t *testing.T, rollover, recover bool) *BasketResult {
	t.Helper()
	cs := liquidityRegressionTape()
	cs = append(cs, entryCausalCandle(cs[3].Begin.Add(time.Minute), 80, 80))
	cs[2] = entryCausalCandle(cs[2].Begin, 100, 80)
	cs[3] = entryCausalCandle(cs[3].Begin, 80, 80)
	if rollover {
		cs[3].Begin = cs[3].Begin.AddDate(0, 0, 1)
		cs[4].Begin = cs[4].Begin.AddDate(0, 0, 1)
	}
	if recover {
		cs[3] = entryCausalCandle(cs[3].Begin, 120, 120)
		cs[4] = entryCausalCandle(cs[4].Begin, 120, 120)
	}
	p := exitCausalParams()
	p.EntryJournal = true
	p.Risk.PerTradeRisk = .5
	p.Risk.MaxPosShare = .5
	p.Risk.MaxDailyLoss = 0
	p.Risk.MaxDrawdown = .05
	r := RunBasket(contractDrawdownControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if r.Full.InputError != "" {
		t.Fatal(r.Full.InputError)
	}
	return r
}

func TestBasketContractRegressionDrawdownStopsNewEntries(t *testing.T) {
	r := contractDrawdownRun(t, false, false)
	if r.EntryExecution.Filled != 1 || len(r.Positions) != 0 {
		t.Fatalf("declared drawdown did not halt new risk: entries=%d positions=%+v", r.EntryExecution.Filled, r.Positions)
	}
}
func TestBasketContractRegressionDrawdownSurvivesRollover(t *testing.T) {
	r := contractDrawdownRun(t, true, false)
	if r.EntryExecution.Filled != 1 || len(r.Positions) != 0 {
		t.Fatalf("day rollover cleared peak drawdown halt: entries=%d", r.EntryExecution.Filled)
	}
}
func TestBasketContractRegressionRecoveryCannotClearDrawdownHalt(t *testing.T) {
	r := contractDrawdownRun(t, false, true)
	if r.EntryExecution.Filled != 1 || len(r.Positions) != 0 {
		t.Fatalf("price recovery cleared peak drawdown halt: entries=%d", r.EntryExecution.Filled)
	}
}
func TestBasketContractRegressionInvalidDrawdownRejected(t *testing.T) {
	p := exitCausalParams()
	p.Risk.MaxDrawdown = math.NaN()
	r := RunBasket(contractDrawdownControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: liquidityRegressionTape()}}, p)
	if r.Full.InputError == "" || r.Dates != 0 {
		t.Fatal("invalid peak drawdown reached simulation")
	}
}
