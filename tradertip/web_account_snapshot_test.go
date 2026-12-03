package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type snapshotBroker struct {
	fakeBroker
	snapshot    broker.AccountSnapshot
	snapshotErr error
	legacyReads int
	quoteAt     time.Time
}

func (b *snapshotBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	return b.snapshot, b.snapshotErr
}
func (b *snapshotBroker) Balance() (float64, error) {
	b.legacyReads++
	return 0, errors.New("legacy cash must not be read")
}
func (b *snapshotBroker) Quote(string) (broker.Quote, error) {
	return broker.Quote{At: b.quoteAt, Bid: 100, Ask: 100.1}, b.quoteErr
}
func validSnapshotBroker() *snapshotBroker {
	return &snapshotBroker{snapshot: broker.AccountSnapshot{AccountID: "selected", RetrievedAt: time.Now(),
		Valuation: "broker_market", Equity: 10000, Cash: 10000, AvailableCash: 10000}, quoteAt: time.Now()}
}

type dashboardAccountFixture struct {
	*snapshotBroker
	requests chan chan broker.AccountSnapshot
}

func (b *dashboardAccountFixture) AccountSnapshotContext(ctx context.Context) (broker.AccountSnapshot, error) {
	reply := make(chan broker.AccountSnapshot, 1)
	select {
	case b.requests <- reply:
	case <-ctx.Done():
		return broker.AccountSnapshot{}, ctx.Err()
	}
	select {
	case snapshot := <-reply:
		return snapshot, nil
	case <-ctx.Done():
		return broker.AccountSnapshot{}, ctx.Err()
	}
}

type accountWaitContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (c *accountWaitContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func TestDashboardAccountPollSharesReadButExplicitRefreshIsFresh(t *testing.T) {
	lifetime, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	b := &dashboardAccountFixture{snapshotBroker: validSnapshotBroker(), requests: make(chan chan broker.AccountSnapshot)}
	b.snapshot.Positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
	e := manualReduceFixture(t, 10, b)
	d := &dashboard{br: b, ctx: lifetime, eng: e}
	mux := d.handler()
	pollCtx, cancelPoll := context.WithCancel(lifetime)
	defer cancelPoll()

	start := func(path string, ctx context.Context) (<-chan struct{}, <-chan *httptest.ResponseRecorder) {
		waiting := make(chan struct{})
		result := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			w := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, path, nil).
				WithContext(&accountWaitContext{Context: ctx, waiting: waiting})
			mux.ServeHTTP(w, request)
			result <- w
		}()
		return waiting, result
	}
	request := func() chan broker.AccountSnapshot {
		t.Helper()
		select {
		case reply := <-b.requests:
			return reply
		case <-lifetime.Done():
			t.Fatal("broker read did not start")
			return nil
		}
	}
	read := func(result <-chan *httptest.ResponseRecorder) *httptest.ResponseRecorder {
		t.Helper()
		select {
		case w := <-result:
			return w
		case <-lifetime.Done():
			t.Fatal("dashboard read did not finish")
			return nil
		}
	}

	_, abandoned := start("/api/portfolio?poll=1", pollCtx)
	shared := request()
	positionReferenceFill(t, e, false, 10)
	positionReferenceFill(t, e, true, 10)
	portfolioWaiting, portfolioResult := start("/api/portfolio?poll=1", lifetime)
	brokerWaiting, brokerResult := start("/api/broker?poll=1", lifetime)
	marketWaiting, marketResult := start("/api/market?poll=1", lifetime)
	for _, waiting := range []<-chan struct{}{portfolioWaiting, brokerWaiting, marketWaiting} {
		select {
		case <-waiting:
		case <-b.requests:
			t.Fatal("overlapping polls started a second broker read")
		case <-lifetime.Done():
			t.Fatal("poll did not join the broker read")
		}
	}
	cancelPoll()
	if w := read(abandoned); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("cancelled poll returned %d", w.Code)
	}

	_, explicitResult := start("/api/portfolio", lifetime)
	explicit := request()
	newer := b.snapshot
	newer.RetrievedAt, newer.Equity, newer.Cash, newer.AvailableCash = time.Now(), 12000, 12000, 12000
	explicit <- newer
	var p portfolioResp
	if w := read(explicitResult); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &p) != nil ||
		p.Deposit != 12000 || !p.RetrievedAt.Equal(newer.RetrievedAt) || p.PositionReferences["A"].Reference == "" {
		t.Fatalf("explicit refresh did not use the newer snapshot: %d %s", w.Code, w.Body.String())
	}
	shared <- b.snapshot
	var joined portfolioResp
	if w := read(portfolioResult); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &joined) != nil ||
		joined.PositionReferences["A"].Reference != "" || joined.PositionReferences["A"].Issue == "" {
		t.Fatalf("joined poll issued an exit reference after the position reopened: %d %s", w.Code, w.Body.String())
	}
	var status brokerStatusResp
	if w := read(brokerResult); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &status) != nil ||
		status.Balance != b.snapshot.Equity || !status.RetrievedAt.Equal(b.snapshot.RetrievedAt) {
		t.Fatalf("broker poll lost its shared snapshot: %d %s", w.Code, w.Body.String())
	}
	var market marketResp
	if w := read(marketResult); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &market) != nil ||
		!market.AccountAvailable || market.AccountValidUntil == nil || !market.AccountValidUntil.Equal(status.ValidUntil) {
		t.Fatalf("market poll did not read the same account: %d %s", w.Code, w.Body.String())
	}

	_, later := start("/api/portfolio?poll=1", lifetime)
	stale := b.snapshot
	stale.RetrievedAt = time.Now().Add(-time.Minute)
	request() <- stale
	if w := read(later); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("poll served old money after receiving a stale broker snapshot: %d %s", w.Code, w.Body.String())
	}
}

func TestAccountAPIsAgreeOnCapitalWithShortsAndWorkingOrders(t *testing.T) {
	b := validSnapshotBroker()
	b.snapshot.Cash, b.snapshot.BlockedCash, b.snapshot.AvailableCash = 13000, 500, 12500
	b.snapshot.Positions = []broker.Position{{Ticker: "A", Qty: -10, AvgPrice: 100}, {Ticker: "B", Qty: -20, AvgPrice: 100}}
	e := recoveryEngine(t, "", b, nil)
	addWorking(e, "reserved", "C", true, 5, 100)
	journal := broker.NewJournal("")
	journal.Add(broker.Entry{Ticker: "A", Status: statusWorking, FillPrice: 100, Commission: 1})
	journal.Add(broker.Entry{Ticker: "B", Status: statusFilled, FillPrice: 100, Commission: 1, CommissionSource: "broker"})
	d := &dashboard{br: b, eng: e, jn: journal}
	w := httptest.NewRecorder()
	d.apiPortfolioHandler(w, httptest.NewRequest(http.MethodGet, "/api/portfolio", nil))
	var p portfolioResp
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil {
		t.Fatalf("portfolio: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	d.apiBrokerStatusHandler(w, httptest.NewRequest(http.MethodGet, "/api/broker", nil))
	var s brokerStatusResp
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil {
		t.Fatalf("broker: %d %s", w.Code, w.Body.String())
	}
	if p.Deposit != 10000 || s.Balance != p.Deposit || s.MarketValue != p.Deposit || s.Account != "selected" {
		t.Fatalf("capital/account disagreement: %+v %+v", p, s)
	}
	if s.Cash != 13000 || s.BlockedCash != 500 || s.AvailableCash != 12500 {
		t.Fatalf("broker cash disagreement: %+v", s)
	}
	if len(s.Journal) != 2 || s.Journal[0].FillPrice != 0 || s.Journal[0].Commission != 0 || s.Journal[1].FillPrice != 100 || s.Journal[1].Commission != 1 || s.Journal[1].CommissionSource != "broker" {
		t.Fatalf("legacy pending estimate or missing broker fill: %+v", s.Journal)
	}
	if journal.Snapshot()[0].Commission != 1 {
		t.Fatal("account view changed the stored journal")
	}
	if p.FreeCapital <= 0 || p.FreeCapital > 6500 || b.legacyReads != 0 {
		t.Fatalf("incorrect free cash or legacy fallback: %+v", p)
	}
}

func TestPortfolioPositionPricesUseOnlyReconciledBrokerValuation(t *testing.T) {
	b := validSnapshotBroker()
	b.snapshot.Positions = []broker.Position{{Ticker: "MOEX", Qty: 30, AvgPrice: 164.40}}
	b.snapshot.MarketPricesRUB = map[string]float64{"MOEX": 164.25}
	b.snapshot.Equity += 30 * 164.25
	d := &dashboard{br: b}
	first, err := d.portfolioResponse()
	if err != nil || first.MarketPricesRUB["MOEX"] != 164.25 {
		t.Fatalf("reconciled broker mark missing: %+v, %v", first, err)
	}
	b.snapshot.Equity += 1
	second, err := d.portfolioResponse()
	if err != nil || len(second.Positions) != 1 || len(second.MarketPricesRUB) != 0 {
		t.Fatalf("inconsistent mark should leave the position visible: %+v, %v", second, err)
	}
}

func TestOrdersEstimateOnlyUnfilledSharesOfWorkingLimitExit(t *testing.T) {
	p := PendingOrder{Ticker: "MOEX", Shares: 10, Price: 167.36, ExecutionType: broker.OrderTypeLimit, Status: statusWorking}
	positions := []Position{{Ticker: "MOEX", Qty: 30, AvgPrice: 164.40}}
	for _, test := range []struct {
		name    string
		change  func(*PendingOrder)
		gross   float64
		present bool
	}{
		{"working sale", func(*PendingOrder) {}, 29.60, true},
		{"partially filled sale", func(o *PendingOrder) { o.Status, o.Filled = statusPartial, 3 }, 20.72, true},
		{"buy", func(o *PendingOrder) { o.IsBuy = true }, 0, false},
		{"filled", func(o *PendingOrder) { o.Status, o.Filled = statusFilled, 10 }, 0, false},
		{"more than held", func(o *PendingOrder) { o.Shares = 40 }, 0, false},
		{"market", func(o *PendingOrder) { o.ExecutionType = broker.OrderTypeMarket }, 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			order := p
			test.change(&order)
			got := enrichOrders([]*PendingOrder{&order}, positions, 0)[0].RemainingExitGross
			if (got != nil) != test.present || got != nil && math.Abs(*got-test.gross) > .000001 {
				t.Fatalf("incorrect estimate: %v", got)
			}
		})
	}
}

func TestAccountAPIsNeverPublishPartialFinancialData(t *testing.T) {
	for _, failure := range []string{"error", "stale", "disconnected"} {
		t.Run(failure, func(t *testing.T) {
			b := validSnapshotBroker()
			d := &dashboard{br: b}
			if failure == "error" {
				b.snapshotErr = errors.New("fixture backend details")
			}
			if failure == "stale" {
				b.snapshot.RetrievedAt = time.Now().Add(-time.Minute)
			}
			if failure == "disconnected" {
				var typedNil *broker.Tinkoff
				d.br = typedNil
			}
			for _, handler := range []http.HandlerFunc{d.apiPortfolioHandler, d.apiBrokerStatusHandler} {
				w := httptest.NewRecorder()
				handler(w, httptest.NewRequest(http.MethodGet, "/", nil))
				var body map[string]any
				if w.Code != 503 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
					t.Fatalf("expected JSON unavailable: %d %s", w.Code, w.Body.String())
				}
				for _, field := range []string{"deposit", "balance", "marketValue", "positions", "freeCapital", "cash", "blockedCash", "availableCash"} {
					if _, ok := body[field]; ok {
						t.Fatalf("partial financial field %s published", field)
					}
				}
			}
			if b.legacyReads != 0 {
				t.Fatal("error triggered legacy cash fallback")
			}
		})
	}
	t.Run("overflowing collateral estimate", func(t *testing.T) {
		b := validSnapshotBroker()
		b.snapshot.Positions = []broker.Position{{Ticker: "A", Qty: -2, AvgPrice: 100}}
		d := &dashboard{br: b, quotes: []Quote{{Ticker: "A", Price: math.MaxFloat64}}}
		w := httptest.NewRecorder()
		d.apiPortfolioHandler(w, httptest.NewRequest(http.MethodGet, "/api/portfolio", nil))
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("nonfinite reserve returned HTTP %d: %s", w.Code, w.Body.String())
		}
	})
}

func TestStartupAccountModeUsesLaunchIdentity(t *testing.T) {
	var disconnected *broker.Tinkoff
	for _, tc := range []struct {
		name    string
		broker  broker.Broker
		account string
		want    string
	}{
		{"selected Sandbox", &admissionIdentityBroker{account: "selected"}, "selected", "sandbox"},
		{"automatically selected", &admissionIdentityBroker{account: "selected"}, "", "sandbox"},
		{"selected live", &admissionIdentityBroker{account: "selected", actualLive: true}, "selected", "live"},
		{"account mismatch", &admissionIdentityBroker{account: "other"}, "selected", "unknown"},
		{"missing identity", &admissionIdentityBroker{}, "selected", "unknown"},
		{"disconnected", disconnected, "selected", "disconnected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := dashboard{br: tc.broker, account: tc.account}
			w := httptest.NewRecorder()
			d.apiStartupHandler(w, httptest.NewRequest(http.MethodGet, "/api/startup", nil))
			var info startupInfo
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &info) != nil || info.AccountMode != tc.want {
				t.Fatalf("want %s, got %d %s", tc.want, w.Code, w.Body.String())
			}
		})
	}
}

func TestSubmissionRejectsUnavailableCashAndUnreconciledPositions(t *testing.T) {
	for _, failure := range []string{"snapshot", "stale", "cash", "quote", "external position", "missing position", "market", "equity drawdown"} {
		t.Run(failure, func(t *testing.T) {
			b := validSnapshotBroker()
			e := recoveryEngine(t, "", b, nil)
			a := Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100}
			a = freshnessAction(t, a, time.Now())
			switch failure {
			case "snapshot":
				b.snapshotErr = errors.New("offline")
			case "stale":
				b.snapshot.RetrievedAt = time.Now().Add(-time.Minute)
			case "cash":
				b.snapshot.AvailableCash, b.snapshot.BlockedCash = 100, 9900
			case "quote":
				b.quoteAt = time.Now().Add(-time.Hour)
			case "external position":
				b.snapshot.Positions = []broker.Position{{Ticker: "X", Qty: 1, AvgPrice: 100}}
			case "missing position":
				e.ledger["X"] = &ledgerPos{qty: 1, avg: 100}
			case "market":
				a.Price = 0
			case "equity drawdown":
				e.rk.Update(10000, time.Now())
				b.snapshot.Equity = 9000
			}
			if err := e.place(context.Background(), a, nil); err == nil || b.buys+b.sells != 0 {
				t.Fatalf("unverified entry reached broker: %v", err)
			}
		})
	}
}

func TestSubmissionAllowsVerifiedEntryAndReductionDuringCashOutage(t *testing.T) {
	b := validSnapshotBroker()
	e := recoveryEngine(t, "", b, nil)
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 4, Price: 100}, time.Now()), nil); err != nil || b.buys != 1 {
		t.Fatalf("verified entry blocked: %v", err)
	}
	b.positions = []broker.Position{{Ticker: "A", Qty: 4, AvgPrice: 100}}
	b.snapshotErr = errors.New("cash limits offline")
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 2, Price: 100}, nil); err != nil || b.sells != 1 {
		t.Fatalf("verified reduction blocked by cash outage: %v", err)
	}
	// The broker has already closed the remainder externally; stale exit is unsafe.
	b.positions = nil
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 2, Price: 100}, nil); err == nil || b.sells != 1 {
		t.Fatalf("stale exit reached broker: %v", err)
	}
}
