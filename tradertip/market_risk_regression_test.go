package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategy"
)

type marketRiskAuditBroker struct {
	decisionSandboxBroker
	reads int
}

func (b *marketRiskAuditBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	b.reads++
	return broker.AccountSnapshot{AccountID: "synthetic-research", RetrievedAt: time.Now(), Equity: b.balance, Cash: b.balance,
		AvailableCash: b.balance, Positions: []broker.Position{}, Valuation: "broker_market"}, nil
}

func marketRiskActualCycleFixture(t *testing.T) (*Engine, *marketRiskAuditBroker, []byte, []byte) {
	t.Helper()
	dir := t.TempDir()
	b := &marketRiskAuditBroker{decisionSandboxBroker: decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}}
	e := recoveryEngine(t, filepath.Join(dir, "state.json"), b, nil)
	e.SetManual(true)
	e.cfg.MaxShare = .2
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	events, err := os.ReadFile(filepath.Join(dir, "audit/events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := os.ReadFile(filepath.Join(dir, "audit/parameter-profiles.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if b.reads != 1 || b.buys+b.sells != 0 || len(e.PendingOrders()) != 1 {
		t.Fatal("observation changed source reads, exposure or proposals", b.reads, e.PendingOrders())
	}
	return e, b, events, profiles
}

func TestMarketRiskActualCycleRetainsConsumedAccountRiskAndReservations(t *testing.T) {
	_, _, events, profiles := marketRiskActualCycleFixture(t)
	var row map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimSpace(profiles), &row); err != nil {
		t.Fatal(err)
	}
	var observation string
	if err := json.Unmarshal(row["cycleObservation"], &observation); err != nil || observation == "" {
		t.Fatal("actual Cycle lost the account, reservation and atomic risk inputs", err)
	}
	result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(result)
	if !bytes.Contains(raw, []byte(`"cycleInputs"`)) {
		t.Fatal("native verifier did not bind actual cycle inputs")
	}
	if result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved {
		t.Fatal("predecision evidence granted trading authority")
	}
	if target := os.Getenv("TRADERTIP_CYCLE_INPUTS_EXPORT"); target != "" {
		if err := os.MkdirAll(target, 0700); err != nil {
			t.Fatal(err)
		}
		for name, raw := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles, "result.json": raw} {
			if err := os.WriteFile(filepath.Join(target, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestMarketRiskInvalidReservationCannotPanicOrPermitNewRisk(t *testing.T) {
	for _, kind := range []string{"nil", "overfilled", "negative-fill", "no-broker-id", "nonfinite-price", "overflow"} {
		t.Run(kind, func(t *testing.T) {
			e := recoveryEngine(t, "", &fakeBroker{}, nil)
			p := &PendingOrder{ID: "synthetic", OrderID: "synthetic", Status: statusWorking, Shares: 10, Price: 100, IsBuy: true}
			switch kind {
			case "nil":
				p = nil
			case "overfilled":
				p.Filled = 11
			case "negative-fill":
				p.Filled = -1
			case "no-broker-id":
				p.OrderID = ""
			case "nonfinite-price":
				p.Price = math.NaN()
			case "overflow":
				p.Price = math.MaxFloat64
			}
			e.pending = []*PendingOrder{p}
			e.ledger["SBER"] = &ledgerPos{qty: 1, avg: 100}
			defer func() {
				if recover() != nil {
					t.Fatal("corrupt pending row crashed reservation read instead of holding new risk")
				}
			}()
			reserved := e.Reserved()
			if math.IsNaN(reserved) || math.IsInf(reserved, 0) {
				t.Fatal("invalid reservation escaped to account/API")
			}
			if err := e.checkAccountingOrder(Action{Ticker: "NEW", IsBuy: true, Shares: 1, Price: 100}); err == nil {
				t.Fatal("invalid reservations permitted new risk")
			}
			if err := e.checkAccountingOrder(Action{Ticker: "SBER", Shares: 1, Price: 100}); err != nil {
				t.Fatal("reservation hold blocked verified reduction", err)
			}
		})
	}
}
