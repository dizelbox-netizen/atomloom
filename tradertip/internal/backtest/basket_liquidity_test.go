package backtest

import (
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func liquidityRun(t *testing.T, ind interface{}, cs []moex.Candle, p BasketParams) *BasketResult {
	t.Helper()
	r := RunBasket(ind, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if r.Full.InputError != "" {
		t.Fatal(r.Full.InputError)
	}
	if r.LiquidityExecution.CapacityCertified || r.LiquidityExecution.EconomicsValidated {
		t.Fatal("synthetic volume granted authority")
	}
	if math.Abs(r.Accounting.ReconciliationResidual) > 1e-7 {
		t.Fatalf("accounting: %+v", r.Accounting)
	}
	return r
}

func TestBasketLiquidityDecimalCapacityAndLots(t *testing.T) {
	limit := newBasketVolumeLimit(.1, 1)
	for _, tc := range []struct {
		v         float64
		lot, want int
	}{{30, 1, 3}, {100, 10, 10}, {99, 10, 0}, {0, 1, 0}, {-1, 1, 0}, {1.5, 1, 0}, {100, 0, 0}} {
		if got := limit.shares(tc.v, tc.lot); got != tc.want {
			t.Fatalf("%+v: %d", tc, got)
		}
	}
}

func TestBasketLiquidityCapacityAtIntegerAndDecimalBoundaries(t *testing.T) {
	const maxVolume = 1 << 53
	for _, tc := range []struct {
		name                        string
		participation, availability float64
		volume                      float64
		lot, want                   int
	}{
		{"exact decimal lot", .1, .3, 100, 3, 3},
		{"below decimal lot", .1, .3, 99, 3, 0},
		{"product exceeds 64 bits", .9999999999999999, 1, maxVolume, 1, maxVolume - 1},
		{"wide fraction near a lot boundary", .9999999999999999, .9999999999999998, maxVolume, 2, maxVolume - 4},
		{"subnormal fraction", math.SmallestNonzeroFloat64, 1, maxVolume, 1, 0},
		{"large lot", 1, 1, maxVolume, maxVolume + 1, 0},
		{"volume beyond exact range", 1, 1, maxVolume + 2, 1, 0},
		{"non-finite volume", 1, 1, math.NaN(), 1, 0},
		{"invalid fraction", math.Inf(1), 1, 100, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limit := newBasketVolumeLimit(tc.participation, tc.availability)
			if got := limit.shares(tc.volume, tc.lot); got != tc.want {
				t.Fatalf("capacity = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestBasketLiquidityInvalidDeclarationsFailBeforeTrading(t *testing.T) {
	changes := []func(*BasketParams, *BasketStock){
		func(p *BasketParams, s *BasketStock) { p.Liquidity.Participation = 0 },
		func(p *BasketParams, s *BasketStock) { p.Liquidity.Availability = 1.1 },
		func(p *BasketParams, s *BasketStock) { p.Liquidity.Participation = math.NaN() },
		func(p *BasketParams, s *BasketStock) { p.Liquidity.EntryPriceBoundPct = -.1 },
		func(p *BasketParams, s *BasketStock) { p.Liquidity.ExtraSignalDelayBars = -1 },
		func(p *BasketParams, s *BasketStock) { p.Initial = 0 },
		func(p *BasketParams, s *BasketStock) { p.Risk.MaxDailyLoss = 0 },
		func(p *BasketParams, s *BasketStock) { p.Risk.PerTradeRisk = 0 },
		func(p *BasketParams, s *BasketStock) { s.IntervalMinutes = 0 },
		func(p *BasketParams, s *BasketStock) { s.Candles[0].Volume = 1<<53 + 1 },
		func(p *BasketParams, s *BasketStock) { p.Short = true; p.Risk.MaxShortShare = 0 },
	}
	for i, change := range changes {
		p := liquidityRegressionParams(t, 0)
		s := BasketStock{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: liquidityRegressionTape()}
		change(&p, &s)
		r := RunBasket(entryOnceCausal{}, []BasketStock{s}, p)
		if r.Full.InputError == "" || r.Dates != 0 || len(r.Positions) != 0 || r.LiquidityExecution.RequestedOrders != 0 {
			t.Fatalf("invalid declaration %d reached execution: %+v", i, r)
		}
	}
}

func TestBasketLiquidityHandPartialIOCAndObservationTime(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[1].Volume = 30
	r := liquidityRun(t, entryOnceCausal{}, cs[:2], liquidityRegressionParams(t, 0))
	a := r.LiquidityExecution
	if len(r.Positions) != 1 || r.Positions[0].Shares != 3 || r.Cash != 9700 || r.Full.Capital != 10000 || a.PartialEntries != 1 {
		t.Fatalf("manual IOC: %+v %+v", r.Positions, a)
	}
	if len(a.Requests) != 1 || a.Requests[0].Submitted != 9 || a.Requests[0].CashReserved != 909 || a.Attempts[0].Cancelled != 6 {
		t.Fatalf("manual submission/remainder: %+v", a)
	}
	e := r.EntryEvents[0]
	if !e.RequestAt.Equal(cs[1].Begin) || !e.AvailableAt.Equal(cs[1].Begin.Add(time.Minute)) || !a.Attempts[0].AvailableAt.Equal(e.AvailableAt) {
		t.Fatalf("early result: %+v", e)
	}
}

func TestBasketLiquidityHandPartialExitFeesAndPersistentRemainder(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[1].Volume = 30
	cs[2] = entryCausalCandle(cs[2].Begin, 110, 110)
	cs[2].Volume = 20
	cs[3] = entryCausalCandle(cs[3].Begin, 90, 90)
	cs[3].Volume = 10
	p := liquidityRegressionParams(t, 0)
	p.Cost = execution.CostModel{CommissionPct: .001}
	r := liquidityRun(t, exitCausalControl{}, cs, p)
	if len(r.Positions) != 0 || len(r.Trades) != 1 || math.Abs(r.Cash-10009.39) > 1e-8 || math.Abs(r.Trades[0].Financials.NetPnL-9.39) > 1e-8 || math.Abs(r.Trades[0].Financials.Commission-.61) > 1e-8 {
		t.Fatalf("hand partial net/fees: cash=%v trades=%+v", r.Cash, r.Trades)
	}
	fills := exitFilled(r)
	if len(fills) != 2 || fills[0].Shares != 2 || fills[0].Remaining != 1 || fills[1].Shares != 1 || len(r.ExitExecution.Pending) != 0 || r.LiquidityExecution.PartialExits != 1 {
		t.Fatalf("partial remainder: %+v %+v", fills, r.ExitExecution)
	}
}

func TestBasketLiquidityTerminalPartialExitRetainsMarkAndIntent(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[1].Volume = 30
	cs[2] = entryCausalCandle(cs[2].Begin, 110, 110)
	cs[2].Volume = 20
	p := liquidityRegressionParams(t, 0)
	p.Cost = execution.CostModel{CommissionPct: .001}
	r := liquidityRun(t, exitCausalControl{}, cs[:3], p)
	if len(r.Trades) != 0 || len(r.Positions) != 1 || r.Positions[0].Shares != 1 || len(r.ExitExecution.Pending) != 1 || r.ExitExecution.Pending[0].Target != 0 || math.Abs(r.Full.Capital-10029.48) > 1e-8 {
		t.Fatalf("terminal partial forced liquidation: %+v", r)
	}
}

func TestBasketLiquidityFutureVolumeCannotChangeOpenSubmission(t *testing.T) {
	var requests [][]BasketLiquidityRequest
	for _, v := range []int{20, 1000} {
		cs := liquidityRegressionTape()
		cs[1].Volume = v
		r := liquidityRun(t, entryOnceCausal{}, cs[:2], liquidityRegressionParams(t, 0))
		requests = append(requests, r.LiquidityExecution.Requests)
	}
	if !reflect.DeepEqual(requests[0], requests[1]) {
		t.Fatalf("future volume resized request: %+v", requests)
	}
}

func TestBasketLiquidityFutureRangeCannotResizeBoundOrBracket(t *testing.T) {
	var requests [][]BasketLiquidityRequest
	for _, high := range []float64{100, 104} {
		cs := liquidityRegressionTape()
		cs[1].High = high
		r := liquidityRun(t, entryOnceCausal{}, cs[:2], liquidityRegressionParams(t, 0))
		requests = append(requests, r.LiquidityExecution.Requests)
		if high == 104 && (len(r.Positions) != 0 || r.LiquidityExecution.Attempts[0].Cancelled != 9 || r.LiquidityExecution.Attempts[0].Reason != "entry_price_bound_not_met") {
			t.Fatalf("future price caused retrospective resizing: %+v", r.LiquidityExecution)
		}
	}
	if !reflect.DeepEqual(requests[0], requests[1]) {
		t.Fatalf("future range changed predeclared risk: %+v", requests)
	}
}

func TestBasketLiquidityEntryAndStopShareCapacityAndLatchRecovery(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[1].Low = 40
	cs[1].Volume = 110
	p := liquidityRegressionParams(t, 0)
	p.IntraBarStopTake = true
	r := liquidityRun(t, entryOnceCausal{}, cs[:3], p)
	a := r.LiquidityExecution.Attempts
	if len(a) != 3 || a[0].Filled != 9 || a[1].Filled != 2 || a[1].UsedBefore != 9 || a[1].Remaining != 7 || a[2].Filled != 7 || len(r.Positions) != 0 || r.Full.Capital != 9880 {
		t.Fatalf("shared capacity/stop recovery: capital=%v attempts=%+v", r.Full.Capital, a)
	}
	if r.LiquidityExecution.Requests[1].ParentRequestID != r.LiquidityExecution.Requests[0].ID {
		t.Fatal("attached stop lost predeclared parent")
	}
}

func TestBasketLiquidityNoPriorClosedCapacityAcrossGap(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[1].Begin = cs[0].Begin.Add(2 * time.Minute)
	r := liquidityRun(t, entryOnceCausal{}, cs[:2], liquidityRegressionParams(t, 0))
	if len(r.Positions) != 0 || r.LiquidityExecution.RequestedOrders != 0 || r.EntryExecution.Rejected["liquidity_prior_capacity_or_reserved_risk"] != 1 {
		t.Fatalf("gap invented opening capacity: %+v", r)
	}
}

type liquidityDelayedControl struct{}

func (liquidityDelayedControl) Signal(p []float64) (strategy.Signal, string) {
	if len(p) == 1 {
		return strategy.Buy, "control"
	}
	if len(p) == 3 {
		return strategy.Sell, "control"
	}
	return strategy.Hold, ""
}

func TestBasketLiquidityExtraDelayOnEntryAndCloseObservedExit(t *testing.T) {
	cs := liquidityRegressionTape()
	cs = append(cs, entryCausalCandle(cs[3].Begin.Add(time.Minute), 100, 100))
	r := liquidityRun(t, liquidityDelayedControl{}, cs, liquidityRegressionParams(t, 1))
	if len(r.Trades) != 1 || r.Trades[0].EntryTime != 2 || r.Trades[0].ExitTime != 4 {
		t.Fatalf("delayed decisions: %+v", r.Trades)
	}
	if !exitFilled(r)[0].AvailableAt.Equal(cs[4].Begin.Add(time.Minute)) {
		t.Fatal("exit observed before source close")
	}
}

func TestBasketLiquidityReservationsAcrossConcurrentTickers(t *testing.T) {
	p := liquidityRegressionParams(t, 0)
	p.Initial = 1000
	p.Risk.MaxPosShare = .5
	p.Risk.PerTradeRisk = .5
	var baseline []BasketLiquidityRequest
	for _, avol := range []int{100000, 0} {
		a, b := liquidityRegressionTape()[:2], liquidityRegressionTape()[:2]
		a[1].Volume = avol
		r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: a}, {Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: b}}, p)
		if r.Full.InputError != "" {
			t.Fatal(r.Full.InputError)
		}
		if r.LiquidityExecution.MaximumReservedCash != 808 || len(r.LiquidityExecution.Requests) != 2 || r.LiquidityExecution.Requests[1].Submitted != 4 {
			t.Fatalf("reserve overspend or retrospective allocation: %+v", r.LiquidityExecution)
		}
		if baseline == nil {
			baseline = r.LiquidityExecution.Requests
		} else if !reflect.DeepEqual(baseline, r.LiquidityExecution.Requests) {
			t.Fatal("future fill failure enlarged other submission")
		}
	}
}

type liquidityFundingControl struct{}

func (liquidityFundingControl) Signal(p []float64) (strategy.Signal, string) {
	if p[0] == 100 {
		if len(p) == 1 {
			return strategy.Buy, "A"
		}
		if len(p) == 2 {
			return strategy.Sell, "A"
		}
	} else if p[0] == 1 && len(p) == 2 {
		return strategy.Buy, "B"
	}
	return strategy.Hold, ""
}

func liquidityFundingRun(t *testing.T, loss bool) *BasketResult {
	t.Helper()
	p := liquidityRegressionParams(t, 0)
	p.Initial = 1000
	p.Risk.MaxPosShare = .8
	p.Risk.PerTradeRisk = .5
	a, b := liquidityRegressionTape()[:3], liquidityRegressionTape()[:3]
	for i := range b {
		b[i] = entryCausalCandle(b[i].Begin, 1, 1)
	}
	a[2] = entryCausalCandle(a[2].Begin, 1100, 1100)
	if loss {
		p.Risk.MaxDailyLoss = .01
		a[2] = entryCausalCandle(a[2].Begin, 100, 1)
	}
	b[2] = entryCausalCandle(b[2].Begin, 100, 100)
	r := RunBasket(liquidityFundingControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: a}, {Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: b}}, p)
	if r.Full.InputError != "" {
		t.Fatal(r.Full.InputError)
	}
	return r
}

func TestBasketLiquidityDoesNotSpendFutureExitProceeds(t *testing.T) {
	r := liquidityFundingRun(t, false)
	if len(r.Positions) != 1 || r.Positions[0].Ticker != "B" || r.Positions[0].Shares != 2 {
		t.Fatalf("same-window future proceeds funded request: %+v", r.Positions)
	}
}

func TestBasketLiquidityFutureLossDoesNotRetroactivelyCancelAcceptedRequest(t *testing.T) {
	r := liquidityFundingRun(t, true)
	if len(r.Positions) != 1 || r.Positions[0].Ticker != "B" || r.Positions[0].Shares != 2 || !r.ExitExecution.DailyHaltedAtDataEnd {
		t.Fatalf("future halt retroactively cancelled request: %+v", r)
	}
}

func TestBasketLiquidityExistingShortPartialAccounting(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[1].Volume = 30
	cs[2] = entryCausalCandle(cs[2].Begin, 90, 90)
	cs[2].Volume = 20
	cs[3] = entryCausalCandle(cs[3].Begin, 110, 110)
	cs[3].Volume = 10
	p := liquidityRegressionParams(t, 0)
	p.Short = true
	p.Risk.MaxShortShare = .1
	p.Cost = execution.CostModel{CommissionPct: .001}
	r := liquidityRun(t, tickDirectionControl{short: true}, cs, p)
	if len(r.Trades) != 1 || len(r.Positions) != 0 || math.Abs(r.Full.Capital-10009.41) > 1e-8 || math.Abs(r.Trades[0].Financials.Commission-.59) > 1e-8 {
		t.Fatalf("existing short partial fees: capital=%v trades=%+v", r.Full.Capital, r.Trades)
	}
}

func TestBasketLiquidityTargetTouchDoesNotGuaranteeFill(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[2].High = 120
	p := liquidityRegressionParams(t, 0)
	p.MinStopPct = .05
	p.IntraBarStopTake = true
	r := liquidityRun(t, entryOnceCausal{}, cs, p)
	if len(r.Trades) != 0 || len(exitFilled(r)) != 0 || len(r.Positions) != 1 {
		t.Fatalf("unconfirmed target touch filled: %+v", r)
	}
}

func TestBasketLiquidityDeclaredTickAndLotOnActualWindowFills(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[0].Volume = 200
	cs[1].Volume = 100
	cs[2] = entryCausalCandle(cs[2].Begin, 110, 110)
	cs[2].Volume = 100
	p := liquidityRegressionParams(t, 0)
	p.Risk.MaxPosShare = .5
	p.Cost = execution.CostModel{SpreadPct: .0001}
	p.RequireMetadataCoverage = true
	m := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
		d.Lot = 10
		d.Tick = "0.5"
		d.KnownAt = cs[0].Begin.Add(-time.Hour)
		d.EffectiveFrom = cs[0].Begin
		d.EffectiveUntil = cs[0].Begin.Add(time.Hour)
	})
	r := RunBasket(exitCausalControl{}, []BasketStock{{Ticker: "A", Lot: 10, IntervalMinutes: 1, Candles: cs[:3], Metadata: []*marketmeta.Snapshot{m}}}, p)
	if r.Full.InputError != "" || len(r.Trades) != 1 || r.EntryEvents[0].Shares != 10 || r.EntryEvents[0].Price != 100.5 || exitFilled(r)[0].Price != 109.5 || r.Full.Capital != 10090 || r.PriceExecution.DeclaredTickFilledOrders != 2 {
		t.Fatalf("declared lot/tick changed in actual window: %+v", r)
	}
}

func TestBasketLiquidityObservedStopUpgradesAnExhaustedPartialReduction(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[2].Begin = cs[1].Begin.AddDate(0, 0, 1)
	cs[3].Begin = cs[2].Begin.Add(time.Minute)
	cs[2].Low = 40
	cs[2].Volume = 30
	p := liquidityRegressionParams(t, 0)
	p.IntraBarStopTake = true
	p.Rebalance = true
	p.TrimThresh = .5
	partial := liquidityRun(t, entryOnceCausal{}, cs[:3], p)
	if len(partial.Positions) != 1 || partial.Positions[0].Shares != 6 || len(partial.ExitExecution.Pending) != 1 || partial.ExitExecution.Pending[0].Target != 0 {
		t.Fatalf("observed stop left a weaker partial target: %+v %+v", partial.Positions, partial.ExitExecution.Pending)
	}
	complete := liquidityRun(t, entryOnceCausal{}, cs, p)
	if len(complete.Positions) != 0 || complete.Full.Capital != 9820 {
		t.Fatalf("stop remainder vanished on recovery: %+v", complete)
	}
}

type liquidityMutatingControl struct{ cfg *BasketLiquidity }

func (c liquidityMutatingControl) Signal(prices []float64) (strategy.Signal, string) {
	c.cfg.Participation = .9
	if len(prices) == 1 {
		return strategy.Buy, "mutation control"
	}
	return strategy.Hold, ""
}

func TestBasketLiquidityAssumptionsAreFrozenBeforeStrategyCallback(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[1].Volume = 30
	p := liquidityRegressionParams(t, 0)
	r := liquidityRun(t, liquidityMutatingControl{p.Liquidity}, cs[:2], p)
	if len(r.Positions) != 1 || r.Positions[0].Shares != 3 || r.LiquidityExecution.Assumptions.Participation != .1 {
		t.Fatalf("strategy mutated executing liquidity config: %+v", r.LiquidityExecution)
	}
}
