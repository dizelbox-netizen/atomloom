package main

// Synthetic journal scenarios. A local status without a broker ID is not
// evidence that any historical FESH trade actually executed.
import (
	"reflect"
	"testing"
	"time"
	"tradertip/internal/broker"
)

func TestPhantomLedgerSweep(t *testing.T) {
	at := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	sale := func(id string, shares int) broker.Entry {
		return broker.Entry{Ticker: "A", Time: at.Add(time.Hour), OrderID: id, Shares: shares, Status: statusFilled}
	}
	tests := []struct {
		name        string
		qty, opened int
		entries     []broker.Entry
		want        bool
	}{
		{"AFKS partial 3200 plus 100 leaves 3100", 3100, 6400, []broker.Entry{sale("one", 3200), sale("two", 100)}, false},
		{"half exit leaves half", 3200, 6400, []broker.Entry{sale("one", 3200)}, false},
		{"small remainder after scale out", 1, 10, []broker.Entry{sale("one", 9)}, false},
		{"full close disagrees with positive checkpoint", 5, 10, []broker.Entry{sale("one", 10)}, true},
		{"full close through two independent orders", 5, 10, []broker.Entry{sale("one", 6), sale("two", 4)}, true},
		{"duplicate order observation", 5, 10, []broker.Entry{sale("one", 6), sale("one", 6)}, false},
		{"cumulative order observation", 5, 10, []broker.Entry{sale("one", 6), sale("one", 7)}, false},
		{"no lifecycle size", 5, 0, []broker.Entry{sale("one", 10)}, false},
		{"inconsistent lifecycle size", 5, 4, []broker.Entry{sale("one", 10)}, false},
		{"short checkpoint", -5, 10, []broker.Entry{sale("one", 10)}, false},
		{"no orders", 5, 10, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &engineStateJSON{Ledger: map[string]ledgerPosJSON{"A": {Qty: tt.qty, Opened: tt.opened, EntryTime: at}}}
			got := phantomLedgerTickers(st, tt.entries)
			if (len(got) > 0) != tt.want {
				t.Fatalf("got %v; want suspicion=%v", got, tt.want)
			}
		})
	}
	for _, mutate := range []struct {
		name   string
		change func(*broker.Entry)
	}{
		{"local label only", func(e *broker.Entry) { e.OrderID = "" }},
		{"before lifecycle", func(e *broker.Entry) { e.Time = at.Add(-time.Second) }},
		{"same timestamp cannot order events", func(e *broker.Entry) { e.Time = at }},
		{"working", func(e *broker.Entry) { e.Status = statusWorking }},
		{"buy", func(e *broker.Entry) { e.IsBuy = true }},
		{"short entry", func(e *broker.Entry) { e.Short = true }},
		{"different ticker", func(e *broker.Entry) { e.Ticker = "OTHER" }},
		{"negative shares", func(e *broker.Entry) { e.Shares = -10 }},
	} {
		t.Run(mutate.name, func(t *testing.T) {
			en := sale("id", 10)
			mutate.change(&en)
			st := &engineStateJSON{Ledger: map[string]ledgerPosJSON{"A": {Qty: 5, Opened: 10, EntryTime: at}}}
			if got := phantomLedgerTickers(st, []broker.Entry{en}); len(got) > 0 {
				t.Fatalf("unreliable event gave %v", got)
			}
		})
	}
	t.Run("later buy at a different price is still a buy", func(t *testing.T) {
		sell := sale("sale", 10)
		buy := broker.Entry{Ticker: "A", Time: at.Add(2 * time.Hour), IsBuy: true, Price: 1000, Status: statusFilled}
		st := &engineStateJSON{Ledger: map[string]ledgerPosJSON{"A": {Qty: 5, Opened: 10, EntryTime: at, Avg: 1}}}
		if got := phantomLedgerTickers(st, []broker.Entry{sell, buy}); len(got) > 0 {
			t.Fatal(got)
		}
	})
	t.Run("sorted output", func(t *testing.T) {
		st := &engineStateJSON{Ledger: map[string]ledgerPosJSON{"Z": {Qty: 5, Opened: 10, EntryTime: at}, "A": {Qty: 5, Opened: 10, EntryTime: at}}}
		a := sale("a", 10)
		z := sale("z", 10)
		z.Ticker = "Z"
		if got := phantomLedgerTickers(st, []broker.Entry{z, a}); !reflect.DeepEqual(got, []string{"A", "Z"}) {
			t.Fatal(got)
		}
	})
}

func TestPhantomLedgerSweepEmpty(t *testing.T) {
	if got := phantomLedgerTickers(nil, nil); len(got) > 0 {
		t.Fatal(got)
	}
	st := &engineStateJSON{Ledger: map[string]ledgerPosJSON{"A": {Qty: 9, Opened: 9}}}
	en := broker.Entry{Ticker: "A", OrderID: "id", Shares: 9, Status: statusFilled, Time: time.Now()}
	if got := phantomLedgerTickers(st, []broker.Entry{en}); len(got) > 0 {
		t.Fatalf("unknown lifecycle time gave %v", got)
	}
}
