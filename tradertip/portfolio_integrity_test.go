package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestBrokerPortfolioSyncIsTransactionalAndOwnsItsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	p := NewBrokerPortfolio(path)
	input := []Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
	if err := p.Sync(input, 2000); err != nil {
		t.Fatal(err)
	}
	input[0].Qty = 500
	if p.Held("A") != 10 {
		t.Fatal("caller mutated cached broker snapshot")
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), -1} {
		if p.Sync(nil, bad) == nil {
			t.Fatal("invalid equity accepted")
		}
	}
	for _, bad := range [][]Position{
		{{Ticker: "A", Qty: 1, AvgPrice: math.NaN()}},
		{{Ticker: "A", Qty: 1, AvgPrice: 100}, {Ticker: "A", Qty: 1, AvgPrice: 100}},
		{{Ticker: "A", Qty: 1, AvgPrice: math.Inf(1)}},
	} {
		if p.Sync(bad, 2000) == nil {
			t.Fatal("invalid positions accepted")
		}
	}
	// A regular file used as parent produces a deterministic persistence failure.
	p.path = filepath.Join(path, "cannot-write.json")
	if p.Sync([]Position{{Ticker: "B", Qty: 1, AvgPrice: 200}}, 3000) == nil {
		t.Fatal("write unexpectedly succeeded")
	}
	if p.GetDeposit() != 2000 || p.Held("A") != 10 || p.Held("B") != 0 {
		t.Fatal("failed write published an uncommitted snapshot")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatal("failed update changed previous durable snapshot")
	}
}
