package main

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func clientFreshnessQuote(at time.Time) Quote {
	return Quote{Ticker: "A", Price: 100, Raw: strategy.Buy, Signal: strategy.Buy, Score: .5,
		BuyBudget: 500, ShortBudget: 100, BuyLimit: 100, SellLimit: 101,
		EntryMarket: &trades.EntryMarketData{BarBegin: at.Add(-time.Minute), ObservedAt: at, IntervalMinutes: 5}}
}

func clientFreshnessREST(t *testing.T, quotes []Quote) []map[string]any {
	t.Helper()
	d := &dashboard{quotes: quotes}
	w := httptest.NewRecorder()
	d.apiQuotesHandler(w, httptest.NewRequest(http.MethodGet, "/api/quotes", nil))
	var result []map[string]any
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatalf("invalid quote response: %d %s", w.Code, w.Body.String())
	}
	return result
}

func TestClientFreshnessRESTExpiresCachedPrice(t *testing.T) {
	q := clientFreshnessQuote(time.Now().Add(-3 * time.Minute))
	out := clientFreshnessREST(t, []Quote{q})
	if len(out) != 1 || out[0]["price"] != float64(0) || out[0]["signal"] != string(strategy.Hold) || out[0]["priceDataIssue"] == nil {
		t.Fatal("REST reissued stale cached price/signal as current", out)
	}
	if q.Price != 100 || q.Signal != strategy.Buy || q.EntryMarket.ObservedAt.IsZero() {
		t.Fatal("publication rewrote the cached/archive quote")
	}
}

func TestClientFreshnessRESTMissingAndDuplicateTiming(t *testing.T) {
	for _, tc := range []string{"missing", "duplicate", "nonfinite"} {
		t.Run(tc, func(t *testing.T) {
			q := clientFreshnessQuote(time.Now())
			quotes := []Quote{q}
			switch tc {
			case "missing":
				quotes[0].EntryMarket = nil
			case "duplicate":
				quotes = append(quotes, q)
			case "nonfinite":
				quotes[0].BuyBudget = math.NaN()
			}
			out := clientFreshnessREST(t, quotes)
			for _, row := range out {
				if row["signal"] != string(strategy.Hold) || row["buyBudget"] != float64(0) || row["shortBudget"] != float64(0) {
					t.Fatal("unusable quote retained an entry allocation", out)
				}
			}
		})
	}
}

func TestClientFreshnessDependencyExpiryKeepsOnlyPrimaryPrice(t *testing.T) {
	q := clientFreshnessQuote(time.Now())
	q.EntryMarket.Dependencies = []trades.EntryTimeframeObservation{{BarBegin: time.Now().Add(-time.Hour), ObservedAt: time.Now().Add(-3 * time.Minute), IntervalMinutes: 60}}
	out := clientFreshnessREST(t, []Quote{q})[0]
	if out["price"] != float64(100) || out["signal"] != string(strategy.Hold) || out["buyBudget"] != float64(0) || out["entryDataIssue"] == nil {
		t.Fatal("expired dependency remained an entry signal or erased valid primary price", out)
	}
}

func TestClientFreshnessSSECarriesExpiryAndError(t *testing.T) {
	d := &dashboard{hub: newRealtimeHub(), quotes: []Quote{clientFreshnessQuote(time.Now()), clientFreshnessQuote(time.Now().Add(-3 * time.Minute))}}
	d.quotes[1].Ticker = "B"
	ch := d.hub.add()
	defer d.hub.remove(ch)
	d.publishQuotes()
	ev := <-ch
	var out []map[string]any
	if ev.Event != "quote" || json.Unmarshal([]byte(ev.Data), &out) != nil || len(out) != 2 {
		t.Fatal("invalid quote event", ev)
	}
	if out[0]["priceValidUntil"] == nil || out[0]["signalValidUntil"] == nil || out[1]["price"] != float64(0) || out[1]["error"] == nil || out[1]["priceDataIssue"] == nil {
		t.Fatal("SSE stripped timing/eligibility or retained stale price", out)
	}
}

func TestClientFreshnessSSEAccountOutageNeverReusesPortfolioCache(t *testing.T) {
	b := validSnapshotBroker()
	b.snapshotErr = errors.New("fixture account unavailable")
	d := &dashboard{hub: newRealtimeHub(), br: b, pf: &Portfolio{Deposit: 999999, Positions: []Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}}, freeCapital: 99999}
	ch := d.hub.add()
	defer d.hub.remove(ch)
	d.publishStatus()
	var out map[string]any
	if err := json.Unmarshal([]byte((<-ch).Data), &out); err != nil {
		t.Fatal(err)
	}
	if out["accountAvailable"] != false || out["accountError"] == nil {
		t.Fatal("missing explicit account outage", out)
	}
	for _, name := range []string{"deposit", "freeCapital", "openPositions", "accountRetrievedAt", "accountValidUntil"} {
		if _, exists := out[name]; exists {
			t.Fatal("SSE published cached/partial financial field", name, out)
		}
	}
}

func TestClientFreshnessAgentMarketDoesNotCountUnusableSignal(t *testing.T) {
	q := clientFreshnessQuote(time.Now().Add(-3 * time.Minute))
	q.Ticker = "B"
	d := &dashboard{quotes: []Quote{clientFreshnessQuote(time.Now()), q}}
	w := httptest.NewRecorder()
	d.agentMarketHandler(w, httptest.NewRequest(http.MethodGet, "/api/agent/market", nil))
	var out map[string]any
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || out["buy"] != float64(1) || out["valid"] != float64(1) || out["unavailable"] != float64(1) {
		t.Fatal("agent market summary counted expired buy as current", w.Body.String())
	}
}

func TestClientFreshnessMarketSeparatesUnavailableFromHold(t *testing.T) {
	now := time.Now()
	buy, hold, missingHistory := clientFreshnessQuote(now), clientFreshnessQuote(now), clientFreshnessQuote(now)
	buy.Ticker, hold.Ticker, missingHistory.Ticker = "BUY", "HOLD", "HISTORY"
	hold.Raw, hold.Signal = strategy.Hold, strategy.Hold
	missingHistory.EntryMarket.Dependencies = []trades.EntryTimeframeObservation{{
		BarBegin: now.Add(-time.Hour), ObservedAt: now.Add(-3 * time.Minute), IntervalMinutes: 60,
	}}
	d := &dashboard{quotes: []Quote{buy, hold, missingHistory, {Ticker: "MISSING"}}}
	req := httptest.NewRequest(http.MethodGet, "/api/market", nil)
	w := httptest.NewRecorder()
	d.apiMarketHandler(w, req)
	var market marketResp
	if err := json.Unmarshal(w.Body.Bytes(), &market); err != nil || w.Code != http.StatusOK ||
		market.Breadth != (marketBreadth{Buy: 1, Hold: 1, Total: 2, Unavailable: 2}) || len(market.Prep) != 4 {
		t.Fatalf("market counted unavailable inputs as decisions: %s", w.Body.String())
	}
	row := market.Prep[2]
	if row.SignalIssue != "entry_dependency_expired_or_future" || row.Signal != "" || row.Ready || row.EnterOK ||
		row.BuyBudget != 0 || row.ShortBudget != 0 || row.Stage != "Ожидает данных" || market.Prep[3].SignalIssue == "" {
		t.Fatalf("unusable signals did not carry separate input status: %+v, %+v", row, market.Prep[3])
	}
	if market.Prep[1].Signal != string(strategy.Hold) || market.Prep[1].SignalIssue != "" {
		t.Fatalf("valid hold lost its signal: %+v", market.Prep[1])
	}
	w = httptest.NewRecorder()
	d.agentMarketHandler(w, httptest.NewRequest(http.MethodGet, "/api/agent/market", nil))
	var agent map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &agent); err != nil || agent["hold"] != float64(1) || agent["unavailable"] != float64(2) {
		t.Fatalf("agent and dashboard disagreed on availability: %s", w.Body.String())
	}
}

func TestClientFreshnessTransportExpiryUsesEarliestDependency(t *testing.T) {
	now := time.Now()
	q := clientFreshnessQuote(now)
	q.EntryMarket.Dependencies = []trades.EntryTimeframeObservation{{BarBegin: now.Add(-time.Hour), ObservedAt: now.Add(-time.Minute), IntervalMinutes: 60}}
	out := clientFreshnessREST(t, []Quote{q})[0]
	price, err := time.Parse(time.RFC3339Nano, out["priceValidUntil"].(string))
	if err != nil || !price.Equal(now.Add(trades.EntrySignalTTL)) {
		t.Fatal("price expiry renewed or auxiliary data erased primary validity", out)
	}
	signal, err := time.Parse(time.RFC3339Nano, out["signalValidUntil"].(string))
	if err != nil || !signal.Equal(now.Add(time.Minute)) {
		t.Fatal("signal expiry ignored earliest dependency", out)
	}
}

func TestClientFreshnessMarketExplainsExpiredQuote(t *testing.T) {
	now := time.Now()
	quote := clientFreshnessQuote(now.Add(-3 * time.Minute))
	d := &dashboard{quotes: []Quote{quote}}
	w := httptest.NewRecorder()
	d.apiMarketHandler(w, httptest.NewRequest(http.MethodGet, "/api/market", nil))
	var response marketResp
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != http.StatusOK || len(response.Prep) != 1 {
		t.Fatalf("invalid market response: %d %s", w.Code, w.Body.String())
	}
	row := response.Prep[0]
	if row.SignalIssue != "entry_data_observation_expired" || row.QuoteObservedAt == nil ||
		!row.QuoteObservedAt.Equal(quote.EntryMarket.ObservedAt) || row.QuoteValidUntil == nil ||
		!row.QuoteValidUntil.Equal(quote.EntryMarket.ObservedAt.Add(trades.EntrySignalTTL)) || row.Ready || row.Signal != "" {
		t.Fatalf("market did not explain expiry or retained a tradable signal: %+v", row)
	}
	begin := now.Truncate(time.Minute).Add(-time.Minute)
	minute := trades.EntryMarketData{BarBegin: begin, ObservedAt: begin.Add(70 * time.Second),
		IntervalMinutes: 1, VolumeReceiptID: strings.Repeat("a", 64)}
	if expiry, err := time.Parse(time.RFC3339Nano, marketValidity(&minute, false)); err != nil || !expiry.Equal(minute.BarValidUntil()) {
		t.Fatalf("published deadline should match the Sandbox M1 guard: %v %v", expiry, err)
	}
}

func TestMarketCalculationRemainsVisibleBetweenM5Cycles(t *testing.T) {
	closed := time.Date(2026, 12, 3, 13, 20, 0, 0, risk.MSK)
	quote := clientFreshnessQuote(closed.Add(time.Minute))
	quote.EntryMarket.BarBegin = closed.Add(-5 * time.Minute)
	quote.Strategy, quote.StratsMap = "моментум", map[string]float64{"моментум": .5}
	broken := quote
	broken.Ticker, broken.Price, broken.EntryDataIssue = "B", 0, "entry_source_bar_expired"
	d := &dashboard{quotes: []Quote{quote, broken}}
	for _, minute := range []int{4, 5} {
		now := closed.Add(time.Duration(minute) * time.Minute)
		quotes, calculations := d.marketQuoteSnapshot(now)
		result := marketSummaryAt(quotes, 1000, nil, now)
		calc, ok := calculations["A"]
		if !ok || calc.Signal != strategy.Buy || calc.Score != .5 || calc.StratsMap["моментум"] != .5 ||
			calc.BarClosedAt == nil || !calc.BarClosedAt.Equal(closed) || calc.AwaitingBar != (minute == 5) || len(calculations) != 1 {
			t.Fatalf("market lost or mislabeled the completed calculation at %s: %+v", now, calculations)
		}
		if result.Breadth.Total != 0 || result.Prep[0].SignalIssue != "entry_data_observation_expired" ||
			result.Prep[0].Ready || result.Prep[0].BuyLimit != 0 || result.Prep[0].BuyBudget != 0 {
			t.Fatalf("expired calculation revived order eligibility: %+v", result.Prep[0])
		}
		calc.StratsMap["моментум"] = -1
	}
	_, calculations := d.marketQuoteSnapshot(closed.AddDate(0, 0, 1))
	if calc := calculations["A"]; !calc.PreviousDay || calc.AwaitingBar {
		t.Fatalf("previous-day calculation did not carry its date status: %+v", calc)
	}
}

func TestMarketCalculationSurvivesMissingCycleAndSandboxRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dashboard.json")
	now := time.Now()
	closed := now.Truncate(5 * time.Minute).Add(-10 * time.Minute)
	first := clientFreshnessQuote(closed.Add(time.Minute))
	first.EntryMarket.BarBegin = closed.Add(-5 * time.Minute)
	first.StratsMap = map[string]float64{"моментум": .5}
	missing := Quote{Ticker: first.Ticker, EntryDataIssue: "entry_data_missing"}
	other := clientFreshnessQuote(closed.Add(time.Minute))
	other.Ticker = "B"
	d := &dashboard{stocks: []Stock{{Ticker: "A"}, {Ticker: "B"}}, snapPath: path, hub: newRealtimeHub(),
		sandboxCycleQuotes: make(chan sandboxQuoteSnapshot, 1)}
	d.enqueueSandboxCycleQuotes([]Quote{first, other}, nil)
	d.enqueueSandboxCycleQuotes([]Quote{missing, other}, nil)
	snapshot := <-d.sandboxCycleQuotes
	d.publishDashboardSnapshot(snapshot.quotes, 0, snapshot.mapPrices, snapshot.calculations)
	older := clientFreshnessQuote(closed.Add(-4 * time.Minute))
	d.publishDashboardSnapshot([]Quote{older}, 0, nil, nil)
	restarted := &dashboard{stocks: d.stocks, snapPath: path, hub: newRealtimeHub(),
		quotes: []Quote{{Ticker: "A"}, {Ticker: "B"}}, sandboxCycleQuotes: make(chan sandboxQuoteSnapshot, 1)}
	restarted.LoadSnapshot()
	for _, view := range []*dashboard{d, restarted} {
		quotes, calculations := view.marketQuoteSnapshot(now)
		calc, ok := calculations["A"]
		if !ok || calc.BarClosedAt == nil || !calc.BarClosedAt.Equal(closed) || calc.StratsMap["моментум"] != .5 {
			t.Fatalf("missing, expired or older data erased the last calculation: %+v", calculations)
		}
		row := marketSummaryAt(quotes, 1000, nil, now).Prep[0]
		if row.Ready || row.EnterOK || row.Signal != "" || row.BuyLimit != 0 {
			t.Fatalf("display history supplied a signal for orders: %+v", row)
		}
	}
	nextClosed := closed.Add(5 * time.Minute)
	next := clientFreshnessQuote(nextClosed.Add(time.Minute))
	next.EntryMarket.BarBegin = closed
	next.Score = -.25
	restarted.publishDashboardSnapshot([]Quote{next}, 0, nil, nil)
	_, calculations := restarted.marketQuoteSnapshot(now)
	if got := calculations["A"]; got.Score != next.Score || !got.BarBegin.Equal(closed) || got.BarClosedAt == nil || !got.BarClosedAt.Equal(nextClosed) {
		t.Fatalf("new calculation did not replace the previous one: %+v", got)
	}
}

func TestClientFreshnessPublishedCopyDoesNotAliasCache(t *testing.T) {
	q := clientFreshnessQuote(time.Now())
	q.Indicators, q.Strats, q.StratsMap = []float64{1}, []float64{2}, map[string]float64{"s": 3}
	d := &dashboard{quotes: []Quote{q}}
	out := d.snapshotQuotes()
	out[0].EntryMarket.ObservedAt = time.Time{}
	out[0].Indicators[0], out[0].Strats[0], out[0].StratsMap["s"] = 10, 20, 30
	if d.quotes[0].EntryMarket.ObservedAt.IsZero() || d.quotes[0].Indicators[0] != 1 || d.quotes[0].Strats[0] != 2 || d.quotes[0].StratsMap["s"] != 3 {
		t.Fatal("API consumer mutated the engine/dashboard source cache")
	}
}

func TestClientFreshnessSSEAndRESTAgreeOnVerifiedAccountIncludingZero(t *testing.T) {
	for _, equity := range []float64{0, 10000} {
		b := validSnapshotBroker()
		b.snapshot.Equity, b.snapshot.Cash, b.snapshot.AvailableCash = equity, equity, equity
		d := &dashboard{br: b, hub: newRealtimeHub(), pf: &Portfolio{Deposit: 999999}, freeCapital: 99999}
		ch := d.hub.add()
		d.publishStatus()
		var status map[string]any
		if json.Unmarshal([]byte((<-ch).Data), &status) != nil {
			t.Fatal("invalid status")
		}
		d.hub.remove(ch)
		w := httptest.NewRecorder()
		d.apiPortfolioHandler(w, httptest.NewRequest(http.MethodGet, "/api/portfolio", nil))
		var account map[string]any
		if json.Unmarshal(w.Body.Bytes(), &account) != nil || w.Code != 200 || status["accountAvailable"] != true || status["deposit"] != equity || status["openPositions"] != float64(0) || status["freeCapital"] != account["freeCapital"] || status["accountValidUntil"] != account["validUntil"] {
			t.Fatal("SSE account differs from REST or zero was hidden", status, account)
		}
		w = httptest.NewRecorder()
		d.apiBrokerStatusHandler(w, httptest.NewRequest(http.MethodGet, "/api/broker", nil))
		var header map[string]any
		if json.Unmarshal(w.Body.Bytes(), &header) != nil || w.Code != 200 || header["validUntil"] != account["validUntil"] {
			t.Fatal("broker header renewed source expiry", header, account)
		}
	}
}

func TestClientFreshnessSSERejectsExpiredAccountSnapshot(t *testing.T) {
	b := validSnapshotBroker()
	b.snapshot.RetrievedAt = time.Now().Add(-time.Minute)
	d := &dashboard{br: b, hub: newRealtimeHub()}
	ch := d.hub.add()
	defer d.hub.remove(ch)
	d.publishStatus()
	var out map[string]any
	if json.Unmarshal([]byte((<-ch).Data), &out) != nil || out["accountAvailable"] != false || out["deposit"] != nil {
		t.Fatal("SSE accepted stale account", out)
	}
}

func TestClientFreshnessConcurrentPublishAndRefresh(t *testing.T) {
	d := &dashboard{hub: newRealtimeHub(), quotes: []Quote{clientFreshnessQuote(time.Now())}}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				d.mu.Lock()
				d.quotes = []Quote{clientFreshnessQuote(time.Now())}
				d.freeCapital = float64(j)
				d.mu.Unlock()
				d.publishQuotes()
				d.publishStatus()
				d.snapshotQuotes()
			}
		}()
	}
	wg.Wait()
}

func TestClientFreshnessMarketNoAccountCannotClaimReady(t *testing.T) {
	d := &dashboard{quotes: []Quote{clientFreshnessQuote(time.Now())}, freeCapital: 999999}
	w := httptest.NewRecorder()
	d.apiMarketHandler(w, httptest.NewRequest(http.MethodGet, "/api/market", nil))
	var out marketResp
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.AccountAvailable || len(out.Prep) != 1 || out.Prep[0].Ready || out.Prep[0].EnterOK {
		t.Fatal("market preparation used unverified cached capital", w.Body.String())
	}
}

func TestClientFreshnessConcurrentNestedCacheMutation(t *testing.T) {
	q := clientFreshnessQuote(time.Now())
	q.Indicators, q.Strats, q.StratsMap = []float64{1}, []float64{2}, map[string]float64{"s": 3}
	d := &dashboard{quotes: []Quote{q}}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				d.mu.Lock()
				d.quotes[0].StratsMap["s"] = float64(j)
				d.quotes[0].Indicators[0], d.quotes[0].Strats[0] = float64(j), float64(j)
				d.quotes[0].EntryMarket.ObservedAt = time.Now()
				d.mu.Unlock()
				d.snapshotQuotes()
			}
		}()
	}
	wg.Wait()
}

// This is a no-network adapter; its account failures exercise the SSE publisher.
var _ broker.AccountSnapshotter = (*snapshotBroker)(nil)
