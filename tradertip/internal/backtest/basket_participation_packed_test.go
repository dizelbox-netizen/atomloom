package backtest

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

func TestBasketPackedParticipationKeepsEveryObservationAndConsumption(t *testing.T) {
	cfg := BasketParticipationConfig{SourceMinutes: 1, WindowMinutes: 5, Participation: .4, Availability: .5, Lots: map[string]int{"B": 10, "A": 10}, Journal: true}
	full, err := NewBasketParticipationBudget(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.CompactJournal = true
	packed, err := NewBasketParticipationBudget(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		at := participationAt().Add(time.Duration(i) * time.Minute)
		volume := 100 + i
		for _, ticker := range []string{"B", "A"} {
			var expected BasketParticipationWindow
			for n, budget := range []*BasketParticipationBudget{full, packed} {
				window, err := budget.Observe(ticker, at, volume, at.Add(time.Minute))
				if err != nil {
					t.Fatal(err)
				}
				if n == 0 {
					expected = window
				} else if window != expected {
					t.Fatal("encoding changed the available volume")
				}
				if err := budget.Consume(ticker, at, 10); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	a, b := full.Snapshot(), packed.Snapshot()
	if !reflect.DeepEqual(b.Packed.Tickers, []string{"A", "B"}) || len(b.Windows) != 0 || len(b.Consumptions) != 0 || b.ObservedWindows != a.ObservedWindows || b.ConsumedShares != a.ConsumedShares || b.ConsumptionCalls != a.ConsumptionCalls {
		t.Fatal("packed journal lost records")
	}
	for i, w := range a.Windows {
		row := b.Packed.Windows[i]
		if b.Packed.Tickers[row[0]] != w.Ticker || row[1] != w.Begin.Unix() || row[2] != w.ObservedVolume {
			t.Fatal("observation cannot be restored", i)
		}
	}
	for i, u := range a.Consumptions {
		row := b.Packed.Consumptions[i]
		if b.Packed.Tickers[row[0]] != u.Ticker || row[1] != u.Begin.Unix() || row[2] != int64(u.Shares) {
			t.Fatal("consumption cannot be restored", i)
		}
	}
	b.Packed.Windows[0][2], b.Packed.Consumptions[0][2], b.Packed.Tickers[0] = 0, 0, "MUTATED"
	if after := packed.Snapshot(); after.Packed.Windows[0][2] != 100 || after.Packed.Consumptions[0][2] != 10 || after.Packed.Tickers[0] != "A" {
		t.Fatal("packed snapshot aliases internal state")
	}
	rawA, _ := json.Marshal(a)
	rawB, _ := json.Marshal(packed.Snapshot())
	if len(rawB) >= len(rawA)/4 {
		t.Fatalf("packed audit did not reduce redundant fields: %d vs %d", len(rawB), len(rawA))
	}
}

func TestBasketPackedParticipationChangesNoPortfolioEconomics(t *testing.T) {
	fine := clockTape(15)
	fine[5].Volume, fine[6].Volume, fine[6].Low = 30, 20, 40
	p := clockParams()
	p.Cost.CommissionPct, p.IntraBarStopTake = .001, true
	s := clockStock("A", fine)
	full := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{s}, p)
	p.Liquidity.CompactParticipationAudit = true
	packed := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{s}, p)
	if packed.Full.InputError != "" || full.Full.InputError != "" || packed.Cash != full.Cash || math.Abs(packed.Full.Capital-full.Full.Capital) > 1e-10 || !reflect.DeepEqual(packed.Trades, full.Trades) || !reflect.DeepEqual(packed.Accounting, full.Accounting) || !reflect.DeepEqual(packed.EntryEvents, full.EntryEvents) || !reflect.DeepEqual(packed.ExitEvents, full.ExitEvents) || !reflect.DeepEqual(packed.Clock, full.Clock) || !reflect.DeepEqual(packed.LiquidityExecution.Requests, full.LiquidityExecution.Requests) || !reflect.DeepEqual(packed.LiquidityExecution.Attempts, full.LiquidityExecution.Attempts) {
		t.Fatal("audit format changed money, orders or fills")
	}
	if packed.LiquidityExecution.Participation.Packed == nil {
		t.Fatal("explicit compact journal not applied")
	}
}

func TestBasketPackedParticipationRequiresExplicitJournalAndPeriod(t *testing.T) {
	if _, err := NewBasketParticipationBudget(BasketParticipationConfig{SourceMinutes: 1, WindowMinutes: 5, Participation: 1, Availability: 1, Lots: map[string]int{"A": 1}, CompactJournal: true}); err == nil {
		t.Fatal("compact flag silently ignored without a journal")
	}
	p := clockParams()
	p.Liquidity.CompactParticipationAudit, p.EntryJournal = true, false
	if a := ValidateBasketInputs([]BasketStock{clockStock("A", clockTape(15))}, p); a.FatalCount == 0 {
		t.Fatal("compact execution admitted without a journal")
	}
}
