package backtest

import (
	"encoding/json"
	"testing"
	"time"

	"tradertip/internal/moex"
)

// This same driver runs against the before and after source snapshots. Only
// the two new diagnostic result members are excluded from exact comparison.
// All other result members, including fills, risk, cash and journals, remain.
func TestBasketAdmissionLegacyParityEvidence(t *testing.T) {
	results := map[string]json.RawMessage{}
	emit := func(name string, r *BasketResult) {
		t.Helper()
		if r.Full.InputError != "" {
			t.Fatal(name, r.Full.InputError)
		}
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatal(err)
		}
		delete(object, "Admission")
		delete(object, "Compatibility")
		results[name], err = json.Marshal(object)
		if err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	for _, journal := range []bool{false, true} {
		for _, short := range []bool{false, true} {
			for _, filter := range []bool{false, true} {
				p := entryCausalParams()
				p.EntryJournal, p.Short = journal, short
				if filter {
					p.MinEntryPrice = 101
				}
				stock := BasketStock{Ticker: "A", Lot: 1, IntervalMinutes: 1,
					Candles: []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 99),
						entryCausalCandle(at.Add(2*time.Minute), 101, 101), entryCausalCandle(at.Add(3*time.Minute), 101, 101)}}
				ind := &clockControl{Buy: map[int]bool{1: true}, Sell: map[int]bool{3: true}}
				if short {
					ind.Buy, ind.Sell = ind.Sell, ind.Buy
				}
				name := "legacy"
				if journal {
					name += "_journal"
				}
				if short {
					name += "_short"
				}
				if filter {
					name += "_filter"
				}
				emit(name, RunBasket(ind, []BasketStock{stock}, p))
			}
		}
	}
	for _, name := range []string{"default", "denied", "zero_fill", "ai", "ttl"} {
		fine := clockTape(20)
		p := clockParams()
		ind := &clockControl{Buy: map[int]bool{1: true}, Sell: map[int]bool{3: true}}
		switch name {
		case "denied":
			p.MinEntryPrice = 101
		case "zero_fill":
			for i := 5; i < 10; i++ {
				fine[i].Volume = 0
			}
		case "ttl":
			p.Liquidity.EntryTTLMinutes = 3
			for i := 5; i < 8; i++ {
				fine[i].Volume = 10
			}
		}
		stock := clockStock("A", fine)
		if name == "ai" {
			ind.Buy = nil
			p.AIScoreMin = .6
			stock.AI = []float64{.95, 0, 0, 0}
		}
		emit("multiclock_"+name, RunBasket(ind, []BasketStock{stock}, p))
	}
	raw, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("AD1_PARITY=" + string(raw))
}
