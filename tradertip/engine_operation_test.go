package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func TestEngineLifetimeCancelledAdmissionHasNoLateWork(t *testing.T) {
	for _, route := range []string{"place", "confirm", "reduce", "cancel", "cancel-proposal", "sync", "observe", "replace", "automatic", "propose", "behavior"} {
		t.Run(route, func(t *testing.T) {
			b := &fakeBroker{}
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
			e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
			e.saveState()
			before := inspectionFiles(t, e.statePath)
			e.orderMu.Lock()
			ctx, cancel := context.WithCancel(context.Background())
			entered, done := make(chan struct{}), make(chan error, 1)
			go func() {
				close(entered)
				var err error
				switch route {
				case "place":
					err = e.place(ctx, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil)
				case "confirm":
					err = e.Confirm(ctx, "missing")
				case "reduce":
					err = e.ReducePosition(ctx, "A", 1, "long")
				case "cancel":
					_, err = e.CancelAllWorkingContext(ctx)
				case "cancel-proposal":
					err = e.CancelContext(ctx, "missing")
				case "sync":
					err = e.SyncWorking(ctx)
				case "observe":
					_, err = e.readReconciledAccount(ctx)
				case "replace":
					err = e.replaceOrderContext(ctx, &PendingOrder{Ticker: "A"})
				case "automatic":
					err = e.placeAutomatic(ctx, Action{Ticker: "A", Shares: 1, Price: 100})
				case "propose":
					err = e.proposeContext(ctx, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100})
				case "behavior":
					err = e.behaviorUpdateFromSource(ctx, &acknowledgementTrapSource{}, nil, time.Now(), 5)
				}
				done <- err
			}()
			<-entered
			cancel()
			var result error
			returned := false
			select {
			case result = <-done:
				returned = true
			case <-time.After(time.Second):
			}
			e.orderMu.Unlock()
			if !returned {
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Fatal("cleanup did not finish")
				}
				t.Fatal("cancelled admission kept waiting for order lock")
			}
			if !errors.Is(result, context.Canceled) {
				t.Fatal("cancel identity lost", result)
			}
			after := inspectionFiles(t, e.statePath)
			for name, raw := range before {
				if after[name] != raw {
					t.Fatal("cancelled queued request changed durable state", name)
				}
			}
			if b.buys+b.sells+b.cancels != 0 || len(e.pending) != 0 || e.ledger["A"].qty != 10 {
				t.Fatal("cancelled waiter performed work later")
			}
		})
	}
}

func TestEngineLifetimeMutexCancellationAndSerialization(t *testing.T) {
	var m operationMutex
	m.Lock()
	if m.TryLock() {
		t.Fatal("TryLock bypassed holder")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- m.LockContext(ctx) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled mutex waiter stuck")
	}
	m.Unlock()
	if !m.TryLock() {
		t.Fatal("cancelled waiter retained lock")
	}
	m.Unlock()
	var active, maxSeen atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := m.LockContext(context.Background()); err != nil {
				t.Error(err)
				return
			}
			n := active.Add(1)
			for old := maxSeen.Load(); n > old; old = maxSeen.Load() {
				if maxSeen.CompareAndSwap(old, n) {
					break
				}
			}
			active.Add(-1)
			m.Unlock()
		}()
	}
	wg.Wait()
	if maxSeen.Load() != 1 || active.Load() != 0 {
		t.Fatal("submission boundary lost exclusivity")
	}
	for i := 0; i < 100; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := m.LockContext(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal("pre-cancelled owner acquired lock", err)
		}
	}
	if !m.TryLock() {
		t.Fatal("pre-cancelled requests leaked ownership")
	}
	m.Unlock()
	if err := m.LockContext(nil); err == nil {
		t.Fatal("nil context acquired ownership")
	}
}

func TestEngineLifetimeBehaviorPublicationDoesNotOutliveCycle(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	source := &acknowledgementTrapSource{}
	e.orderMu.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, done := make(chan struct{}), make(chan error, 1)
	go func() {
		close(started)
		done <- e.behaviorUpdateFromSource(ctx, source, nil, time.Now(), 5)
	}()
	<-started
	select {
	case err := <-done:
		e.orderMu.Unlock()
		t.Fatal("publication bypassed the submission boundary", err)
	case <-time.After(25 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		e.orderMu.Unlock()
		if !errors.Is(err, context.Canceled) {
			t.Fatal("publication lost caller cancellation", err)
		}
	case <-time.After(time.Second):
		e.orderMu.Unlock()
		<-done
		t.Fatal("publication waited beyond the cancelled cycle")
	}
	if e.behDay != "" || len(e.behRuntime) != 0 || source.calls.Load() != 0 {
		t.Fatal("cancelled publication changed market context")
	}
}

type operationBudgetBroker struct {
	*snapshotBroker
	deadlines []time.Time
	positions []broker.Position
}

func (b *operationBudgetBroker) record(ctx context.Context) {
	d, _ := ctx.Deadline()
	b.deadlines = append(b.deadlines, d)
}
func (b *operationBudgetBroker) AccountSnapshotContext(ctx context.Context) (broker.AccountSnapshot, error) {
	b.record(ctx)
	return b.snapshotBroker.AccountSnapshot()
}
func (b *operationBudgetBroker) WorkingOrdersContext(ctx context.Context) ([]broker.Order, error) {
	b.record(ctx)
	return nil, nil
}
func (b *operationBudgetBroker) QuoteContext(ctx context.Context, ticker string) (broker.Quote, error) {
	b.record(ctx)
	return b.snapshotBroker.Quote(ticker)
}
func (b *operationBudgetBroker) PositionsContext(ctx context.Context) ([]broker.Position, error) {
	b.record(ctx)
	return b.positions, nil
}

func TestEngineLifetimePreflightSharesExistingFreshnessDeadline(t *testing.T) {
	for _, entry := range []bool{false, true} {
		for _, shortParent := range []bool{false, true} {
			t.Run(strings.Join([]string{map[bool]string{false: "reduction", true: "entry"}[entry], map[bool]string{false: "default", true: "parent"}[shortParent]}, "/"), func(t *testing.T) {
				e, existing, a := evidenceEngine(t, "", false)
				b := &operationBudgetBroker{snapshotBroker: existing.snapshotBroker}
				e.br = b
				ctx := context.Background()
				var stop context.CancelFunc
				if shortParent {
					ctx, stop = context.WithTimeout(ctx, time.Second)
					defer stop()
				}
				start := time.Now()
				if entry {
					_, _ = e.checkBrokerAccountEvidenceContext(ctx, a, false, positionObservationBasis{})
				} else {
					b.positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
					if err := e.checkBrokerReductionContext(ctx, Action{Ticker: "A", Shares: 1}, 10, positionObservationBasis{}); err != nil {
						t.Fatal(err)
					}
				}
				want := 2
				if entry {
					want = 3
				}
				if len(b.deadlines) != want {
					t.Fatal("fixture did not cover expected reads", len(b.deadlines))
				}
				for _, d := range b.deadlines {
					if d.IsZero() || d.After(start.Add(broker.AccountSnapshotTTL+100*time.Millisecond)) || !d.Equal(b.deadlines[0]) {
						t.Fatal("preflight renewed or omitted its shared deadline", b.deadlines)
					}
				}
				if shortParent {
					parent, _ := ctx.Deadline()
					if !parent.Equal(b.deadlines[0]) {
						t.Fatal("observation extended caller deadline")
					}
				}
			})
		}
	}
}

type batchBudgetBroker struct {
	fakeBroker
	deadlines     []time.Time
	state         *broker.OrderState
	cancelOnState context.CancelFunc
}

func (b *batchBudgetBroker) CancelOrderContext(ctx context.Context, _ string) error {
	d, _ := ctx.Deadline()
	b.deadlines = append(b.deadlines, d)
	b.cancels++
	return nil
}
func (b *batchBudgetBroker) OrderStateContext(ctx context.Context, _ string) (*broker.OrderState, error) {
	d, _ := ctx.Deadline()
	b.deadlines = append(b.deadlines, d)
	if b.cancelOnState != nil {
		b.cancelOnState()
	}
	if b.state != nil {
		return b.state, nil
	}
	return &broker.OrderState{Status: statusCanceled}, nil
}
func TestEngineLifetimeBatchDoesNotRenewCommandDeadline(t *testing.T) {
	b := &batchBudgetBroker{}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	addWorking(e, "one", "A", true, 1, 100)
	addWorking(e, "two", "B", true, 1, 100)
	start := time.Now()
	n, err := e.CancelAllWorkingContext(context.Background())
	if err != nil || n != 2 || b.cancels != 2 || len(b.deadlines) != 4 {
		t.Fatal("batch fixture failed", n, err, len(b.deadlines))
	}
	for _, d := range b.deadlines {
		if d.IsZero() || d.After(start.Add(broker.OperationTimeout+100*time.Millisecond)) || !d.Equal(b.deadlines[0]) {
			t.Fatal("command deadline reset across cancel/state RPCs")
		}
	}
}

func TestEngineLifetimeKnownFinalFillSurvivesCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fee := .4
	b := &batchBudgetBroker{state: &broker.OrderState{Status: statusCanceled, FilledShares: 4, Price: 100, Commission: &fee}, cancelOnState: cancel}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	addWorking(e, "entry", "A", true, 10, 100)
	p := e.pending[0]
	_, err := e.CancelTickerContext(ctx, "A")
	if err != nil || p.Filled != 4 || e.ledger["A"].qty != 4 || e.ledger["A"].commission != fee || b.cancels != 1 {
		t.Fatal("known fill/fee erased by operation cancellation", err)
	}
}

type cycleContextSource struct {
	cancel   context.CancelFunc
	deadline time.Time
	calls    int
}

func (s *cycleContextSource) Candles(ctx context.Context, _ string, _ int, _, _ time.Time) ([]moex.Candle, error) {
	s.calls++
	s.deadline, _ = ctx.Deadline()
	s.cancel()
	return nil, context.Canceled
}
func TestEngineLifetimeCycleUsesCooperativeBudget(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &cycleContextSource{cancel: cancel}
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	start := time.Now()
	e.Cycle(ctx, s, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	if s.calls != 1 || s.deadline.IsZero() || s.deadline.After(start.Add(maxCycleStuck-broker.OperationTimeout+100*time.Millisecond)) || !s.deadline.Before(start.Add(maxCycleStuck)) || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("actual cycle omitted deadline or performed work after cancellation")
	}
	shorter, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	child, done, err := engineCycleContext(shorter)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	a, _ := shorter.Deadline()
	d, _ := child.Deadline()
	if !a.Equal(d) {
		t.Fatal("cycle extended caller deadline")
	}
}

type cycleSlowQuotes struct{}

func (cycleSlowQuotes) Candles(ctx context.Context, ticker string, interval int, from, through time.Time) ([]moex.Candle, error) {
	if ticker == "SBER" {
		return (workflowTestSource{}).Candles(ctx, ticker, interval, from, through)
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

type cycleObservedAccount struct {
	*workflowTestBroker
	reads atomic.Int32
}

func (b *cycleObservedAccount) AccountSnapshotContext(ctx context.Context) (broker.AccountSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return broker.AccountSnapshot{}, err
	}
	b.reads.Add(1)
	return b.AccountSnapshot()
}

func TestEngineLifetimeQuoteDeadlinePreservesAccountAndHealthyDecision(t *testing.T) {
	for _, tc := range []struct {
		name        string
		healthy     bool
		unavailable bool
		state       string
		stage       string
		orders      int
	}{
		{name: "all quotes timed out", state: "completed", stage: "finished"},
		{name: "one fresh buy", healthy: true, state: "completed", stage: "finished", orders: 1},
		{name: "account unavailable", healthy: true, unavailable: true, state: "blocked", stage: "account"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &cycleObservedAccount{workflowTestBroker: &workflowTestBroker{cash: 10000, unavailable: tc.unavailable}}
			e := newExecutionTestEngine(EngineConfig{MaxShare: .1}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
			e.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
			ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
			defer stop()
			stocks := []Stock{{Ticker: "SLOW"}}
			buySignals := 0
			if tc.healthy {
				buySignals = 1
				stocks = append(stocks, Stock{Ticker: "SBER"})
			}
			e.Cycle(ctx, cycleSlowQuotes{}, mandatoryChoiceIndicator{strategy.Buy}, stocks, 1, 2, 0, 0)
			result, report := e.cycleStatusSnapshot()
			if b.reads.Load() == 0 || result.State != tc.state || result.Stage != tc.stage || (report == nil) != tc.unavailable ||
				!result.QuoteDeadlineReached || result.QuoteElapsedMS <= 0 || result.Quotes != len(stocks) || result.InvalidPrices != 1 || result.BuySignals != buySignals {
				t.Fatalf("unexpected result after quote timeout: %+v account reads=%d", result, b.reads.Load())
			}
			if b.requests != tc.orders || result.PlacementAttempts != tc.orders || result.PlacementOK != tc.orders {
				t.Fatal("unexpected number of orders after quote timeout", b.requests, result)
			}
			d := &dashboard{eng: e, br: b}
			response := httptest.NewRecorder()
			d.handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
			var orders ordersResp
			if err := json.Unmarshal(response.Body.Bytes(), &orders); err != nil || response.Code != http.StatusOK ||
				orders.Cycle.QuoteElapsedMS != result.QuoteElapsedMS || !orders.Cycle.QuoteDeadlineReached || len(orders.Orders) != tc.orders {
				t.Fatal("orders API lost quote timeout or submission outcome", response.Code, orders.Cycle, err)
			}
		})
	}
}

func TestEngineLifetimeCancelledMaintenancePreservesOrders(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	addWorking(e, "protection", "A", false, 10, 110)
	p := e.pending[0]
	p.Protect = true
	e.saveState()
	before := inspectionFiles(t, e.statePath)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.maintainPositionProtectsContext(ctx)
	if b.cancels+b.sells+b.buys != 0 || p.Status != statusWorking || p.Filled != 0 {
		t.Fatal("expired maintenance removed a protection")
	}
	after := inspectionFiles(t, e.statePath)
	for n, v := range before {
		if after[n] != v {
			t.Fatal("expired maintenance changed checkpoint")
		}
	}
}

type acknowledgementTrapSource struct{ calls atomic.Int32 }

func (s *acknowledgementTrapSource) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	s.calls.Add(1)
	return nil, errors.New("unexpected market refresh")
}
func TestEngineLifetimeAcknowledgementDoesNotRefreshWholeMarket(t *testing.T) {
	source := &acknowledgementTrapSource{}
	d := &dashboard{client: source, stocks: []Stock{{Ticker: "A"}}, pf: &Portfolio{}, ctx: context.Background(), interval: 5, history: 1}
	acknowledged := 0
	handler := d.apiPostHandler(func(context.Context, []byte) error { acknowledged++; return nil })
	w := httptest.NewRecorder()
	handler(w, httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{}`)))
	if acknowledged != 1 || w.Code != 200 || source.calls.Load() != 0 || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatal("known mutation acknowledgement waited for unrelated market I/O", w.Code, source.calls.Load())
	}
}
