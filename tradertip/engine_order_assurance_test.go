package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"tradertip/internal/broker"
)

// Existing cancellation tests model "no additional fills during cancellation".
// Make that assumption an explicit final-state fixture; leave minimal brokers
// unchanged so unsupported capabilities continue to exercise fail-closed paths.
type assuredCancellationFixture struct {
	broker.Broker
	mu        sync.Mutex
	states    map[string]broker.OrderState
	cancelled map[string]bool
}

func (*assuredCancellationFixture) offlineEntryTimingFixture() {}

func (b *assuredCancellationFixture) CancelOrder(id string) error {
	if err := b.Broker.CancelOrder(id); err != nil {
		return err
	}
	b.mu.Lock()
	b.cancelled[id] = true
	b.mu.Unlock()
	return nil
}

func (b *assuredCancellationFixture) OrderState(id string) (*broker.OrderState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	state, ok := b.states[id]
	if !ok {
		return nil, fmt.Errorf("no explicit final-state fixture for %s", id)
	}
	if b.cancelled[id] {
		state.Status = statusCanceled
	}
	return &state, nil
}

func assureCancelledOrderFixture(t *testing.T, e *Engine) {
	t.Helper()
	if _, ok := e.br.(interface{ offlineEntryTimingFixture() }); !ok {
		t.Fatal("cancellation fixture requires an existing deterministic offline broker")
	}
	if _, ok := e.br.(detailedOrderBroker); ok {
		t.Fatal("fixture must not replace an existing detailed adapter")
	}
	if _, ok := e.br.(broker.ContextDetailedOrderBroker); ok {
		t.Fatal("fixture must not replace an existing contextual adapter")
	}
	b := &assuredCancellationFixture{Broker: e.br, states: map[string]broker.OrderState{}, cancelled: map[string]bool{}}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
		if p.OrderID == "" {
			continue
		}
		if _, duplicate := b.states[p.OrderID]; duplicate {
			t.Fatal("ambiguous fixture order ID")
		}
		price := p.Price
		if p.Filled > 0 && p.FilledNotional > 0 {
			price = p.FilledNotional / float64(p.Filled)
		}
		var fee *float64
		if p.FeeSource == "broker" {
			value := p.FilledCommission
			fee = &value
		}
		b.states[p.OrderID] = broker.OrderState{Status: p.Status, FilledShares: p.Filled, Price: price, Commission: fee}
	}
	e.br = b
}

type assuranceLegacyBroker struct {
	fakeBroker
	state    *broker.OrderState
	stateErr error
	reads    int
	onRead   func()
}

func (b *assuranceLegacyBroker) OrderState(string) (*broker.OrderState, error) {
	b.reads++
	if b.onRead != nil {
		b.onRead()
	}
	return b.state, b.stateErr
}

type assuranceContextBroker struct{ *assuranceLegacyBroker }

func (b *assuranceContextBroker) OrderStateContext(context.Context, string) (*broker.OrderState, error) {
	// Intentionally leaves dispatch cancellation to the engine contract.
	return b.OrderState("fixture-order")
}

func TestOrderAssuranceNoDetailedStateCannotEraseCancelledOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &fakeBroker{}
	e := recoveryEngine(t, path, b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	addWorking(e, "pending-buy", "A", true, 5, 100)
	p := e.pending[0]
	e.saveState()
	n, err := e.CancelTickerContext(context.Background(), "A")
	if err == nil || n != 0 || len(e.pending) != 1 || p.Status != statusWorking || p.Filled != 0 || e.ledger["A"].qty != 10 {
		t.Fatalf("acknowledgement erased unconfirmed final state: cancelled=%d err=%v pending=%d status=%s filled=%d", n, err, len(e.pending), p.Status, p.Filled)
	}
	if b.cancels != 1 || b.buys+b.sells != 0 || !e.uncertainTickers["A"] || e.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("unknown cancellation did not block replacement/new account risk")
	}
	restored := recoveryEngine(t, path, b, nil)
	restored.RestoreState()
	if len(restored.pending) != 1 || restored.pending[0].OrderID != p.OrderID || !restored.uncertainTickers["A"] || restored.ledger["A"].qty != 10 {
		t.Fatal("restart lost uncertainty or original holdings")
	}
}

func TestOrderAssuranceMissingFinalStateBlocksUrgentReplacement(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	addWorking(e, "limit-exit", "A", false, 10, 100)
	p := e.pending[0]
	a := Action{Ticker: "A", Shares: 10}
	e.orderMu.Lock()
	_, err := e.prepareUrgentExitSerial(context.Background(), &a, nil)
	e.orderMu.Unlock()
	if err == nil || p.Status != statusWorking || p.Filled != 0 || !e.uncertainTickers["A"] || b.cancels != 1 || b.sells+b.buys != 0 {
		t.Fatalf("unverified cancellation permitted replacement: err=%v status=%s shares=%d", err, p.Status, a.Shares)
	}
}

func TestOrderAssurancePreCancelledReadNeverDispatches(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "native"}[native], func(t *testing.T) {
			base := &assuranceLegacyBroker{state: &broker.OrderState{Status: statusCanceled}}
			var br broker.Broker = base
			if native {
				br = &assuranceContextBroker{base}
			}
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), br, nil)
			addWorking(e, "order", "A", true, 5, 100)
			p := e.pending[0]
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			err := e.refreshFinalFillContext(ctx, p)
			if !errors.Is(err, context.Canceled) || base.reads != 0 || p.Status != statusWorking || !e.uncertainTickers["A"] {
				t.Fatalf("pre-cancelled confirmation reached adapter or lost hold: reads=%d err=%v status=%s", base.reads, err, p.Status)
			}
		})
	}
}

func TestOrderAssuranceLateValidFillIsPreservedExactlyOnceWithoutClearingHold(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "native"}[native], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			fee := .3
			base := &assuranceLegacyBroker{state: &broker.OrderState{Status: statusCanceled, FilledShares: 3, Price: 101, Commission: &fee}, onRead: cancel}
			var br broker.Broker = base
			if native {
				br = &assuranceContextBroker{base}
			}
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, br, nil)
			addWorking(e, "order", "A", true, 5, 100)
			p := e.pending[0]
			e.mu.Lock()
			e.uncertainExecutionLocked("A", p.OrderID)
			e.mu.Unlock()
			if err := e.refreshFinalFillContext(ctx, p); err != nil {
				t.Fatal("known late financial fact discarded", err)
			}
			if ctx.Err() == nil || base.reads != 1 || p.Filled != 3 || p.Status != statusCanceled || e.ledger["A"].qty != 3 || e.ledger["A"].avg != 101 || e.ledger["A"].commission != fee || !e.uncertainTickers["A"] {
				t.Fatal("late fill/fee/hold changed")
			}
			if err := e.refreshFinalFillContext(context.Background(), p); err != nil || e.ledger["A"].qty != 3 || e.ledger["A"].commission != fee {
				t.Fatal("repeated observation duplicated accounting", err)
			}
			restored := recoveryEngine(t, path, br, nil)
			restored.RestoreState()
			if restored.ledger["A"].qty != 3 || restored.ledger["A"].avg != 101 || restored.ledger["A"].commission != fee || !restored.uncertainTickers["A"] || restored.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1}) == nil {
				t.Fatal("restart lost accounting or admitted new risk")
			}
		})
	}
}

func TestOrderAssuranceNilContextDoesNotPanicOrDispatch(t *testing.T) {
	b := &assuranceLegacyBroker{state: &broker.OrderState{Status: statusCanceled}}
	e := recoveryEngine(t, "", b, nil)
	if _, err := e.readOrderStateContext(nil, "order"); err == nil || b.reads != 0 {
		t.Fatal("nil context dispatched or succeeded")
	}
}

func TestOrderAssuranceMalformedLateReplyCannotChangeAccounting(t *testing.T) {
	for _, kind := range []string{"status", "quantity", "commission", "transport"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			fee := .3
			b := &assuranceLegacyBroker{state: &broker.OrderState{Status: statusCanceled, FilledShares: 3, Price: 101, Commission: &fee}, onRead: cancel}
			switch kind {
			case "status":
				b.state.Status = "unrecognised"
			case "quantity":
				b.state.FilledShares = 6
			case "commission":
				fee = -1
			case "transport":
				b.stateErr = context.DeadlineExceeded
			}
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, b, nil)
			addWorking(e, "order", "A", true, 5, 100)
			p := e.pending[0]
			if err := e.refreshFinalFillContext(ctx, p); err == nil || p.Filled != 0 || p.Status != statusWorking || e.ledger["A"] != nil || !e.uncertainTickers["A"] {
				t.Fatal("invalid late reply consumed as financial fact")
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if r.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1}) == nil {
				t.Fatal("restart cleared malformed reply hold")
			}
		})
	}
}

func TestOrderAssuranceExportIndependentScenarios(t *testing.T) {
	cases := map[string]any{}
	for _, buy := range []bool{true, false} {
		name := map[bool]string{true: "late_buy", false: "late_reduction"}[buy]
		ctx, cancel := context.WithCancel(context.Background())
		price, fee := 101., .3
		if !buy {
			price = 110
		}
		b := &assuranceLegacyBroker{state: &broker.OrderState{Status: statusCanceled, FilledShares: 3, Price: price, Commission: &fee}, onRead: cancel}
		path := filepath.Join(t.TempDir(), "engine.json")
		e := recoveryEngine(t, path, b, nil)
		if !buy {
			e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100, commission: 1}
		}
		addWorking(e, "order", "A", buy, 5, 100)
		p := e.pending[0]
		e.mu.Lock()
		e.uncertainExecutionLocked("A", p.OrderID)
		e.mu.Unlock()
		e.saveState()
		snapshot := func(engine *Engine) map[string]any {
			lp := engine.ledger["A"]
			return map[string]any{"quantity": lp.qty, "average": lp.avg, "realized": lp.realized, "commission": lp.commission,
				"uncertain": engine.uncertainTickers["A"], "entry_blocked": engine.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1}) != nil}
		}
		if err := e.refreshFinalFillContext(ctx, p); err != nil {
			t.Fatal(err)
		}
		cancel()
		after := snapshot(e)
		journal, err := os.ReadFile(path + ".fills.jsonl")
		if err != nil {
			t.Fatal(err)
		}
		if err = e.refreshFinalFillContext(context.Background(), p); err != nil {
			t.Fatal(err)
		}
		repeated := snapshot(e)
		journalAgain, err := os.ReadFile(path + ".fills.jsonl")
		if err != nil || !bytes.Equal(journal, journalAgain) {
			t.Fatal("duplicate read changed fill journal")
		}
		r := recoveryEngine(t, path, b, nil)
		r.RestoreState()
		cases[name] = map[string]any{"after": after, "repeated": repeated, "restored": snapshot(r), "journal": json.RawMessage(bytes.TrimSpace(journal)), "journal_unchanged": true, "context_cancelled": ctx.Err() != nil}
	}
	raw, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("OOA1_ACCOUNTING=%s", raw)
}
