package main

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
)

func TestProactiveImmediateFillKeepsItsOwnBranch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &partialThenFullBroker{}, nil)
	a := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, ProactBranch: "original", ProactMul: .5}
	if err := e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	if p := e.ledger["SBER"]; p.proactBranch != "original" || p.proactMul != .5 {
		t.Fatalf("immediate fill lost its strategy: branch=%q multiplier=%v", p.proactBranch, p.proactMul)
	}
}

func TestProactivePartialFillAttributionSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &partialThenFullBroker{}
	e := recoveryEngine(t, path, b, nil)
	a := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, ProactBranch: "original", ProactMul: .5}
	if err := e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if len(r.pending) != 1 || r.pending[0].ProactBranch != a.ProactBranch || r.pending[0].ProactMul != a.ProactMul {
		t.Fatal("order attribution lost in checkpoint")
	}
	r.refreshWorking(context.Background())
	r.refreshWorking(context.Background())
	if p := r.ledger[a.Ticker]; p.qty != 10 || p.proactBranch != a.ProactBranch || p.proactMul != a.ProactMul {
		t.Fatalf("position attribution lost: %+v", p)
	}
	j, err := readOrderFillJournal(context.Background(), path+".fills.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	f := j.Orders["partial-full"]
	if f.RecordedDeltas != 2 || f.ProactBranch != a.ProactBranch || f.ProactMul != a.ProactMul {
		t.Fatalf("fill attribution lost or duplicated: %+v", f)
	}
}

type proactiveDeferredBroker struct {
	fakeBroker
	state broker.OrderState
}

func (b *proactiveDeferredBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	return &broker.Order{ID: "deferred", Ticker: t, IsBuy: true, Shares: s, Price: p, Status: broker.StatusWorking}, nil
}
func (b *proactiveDeferredBroker) OrderState(string) (*broker.OrderState, error) {
	return &b.state, nil
}

func TestProactiveDeferredFillAfterRestart(t *testing.T) {
	for _, branch := range []string{"branch", ""} {
		t.Run(branch, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &proactiveDeferredBroker{state: broker.OrderState{Status: broker.StatusFilled, FilledShares: 10, Price: 100}}
			e := recoveryEngine(t, path, b, nil)
			a := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, ProactBranch: branch, ProactMul: .5}
			if err := e.place(context.Background(), a, nil); err != nil {
				t.Fatal(err)
			}
			if len(e.cfg.ProactBranches) != 0 {
				t.Fatal("unfilled order labeled a position")
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			r.refreshWorking(context.Background())
			if p := r.ledger["SBER"]; p.qty != 10 || p.proactBranch != branch || p.proactMul != .5 {
				t.Fatalf("first deferred fill lost attribution: %+v", p)
			}
		})
	}
}

func TestProactiveCanceledOrderCannotLabelLaterPurchase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &proactiveDeferredBroker{state: broker.OrderState{Status: statusCanceled}}
	e := recoveryEngine(t, path, b, nil)
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, ProactBranch: "canceled", ProactMul: .5}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.CancelTicker("SBER"); err != nil {
		t.Fatal(err)
	}
	e.br = &partialThenFullBroker{}
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	if p := e.ledger["SBER"]; p.proactBranch != "" || p.proactMul != 0 || len(e.cfg.ProactBranches) != 0 {
		t.Fatal("unrelated entry inherited canceled branch")
	}
}

func TestProactiveUncertainIntentRetainsAttributionWithoutPosition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &identityBroker{t: t, path: path, outcome: "timeout"}
	e := recoveryEngine(t, path, b, nil)
	a := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, ProactBranch: "unknown", ProactMul: .5}
	if err := e.place(context.Background(), a, nil); err == nil {
		t.Fatal("missing uncertain error")
	}
	intents, err := readPendingSubmissions(path + ".submissions.jsonl")
	if err != nil || len(intents) != 1 || intents[0].ProactBranch != a.ProactBranch || intents[0].ProactMul != a.ProactMul {
		t.Fatalf("lost intent attribution: %+v %v", intents, err)
	}
	if len(e.cfg.ProactBranches) != 0 || e.ledger["SBER"] != nil {
		t.Fatal("unknown request fabricated a position")
	}
}

func TestProactiveAdditionalFillDoesNotRelabelPosition(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
	e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100, proactBranch: "first", proactMul: .5}
	e.cfg.ProactBranches = map[string]string{"SBER": "first"}
	o := &orderFillEvidence{OrderID: "second", Ticker: "SBER", Buy: true, RequestedShares: 5, CumulativeShares: 5, CumulativeNotional: 500, ProactBranch: "second", ProactMul: .7}
	e.applyFillRecordedSerial("SBER", true, 5, 100, 0, "test", "", nil, time.Now(), false, "broker", o)
	if p := e.ledger["SBER"]; p.proactBranch != "first" || p.proactMul != .5 {
		t.Fatal("additional order rewrote opening attribution")
	}
}

func TestProactiveOrderMetadataValidatedBeforeSubmission(t *testing.T) {
	for _, mul := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		b := &fakeBroker{}
		e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
		if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, ProactBranch: "branch", ProactMul: mul}, nil); err == nil || b.buys != 0 {
			t.Fatal("invalid metadata reached broker")
		}
	}
}

func TestProactiveFillJournalRejectsChangedOrderAttribution(t *testing.T) {
	a, b := evidenceRecord("same", 4, 4, 100, 400, 1, 1), evidenceRecord("same", 6, 10, 100, 1000, 1, 2)
	a.Order.ProactBranch, a.Order.ProactMul = "first", .5
	b.Order.ProactBranch, b.Order.ProactMul = "second", .5
	path := filepath.Join(t.TempDir(), "fills.jsonl")
	writeEvidence(t, path, a, b)
	if _, err := readOrderFillJournal(context.Background(), path); err == nil {
		t.Fatal("changed attribution accepted")
	}
}

func TestProactiveProposedOrderRetainsLatestAttribution(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &partialThenFullBroker{}, nil)
	e.rk = risk.New(risk.Config{TradeOnGap: true}) // Synthetic broker: test is independent of wall-clock session.
	a := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, ProactBranch: "old", ProactMul: .3}
	e.propose(a)
	a.ProactBranch, a.ProactMul = "new", .5
	e.propose(a)
	if len(e.pending) != 1 {
		t.Fatal("duplicate proposal")
	}
	if err := e.Confirm(context.Background(), e.pending[0].ID); err != nil {
		t.Fatal(err)
	}
	if p := e.ledger["SBER"]; p.proactBranch != "new" || p.proactMul != .5 {
		t.Fatal("confirmation lost updated attribution")
	}
}
