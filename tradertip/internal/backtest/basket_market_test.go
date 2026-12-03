package backtest

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/marketstrategy"
	"tradertip/internal/moex"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
)

func marketFixture(t *testing.T) (*marketstrategy.RelativeStrength, []BasketStock, BasketParams) {
	t.Helper()
	_, _, p := sessionFixture(t)
	p.Intraday, p.MaxHoldBars = true, 2
	start := time.Date(2023, 1, 9, 10, 0, 0, 0, msk)
	var stocks []BasketStock
	for _, tk := range []string{"A", "B", "C"} {
		var fine []moex.Candle
		for i := 0; i < 100; i++ {
			close := 100. + float64(i/5)*.1
			if tk == "C" {
				close = 100
			}
			fine = append(fine, moex.Candle{Begin: start.Add(time.Duration(i) * time.Minute), Open: close,
				Close: close, High: close + .02, Low: close - .02, Volume: 10000})
		}
		stocks = append(stocks, clockStock(tk, fine))
	}
	ind, err := marketstrategy.NewRelativeStrength(marketstrategy.DefaultConfig([]string{"A", "B", "C"}))
	if err != nil {
		t.Fatal(err)
	}
	return ind, stocks, p
}

func TestBasketMarketCommonClockCacheAndPureEvaluationParity(t *testing.T) {
	ind, stocks, p := marketFixture(t)
	c := PrecomputeSignals(ind, stocks, p)
	if c.InputError != "" || c.Binding == nil {
		t.Fatal(c.InputError)
	}
	for i := range stocks[0].Candles {
		at := stocks[0].Candles[i].Begin.Add(5 * time.Minute).UTC()
		var prefixes []marketstrategy.Series
		for _, s := range stocks {
			prefixes = append(prefixes, marketstrategy.Series{Ticker: s.Ticker, IntervalMinutes: 5, Candles: s.Candles[: i+1 : i+1]})
		}
		direct, err := ind.EvaluateMarketClosed(at, prefixes)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range stocks {
			if !reflect.DeepEqual(c.Decisions[s.Ticker][i], direct[s.Ticker]) {
				t.Fatal("cached common clock differs from direct pure decision", s.Ticker, i)
			}
		}
	}
	if c.ByTk["A"][12].Sig != 1 || c.ByTk["B"][12].Sig == 1 || c.ByTk["A"][13].Sig == 1 {
		t.Fatal("missing matched event or repeated unchanged pool", c.ByTk)
	}
	stocks[0], stocks[2] = stocks[2], stocks[0]
	reordered := PrecomputeSignals(ind, stocks, p)
	if !reflect.DeepEqual(c, reordered) {
		t.Fatal("stock iteration order changes cache")
	}
}

func TestBasketMarketFutureSuffixAndExecutionPricesCannotAffectPastSignals(t *testing.T) {
	ind, stocks, p := marketFixture(t)
	original := PrecomputeSignals(ind, stocks, p)
	for i := range stocks {
		stocks[i].Candles = stocks[i].Candles[:14]
		stocks[i].ExecutionCandles = stocks[i].ExecutionCandles[:70]
	}
	short := PrecomputeSignals(ind, stocks, p)
	if short.InputError != "" {
		t.Fatal(short.InputError)
	}
	for _, s := range stocks {
		if !reflect.DeepEqual(original.Decisions[s.Ticker][:14], short.Decisions[s.Ticker]) {
			t.Fatal("future suffix changes earlier decision")
		}
	}
	for k := range stocks {
		for i := 0; i < len(stocks[k].ExecutionCandles); i += 5 {
			stocks[k].ExecutionCandles[i].Volume += 100
			stocks[k].ExecutionCandles[i+4].Volume -= 100
		}
	}
	changedTape := PrecomputeSignals(ind, stocks, p)
	if changedTape.InputError != "" || !reflect.DeepEqual(short.Decisions, changedTape.Decisions) || short.Binding.DataID == changedTape.Binding.DataID {
		t.Fatal("execution tape enters features or is not bound", changedTape.InputError)
	}
}

func TestBasketMarketMissingPeerNeverBecomesEmptyEligiblePool(t *testing.T) {
	ind, stocks, p := marketFixture(t)
	// A peer misses the initial event clock. Full session history remains
	// gapped after recovery, so it cannot manufacture a new entry event.
	stocks[1].Candles = append(stocks[1].Candles[:12:12], stocks[1].Candles[13:]...)
	c := PrecomputeSignals(ind, stocks, p)
	if c.InputError != "" {
		t.Fatal(c.InputError)
	}
	for _, rows := range c.ByTk {
		for _, d := range rows {
			if d.Sig == 1 {
				t.Fatal("stale/gapped peer created fresh purchase")
			}
		}
	}
}

type prefixProbe struct {
	calls int
}

func (*prefixProbe) ResearchDefinition() ([]byte, error) {
	return []byte(`{"schema":"prefix-probe-v1"}`), nil
}
func (p *prefixProbe) EvaluateMarketClosed(at time.Time, series []marketstrategy.Series) (map[string]sessionstrategy.Decision, error) {
	p.calls++
	out := map[string]sessionstrategy.Decision{}
	for _, s := range series {
		if len(s.Candles) != cap(s.Candles) {
			return nil, fmt.Errorf("future can be resliced")
		}
		for _, bar := range s.Candles {
			if bar.Begin.Add(time.Duration(s.IntervalMinutes) * time.Minute).After(at) {
				return nil, fmt.Errorf("future/forming bar")
			}
		}
		out[s.Ticker] = sessionstrategy.Decision{Schema: sessionstrategy.DecisionSchema, At: at,
			SessionDay: at.In(msk).Format("2006-01-02"), SourceBars: len(s.Candles), Signal: strategy.Hold, Reason: "prefix_probe"}
	}
	return out, nil
}

func TestBasketMarketPrefixesCappedAndWindowedBeforeEvaluation(t *testing.T) {
	_, stocks, p := marketFixture(t)
	p.EvalWindow = 13
	probe := &prefixProbe{}
	c := PrecomputeSignals(probe, stocks, p)
	if c.InputError != "" || probe.calls != len(stocks[0].Candles) {
		t.Fatal(c.InputError, probe.calls)
	}
	if c.Decisions["A"][19].SourceBars != 13 {
		t.Fatal("EvalWindow not applied")
	}
}

func TestBasketMarketRehashedInvalidContextRejected(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*sessionstrategy.MarketContext)
	}{
		{"future_peer", func(m *sessionstrategy.MarketContext) { m.Peers[0].At = m.At.Add(time.Minute) }},
		{"universe", func(m *sessionstrategy.MarketContext) { m.Universe[0] = "OTHER" }},
		{"wrong_selection", func(m *sessionstrategy.MarketContext) { m.Selected = []string{"B"} }},
		{"unknown_previous", func(m *sessionstrategy.MarketContext) { m.PreviousEligible = []string{"A"} }},
		{"nan_rank", func(m *sessionstrategy.MarketContext) { m.Peers[0].Normalized = math.Inf(1) }},
		{"control", func(m *sessionstrategy.MarketContext) { m.Control = "best_future" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ind, stocks, p := marketFixture(t)
			p.Signals = PrecomputeSignals(ind, stocks, p)
			tc.change(p.Signals.Decisions["A"][12].Market)
			p.Signals.Binding.DecisionID, _ = sessionDecisionID(p.Signals.Decisions)
			r := RunBasket(ind, stocks, p)
			if r.Full.InputError == "" || r.Dates != 0 || r.EntryExecution.Filled != 0 {
				t.Fatal("malformed market context reached simulation")
			}
		})
	}
}

func TestBasketMarketRequiresCacheAndPreservesRiskContracts(t *testing.T) {
	for _, mutate := range []func(*BasketParams){
		func(p *BasketParams) { p.Short = true },
		func(p *BasketParams) { p.Leverage = 2 },
		func(p *BasketParams) { p.MinExitProfit = .01 },
		func(p *BasketParams) { p.MaxHoldBars = 0 },
		func(p *BasketParams) { p.Intraday = false },
		func(p *BasketParams) { p.ReversalExitMode = ReversalConfirmNextClose },
	} {
		ind, stocks, p := marketFixture(t)
		mutate(&p)
		c := PrecomputeSignals(ind, stocks, p)
		if c.InputError == "" {
			t.Fatal("unsupported contract accepted")
		}
	}
	ind, stocks, p := marketFixture(t)
	if r := RunBasket(ind, stocks, p); r.InputAudit.FailureCodes["market_strategy_requires_bound_cache"] != 1 || r.Dates != 0 {
		t.Fatal("silent per-ticker fallback")
	}
	var missing *marketstrategy.RelativeStrength
	if c := PrecomputeSignals(missing, stocks, p); c.InputError == "" {
		t.Fatal("nil market strategy accepted")
	}
}

func TestBasketMarketNextWindowExecutionAndCashReconcile(t *testing.T) {
	ind, stocks, p := marketFixture(t)
	p.Signals = PrecomputeSignals(ind, stocks, p)
	r := RunBasket(ind, stocks, p)
	if r.Full.InputError != "" || len(r.Trades) != 1 || len(r.Positions) != 0 || r.EntryExecution.Filled == 0 {
		t.Fatal("market integration unavailable", r.Full.InputError, r.EntryExecution, len(r.Trades), r.Positions)
	}
	at := stocks[0].Candles[12].Begin.Add(5 * time.Minute)
	for _, e := range r.EntryEvents {
		if e.Reason == "filled" && (e.RequestAt.Before(at) || !e.AvailableAt.After(e.RequestAt)) {
			t.Fatal("noncausal market fill", e)
		}
	}
	if math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 || r.Accounting.PaidCommission <= 0 {
		t.Fatal("cash or two-sided fees failed", r.Accounting)
	}
	raw, _ := json.Marshal(map[string]interface{}{"Result": r, "Stocks": stocks, "Parameters": p})
	t.Log("RS1_SYNTHETIC=" + string(raw))
}
