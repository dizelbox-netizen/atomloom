package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

func cycleInputsFixture(t *testing.T) (*decisionEnvelope, decisionParameterAuditRecord, cycleInputsObservation) {
	t.Helper()
	_, _, events, profiles := marketRiskActualCycleFixture(t)
	records, err := readDecisionAudit(bytes.NewReader(events), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	var envelope *decisionEnvelope
	for _, record := range records {
		if record.Stage == "decision" {
			envelope = record.Envelope
		}
	}
	var row decisionParameterAuditRecord
	if err := json.Unmarshal(bytes.TrimSpace(profiles), &row); err != nil {
		t.Fatal(err)
	}
	var observation cycleInputsObservation
	if err := json.Unmarshal([]byte(row.CycleObservation), &observation); err != nil {
		t.Fatal(err)
	}
	return envelope, row, observation
}

func TestCycleInputsObserverDoesNotChangeBrokerReadsOrManualProposal(t *testing.T) {
	var first *PendingOrder
	for _, record := range []bool{false, true} {
		b := &marketRiskAuditBroker{decisionSandboxBroker: decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}}
		e := recoveryEngine(t, "", b, nil)
		e.SetManual(true)
		e.cfg.MaxShare = .2
		if record {
			if err := configureDecisionAudit(e, filepath.Join(t.TempDir(), "audit"), decisionParametersCode(), 8<<20); err != nil {
				t.Fatal(err)
			}
		}
		e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
		if record {
			if err := e.closeDecisionAudit(); err != nil {
				t.Fatal(err)
			}
		}
		pending := e.PendingOrders()
		if len(pending) != 1 || b.reads != 1 || b.buys+b.sells != 0 {
			t.Fatal("observation changed broker reads or proposal count")
		}
		if first == nil {
			first = pending[0]
		} else if first.Ticker != pending[0].Ticker || first.IsBuy != pending[0].IsBuy || first.Shares != pending[0].Shares || first.Price != pending[0].Price {
			t.Fatal("observation changed proposed trade")
		}
	}
}

func TestCycleInputsActualNativeBindingAndOwnedState(t *testing.T) {
	envelope, row, observation := cycleInputsFixture(t)
	if row.Schema != cycleInputsAuditSchema {
		t.Fatal("new sidecar schema missing")
	}
	result, err := verifyCycleInputs([]byte(row.Profile), envelope, row.CycleObservation)
	if err != nil || result == nil || !result.BrokerValuationVerified || result.SpendableRub != 10000 || result.CheckpointStatus != "PERSISTED" || result.FullProfileReady || result.ExecutionAuthorized {
		t.Fatal(err, result)
	}
	if result.FreshQuoteTimings != 1 {
		t.Fatal("actual quote receipt not bound", result)
	}
	observation.Account.Snapshot.Equity = 1
	again, err := verifyCycleInputs([]byte(row.Profile), envelope, row.CycleObservation)
	if err != nil || !reflect.DeepEqual(result, again) {
		t.Fatal("later state mutation changed retained receipt")
	}
}

func TestCycleInputsRejectRehashedForeignInputs(t *testing.T) {
	for _, kind := range []string{"cash", "equity", "positions", "ledger", "reserve", "reserve-order", "leverage", "risk-after", "risk-entry", "risk-config", "interleaved-risk", "checkpoint", "account-clock", "stale-account", "market-future", "capture-clock", "risk-receipt-clock", "account-expired-at-consumption"} {
		t.Run(kind, func(t *testing.T) {
			envelope, row, observation := cycleInputsFixture(t)
			switch kind {
			case "capture-clock":
				observation.ConsumedAt = time.Time{}
			case "risk-receipt-clock":
				observation.RiskReceivedAt = observation.ConsumedAt.Add(time.Second)
			case "account-expired-at-consumption":
				observation.ConsumedAt = observation.DecisionAt.Add(20 * time.Second)
			case "cash":
				observation.Account.Snapshot.AvailableCash = 9000
			case "equity":
				observation.Account.Snapshot.Equity = 11000
			case "positions":
				observation.Account.Snapshot.Positions = []broker.Position{{Ticker: "SBER", Qty: 1, AvgPrice: 100}}
			case "ledger":
				observation.Account.Ledger["SBER"] = cycleLedgerPosition{Quantity: 1, Average: 100}
			case "reserve":
				observation.Reservations.Value = 1
			case "reserve-order":
				observation.Reservations.Orders = []cycleReservationOrder{{ID: "test", OrderID: "test", Status: statusWorking, Shares: 2, Price: 100, IsBuy: true}}
			case "leverage":
				observation.ShortLeverage = 2
			case "risk-after":
				observation.RiskUpdate.After.DayPnL = -.5
			case "risk-entry":
				observation.RiskEntry.Result.Allow = !observation.RiskEntry.Result.Allow
			case "risk-config":
				observation.RiskEntry.Config.MaxDailyLoss = .9
			case "interleaved-risk":
				observation.RiskEntry.State.PeakEquity = 11000
			case "checkpoint":
				observation.CheckpointStatus = "FAILED"
			case "account-clock":
				observation.Account.CompletedAt = observation.DecisionAt.Add(time.Second)
			case "stale-account":
				observation.Account.Snapshot.RetrievedAt = observation.DecisionAt.Add(-16 * time.Second)
			case "market-future":
				q, err := envelope.Input.Quotes[0].restore()
				if err != nil {
					t.Fatal(err)
				}
				q.EntryMarket.ObservedAt = observation.DecisionAt.Add(time.Second)
				envelope.Input.Quotes[0], err = decisionQuoteSnapshot(q)
				if err != nil {
					t.Fatal(err)
				}
			}
			raw, _ := json.Marshal(observation)
			envelope.Input.CycleInputsID = researchstore.Hash(raw)
			if result, err := verifyCycleInputs([]byte(row.Profile), envelope, string(raw)); err == nil || result != nil {
				t.Fatal("rewritten predecision inputs passed", kind, result)
			}
		})
	}
}

func TestCycleInputsHandComputedReservationAndCash(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cost = execution.CostModel{CommissionPct: .01, SpreadPct: .02, SlippagePct: .03}
	e.pending = []*PendingOrder{
		{ID: "long", OrderID: "1", Status: statusPartial, Shares: 10, Filled: 4, Price: 100, IsBuy: true},
		{ID: "short", OrderID: "2", Status: statusWorking, Shares: 20, Filled: 5, Price: 50, Short: true},
		{ID: "exit", OrderID: "3", Status: statusWorking, Shares: 5, Price: 100},
		{ID: "proposal", Status: statusProposed, Shares: 100, Price: 100, IsBuy: true},
	}
	var observed cycleReservationObservation
	value := e.reservedObserved(&observed)
	// Six long shares *100*1.06 + fifteen outstanding short shares *50*1.06.
	if value != 1431 {
		t.Fatal("reservation arithmetic differs from hand calculation", value)
	}
	if again, err := reservationValue(observed); err != nil || again != value {
		t.Fatal("native reservation replay differs", again, err)
	}
	account := broker.AccountSnapshot{Cash: 10000, AvailableCash: 9400, BlockedCash: 600}
	if got := account.Spendable(value, 220, 220); got != 8129 {
		t.Fatal("blocked cash/local reserve overlap or collateral counted incorrectly", got)
	}
	if target := os.Getenv("TRADERTIP_CYCLE_INPUTS_EXPORT"); target != "" {
		if err := os.MkdirAll(target, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(map[string]any{"reservations": observed, "account": account, "short_notional": 220, "short_margin": 220, "expected_reserve": 1431, "expected_spendable": 8129, "synthetic_arithmetic_only": true})
		if err := os.WriteFile(filepath.Join(target, "reservation-vector.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	e.pending[0].Price = 9999
	if again, err := reservationValue(observed); err != nil || again != 1431 {
		t.Fatal("observation aliased pending order", again, err)
	}
}

func TestCycleInputsMultipleActualCyclesRetainEquityAndRiskRefusal(t *testing.T) {
	dir := t.TempDir()
	b := &marketRiskAuditBroker{decisionSandboxBroker: decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}}
	e := recoveryEngine(t, filepath.Join(dir, "state.json"), b, nil)
	e.SetManual(true)
	e.cfg.MaxShare = .2
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	for _, equity := range []float64{10000, 10100, 9500} {
		b.balance = equity
		e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	}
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
	result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20)
	if err != nil || len(result.Bindings) != 3 || b.reads != 3 || b.buys+b.sells != 0 {
		t.Fatal("multiple actual equity episodes not verified", err, result)
	}
	for i, allowed := range []bool{true, true, false} {
		if result.Bindings[i].Binding.CycleInputs.RiskEntryAllowed != allowed {
			t.Fatal("risk refusal lost", i, result)
		}
	}
	if target := os.Getenv("TRADERTIP_CYCLE_INPUTS_MULTI_EXPORT"); target != "" {
		if err := os.MkdirAll(target, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(result)
		for name, data := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles, "result.json": raw} {
			if err := os.WriteFile(filepath.Join(target, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestCycleInputsMissingAndDowngradedReceiptFailClosed(t *testing.T) {
	_, _, events, profiles := marketRiskActualCycleFixture(t)
	var row decisionParameterAuditRecord
	if err := json.Unmarshal(bytes.TrimSpace(profiles), &row); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"drop", "downgrade", "foreign"} {
		changed := row
		switch kind {
		case "drop":
			changed.CycleObservation = ""
		case "downgrade":
			changed.Schema = decisionParameterAuditSchema
			changed.CycleObservation = ""
		case "foreign":
			changed.CycleObservation += " "
		}
		changed.Digest, _ = parameterAuditDigest(changed)
		raw, _ := json.Marshal(changed)
		if _, err := verifyDecisionParameterAudit(events, append(raw, '\n'), decisionParametersCode(), 8<<20); err == nil {
			t.Fatal("incomplete sidecar passed", kind)
		}
	}
}

func TestCycleInputsCaptureBudgetCannotBecomeReducedProof(t *testing.T) {
	observation := &cycleInputsObservation{Schema: cycleInputsSchema, ShortPrices: map[string]float64{}}
	for i := 0; i < 6000; i++ {
		observation.Reservations.Orders = append(observation.Reservations.Orders, cycleReservationOrder{ID: string(bytes.Repeat([]byte("X"), 1000))})
	}
	raw := encodeCycleInputs(observation)
	var retained cycleInputsObservation
	if len(raw) > maxCycleInputsBytes || json.Unmarshal([]byte(raw), &retained) != nil || retained.Issue == "" {
		t.Fatal("capture budget created a supposedly complete partial proof")
	}
}

func TestCycleInputsAI2UsesBoundCaptureClockWithoutChangingDecisionArgument(t *testing.T) {
	_, envelope, raw := consumedAI2Fixture(t, true, true)
	originalAt := envelope.Input.At
	if _, err := verifyConsumedAI2(envelope, []string{raw}, originalAt.Add(-time.Second)); err == nil {
		t.Fatal("consumption clock moved backwards")
	}
	if _, err := verifyConsumedAI2(envelope, []string{raw}, originalAt.Add(2*time.Hour)); err == nil {
		t.Fatal("expired source certified at actual consumption")
	}
	if !envelope.Input.At.Equal(originalAt) {
		t.Fatal("original decision argument clock was replaced")
	}
}
