package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// No network client and no production application mode. Every amount is fixed
// by the preregistered scenario, including a gap below the local stop.
type positionFlowBroker struct {
	mu               sync.Mutex
	cash, mark       float64
	qty, buys, sells int
	order            *broker.Order
	offline          bool
}

func (b *positionFlowBroker) Name() string { return "SYNTHETIC POSITION FLOW" }
func (b *positionFlowBroker) Accounts() ([]broker.Account, error) {
	return []broker.Account{{ID: "fixture"}}, nil
}
func (b *positionFlowBroker) Lot(string) int             { return 1 }
func (b *positionFlowBroker) MarketOrderSupported() bool { return true }
func (b *positionFlowBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.offline {
		return broker.AccountSnapshot{}, fmt.Errorf("synthetic account outage")
	}
	ps := []broker.Position{}
	if b.qty != 0 {
		ps = append(ps, broker.Position{Ticker: "SBER", Qty: b.qty, AvgPrice: 100})
	}
	blocked := 0.0
	if b.order != nil && b.order.Status == broker.StatusPartial {
		blocked = float64(b.order.Shares-b.order.FilledShares) * 100 * 1.001
	}
	return broker.AccountSnapshot{AccountID: "fixture", RetrievedAt: time.Now(), Valuation: "broker_market",
		Equity: b.cash + float64(b.qty)*b.mark, Cash: b.cash, BlockedCash: blocked, AvailableCash: b.cash - blocked, Positions: ps}, nil
}
func (b *positionFlowBroker) Positions() ([]broker.Position, error) {
	s, err := b.AccountSnapshot()
	return s.Positions, err
}
func (b *positionFlowBroker) Balance() (float64, error) {
	s, err := b.AccountSnapshot()
	return s.Cash, err
}
func (b *positionFlowBroker) Quote(string) (broker.Quote, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return broker.Quote{At: time.Now(), Bid: b.mark, Ask: b.mark}, nil
}
func (b *positionFlowBroker) WorkingOrders() ([]broker.Order, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.order != nil && b.order.Status == broker.StatusPartial {
		return []broker.Order{*b.order}, nil
	}
	return []broker.Order{}, nil
}
func (b *positionFlowBroker) Buy(ticker string, n int, price float64) (*broker.Order, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ticker != "SBER" || n != 10 || price != 100 || b.buys != 0 {
		return nil, fmt.Errorf("unexpected fixture buy")
	}
	b.buys++
	fee := .4
	b.qty, b.cash = 4, b.cash-400-fee
	b.order = &broker.Order{ID: "flow-buy", Ticker: ticker, IsBuy: true, Shares: n, Price: price, FilledShares: 4, FilledPrice: 100, Commission: &fee, Status: broker.StatusPartial}
	copy := *b.order
	return &copy, nil
}
func (b *positionFlowBroker) complete() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.order == nil || b.order.Status != broker.StatusPartial {
		return
	}
	b.qty, b.cash = 10, b.cash-600-.6
	fee := 1.0
	b.order.FilledShares, b.order.Commission, b.order.Status = 10, &fee, broker.StatusFilled
}
func (b *positionFlowBroker) OrderState(id string) (*broker.OrderState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if id != "flow-buy" || b.order == nil {
		return nil, fmt.Errorf("unknown synthetic order")
	}
	return &broker.OrderState{Status: b.order.Status, FilledShares: b.order.FilledShares, Price: b.order.FilledPrice, Commission: b.order.Commission}, nil
}
func (b *positionFlowBroker) OrderStatus(id string) (string, error) {
	s, err := b.OrderState(id)
	if err != nil {
		return "", err
	}
	return s.Status, nil
}
func (b *positionFlowBroker) CancelOrder(string) error {
	return fmt.Errorf("fixture has no cancellable order at this phase")
}
func (b *positionFlowBroker) Sell(ticker string, n int, price float64) (*broker.Order, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ticker != "SBER" || n != 10 || b.qty != 10 || price != 0 || b.mark != 97 {
		return nil, fmt.Errorf("unexpected fixture stop sale")
	}
	b.sells++
	fee := .97
	b.qty, b.cash = 0, b.cash+970-fee
	return &broker.Order{ID: "flow-stop", Ticker: ticker, Shares: n, Price: 0, FilledShares: n, FilledPrice: 97, Commission: &fee, Status: broker.StatusFilled}, nil
}

type positionFlowSource struct{ broker *positionFlowBroker }

func (s positionFlowSource) Candles(ctx context.Context, ticker string, interval int, from, to time.Time) ([]moex.Candle, error) {
	rows, err := (workflowTestSource{}).Candles(ctx, ticker, interval, from, to)
	s.broker.mu.Lock()
	price := s.broker.mark
	s.broker.mu.Unlock()
	for i := range rows {
		rows[i].Open, rows[i].High, rows[i].Low, rows[i].Close = price, price, price, price
	}
	return rows, err
}

type positionFlowFixture struct {
	d     *dashboard
	br    *positionFlowBroker
	src   positionFlowSource
	state string
}

func newPositionFlowFixture(t *testing.T) *positionFlowFixture {
	t.Helper()
	root := t.TempDir()
	b := &positionFlowBroker{cash: 20000, mark: 100}
	e := newExecutionTestEngine(EngineConfig{Manual: true, MinStopPct: .02, MaxShare: .05}, b, broker.NewJournal(""), nil, execution.CostModel{CommissionPct: .001}, false)
	state := filepath.Join(root, "engine.json")
	e.SetStatePath(state)
	store, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(store)
	src := positionFlowSource{b}
	stocks := []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}
	ind := mandatoryChoiceIndicator{strategy.Buy}
	e.Cycle(context.Background(), src, ind, stocks, 1, 2, 0, 0)
	if ps := e.PendingOrders(); len(ps) != 1 || ps[0].Shares != 10 {
		t.Fatalf("fixture did not create the preregistered proposal: %+v", ps)
	}
	quotes, _ := fetchAllQuotes(context.Background(), src, ind, stocks, 1, 2, 0, 0, 0, 0, 0, 0, false, 0, false)
	d := &dashboard{eng: e, br: b, jn: e.jn, tr: store, allTr: store, ctx: context.Background(), account: "fixture", hub: newRealtimeHub(),
		pf: &Portfolio{Deposit: 20000, Positions: []Position{{Ticker: "SBER", Qty: 999, AvgPrice: 777}}}, stocks: stocks, quotes: quotes,
		client: src, histClient: src, ind: ind, interval: 1, history: 2, histCache: map[string]histEntry{}, tuneDataDir: filepath.Join(root, "tune")}
	return &positionFlowFixture{d, b, src, state}
}
func (f *positionFlowFixture) complete() {
	f.br.complete()
	f.d.eng.refreshWorking(context.Background())
	f.d.eng.refreshWorking(context.Background())
}
func (f *positionFlowFixture) stop() {
	f.br.mu.Lock()
	f.br.mark = 97
	f.br.mu.Unlock()
	f.d.eng.Cycle(context.Background(), f.src, mandatoryChoiceIndicator{strategy.Hold}, f.d.stocks, 1, 2, 0, 0)
}
func (f *positionFlowFixture) capture(t *testing.T, label, route string, out any) []byte {
	t.Helper()
	w := httptest.NewRecorder()
	f.d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, route, nil))
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), out) != nil {
		t.Fatalf("%s: %d %s", route, w.Code, w.Body.String())
	}
	if root := os.Getenv("TRADERTIP_POSITION_FLOW_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, label+".json"), w.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return w.Body.Bytes()
}
func flowProtection(t *testing.T, raw []byte, qty int) {
	t.Helper()
	var v struct {
		PositionReferences map[string]struct {
			Reference  string
			Protection struct {
				State                 string
				StopPrice, SizingStop float64
			}
		}
	}
	if json.Unmarshal(raw, &v) != nil {
		t.Fatal("invalid portfolio JSON")
	}
	p := v.PositionReferences["SBER"]
	if p.Reference == "" || p.Protection.State != "local_stop" || p.Protection.StopPrice != 98 || p.Protection.SizingStop != 98 {
		t.Errorf("position %d lost its verified local stop: %s", qty, raw)
	}
}

func TestPositionFlowActualRoutesPartialStopAndAnalytics(t *testing.T) {
	f := newPositionFlowFixture(t)
	var market struct{ Prep []json.RawMessage }
	f.capture(t, "market-proposed", "/api/market", &market)
	if len(market.Prep) != 1 {
		t.Fatal("preparation disappeared", market)
	}
	var before ordersResp
	f.capture(t, "orders-proposed", "/api/orders", &before)
	p := before.Pending[0]
	body, _ := json.Marshal(map[string]string{"id": p.ID, "revision": p.Revision})
	confirm := func() int {
		w := httptest.NewRecorder()
		f.d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/orders/confirm", bytes.NewReader(body)))
		if w.Code != 200 {
			t.Log(w.Body.String())
		}
		return w.Code
	}
	if confirm() != 200 {
		t.Fatal("actual confirmation route rejected a valid proposal")
	}
	var partial ordersResp
	f.capture(t, "orders-partial", "/api/orders", &partial)
	if len(partial.Orders) != 1 || partial.Orders[0].Filled != 4 || partial.Orders[0].Status != statusPartial {
		t.Fatal("partial order disappeared", partial)
	}
	if partial.Orders[0].PfAvg != 100 {
		t.Errorf("orders used stale local average: got %g want 100", partial.Orders[0].PfAvg)
	}
	var portfolio portfolioResp
	raw := f.capture(t, "portfolio-partial", "/api/portfolio", &portfolio)
	flowProtection(t, raw, 4)
	if len(portfolio.Positions) != 1 || portfolio.Positions[0].Qty != 4 || math.Abs(portfolio.FreeCapital-18999) > 1e-8 {
		t.Fatal("partial funds or quantity disagree", portfolio)
	}
	ch := f.d.hub.add()
	defer f.d.hub.remove(ch)
	f.d.publishStatus()
	var event statusEvent
	if e := <-ch; e.Event != "status" || json.Unmarshal([]byte(e.Data), &event) != nil || event.FreeCapital == nil || math.Abs(*event.FreeCapital-portfolio.FreeCapital) > 1e-8 {
		t.Fatal("SSE and REST disagree", e, event)
	}
	if confirm() != 400 {
		t.Fatal("old confirmation replayed")
	}
	f.complete()
	raw = f.capture(t, "portfolio-filled", "/api/portfolio", &portfolio)
	flowProtection(t, raw, 10)
	if portfolio.Positions[0].Qty != 10 || math.Abs(portfolio.FreeCapital-18999) > 1e-8 {
		t.Fatal("full fill cash mismatch", portfolio)
	}
	// A new engine consumes only its acknowledged checkpoint before the stop.
	r := newExecutionTestEngine(EngineConfig{Manual: true, MinStopPct: .02, MaxShare: .05}, f.br, f.d.jn, nil, execution.CostModel{CommissionPct: .001}, false)
	r.SetStatePath(f.state)
	r.SetTrades(f.d.tr)
	r.RestoreState()
	f.d.eng = r
	f.stop()
	f.stop()
	var closed analyticsResp
	f.capture(t, "analytics-closed", "/api/analytics", &closed)
	var tradesOnly []trades.Trade
	f.capture(t, "trades-closed", "/api/analytics/trades", &tradesOnly)
	f.capture(t, "portfolio-closed", "/api/portfolio", &portfolio)
	if len(portfolio.Positions) != 0 || math.Abs(portfolio.Deposit-19968.03) > 1e-8 || math.Abs(portfolio.FreeCapital-19968.03) > 1e-8 {
		t.Fatal("closed account mismatch", portfolio)
	}
	if len(tradesOnly) != 1 || len(closed.Trades) != 1 || closed.Summary.Count != 1 || math.Abs(closed.Summary.Total+31.97) > 1e-8 || math.Abs(tradesOnly[0].Commission-1.97) > 1e-8 || !strings.Contains(tradesOnly[0].Reason, "стоп") {
		t.Fatal("closed trade, fee or PnL missing/duplicated", closed, tradesOnly)
	}
	// The fixture's initial cash is known to this test, not to the historical
	// analytics API. Current portfolio equity must never become its baseline.
	if len(closed.Equity) != 1 || math.Abs(closed.Equity[0].Pnl+31.97) > 1e-8 || closed.Equity[0].Deposit != 0 || closed.CapitalAvailable || closed.Basis != "closed_trades_realized_pnl" {
		t.Fatal("realized series invented an unobserved capital baseline", closed.Equity)
	}
	f.br.mu.Lock()
	buys, sells := f.br.buys, f.br.sells
	f.br.mu.Unlock()
	if buys != 1 || sells != 1 || !r.Manual() || r.requiresReconciliation() {
		t.Fatalf("execution was not bounded and automatic: buys=%d sells=%d manual=%v", buys, sells, r.Manual())
	}
}

func TestPositionFlowAccountOutageCannotReuseLocalAverage(t *testing.T) {
	f := newPositionFlowFixture(t)
	p := f.d.eng.PendingOrders()[0]
	if err := f.d.eng.Confirm(context.Background(), p.ID, p.Revision); err != nil {
		t.Fatal(err)
	}
	f.br.mu.Lock()
	f.br.offline = true
	f.br.mu.Unlock()
	var orders ordersResp
	f.capture(t, "orders-offline", "/api/orders", &orders)
	if orders.Orders[0].PfAvg != 0 {
		t.Fatal("account outage reused persisted portfolio average", orders.Orders[0].PfAvg)
	}
	w := httptest.NewRecorder()
	f.d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/portfolio", nil))
	if w.Code != 503 || strings.Contains(w.Body.String(), "positionReferences") || strings.Contains(w.Body.String(), "deposit") {
		t.Fatal("outage published stale account/protection", w.Body.String())
	}
}

func TestPositionFlowProtectionRequiresMatchingObservation(t *testing.T) {
	for _, problem := range []string{"quantity", "revision", "accounting", "unavailable stop"} {
		t.Run(problem, func(t *testing.T) {
			f := newPositionFlowFixture(t)
			p := f.d.eng.PendingOrders()[0]
			if err := f.d.eng.Confirm(context.Background(), p.ID, p.Revision); err != nil {
				t.Fatal(err)
			}
			e := f.d.eng
			basis := e.positionPublicationBasis()
			s, err := f.br.AccountSnapshot()
			if err != nil {
				t.Fatal(err)
			}
			switch problem {
			case "quantity":
				s.Positions[0].Qty++
			case "revision":
				e.mu.Lock()
				e.positionChangedLocked("SBER", 4, 4)
				e.mu.Unlock()
			case "accounting":
				e.mu.Lock()
				e.accountingHaltLocked("SBER", "synthetic dispute")
				e.mu.Unlock()
			case "unavailable stop":
				e.mu.Lock()
				e.stops["SBER"] = math.NaN()
				e.mu.Unlock()
			}
			raw, err := json.Marshal(e.publishPositionReferences(s, basis, time.Now()))
			if err != nil {
				t.Fatal("nonfinite protection poisoned response", err)
			}
			var result map[string]struct {
				Protection struct {
					State     string
					StopPrice float64
				}
			}
			if json.Unmarshal(raw, &result) != nil || result["SBER"].Protection.State == "local_stop" || result["SBER"].Protection.StopPrice != 0 {
				t.Fatalf("disputed protection published: %s", raw)
			}
		})
	}
}

func TestPositionFlowExitRequiresMatchingObservation(t *testing.T) {
	f := newPositionFlowFixture(t)
	e := f.d.eng
	p := e.PendingOrders()[0]
	if err := e.Confirm(context.Background(), p.ID, p.Revision); err != nil {
		t.Fatal(err)
	}

	e.mu.Lock()
	e.exitContinuations = map[string]exitContinuation{"SBER": {ID: "test-exit", Ticker: "SBER", Remaining: 4,
		Reason: "внутридневной выход", CreatedAt: time.Now().UTC()}}
	e.mu.Unlock()
	portfolio := func() positionReferenceView {
		t.Helper()
		var account portfolioResp
		f.capture(t, "portfolio-exit", "/api/portfolio", &account)
		return account.PositionReferences["SBER"]
	}
	first, refreshed := portfolio(), portfolio()
	if first.Exit == nil || first.Exit.State != "continuing" || first.Exit.Remaining != 4 ||
		first.Exit.Reason != "внутридневной выход" || first.PositionVersion == "" ||
		first.PositionVersion != refreshed.PositionVersion || first.Reference == refreshed.Reference {
		t.Fatalf("exit or position version changed with the account refresh: %+v %+v", first, refreshed)
	}
	e.mu.Lock()
	e.suspendExitLocked("SBER", "manual resolution required")
	e.mu.Unlock()
	if paused := portfolio(); paused.Exit == nil || paused.Exit.State != "suspended" || paused.Exit.Remaining != 4 ||
		paused.PositionVersion != first.PositionVersion {
		t.Fatalf("paused exit lost its confirmed quantity: %+v", paused)
	}
	f.complete()
	after := portfolio()
	if after.Exit == nil || after.Exit.State != "suspended" || after.Exit.Remaining != 10 || after.PositionVersion == first.PositionVersion {
		t.Fatalf("late fill did not advance the position version and exit quantity: %+v", after)
	}
	f.br.mu.Lock()
	f.br.qty = 7
	f.br.mu.Unlock()
	if mismatch := portfolio(); mismatch.Exit == nil || mismatch.Exit.State != "unconfirmed" ||
		mismatch.Exit.Remaining != 0 || mismatch.Exit.Reason != "" || mismatch.PositionVersion != "" || mismatch.Reference != "" {
		t.Fatalf("unmatched broker quantity was presented as a confirmed exit: %+v", mismatch)
	}
}

func TestPositionFlowBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_POSITION_FLOW_NODE"), os.Getenv("TRADERTIP_POSITION_FLOW_BROWSER"), os.Getenv("TRADERTIP_POSITION_FLOW_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser driver required")
	}
	f := newPositionFlowFixture(t)
	handler := f.d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/__fixture/") {
			switch r.URL.Path {
			case "/__fixture/complete":
				f.complete()
			case "/__fixture/stop":
				f.stop()
			case "/__fixture/offline":
				f.br.mu.Lock()
				f.br.offline = true
				f.br.mu.Unlock()
			case "/__fixture/online":
				f.br.mu.Lock()
				f.br.offline = false
				f.br.mu.Unlock()
			case "/__fixture/exit", "/__fixture/exit-suspended":
				e := f.d.eng
				e.mu.Lock()
				if p := e.ledger["SBER"]; p == nil || p.qty <= 0 {
					e.mu.Unlock()
					http.Error(w, "no fixture position", http.StatusConflict)
					return
				} else {
					e.exitContinuations = map[string]exitContinuation{"SBER": {ID: "test-exit", Ticker: "SBER", Remaining: p.qty,
						Reason: "внутридневной выход", CreatedAt: time.Now().UTC(),
						Suspended: r.URL.Path == "/__fixture/exit-suspended"}}
				}
				e.mu.Unlock()
			case "/__fixture/exit-clear":
				f.d.eng.mu.Lock()
				delete(f.d.eng.exitContinuations, "SBER")
				f.d.eng.mu.Unlock()
			default:
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(204)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !(r.Method == http.MethodPost && r.URL.Path == "/api/orders/confirm") {
			http.Error(w, "fixture method denied", 405)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := command.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("position flow browser", err)
	}
	f.br.mu.Lock()
	buys, sells, qty := f.br.buys, f.br.sells, f.br.qty
	f.br.mu.Unlock()
	if buys != 1 || sells != 1 || qty != 0 {
		t.Fatal("browser scenario generated unexpected executions", buys, sells, qty)
	}
}
