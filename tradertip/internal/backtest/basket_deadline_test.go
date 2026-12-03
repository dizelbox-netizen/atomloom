package backtest

import (
	"math"
	"testing"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

func TestBasketPositionDeadlineExecutesWithoutClosedSignalCandle(t *testing.T) {
	fine := clockTape(20)
	fine[10].Volume = 10000 // a foreign row at the deadline cannot fill A
	fine[11] = entryCausalCandle(fine[11].Begin, 110, 110)
	fine[11].Volume = 30
	fine[12] = entryCausalCandle(fine[12].Begin, 100, 100)
	fine[12].Volume = 20
	fine[13] = entryCausalCandle(fine[13].Begin, 90, 90)
	fine[13].Volume = 40
	stock := clockStock("A", fine)
	stock.Candles = append(stock.Candles[:2:2], stock.Candles[3])
	stock.ExecutionCandles = append(append([]moex.Candle(nil), fine[:10]...), fine[11:]...)
	foreign := clockStock("B", clockTape(20))
	foreign.WarmupBars = 20
	stocks := []BasketStock{foreign, stock}
	p := clockParams()
	p.Cost = execution.CostModel{CommissionPct: .001}
	run := func() *BasketResult {
		return RunBasket(&clockControl{Buy: map[int]bool{1: true}}, stocks, p)
	}
	control := run()
	if control.Full.InputError != "" || len(control.Positions) != 1 || len(exitFilled(control)) != 0 {
		t.Fatal("the missing strategy candle did not leave the control open", control.Full, control.Positions)
	}
	p.PositionDeadlines = []BasketPositionDeadline{{Ticker: "A", SignalAt: fine[5].Begin.UTC(), ExitAt: fine[10].Begin}}
	r := run()
	fills := exitFilled(r)
	if r.Full.InputError != "" || len(r.Positions) != 0 || len(r.Trades) != 1 || len(fills) != 3 ||
		math.Abs(r.Cash-9988.21) > 1e-8 || math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 {
		t.Fatal("expected a complete, reconciled exit without M5", r.Full, r.Positions, r.Accounting, fills)
	}
	for i, f := range fills {
		if f.Ticker != "A" || f.DecisionBar != -1 || f.Reason != basketDeadlineExitReason ||
			!f.ExecutionBarBegin.Equal(fine[11+i].Begin) || f.Shares != []int{3, 2, 4}[i] {
			t.Fatal("wrong execution window or partial fill", f)
		}
	}
	if a := r.ExitProgress; !a.Consistent || a.Completed != 1 || a.PartialFills != 2 || len(a.Pending) != 0 {
		t.Fatal("partial fills lost or duplicated the obligation", a)
	}
}

func TestBasketPositionDeadlineKeepsUnfilledExitVisible(t *testing.T) {
	fine := clockTape(15)
	stock := clockStock("A", fine[:10])
	foreign := clockStock("B", fine)
	foreign.WarmupBars = 15
	p := clockParams()
	p.PositionDeadlines = []BasketPositionDeadline{{Ticker: "A", SignalAt: fine[5].Begin, ExitAt: fine[10].Begin}}
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{stock, foreign}, p)
	if r.Full.InputError != "" || len(r.Positions) != 1 || len(r.Trades) != 0 || len(exitFilled(r)) != 0 || !r.ExitProgress.Consistent {
		t.Fatal("used a price from another instrument", r.Full, r.Positions, r.ExitProgress)
	}
	pending := r.ExitExecution.Pending
	if len(pending) != 1 || pending[0].Ticker != "A" || pending[0].Reason != basketDeadlineExitReason ||
		pending[0].DecisionBar != -1 || !pending[0].ReadyAt.Equal(fine[10].Begin) || len(r.ExitProgress.Pending) != 1 {
		t.Fatal("missing persistent clock exit", pending, r.ExitProgress)
	}
}

func TestBasketPositionDeadlineCancelsWorkingEntryRemainder(t *testing.T) {
	fine := clockTape(15)
	fine[5].Volume = 30
	p := clockParams()
	p.PositionDeadlines = []BasketPositionDeadline{{Ticker: "A", SignalAt: fine[5].Begin, ExitAt: fine[7].Begin}}
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, p)
	if r.Full.InputError != "" || len(r.Positions) != 0 || r.Clock == nil || len(r.Clock.Orders) != 1 || len(r.Trades) != 1 {
		t.Fatal("scheduled expiry did not close the partial position", r.Full, r.Positions, r.Clock)
	}
	order := r.Clock.Orders[0]
	if order.Filled != 3 || order.Cancelled != order.Submitted-3 || order.Remaining != 0 ||
		order.Reason != "position_deadline_before_entry" || !order.ClosedAt.Equal(fine[6].Begin) {
		t.Fatal("working remainder entered across the deadline", order)
	}
}
