package backtest

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

func reversalParams(mode BasketReversalExitMode) BasketParams {
	p := exitCausalParams()
	p.Intraday, p.EntryJournal, p.ReversalExitMode = true, true, mode
	return p
}

func reversalTape() []moex.Candle {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	return []moex.Candle{entryCausalCandle(at, 100, 100),
		entryCausalCandle(at.Add(time.Minute), 100, 105),
		entryCausalCandle(at.Add(2*time.Minute), 110, 90),
		entryCausalCandle(at.Add(3*time.Minute), 95, 95)}
}

func reversalRun(t *testing.T, p BasketParams, sell ...int) *BasketResult {
	t.Helper()
	sells := map[int]bool{}
	for _, n := range sell {
		sells[n] = true
	}
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true}, Sell: sells},
		[]BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: reversalTape()}}, p)
	if r.Full.InputError != "" || math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 {
		t.Fatalf("invalid/reconciliation: %+v", r)
	}
	return r
}

func TestBasketReversalConfirmationUsesOnlySecondClosedBarAndSubsequentOpen(t *testing.T) {
	base := reversalRun(t, reversalParams(""), 2, 3)
	r := reversalRun(t, reversalParams(ReversalConfirmNextClose), 2, 3)
	fills := exitFilled(r)
	// Ten shares entered at 100. Legacy exits at 110; confirmation exits at
	// subsequent Open=95, never at either favourable close/high in the signal.
	if base.Full.Capital != 10100 || r.Cash != 9950 || len(fills) != 1 || fills[0].DecisionBar != 2 || fills[0].ExecutionBar != 3 || fills[0].Price != 95 {
		t.Fatalf("confirmation used unavailable prices: base=%+v r=%+v fills=%+v", base.Full, r.Full, fills)
	}
	if r.ReversalExit.Actions["armed"] != 1 || r.ReversalExit.Actions["confirmed"] != 1 || len(r.ReversalExit.Events) != 2 ||
		!r.ReversalExit.Events[1].At.Equal(reversalTape()[3].Begin) || !r.ReversalExit.Events[1].FirstAt.Equal(reversalTape()[2].Begin) {
		t.Fatal("wrong source decision clocks", r.ReversalExit)
	}
}

func TestBasketReversalWithdrawnSignalDiffersFromClockDelayControl(t *testing.T) {
	confirm := reversalRun(t, reversalParams(ReversalConfirmNextClose), 2)
	delay := reversalRun(t, reversalParams(ReversalDelayNextClose), 2)
	if len(confirm.Trades) != 0 || len(confirm.Positions) != 1 || confirm.ReversalExit.Actions["signal_withdrawn"] != 1 ||
		len(delay.Trades) != 1 || delay.Cash != 9950 || delay.ReversalExit.Actions["delay_elapsed"] != 1 {
		t.Fatal("confirmation became an unconditional delay", confirm, delay)
	}
}

func TestBasketReversalHandCashIncludesBothFees(t *testing.T) {
	p := reversalParams(ReversalConfirmNextClose)
	p.Cost = execution.CostModel{CommissionPct: .001}
	r := reversalRun(t, p, 2, 3)
	// Ten shares: 10000 - 1000 - 1 + 10*95 - .95 = 9948.05.
	// MaxPosShare limits position principal; free cash also pays both fees.
	if len(r.Trades) != 1 || math.Abs(r.Cash-9948.05) > 1e-8 || math.Abs(r.Full.Capital-r.Cash) > 1e-8 {
		t.Fatalf("hand money differs: cash=%v trades=%+v", r.Cash, r.Trades)
	}
}

func TestBasketReversalProtectiveTimedWaitsForLimit(t *testing.T) {
	p := reversalParams(ReversalProtectiveTimed)
	p.MaxHoldBars = 2
	result := reversalRun(t, p, 2)
	fills := exitFilled(result)
	if len(fills) != 1 || fills[0].Reason != "max_hold_bars" || fills[0].Price != 95 ||
		result.ReversalExit.Actions["ordinary_reversal_skipped"] != 1 {
		t.Fatal("ordinary sell displaced timed exit", fills, result.ReversalExit.Actions)
	}

	p.MaxHoldBars = 0
	tape := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: reversalTape()}}
	if audit := ValidateBasketInputs(tape, p); audit.FailureCodes["protective_timed_exit_requires_holding_limit"] == 0 {
		t.Fatal("protective-timed mode accepted without a holding limit")
	}
}

func TestBasketReversalProtectiveTimedHonorsEarlyLoss(t *testing.T) {
	p := reversalParams(ReversalProtectiveTimed)
	p.MaxHoldBars, p.EarlyExitLoss = 8, .05
	result := reversalRun(t, p, 3)
	fills := exitFilled(result)
	if len(fills) != 1 || fills[0].Reason != "reversal_signal" ||
		result.ReversalExit.Actions["early_loss_bypass"] != 1 || result.Cash != 9950 {
		t.Fatal("early loss failed to override the timed exit", fills, result.Cash)
	}
}

func TestBasketReversalProtectiveTimedKeepsIncompleteReduction(t *testing.T) {
	fine := clockTape(25)
	for i := 15; i < len(fine); i++ {
		fine[i].Volume = 0
	}
	fine[16].Volume = 30
	p := clockParams()
	p.Intraday, p.ReversalExitMode, p.MaxHoldBars = true, ReversalProtectiveTimed, 2
	ind := &clockControl{Buy: map[int]bool{1: true}, Sell: map[int]bool{2: true, 4: true}}
	r := RunBasket(ind, []BasketStock{clockStock("A", fine)}, p)
	fills := exitFilled(r)
	if r.Full.InputError != "" || len(fills) != 1 || fills[0].Reason != "max_hold_bars" ||
		fills[0].Shares != 3 || len(r.Positions) != 1 || r.Positions[0].Shares != 6 ||
		len(r.ExitExecution.Pending) != 1 || r.Cash != 9400 || r.Full.Capital != 10000 ||
		r.ReversalExit.Actions["ordinary_reversal_skipped"] != 1 {
		t.Fatal("timed exit lost or duplicated a partial reduction", fills, r.Cash, r.ExitExecution.Pending)
	}
}

func TestBasketReversalTerminalConfirmationRetainsUnfilledRisk(t *testing.T) {
	cs := reversalTape()[:3]
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true}, Sell: map[int]bool{2: true, 3: true}},
		[]BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, reversalParams(ReversalConfirmNextClose))
	if r.Full.InputError != "" || len(r.Trades) != 0 || r.Cash != 9000 || r.Full.Capital != 9900 ||
		len(r.ExitExecution.Pending) != 1 || r.ExitExecution.Pending[0].DecisionBar != 2 {
		t.Fatal("terminal close fabricated an exit", r)
	}
}

func TestBasketReversalGapCannotConfirmAndOtherTickerCannotAdvanceIt(t *testing.T) {
	cs := reversalTape()
	cs[2].Begin = cs[2].Begin.Add(time.Minute)
	cs[3].Begin = cs[3].Begin.Add(time.Minute)
	ind := &clockControl{Buy: map[int]bool{1: true}, Sell: map[int]bool{2: true, 3: true}}
	r := RunBasket(ind, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs},
		{Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{entryCausalCandle(cs[1].Begin.Add(time.Minute), 300, 300)}}}, reversalParams(ReversalConfirmNextClose))
	if r.Full.InputError != "" || len(r.Trades) != 0 || r.ReversalExit.Actions["gap_reset"] != 1 ||
		r.ReversalExit.Actions["confirmed"] != 0 || r.ReversalExit.Actions["armed"] != 2 {
		t.Fatal("gap/foreign bar supplied a confirmation", r)
	}
}

func TestBasketReversalStateDoesNotCrossLifeSessionOrDuplicateClock(t *testing.T) {
	at := reversalTape()[0].Begin
	for _, mode := range []BasketReversalExitMode{ReversalConfirmNextClose, ReversalDelayNextClose} {
		a := newBasketReversalExitAudit(mode, true)
		s := basketReversalState{}
		if a.observe(&s, "A", 1, at, 1, true, false) || a.observe(&s, "A", 1, at, 1, true, false) {
			t.Fatal("same timestamp confirmed itself")
		}
		if a.observe(&s, "A", 2, at.Add(time.Minute), 1, true, false) || a.Actions["position_reset"] != 1 {
			t.Fatal("new position inherited confirmation")
		}
		if a.observe(&s, "A", 2, at.Add(24*time.Hour), 1, true, false) || a.Actions["gap_reset"] != 1 {
			t.Fatal("new date inherited confirmation")
		}
	}
}

func TestBasketReversalProtectiveExitOverridesArmedConfirmation(t *testing.T) {
	for _, kind := range []string{"stop", "panic", "max_hold"} {
		t.Run(kind, func(t *testing.T) {
			p := reversalParams(ReversalConfirmNextClose)
			cs := reversalTape()
			want := "max_hold_bars"
			switch kind {
			case "stop":
				p.MinStopPct, p.IntraBarStopTake = .1, true
				cs[2] = entryCausalCandle(cs[2].Begin, 80, 80)
				want = "standing_gap_stop"
			case "panic":
				p.PanicStopPct = .05
				want = "close_observed_panic"
			case "max_hold":
				p.MaxHoldBars = 2
			}
			r := RunBasket(&clockControl{Buy: map[int]bool{1: true}, Sell: map[int]bool{2: true}},
				[]BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
			fills := exitFilled(r)
			if r.Full.InputError != "" || len(fills) != 1 || fills[0].Reason != want || r.ReversalExit.Actions["confirmed"] != 0 {
				t.Fatalf("protected %s deferred: fills=%+v result=%+v", kind, fills, r)
			}
		})
	}
}

func TestBasketReversalEarlyLossEligibleExitBypassesConfirmation(t *testing.T) {
	p := reversalParams(ReversalConfirmNextClose)
	p.EarlyExitLoss, p.MinExitProfit = .05, .02
	r := reversalRun(t, p, 3)
	if len(r.Trades) != 1 || r.Cash != 9950 || r.ReversalExit.Actions["early_loss_bypass"] != 1 ||
		r.ReversalExit.Actions["armed"] != 0 {
		t.Fatal("eligible early-loss reduction was deferred", r)
	}
}

func TestBasketReversalPendingPartialReductionPersistsWithoutReconfirmation(t *testing.T) {
	fine := clockTape(25)
	for i := 15; i < len(fine); i++ {
		fine[i].Volume = 0
	}
	fine[16].Volume = 30
	p := clockParams()
	p.Intraday, p.ReversalExitMode = true, ReversalConfirmNextClose
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true}, Sell: map[int]bool{2: true, 3: true, 4: true, 5: true}},
		[]BasketStock{clockStock("A", fine)}, p)
	fills := exitFilled(r)
	// Entry reservation uses its 1% price bound: nine shares at actual 100;
	// three sell at 100, six remain marked at 100, cash=9400, equity=10000.
	if r.Full.InputError != "" || len(fills) != 1 || fills[0].Shares != 3 || len(r.Positions) != 1 || r.Positions[0].Shares != 6 ||
		len(r.ExitExecution.Pending) != 1 || r.ReversalExit.Actions["armed"] != 1 || r.ReversalExit.Actions["confirmed"] != 1 ||
		!fills[0].ExecutionBarBegin.Equal(fine[16].Begin) || r.Cash != 9400 || r.Full.Capital != 10000 {
		t.Fatalf("partial reduction rearmed/cancelled/faked: fills=%+v result=%+v", fills, r)
	}
	for _, event := range r.ReversalExit.Events {
		if event.At.Minute()%5 != 0 {
			t.Fatal("physical minute substituted for source confirmation", event)
		}
	}
}

func TestBasketReversalConfigurationRejectsUnknownClockShortAndMode(t *testing.T) {
	for _, mutate := range []func(*BasketParams, *BasketStock){
		func(p *BasketParams, _ *BasketStock) { p.ReversalExitMode = "three_bars" },
		func(p *BasketParams, _ *BasketStock) { p.Short = true },
		func(p *BasketParams, _ *BasketStock) { p.Leverage = 2 },
		func(p *BasketParams, _ *BasketStock) { p.Leverage = -1 },
		func(p *BasketParams, _ *BasketStock) { p.Risk.ShortLeverage = math.NaN() },
		func(p *BasketParams, _ *BasketStock) { p.Intraday = false },
		func(_ *BasketParams, s *BasketStock) { s.IntervalMinutes = 0 },
	} {
		p := reversalParams(ReversalConfirmNextClose)
		s := BasketStock{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: reversalTape()}
		mutate(&p, &s)
		r := RunBasket(exitCausalControl{}, []BasketStock{s}, p)
		if r.Full.InputError == "" || r.Dates != 0 || len(r.Trades) != 0 || r.Cash != p.Initial {
			t.Fatal("invalid policy reached execution", r)
		}
	}
}

func TestBasketReversalLegacyDefaultOmitsFieldsAndKeepsMoney(t *testing.T) {
	p := reversalParams("")
	r := reversalRun(t, p, 2, 3)
	for _, value := range []interface{}{p, r} {
		raw, err := json.Marshal(value)
		if err != nil || strings.Contains(string(raw), "ReversalExit") {
			t.Fatal("zero-value policy changed legacy JSON", string(raw), err)
		}
	}
	if r.ReversalExit != nil || r.Cash != 10100 {
		t.Fatal("legacy changed", r)
	}
}

func TestBasketReversalJournalIsOptionalAndDoesNotChangeTrades(t *testing.T) {
	p := reversalParams(ReversalConfirmNextClose)
	a := reversalRun(t, p, 2, 3)
	p.EntryJournal = false
	b := reversalRun(t, p, 2, 3)
	if !reflect.DeepEqual(a.Trades, b.Trades) || a.Full.Capital != b.Full.Capital || b.ReversalExit.Events != nil ||
		!reflect.DeepEqual(a.ReversalExit.Actions, b.ReversalExit.Actions) {
		t.Fatal("journaling changes economics", a.ReversalExit, b.ReversalExit)
	}
}

// A timed Sell can be a target/mandatory rule rather than a discretionary
// technical reversal. The experiment must not wrap those strategies.
func TestBasketReversalSessionStrategyIsRejected(t *testing.T) {
	ind, stocks, p := sessionFixture(t)
	p.Intraday, p.ReversalExitMode = true, ReversalConfirmNextClose
	r := RunBasket(ind, stocks, p)
	if r.InputAudit.FailureCodes["reversal_exit_not_applicable_to_session_strategy"] == 0 || r.Dates != 0 {
		t.Fatal("timed target exit entered reversal experiment", r)
	}
}

func TestBasketReversalProfitFloorDoesNotCountAnIneligibleSell(t *testing.T) {
	p := reversalParams(ReversalConfirmNextClose)
	p.MinExitProfit = .06
	r := reversalRun(t, p, 2, 3)
	if len(r.Trades) != 0 || r.ReversalExit.Actions["armed"] != 0 || r.ReversalExit.Actions["confirmed"] != 0 {
		t.Fatal("ineligible sell built confirmation", r)
	}
}

func TestBasketReversalResearchProfileBindsModeAndRejectsMutation(t *testing.T) {
	ind, stocks, p := contractFixture(t)
	at := stocks[0].Candles[0].Begin
	p.Intraday, p.RequireSessionCalendar = true, true
	p.SessionCalendar = calendarFixture(t, calendarRecord(at, at.Add(time.Hour)))
	legacy, err := RegisterBasketResearch(ind, stocks, p)
	if err != nil {
		t.Fatal(err)
	}
	p.ReversalExitMode = ReversalConfirmNextClose
	profile, err := RegisterBasketResearch(ind, stocks, p)
	if err != nil || profile.Info().ConfigID == legacy.Info().ConfigID {
		t.Fatal("policy not included in configuration identity", profile, err)
	}
	if _, err := ParseBasketResearchProfile(profile.Artifact()); err != nil {
		t.Fatal("policy profile cannot round trip", err)
	}
	p.ResearchProfile = profile
	p.ReversalExitMode = ReversalDelayNextClose
	r := RunBasket(ind, stocks, p)
	if r.InputAudit.FailureCodes["research_profile_rejected"] == 0 || r.Dates != 0 {
		t.Fatal("changed mode reused confirmation profile", r)
	}
}
