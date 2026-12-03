package backtest

import (
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

func entryRunAt(open, close float64, lot int, p BasketParams) *BasketResult {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), open, close)}
	return RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: lot, IntervalMinutes: 1, Candles: cs}}, p)
}

func TestBasketEntryOpenJournalAndCashReconcileByHand(t *testing.T) {
	p := entryCausalParams()
	p.EntryJournal = true
	r := entryRunAt(125, 130, 1, p)
	if len(r.Positions) != 1 || len(r.EntryEvents) != 1 {
		t.Fatalf("missing position/journal: %+v", r)
	}
	pos, event := r.Positions[0], r.EntryEvents[0]
	if pos.Shares != 8 || pos.EntryPrice != 125 || pos.Mark != 130 || pos.EntryBar != 1 || pos.SignalBar != 0 {
		t.Fatalf("expected 8 shares at actual open=125, marked 130: %+v", pos)
	}
	if event.RequestedShares != 10 || event.Shares != 8 || event.Price != 125 || event.Reason != "filled" || event.SignalBar != 0 || event.ExecutionBar != 1 || event.ExecutionBarBegin.Sub(event.SignalBarBegin) != time.Minute {
		t.Fatalf("entry provenance: %+v", event)
	}
	// 10000 - 8*125 = 9000 cash; 8*130 = 1040 mark; total 10040.
	if r.Cash != 9000 || r.Full.Capital != 10040 || r.Full.Capital != r.Cash+float64(pos.Shares)*pos.Mark || len(r.Trades) != 0 {
		t.Fatalf("cash/positions/equity failed manual reconciliation: %+v", r)
	}
	if r.EntryExecution.Candidates != 1 || r.EntryExecution.Filled != 1 || len(r.EntryExecution.Rejected) != 0 || len(r.EntryExecution.UnknownIntervalTickers) != 0 {
		t.Fatalf("audit totals: %+v", r.EntryExecution)
	}
}

func TestBasketEntryCostsAreAppliedOnceByHand(t *testing.T) {
	p := entryCausalParams()
	p.EntryJournal = true
	p.Cost = execution.CostModel{CommissionPct: .001, SpreadPct: .002, SlippagePct: .003}
	p.BuyBias = .01
	r := entryRunAt(125, 130, 1, p)
	// Fill = 125*1.01*1.005 = 126.88125; cap=floor(1000/fill)=7.
	// Cash = 10000 - 7*126.88125*1.001 = 9110.94308125.
	if len(r.Positions) != 1 || r.Positions[0].Shares != 7 || math.Abs(r.Positions[0].EntryPrice-126.88125) > 1e-10 || math.Abs(r.Cash-9110.94308125) > 1e-8 || math.Abs(r.Full.Capital-10020.94308125) > 1e-8 {
		t.Fatalf("entry costs or mark-to-market differ from hand calculation: %+v", r)
	}
}

func TestBasketEntryRiskCapIsRoundedDownToLot(t *testing.T) {
	p := entryCausalParams()
	p.Risk.MaxPosShare = .2
	p.EntryJournal = true
	r := entryRunAt(130, 130, 10, p)
	// Requested 20 at signal=100. At open=130 the cap is 15 shares;
	// a 10-share lot means fill 10, never 15 and never the old 20.
	if len(r.Positions) != 1 || r.Positions[0].Shares != 10 || r.Cash != 8700 || r.Full.Capital != 10000 || r.EntryEvents[0].RequestedShares != 20 {
		t.Fatalf("lot/exposure cap at actual execution: %+v", r)
	}
}

func TestBasketEntryFavorableGapCannotEnlargeRequestedQuantity(t *testing.T) {
	r := entryRunAt(50, 50, 1, entryCausalParams())
	if len(r.Positions) != 1 || r.Positions[0].Shares != 10 || r.Cash != 9500 || r.Full.Capital != 10000 {
		t.Fatalf("favorable gap enlarged the original order: %+v", r)
	}
}

func TestBasketEntryDecisionDoesNotReadCurrentBarClose(t *testing.T) {
	p := entryCausalParams()
	p.EntryJournal = true
	a, b := entryRunAt(125, 130, 1, p), entryRunAt(125, 150, 1, p)
	if !reflect.DeepEqual(a.EntryEvents, b.EntryEvents) || a.Cash != b.Cash || a.Positions[0].Shares != b.Positions[0].Shares {
		t.Fatalf("future within-bar prices changed open decision: a=%+v b=%+v", a, b)
	}
}

func TestBasketEntryDeclaredIntervalRejectsOverlappingSignal(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	for _, minutes := range []int{1, 5} {
		cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Duration(minutes)*time.Minute), 125, 125)}
		r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 5, Candles: cs}}, entryCausalParams())
		if minutes == 1 && (r.InputAudit.FailureCodes["overlapping_bars"] != 1 || r.EntryExecution.Filled != 0 || r.Dates != 0) || minutes == 5 && (len(r.Positions) != 1 || r.EntryExecution.Filled != 1) {
			t.Fatalf("source interval gate minutes=%d: %+v", minutes, r)
		}
	}
}

func TestBasketEntryUnknownIntervalIsVisibleAndUnfilledSignalsExpire(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	stocks := []BasketStock{
		{Ticker: "A", Lot: 1, Candles: []moex.Candle{entryCausalCandle(at, 100, 100)}},
		{Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{entryCausalCandle(at.Add(time.Minute), 300, 300)}},
	}
	r := RunBasket(entryOnceCausal{}, stocks, entryCausalParams())
	if !reflect.DeepEqual(r.EntryExecution.UnknownIntervalTickers, []string{"A"}) || r.EntryExecution.Rejected["no_subsequent_instrument_open"] != 1 || r.EntryExecution.Filled != 0 || r.Cash != 10000 || r.Full.Capital != 10000 {
		t.Fatalf("unknown interval or terminal candidate was silently accepted: %+v", r)
	}
}

func TestBasketEntryCutoffIsRecheckedAtActualOpen(t *testing.T) {
	at := time.Date(2026, 1, 12, 15, 28, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(2*time.Minute), 100, 100)}
	p := entryCausalParams()
	p.LastEntryMinute = 15*60 + 30
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if r.EntryExecution.Candidates != 1 || r.EntryExecution.Rejected["execution_outside_entry_window"] != 1 || len(r.Positions) != 0 {
		t.Fatalf("signal-time approval bypassed execution-time cutoff: %+v", r)
	}
}

func TestBasketEntryWindowUsesClosedSignalTime(t *testing.T) {
	for _, test := range []struct {
		name                  string
		startHour, startMin   int
		firstMinutes, lastMin int
		deny                  string
	}{
		{name: "still in opening pause", startHour: 10, startMin: 25, firstMinutes: 31, deny: "first_minutes"},
		{name: "closes when opening pause ends", startHour: 10, startMin: 25, firstMinutes: 30},
		{name: "closes at deadline", startHour: 15, startMin: 25, lastMin: 15*60 + 30, deny: "last_entry"},
		{name: "closes before deadline", startHour: 15, startMin: 25, lastMin: 15*60 + 31},
	} {
		t.Run(test.name, func(t *testing.T) {
			start := time.Date(2026, 1, 12, test.startHour, test.startMin, 0, 0, msk)
			closeAt := start.Add(5 * time.Minute)
			candles := []moex.Candle{entryCausalCandle(start, 100, 100), entryCausalCandle(closeAt, 100, 100)}
			p := entryCausalParams()
			p.EntryJournal = true
			p.NoEntryFirstMin, p.LastEntryMinute = test.firstMinutes, test.lastMin
			r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 5, Candles: candles}}, p)
			if r.Full.InputError != "" || r.Admission == nil || len(r.Admission.Events) != 1 || !r.Admission.Events[0].DecisionAt.Equal(closeAt) {
				t.Fatal("missing closed-bar decision", r.Full.InputError, r.Admission)
			}
			if test.deny != "" {
				if r.Admission.Events[0].Reason != test.deny || r.EntryExecution.Candidates != 0 || r.EntryExecution.Filled != 0 {
					t.Fatal("out-of-window decision reached execution", r.Admission.Events[0], r.EntryExecution)
				}
				return
			}
			if r.Admission.Events[0].Reason != "scheduled" || r.EntryExecution.Filled != 1 || len(r.EntryEvents) != 1 ||
				!r.EntryEvents[0].ExecutionBarBegin.Equal(closeAt) {
				t.Fatal("eligible close did not reach execution", r.Admission.Events[0], r.EntryEvents)
			}
		})
	}
}

func TestBasketEntryOpeningMarksCanBlockNewRiskBeforeClose(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	stocks := []BasketStock{
		{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(at.Add(2*time.Minute), 80, 80)}},
		{Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(at.Add(2*time.Minute), 100, 100)}},
	}
	p := entryCausalParams()
	p.Risk.MaxDailyLoss = .01
	r := RunBasket(entryOnceCausal{}, stocks, p)
	if r.EntryExecution.Filled != 1 || r.EntryExecution.Rejected["daily_loss_halt"] != 1 || r.Full.Capital != 9800 {
		t.Fatalf("new order used stale portfolio marks across opening gap: %+v", r)
	}
}
