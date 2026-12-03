package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/trades"
)

type initialRiskFixtureBroker struct{ fillStopBroker }

func (b *initialRiskFixtureBroker) Buy(ticker string, shares int, limit float64) (*broker.Order, error) {
	o, err := b.fillStopBroker.Buy(ticker, shares, limit)
	if o != nil {
		fee := 0.0
		o.Commission = &fee
	}
	return o, err
}

func (b *initialRiskFixtureBroker) Sell(ticker string, shares int, limit float64) (*broker.Order, error) {
	o, err := b.fillStopBroker.Sell(ticker, shares, limit)
	if o != nil {
		fee := 0.0
		o.Commission = &fee
	}
	return o, err
}

func initialRiskNativeRegression(t *testing.T, actions []Action) trades.Trade {
	t.Helper()
	root := t.TempDir()
	b := &initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1}}
	e := fillStopEngine(t, filepath.Join(root, "engine.json"), b, false)
	s, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(s)
	for _, a := range actions {
		if a.IsBuy {
			a = freshnessAction(t, a, time.Now())
		}
		if err := e.place(context.Background(), a, nil); err != nil {
			t.Fatal("native fixture could not execute", err)
		}
	}
	rows, err := s.All()
	if err != nil || len(rows) != 1 {
		t.Fatal("native fixture closed history missing", len(rows), err)
	}
	if out := os.Getenv("TRADERTIP_INITIAL_RISK_EXPORT"); out != "" {
		folder := filepath.Join(out, "native", t.Name())
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		trade, err := json.Marshal(rows[0])
		if err != nil {
			t.Fatal(err)
		}
		input, err := json.Marshal(actions)
		if err != nil {
			t.Fatal(err)
		}
		files := map[string][]byte{"trade.json": trade, "actions.json": input}
		for name, source := range map[string]string{"fills.jsonl": filepath.Join(root, "engine.json.fills.jsonl"), "checkpoint.json": filepath.Join(root, "engine.json")} {
			value, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			files[name] = value
		}
		for name, value := range files {
			if err := os.WriteFile(filepath.Join(folder, name), value, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return rows[0]
}

// Only KF2 APIs: executable on the exact retained pre-fix source archive.
func TestInitialRiskTighterAdditionCannotRewritePastEntry(t *testing.T) {
	tr := initialRiskNativeRegression(t, []Action{
		{Ticker: "A", IsBuy: true, Shares: 5, Price: 100, StopDist: .02},
		{Ticker: "A", IsBuy: true, Shares: 5, Price: 102, StopDist: 2.0 / 102},
		{Ticker: "A", Shares: 10, Price: 100},
	})
	// Initial nominal risk: 5*(100-98) + 5*(102-100) = 20 RUB.
	// Net PnL with explicitly confirmed zero fees = -10 RUB, R = -.5.
	if tr.PnL != -10 || math.Abs(tr.RMultiple-(-.5)) > 1e-10 {
		t.Error("later tighter stop rewrote past initial risk", tr.PnL, tr.RMultiple, "want -10 RUB, -.5R")
	}
}

func TestInitialRiskPartialCloseAndAdditionKeepOriginalLegs(t *testing.T) {
	tr := initialRiskNativeRegression(t, []Action{
		{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02},
		{Ticker: "A", Shares: 4, Price: 101},
		{Ticker: "A", IsBuy: true, Shares: 4, Price: 110, StopDist: 10.0 / 110},
		{Ticker: "A", Shares: 10, Price: 100},
	})
	// Nominal risk = 10*2 + 4*10 = 60; net PnL = 4 - 40 = -36 RUB.
	if tr.PnL != -36 || math.Abs(tr.RMultiple-(-.6)) > 1e-10 {
		t.Error("partial-close history changed original risk budget", tr.PnL, tr.RMultiple, "want -36 RUB, -.6R")
	}
}

func TestInitialRiskLegacyStopMapCannotInventSource(t *testing.T) {
	root := t.TempDir()
	e := fillStopEngine(t, filepath.Join(root, "engine.json"), &fakeBroker{}, false)
	s, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(s)
	e.applyFill("A", true, 10, 100, 0, "legacy entry", "", nil, time.Now(), true)
	e.entryStops["A"] = .02 // a later scalar is not original order evidence
	e.applyFill("A", false, 10, 99, 0, "legacy exit", "", nil, time.Now(), true)
	rows, err := s.All()
	if err != nil || len(rows) != 1 {
		t.Fatal(err)
	}
	if rows[0].RMultiple != 0 {
		t.Error("legacy current stop invented an original risk denominator", rows[0].RMultiple)
	}
}
