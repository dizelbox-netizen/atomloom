package backtest

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func tickStockFixture(t *testing.T, ticker string, cs []moex.Candle, tick string) BasketStock {
	t.Helper()
	d := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: ticker, Board: "TQBR", Lot: 1, Tick: tick,
		KnownAt: cs[0].Begin.Add(-time.Hour), EffectiveFrom: cs[0].Begin, EffectiveUntil: cs[len(cs)-1].Begin.Add(time.Minute)}
	raw, _ := json.Marshal(d)
	snapshot, err := marketmeta.Declared(raw, cs[0].Begin.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	return BasketStock{Ticker: ticker, Lot: 1, IntervalMinutes: 1, Candles: cs, Metadata: []*marketmeta.Snapshot{snapshot}}
}

func tickControlCandles(at time.Time, exit float64) []moex.Candle {
	return []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(at.Add(2*time.Minute), exit, exit)}
}

type tickHoldControl struct{ short bool }

func (c tickHoldControl) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) == 1 {
		return (tickDirectionControl{c.short}).Signal(prices)
	}
	return strategy.Hold, ""
}

func TestBasketTickCashNetAndFeesByHand(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	for _, short := range []bool{false, true} {
		exit, want, fees, shares := 110., 10079.11, 1.89, 9
		if short {
			exit, want, fees, shares = 90, 10088.1, 1.9, 10
		}
		stock := tickStockFixture(t, "A", tickControlCandles(at, exit), "0.5")
		p := exitCausalParams()
		p.EntryJournal, p.Short, p.RequireMetadataCoverage = true, short, true
		p.Risk.MaxShortShare = .1
		p.Cost = execution.CostModel{CommissionPct: .001, SpreadPct: .0001}
		r := RunBasket(tickDirectionControl{short}, []BasketStock{stock}, p)
		if len(r.Trades) != 1 || math.Abs(r.Cash-want) > 1e-8 || r.Cash != r.Full.Capital || math.Abs(r.Accounting.ClosedNetPnL-(want-10000)) > 1e-8 || math.Abs(r.Accounting.PaidCommission-fees) > 1e-8 || math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 || r.Trades[0].Financials.Shares != shares {
			t.Fatalf("short=%v manual ledger differs: %+v", short, r)
		}
		if r.PriceExecution.FilledOrders != 2 || r.PriceExecution.DeclaredTickFilledOrders != 2 || r.PriceExecution.LegacyUnverifiedOrders != 0 || r.PriceExecution.EconomicsValidated || r.InputAudit.EconomicsValidated {
			t.Fatal(r.PriceExecution)
		}
		if math.Abs(r.PriceExecution.RecordedTurnover-r.Accounting.Turnover) > 1e-8 ||
			math.Abs(r.PriceExecution.PriceAdjustment-float64(shares)) > 1e-8 {
			t.Fatal("fill price adjustments differ from the manual check", r.PriceExecution)
		}
		for _, e := range r.EntryEvents {
			if e.Reason == "filled" && (e.PriceEvidence == nil || e.PriceEvidence.MetadataID != stock.Metadata[0].Info().ID || e.PriceEvidence.Tick != "0.5" || e.PriceEvidence.Model != basketDeclaredPriceModel) {
				t.Fatal(e)
			}
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBasketTickEntryRechecksRoundedPriceAndLot(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	stock := tickStockFixture(t, "A", tickControlCandles(at, 100)[:2], "0.5")
	stock.Lot = 10
	d := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: "0.5", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.Add(time.Hour)}
	raw, _ := json.Marshal(d)
	snapshot, err := marketmeta.Declared(raw, at.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	stock.Metadata = []*marketmeta.Snapshot{snapshot}
	p := entryCausalParams()
	p.EntryJournal = true
	p.Risk.MaxPosShare = .2
	p.Cost.SpreadPct = .0001
	r := RunBasket(entryOnceCausal{}, []BasketStock{stock}, p)
	if len(r.Positions) != 1 || r.Positions[0].Shares != 10 || r.Positions[0].EntryPrice != 100.5 || r.EntryEvents[0].RequestedShares != 20 || r.Cash != 8995 {
		t.Fatalf("rounded fill bypassed size/lot check: %+v", r)
	}
}

func TestBasketTickExecutionUsesOwnPeriodAndIgnoresFutureRule(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := tickControlCandles(at, 110)
	stock := tickStockFixture(t, "A", cs, "0.5")
	first := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
		d.KnownAt = at.Add(-time.Hour)
		d.EffectiveFrom = at
		d.EffectiveUntil = at.Add(time.Minute)
		d.Tick = "0.01"
	})
	second := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
		d.KnownAt = at.Add(-time.Hour)
		d.EffectiveFrom = at.Add(time.Minute)
		d.EffectiveUntil = at.Add(time.Hour)
		d.Tick = "0.5"
	})
	future := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
		d.KnownAt = at.Add(time.Hour)
		d.EffectiveFrom = at
		d.EffectiveUntil = at.Add(time.Hour)
		d.Tick = "0.1"
	})
	stock.Metadata = []*marketmeta.Snapshot{future, second, first}
	p := exitCausalParams()
	p.EntryJournal = true
	p.Cost.SpreadPct = .0001
	r := RunBasket(tickDirectionControl{}, []BasketStock{stock}, p)
	if r.Full.InputError != "" || len(r.EntryEvents) != 1 || r.EntryEvents[0].Price != 100.5 || r.EntryEvents[0].PriceEvidence.MetadataID != second.Info().ID || exitFilled(r)[0].PriceEvidence.MetadataID != second.Info().ID {
		t.Fatalf("signal/future tick substituted for execution period: %+v", r)
	}
}

func TestBasketTickEntryDoesNotUseFutureClose(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	var results []*BasketResult
	for _, close := range []float64{100, 200} {
		cs := tickControlCandles(at, 110)[:2]
		cs[1] = entryCausalCandle(cs[1].Begin, 100, close)
		stock := tickStockFixture(t, "A", cs, "0.5")
		p := exitCausalParams()
		p.EntryJournal = true
		p.Cost.SpreadPct = .0001
		results = append(results, RunBasket(entryOnceCausal{}, []BasketStock{stock}, p))
	}
	if results[0].Cash != results[1].Cash || !reflect.DeepEqual(results[0].EntryEvents, results[1].EntryEvents) {
		t.Fatal("future close changed tick entry")
	}
}

func TestBasketTickPartialExitsAndFullLifecycleReconcile(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 140), entryCausalCandle(at.Add(2*time.Minute), 110, 105), entryCausalCandle(at.Add(3*time.Minute), 80, 80)}
	stock := tickStockFixture(t, "A", cs, "0.5")
	p := entryCausalParams()
	p.EntryJournal = true
	p.MinStopPct = .05
	p.TakeProfit = true
	p.ScaleOut = true
	p.ScaleFirst = .5
	p.ManageWinners = true
	p.Cost = execution.CostModel{CommissionPct: .001, SpreadPct: .0001}
	r := RunBasket(entryOnceCausal{}, []BasketStock{stock}, p)
	fills := exitFilled(r)
	// Nine at 100.5, four out at 109.5, five out at 79.5.
	// Gross -69; fees .9045 + .438 + .3975 = 1.74; net -70.74.
	if len(fills) != 2 || fills[0].Shares != 4 || fills[0].Price != 109.5 || fills[1].Shares != 5 || fills[1].Price != 79.5 || math.Abs(r.Cash-9929.26) > 1e-8 || math.Abs(r.Accounting.PaidCommission-1.74) > 1e-8 || math.Abs(r.Accounting.ClosedNetPnL+70.74) > 1e-8 || math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 || r.PriceExecution.DeclaredTickFilledOrders != 3 {
		t.Fatalf("partial rounded ledger differs: %+v fills=%+v", r, fills)
	}
}

func TestBasketTickStandingGapScheduledAndAmbiguousPaths(t *testing.T) {
	for _, short := range []bool{false, true} {
		for _, kind := range []string{"gap", "stop", "take", "scheduled"} {
			at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
			if kind == "scheduled" {
				at = time.Date(2026, 1, 12, 22, 9, 0, 0, msk)
			}
			cs := tickControlCandles(at, 110)
			want, reason := 90., "standing_intrabar_stop"
			cs[2] = moex.Candle{Begin: cs[2].Begin, Open: 100, High: 130, Low: 70, Close: 110, Volume: 100000}
			if kind == "gap" {
				cs[2].Open = 80
				want, reason = 79.5, "standing_gap_stop"
			}
			if kind == "take" {
				cs[2].Open, cs[2].Low, cs[2].Close = 110, 110, 120
				want, reason = 120.5, "standing_intrabar_take"
			}
			if kind == "scheduled" {
				cs[2].Begin = at.Add(31 * time.Minute)
				cs[2].Open = 80
				want, reason = 79.5, "scheduled_intraday_open_exit"
			}
			if short {
				cs[2].Close = 90
				want = 109.5
				if kind == "gap" {
					cs[2].Open = 120
					want = 120.5
				}
				if kind == "take" {
					cs[2].Open, cs[2].High, cs[2].Low, cs[2].Close = 90, 90, 70, 80
					want = 80
				}
				if kind == "scheduled" {
					want = 80.5
				}
			}
			stock := tickStockFixture(t, "A", cs, "0.5")
			p := entryCausalParams()
			p.MinStopPct = .1
			p.EntryJournal = true
			p.Short = short
			p.Risk.MaxShortShare = .1
			p.IntraBarStopTake = kind != "scheduled"
			p.TakeProfit = true // explicitly exercise the standing-target policy
			p.Intraday = kind == "scheduled"
			p.Cost.SpreadPct = .0001
			r := RunBasket(tickHoldControl{short: short}, []BasketStock{stock}, p)
			fills := exitFilled(r)
			if len(fills) != 1 || fills[0].Price != want || fills[0].Reason != reason || fills[0].PriceEvidence == nil || fills[0].PriceEvidence.Tick != "0.5" {
				t.Fatalf("short=%v path=%s want=%g reason=%s fills=%+v input=%s", short, kind, want, reason, fills, r.Full.InputError)
			}
		}
	}
}

func TestBasketTickFailedExitRetainsPendingPosition(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	stock := tickStockFixture(t, "A", tickControlCandles(at, .5), "0.5")
	p := exitCausalParams()
	p.EntryJournal = true
	p.Cost.SpreadPct = .99
	r := RunBasket(tickDirectionControl{}, []BasketStock{stock}, p)
	if len(exitFilled(r)) != 0 || len(r.Positions) != 1 || len(r.ExitExecution.Pending) != 1 || r.PriceExecution.FailedPrices["nonpositive_tick_price"] != 1 || r.Accounting.Completed != 0 || len(r.Trades) != 0 {
		t.Fatalf("failed sell lost pending exposure: %+v", r)
	}
	deferred := 0
	for _, e := range r.ExitEvents {
		if e.Status == "deferred" && e.PriceEvidence != nil && e.PriceEvidence.FailureCode == "nonpositive_tick_price" {
			deferred++
		}
	}
	if deferred != 1 {
		t.Fatal("missing explicit failed exit observation", r.ExitEvents)
	}
}

func TestBasketTickUnrepresentableEntryIsRejectedWithoutFallback(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	stock := tickStockFixture(t, "A", tickControlCandles(at, 100)[:2], "0.000000000000000001")
	p := entryCausalParams()
	p.EntryJournal = true
	p.Cost.SlippagePct = 1e-18
	r := RunBasket(entryOnceCausal{}, []BasketStock{stock}, p)
	if r.Full.InputError != "" || r.EntryExecution.Filled != 0 || r.EntryExecution.Rejected["unrepresentable_tick_price"] != 1 || r.PriceExecution.FailedPrices["unrepresentable_tick_price"] != 1 || r.Cash != 10000 || len(r.Positions) != 0 {
		t.Fatal(r)
	}
}

func TestBasketTickLegacyPricesRemainExplicitlyUnverified(t *testing.T) {
	p := entryCausalParams()
	p.Cost.SpreadPct = .0001
	r := entryRunAt(100, 100, 1, p)
	if len(r.Positions) != 1 || r.Positions[0].EntryPrice != 100.01 || r.PriceExecution.LegacyUnverifiedOrders != 1 || r.PriceExecution.DeclaredTickFilledOrders != 0 || r.PriceExecution.EconomicsValidated {
		t.Fatal(r)
	}
}

func TestBasketTickPriceFailuresNeverExtrapolateMetadata(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	stock := tickStockFixture(t, "A", tickControlCandles(at, 110), "0.5")
	m := newBasketPrices([]BasketStock{stock}, entryCausalParams())
	for _, when := range []time.Time{{}, at.Add(-time.Minute), at.Add(time.Hour)} {
		if _, why := m.at("A", when, 100, true); why == "" {
			t.Fatal("metadata extrapolated", when)
		}
	}
	if _, why := m.at("B", at, 100, true); why != "execution_instrument_missing" {
		t.Fatal(why)
	}
	if e, why := m.at("A", at, math.Inf(1), true); why != "invalid_execution_price" || e.ReferencePrice != nil {
		t.Fatal(e, why)
	}
}

func TestBasketTickInstrumentEvidenceCannotCrossTickers(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	a := tickStockFixture(t, "A", tickControlCandles(at, 100)[:2], "0.5")
	b := tickStockFixture(t, "B", tickControlCandles(at, 100)[:2], "1")
	p := entryCausalParams()
	p.EntryJournal = true
	p.Cost.SpreadPct = .0001
	r := RunBasket(entryOnceCausal{}, []BasketStock{a, b}, p)
	if len(r.EntryEvents) != 2 || r.PriceExecution.DeclaredTickFilledOrders != 2 {
		t.Fatal(r)
	}
	for _, e := range r.EntryEvents {
		expected := a.Metadata[0].Info().ID
		want := 100.5
		if e.Ticker == "B" {
			expected = b.Metadata[0].Info().ID
			want = 101
		}
		if e.PriceEvidence == nil || e.PriceEvidence.MetadataID != expected || e.Price != want {
			t.Fatal(e)
		}
	}
}
