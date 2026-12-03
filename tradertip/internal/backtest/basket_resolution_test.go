package backtest

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

func resolutionFixture(t *testing.T, submitted int, bound float64, change func(*BasketParams)) (BasketResolutionOrigin, *BasketResult, []BasketStock, []BasketStock, BasketParams) {
	t.Helper()
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, resolutionMSK)
	minute := []moex.Candle{
		{Begin: at, Open: 100, High: 101, Low: 99, Close: 100, Volume: 100},
		{Begin: at.Add(time.Minute), Open: 100, High: 102, Low: 100, Close: 101, Volume: 200},
		{Begin: at.Add(2 * time.Minute), Open: 101, High: 104, Low: 100, Close: 103, Volume: 300},
		{Begin: at.Add(3 * time.Minute), Open: 103, High: 106, Low: 102, Close: 104, Volume: 200},
		{Begin: at.Add(4 * time.Minute), Open: 104, High: 105, Low: 103, Close: 105, Volume: 200},
	}
	m := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
		d.Lot = 10
		d.KnownAt = at.Add(-time.Hour)
		d.EffectiveFrom = at
		d.EffectiveUntil = at.Add(time.Hour)
	})
	coarse := []BasketStock{{Ticker: "A", Lot: 10, IntervalMinutes: 5, Metadata: []*marketmeta.Snapshot{m}, Candles: []moex.Candle{{Begin: at, Open: 100, High: 106, Low: 99, Close: 105, Volume: 1000}}}}
	fine := []BasketStock{{Ticker: "A", Lot: 10, IntervalMinutes: 1, Metadata: []*marketmeta.Snapshot{m}, Candles: minute}}
	p := BasketParams{Initial: 1000000, MinStopPct: .01, MaxPositions: 3, EntryJournal: true, RequireMetadataCoverage: true,
		Cost: execution.CostModel{CommissionPct: .001}, Liquidity: &BasketLiquidity{Participation: .1, Availability: 1, EntryPriceBoundPct: .002},
		Risk: risk.Config{PerTradeRisk: .0025, MaxPosShare: .05, MaxDailyLoss: .01, MaxDrawdown: .1}}
	if change != nil {
		change(&p)
	}
	if p.ObservedTurnoverCurrency == "RUB" {
		for i := range minute {
			minute[i].TradedValue = minute[i].Close * float64(minute[i].Volume)
			coarse[0].Candles[0].TradedValue += minute[i].TradedValue
		}
	}
	profile, e := RegisterBasketResearch(contractDeclaredControl{}, coarse, p)
	if e != nil {
		t.Fatal(e)
	}
	origin := BasketResolutionOrigin{Attempt: BasketAttempt{ID: "11111111-1111-4111-8111-111111111111", CodeID: strings.Repeat("a", 64), TerminalHash: strings.Repeat("b", 64), State: "TESTED", Recorded: true}, ResultHash: strings.Repeat("c", 64)}
	info := profile.Info()
	info.BindingsConsistent = true
	info.DeclaredCodeID = origin.Attempt.CodeID
	info.AttemptID = origin.Attempt.ID
	price, failure := newBasketPrices(coarse, p).at("A", at, 106, true)
	if failure != "" {
		t.Fatal(failure)
	}
	cap := newBasketVolumeLimit(p.Liquidity.Participation, p.Liquidity.Availability).shares(1000, 10)
	q := submitted
	if q > cap {
		q = cap
	}
	why := "filled"
	if price.Price > bound {
		q = 0
		why = "entry_price_bound_not_met"
	} else if q == 0 {
		why = "window_capacity_exhausted"
	}
	actual := price.Price
	if q == 0 {
		actual = 0
	}
	r := BasketLiquidityRequest{ID: 1, Ticker: "A", Side: "BUY", Kind: "entry_ioc", WindowBegin: at, WindowEnd: at.Add(5 * time.Minute), RequestAt: at, Requested: submitted, Submitted: submitted, PriceBound: bound, Stop: 99, Take: 110, CashReserved: float64(submitted) * bound * (1 + p.Cost.CommissionPct)}
	a := BasketLiquidityAttempt{RequestID: 1, Ticker: "A", Side: "BUY", Kind: "entry_ioc", Reason: why, WindowBegin: at, AvailableAt: r.WindowEnd, ObservedVolume: 1000, WindowCapacity: cap, Submitted: submitted, Filled: q, Cancelled: submitted - q, Price: actual}
	parent := &BasketResult{Full: Report{Research: &info, ResearchArtifact: profile.Artifact()}, LiquidityExecution: BasketLiquidityAudit{Enabled: true, Model: basketLiquidityModel, Assumptions: p.Liquidity, Requests: []BasketLiquidityRequest{r}, Attempts: []BasketLiquidityAttempt{a}}}
	return origin, parent, coarse, fine, p
}

func TestBasketResolutionHandFirstMinutePriceAndAvailability(t *testing.T) {
	o, parent, coarse, fine, p := resolutionFixture(t, 10, 107, nil)
	r := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionFirstMinute)
	if r.Error != "" || r.Requests != 1 || r.FineFilledShares != 10 || r.MatchedShares != 10 || r.PairedPriceDifferenceRub != 50 || math.Abs(r.FineCommission-1.01) > 1e-12 {
		t.Fatalf("hand price/cost: %+v", r)
	}
	row := r.Rows[0]
	m := row.Minutes[0]
	if m.Price != 101 || len(row.Minutes) != 1 || !m.AvailableAt.Equal(m.Begin.Add(time.Minute)) || !reflect.DeepEqual(row.Request, parent.LiquidityExecution.Requests[0]) || r.PortfolioReturnAvailable || r.EconomicsValidated || r.LiveAuthorized {
		t.Fatal("request/availability/authority changed", row)
	}
}

func TestBasketResolutionRejectsOffGridParentLimit(t *testing.T) {
	o, parent, coarse, fine, p := resolutionFixture(t, 10, 107.003, nil)
	result := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionFirstMinute)
	if !strings.Contains(result.Error, "entry_limit_off_current_tick_grid") || len(result.Rows) != 0 {
		t.Fatal("resolution replay accepted an invalid exchange limit", result.Error)
	}
}

func TestBasketResolutionRejectsLimitMetadataMismatch(t *testing.T) {
	o, parent, coarse, fine, p := resolutionFixture(t, 10, 107, nil)
	parent.LiquidityExecution.Requests[0].LimitTick = "0.05"
	parent.LiquidityExecution.Requests[0].LimitMetadataID = "different-source-period"
	result := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionFirstMinute)
	if !strings.Contains(result.Error, "parent limit metadata differs") || len(result.Rows) != 0 {
		t.Fatal("resolution replay accepted substituted limit metadata", result.Error)
	}
}
func TestBasketResolutionHandSameHorizonPartialSequence(t *testing.T) {
	o, parent, coarse, fine, p := resolutionFixture(t, 50, 107, nil)
	r := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionSameHorizon)
	if r.Error != "" || r.FineFilledShares != 50 || r.PairedPriceDifferenceRub != 170 || r.Rows[0].FineCancelled != 0 || math.Abs(r.FineCommission-5.13) > 1e-12 {
		t.Fatalf("hand sequence: %+v", r)
	}
	got := []int{}
	for _, m := range r.Rows[0].Minutes {
		got = append(got, m.Shares)
	}
	if !reflect.DeepEqual(got, []int{10, 20, 20, 0, 0}) {
		t.Fatal("minute allocation", got)
	}
}
func TestBasketResolutionUnfilledParentsAreRetainedAndNotCalledProfit(t *testing.T) {
	o, parent, coarse, fine, p := resolutionFixture(t, 50, 102.5, nil)
	r := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionSameHorizon)
	if r.Error != "" || r.CoarseFilledRequests != 0 || r.FineFilledShares != 30 || r.CoarseUnfilledFineFilled != 1 || r.MatchedShares != 0 || r.PairedPriceDifferenceRub != 0 || r.Rows[0].FineCancelled != 20 || r.PortfolioReturnAvailable {
		t.Fatalf("unfilled selection or invented profit: %+v", r)
	}
}
func TestBasketResolutionPerMinuteLotFragmentationCanReduceFills(t *testing.T) {
	o, parent, coarse, fine, p := resolutionFixture(t, 50, 107, func(p *BasketParams) { p.Liquidity.Participation = .03; p.Liquidity.Availability = .5 })
	r := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionSameHorizon)
	if r.Error != "" || r.CoarseFilledShares != 10 || r.FineFilledShares != 0 || r.CoarseFilledFineUnfilled != 1 || r.PairedPriceDifferenceRub != 0 {
		t.Fatalf("lot fragments invented liquidity: %+v", r)
	}
}
func TestBasketResolutionNoFutureVolumeResizesSealedRequest(t *testing.T) {
	o, parent, coarse, fine, p := resolutionFixture(t, 50, 107, nil)
	first := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionFirstMinute)
	fine[0].Candles[0].Volume = 1000
	for i := 1; i < 5; i++ {
		fine[0].Candles[i].Volume = 0
	}
	second := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionFirstMinute)
	if first.Error != "" || second.Error != "" || first.FineFilledShares != 10 || second.FineFilledShares != 50 || !reflect.DeepEqual(first.Rows[0].Request, second.Rows[0].Request) {
		t.Fatal("future quantity changed request or result unavailable", first.Error, second.Error)
	}
}
func TestBasketResolutionRejectsMissingSourceChangedParentAndParameters(t *testing.T) {
	for _, kind := range []string{"missing_minute", "aggregate", "duplicate_minute", "parent_price", "parent_capacity", "receipt", "parameters", "metadata", "mode"} {
		t.Run(kind, func(t *testing.T) {
			o, parent, coarse, fine, p := resolutionFixture(t, 50, 107, nil)
			mode := BasketResolutionFirstMinute
			switch kind {
			case "missing_minute":
				fine[0].Candles = append(fine[0].Candles[:2], fine[0].Candles[3:]...)
			case "aggregate":
				fine[0].Candles[0].Volume++
			case "duplicate_minute":
				fine[0].Candles[1].Begin = fine[0].Candles[0].Begin
			case "parent_price":
				parent.LiquidityExecution.Attempts[0].Price++
			case "parent_capacity":
				parent.LiquidityExecution.Attempts[0].UsedBefore = 10
			case "receipt":
				o.Attempt.TerminalHash = ""
			case "parameters":
				p.Cost.CommissionPct = .0001
			case "metadata":
				fine[0].Metadata = []*marketmeta.Snapshot{metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
					d.Lot = 10
					d.Tick = "0.05"
					d.KnownAt = coarse[0].Candles[0].Begin.Add(-time.Hour)
					d.EffectiveFrom = coarse[0].Candles[0].Begin
					d.EffectiveUntil = d.EffectiveFrom.Add(time.Hour)
				})}
			case "mode":
				mode = "best_future_low"
			}
			r := CompareBasketEntryResolution(o, parent, coarse, fine, p, mode)
			if r.Error == "" || r.Rows != nil {
				t.Fatal("invalid calibration accepted", kind, r)
			}
		})
	}
}
func TestBasketResolutionUsesAdverseDecimalCostsAndTickOnce(t *testing.T) {
	o, parent, coarse, fine, p := resolutionFixture(t, 10, 108, func(p *BasketParams) { p.Cost.SpreadPct = .001; p.Cost.SlippagePct = .0015 })
	r := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionFirstMinute)
	if r.Error != "" || r.Rows[0].Minutes[0].Price != 101.26 || math.Abs(r.PairedPriceDifferenceRub-50.1) > 1e-10 || math.Abs(r.FineCommission-1.0126) > 1e-12 {
		t.Fatalf("decimal adverse price: %+v", r)
	}
}

func TestBasketResolutionChecksObservedCashTurnoverAcrossClocks(t *testing.T) {
	o, parent, coarse, fine, p := resolutionFixture(t, 10, 107, func(p *BasketParams) {
		p.ObservedTurnoverCurrency = "RUB"
	})
	if got := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionSameHorizon); got.Error != "" || got.FineFilledShares != 10 {
		t.Fatalf("matching source rejected: %+v", got)
	}
	// The alternative value still fits the minute OHLC, while its cash sum
	// no longer matches the five-minute source.
	fine[0].Candles[0].TradedValue += 50
	got := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionSameHorizon)
	if got.Error != "minute aggregate turnover differs from parent" || len(got.Rows) != 0 {
		t.Fatalf("inconsistent cash turnover accepted: %+v", got)
	}
}

func TestBasketResolutionSeparatesLateHaltFromTheSubmissionClock(t *testing.T) {
	for _, tc := range []struct {
		name, lastReason string
		notice           time.Duration
		filled           int
	}{
		{"after_horizon", "filled", time.Hour, 50},
		{"during_halt", "request_cancelled_by_calendar", 3 * time.Minute, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, parent, coarse, fine, p := resolutionFixture(t, 100, 107, func(p *BasketParams) {
				at := time.Date(2026, 1, 12, 10, 0, 0, 0, resolutionMSK)
				morning := calendarRecord(at, at.Add(6*time.Hour))
				halt := morning
				halt.KnownAt = at.Add(tc.notice)
				halt.Phases = []sessioncalendar.Phase{
					{From: at, Until: at.Add(2 * time.Minute), Mode: sessioncalendar.Continuous},
					{From: at.Add(2 * time.Minute), Until: at.Add(4 * time.Minute), Mode: sessioncalendar.Halt},
					{From: at.Add(4 * time.Minute), Until: at.Add(6 * time.Hour), Mode: sessioncalendar.Continuous},
				}
				p.SessionCalendar = calendarFixture(t, morning, halt)
				p.RequireSessionCalendar = true
			})
			forged := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionSameHorizon)
			if forged.Error == "" || len(forged.Rows) != 0 {
				t.Fatalf("parent fill crossed the halt: %+v", forged)
			}
			a := &parent.LiquidityExecution.Attempts[0]
			a.WindowCapacity, a.Filled, a.Cancelled, a.Price = 0, 0, 100, 0
			a.Reason = "calendar_window_crosses_phase"
			got := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionSameHorizon)
			if got.Error != "" || got.CoarseFilledShares != 0 || got.FineFilledShares != tc.filled || got.Rows[0].FineCancelled != 100-tc.filled {
				t.Fatalf("halt routing or quantity differs: %+v", got)
			}
			for _, minute := range got.Rows[0].Minutes[2:4] {
				if minute.Capacity != 0 || minute.Shares != 0 || minute.Price != 0 {
					t.Fatalf("ineligible minute contributed volume: %+v", minute)
				}
			}
			if got.Rows[0].Minutes[2].Reason != "calendar_mode_unsupported" || got.Rows[0].Minutes[4].Reason != tc.lastReason {
				t.Fatal("halt and cancellation reasons were conflated", got.Rows[0].Minutes)
			}
		})
	}
}

func TestBasketResolutionRejectsOrphanAttemptWithoutPartialTotals(t *testing.T) {
	o, parent, coarse, fine, p := resolutionFixture(t, 10, 107, nil)
	orphan := parent.LiquidityExecution.Attempts[0]
	orphan.RequestID++
	parent.LiquidityExecution.Attempts = append(parent.LiquidityExecution.Attempts, orphan)
	got := CompareBasketEntryResolution(o, parent, coarse, fine, p, BasketResolutionFirstMinute)
	if got.Error != "parent entry request/attempt coverage differs" || got.Rows != nil || got.Requests != 0 || got.FineCommission != 0 || got.MatchedShares != 0 {
		t.Fatalf("invalid parent exposed partial totals: %+v", got)
	}
}

func TestBasketResolutionReconstructsCalendarVetoFromTheSimulator(t *testing.T) {
	fineTape := clockTape(15)
	at := fineTape[0].Begin
	for i := 5; i < 10; i++ {
		fineTape[i].Volume = 20
	}
	week := calendarRecord(at, h24TestDayEnd(at))
	late := week
	late.KnownAt = at.Add(time.Hour)
	late.Phases = []sessioncalendar.Phase{
		{From: at, Until: fineTape[7].Begin, Mode: sessioncalendar.Continuous},
		{From: fineTape[7].Begin, Until: fineTape[9].Begin, Mode: sessioncalendar.Halt},
		{From: fineTape[9].Begin, Until: h24TestDayEnd(at), Mode: sessioncalendar.Continuous},
	}
	p := calendarParams(calendarFixture(t, week, late))
	p.RequireMetadataCoverage = true
	p.Risk.PerTradeRisk, p.Risk.MaxPosShare = .1, .1
	p.Liquidity = &BasketLiquidity{Participation: .1, Availability: 1, EntryPriceBoundPct: .01}
	stock := clockStock("A", fineTape)
	stock.ExecutionCandles = nil
	stock.Metadata = []*marketmeta.Snapshot{metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
		d.KnownAt, d.EffectiveFrom, d.EffectiveUntil = at.Add(-time.Hour), at, at.Add(time.Hour)
	})}
	coarse := []BasketStock{stock}
	fine := []BasketStock{{Ticker: stock.Ticker, Lot: stock.Lot, Candles: fineTape, IntervalMinutes: 1, Metadata: stock.Metadata}}
	ind := contractDeclaredControl{}
	profile, err := RegisterBasketResearch(ind, coarse, p)
	if err != nil {
		t.Fatal(err)
	}
	p.ResearchProfile = profile
	parent := RunBasket(ind, coarse, p)
	if parent.Full.InputError != "" || len(parent.LiquidityExecution.Attempts) != 1 || parent.Cash != p.Initial {
		t.Fatal("simulator did not record a single unfilled order", parent.Full.InputError, parent.LiquidityExecution, parent.Cash)
	}
	a := parent.LiquidityExecution.Attempts[0]
	if a.Reason != "calendar_window_crosses_phase" || a.ObservedVolume != 100 || a.WindowCapacity != 0 {
		t.Fatal("unexpected simulator calendar decision", a)
	}
	origin := BasketResolutionOrigin{Attempt: BasketAttempt{ID: "fixture", CodeID: strings.Repeat("a", 64), TerminalHash: strings.Repeat("b", 64), State: "TESTED", Recorded: true}, ResultHash: strings.Repeat("c", 64)}
	parent.Full.Research.DeclaredCodeID, parent.Full.Research.AttemptID = origin.Attempt.CodeID, origin.Attempt.ID
	got := CompareBasketEntryResolution(origin, parent, coarse, fine, p, BasketResolutionSameHorizon)
	if got.Error != "" || got.CoarseFilledShares != 0 || got.FineFilledShares != 6 || got.MatchedShares != 0 {
		t.Fatalf("comparison disagrees with hand count 2+2+0+0+2: %+v", got)
	}
}
