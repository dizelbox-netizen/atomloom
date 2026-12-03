package main

// The actual dashboard router and execution engine run together against a
// memory-only test broker. This is not an application mode or a paper broker.
import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

type workflowTestBroker struct {
	mu                 sync.Mutex
	cash               float64
	quantity, requests int
	unavailable        bool
}

type workflowTestSource struct{}

func (workflowTestSource) Candles(_ context.Context, _ string, interval int, _, _ time.Time) ([]moex.Candle, error) {
	step := time.Duration(interval) * time.Minute
	last := time.Now().Truncate(step).Add(-step)
	rows := make([]moex.Candle, 64)
	for i := range rows {
		rows[i] = moex.Candle{Begin: last.Add(time.Duration(i-63) * step), Open: 100, High: 100, Low: 100, Close: 100, Volume: 1000}
	}
	return rows, nil
}

func (b *workflowTestBroker) Name() string { return "LOCAL TEST FIXTURE" }
func (b *workflowTestBroker) Accounts() ([]broker.Account, error) {
	return []broker.Account{{ID: "fixture"}}, nil
}
func (b *workflowTestBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.unavailable {
		return broker.AccountSnapshot{}, fmt.Errorf("synthetic account unavailable")
	}
	positions := []broker.Position{}
	if b.quantity != 0 {
		positions = append(positions, broker.Position{Ticker: "SBER", Qty: b.quantity, AvgPrice: 100})
	}
	return broker.AccountSnapshot{AccountID: "fixture", RetrievedAt: time.Now(), Valuation: "broker_market", Equity: b.cash + float64(b.quantity)*100, Cash: b.cash, AvailableCash: b.cash, Positions: positions}, nil
}
func (b *workflowTestBroker) Positions() ([]broker.Position, error) {
	s, e := b.AccountSnapshot()
	return s.Positions, e
}
func (b *workflowTestBroker) Balance() (float64, error) {
	s, e := b.AccountSnapshot()
	return s.Cash, e
}
func (b *workflowTestBroker) Lot(string) int { return 1 }
func (b *workflowTestBroker) Quote(string) (broker.Quote, error) {
	return broker.Quote{At: time.Now(), Bid: 100, Ask: 100}, nil
}
func (b *workflowTestBroker) WorkingOrders() ([]broker.Order, error) { return []broker.Order{}, nil }
func (b *workflowTestBroker) OrderStatus(string) (string, error)     { return broker.StatusFilled, nil }
func (b *workflowTestBroker) CancelOrder(string) error               { return fmt.Errorf("no working fixture order") }
func (b *workflowTestBroker) Buy(ticker string, n int, price float64) (*broker.Order, error) {
	return b.fill(ticker, n, price, true)
}
func (b *workflowTestBroker) Sell(ticker string, n int, price float64) (*broker.Order, error) {
	return b.fill(ticker, n, price, false)
}
func (b *workflowTestBroker) fill(ticker string, n int, price float64, buy bool) (*broker.Order, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ticker != "SBER" || n <= 0 || price != 100 || (!buy && n > b.quantity) || (buy && float64(n)*price > b.cash) {
		return nil, fmt.Errorf("invalid fixture request")
	}
	b.requests++
	sign := 1
	if !buy {
		sign = -1
	}
	b.quantity += sign * n
	b.cash -= float64(sign*n) * price
	fee := 0.0
	return &broker.Order{ID: fmt.Sprintf("fixture-%d", b.requests), Ticker: ticker, IsBuy: buy, Shares: n, FilledShares: n, Price: price, FilledPrice: price, Commission: &fee, Status: broker.StatusFilled}, nil
}

func TestTradingWorkflowMainDashboardBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_BROWSER_NODE"), os.Getenv("TRADERTIP_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated Chrome driver required")
	}
	root := t.TempDir()
	br := &workflowTestBroker{cash: 10000}
	journal := broker.NewJournal("")
	eng := newExecutionTestEngine(EngineConfig{Manual: true, MaxShare: .1}, br, journal, nil, execution.CostModel{}, false)
	eng.SetStatePath(filepath.Join(root, "engine.json"))
	store, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	eng.SetTrades(store)
	source := workflowTestSource{}
	indicator := mandatoryChoiceIndicator{strategy.Buy}
	stocks := []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}
	eng.Cycle(context.Background(), source, indicator, stocks, 1, 2, 0, 0)
	if len(eng.PendingOrders()) != 1 {
		t.Fatal("fixture must create one actual engine proposal")
	}
	expected := eng.PendingOrders()[0].Shares
	quotes, _ := fetchAllQuotes(context.Background(), source, indicator, stocks, 1, 2, 0, 0, 0, 0, 0, 0, false, 0, false)
	pf := &Portfolio{Deposit: 10000, path: filepath.Join(root, "portfolio.json")}
	d := &dashboard{eng: eng, br: br, jn: journal, pf: pf, tr: store, allTr: store, account: "fixture", ctx: context.Background(), tuneDataDir: filepath.Join(root, "tune"),
		stocks: stocks, quotes: quotes, client: source, histClient: source, ind: indicator, interval: 1, history: 2, histCache: map[string]histEntry{}}
	h := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/__fixture/orders/age" {
			eng.mu.Lock()
			for _, p := range eng.pending {
				if p.Status == statusFilled {
					p.Created, p.Updated = time.Now().Add(-3*time.Minute), time.Now().Add(-2*time.Minute)
				}
			}
			eng.mu.Unlock()
			journal.Add(broker.Entry{Time: time.Now(), Ticker: "SYNTHETIC", Status: statusError,
				Message: `<img src=x onerror="window.orderJournalInjection=1"> synthetic refusal`})
			eng.noteReject("SYNTHETIC", "BUY", `<img src=x onerror="window.orderRejectInjection=1"> synthetic entry blocked`)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPost && (r.URL.Path == "/__fixture/cycle/offline" || r.URL.Path == "/__fixture/cycle/hold") {
			br.mu.Lock()
			br.unavailable = r.URL.Path == "/__fixture/cycle/offline"
			br.mu.Unlock()
			eng.Cycle(r.Context(), source, mandatoryChoiceIndicator{strategy.Hold}, stocks, 1, 2, 0, 0)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPost && (r.URL.Path == "/__fixture/account/offline" || r.URL.Path == "/__fixture/account/online") {
			br.mu.Lock()
			br.unavailable = r.URL.Path == "/__fixture/account/offline"
			br.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !(r.Method == http.MethodPost && r.URL.Path == "/api/orders/confirm") {
			http.Error(w, "fixture allows only order confirmation", http.StatusMethodNotAllowed)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output, strconv.Itoa(expected))
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := command.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("main dashboard browser:", err)
	}
	br.mu.Lock()
	requests, quantity := br.requests, br.quantity
	br.mu.Unlock()
	if requests != 1 || quantity != expected {
		t.Fatalf("wrong actual fixture execution: requests=%d quantity=%d", requests, quantity)
	}
	if eng.requiresReconciliation() {
		t.Fatal("clean fixture execution left unresolved accounting")
	}
}

func TestTradingWorkflowAutomaticCyclePublishesExecution(t *testing.T) {
	br := &workflowTestBroker{cash: 10000}
	eng := newExecutionTestEngine(EngineConfig{MaxShare: .1}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
	eng.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	d := &dashboard{eng: eng, br: br}
	w := httptest.NewRecorder()
	d.apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	var response ordersResp
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || !response.TradeOn || response.Manual || len(response.Orders) != 1 || response.Orders[0].Status != statusFilled {
		t.Fatal("automatic execution not visible in dashboard", w.Body.String())
	}
	br.mu.Lock()
	requests, quantity := br.requests, br.quantity
	br.mu.Unlock()
	if requests != 1 || quantity <= 0 || response.Orders[0].Filled != quantity {
		t.Fatal("execution/portfolio mismatch")
	}
	if len(eng.PendingOrders()) != 0 || eng.requiresReconciliation() {
		t.Fatal("filled fixture still pending or unresolved")
	}
}

func TestTradingWorkflowUnavailableBrokerCannotCreateOrders(t *testing.T) {
	br := &workflowTestBroker{cash: 10000, unavailable: true}
	eng := newExecutionTestEngine(EngineConfig{MaxShare: .1}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
	eng.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if br.requests != 0 || len(eng.PendingOrders()) != 0 || len(eng.Orders()) != 0 {
		t.Fatal("unavailable account created an order")
	}
	d := &dashboard{eng: eng, br: br}
	w := httptest.NewRecorder()
	d.apiPortfolioHandler(w, httptest.NewRequest(http.MethodGet, "/api/portfolio", nil))
	var response map[string]any
	if w.Code != 503 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response["deposit"] != nil || response["positions"] != nil {
		t.Fatal("unknown account looked usable", w.Body.String())
	}
}
