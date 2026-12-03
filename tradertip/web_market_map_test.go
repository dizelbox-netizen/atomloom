package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
)

func TestMarketMapRestoresPreviousSessionBeforeUpstreamResponds(t *testing.T) {
	const board = `{
		"securities":{"columns":["SECID","BOARDID","PREVPRICE","PREVDATE"],
			"data":[["BSPB","TQBR",250,"2026-11-18"],["FESH","TQBR",60,"2026-11-18"]]},
		"marketdata":{"columns":["SECID","BOARDID","LAST","NUMTRADES","TIME","UPDATETIME","SYSTIME"],
			"data":[["BSPB","TQBR",245,80,"17:29:51","17:30:00","2026-11-19 17:45:00"],
			["FESH","TQBR",61,30,"17:31:00","17:31:01","2026-11-19 17:45:00"]]}
	}`
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "snapshot.json")
	dashboardWithMarket := func(stocks []Stock, transport behaviorCheckpointTransport) *dashboard {
		t.Helper()
		client, err := moex.NewUsingHTTPClient(&http.Client{Transport: transport, Timeout: marketMapRequestTimeout}, datacenter.RetryOpts{}, 0)
		if err != nil {
			t.Fatal(err)
		}
		d := &dashboard{ctx: ctx, stocks: stocks, marketMap: marketMapFeed{client: client}}
		d.SetSnapshotPath(path)
		d.LoadSnapshot()
		return d
	}
	readView := func(d *dashboard, request context.Context) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		d.apiMarketMapHandler(w, httptest.NewRequest(http.MethodGet, "/api/market-map", nil).WithContext(request))
		return w
	}
	first := dashboardWithMarket([]Stock{{Ticker: "BSPB"}, {Ticker: "FESH"}}, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(board))}, nil
	})
	if w := readView(first, ctx); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"price":245`) {
		t.Fatalf("initial board: %d %s", w.Code, w.Body)
	}
	finish := make(chan struct{})
	defer close(finish)
	restarted := dashboardWithMarket([]Stock{{Ticker: "BSPB"}, {Ticker: "ROSN"}}, func(r *http.Request) (*http.Response, error) {
		select {
		case <-finish:
		case <-r.Context().Done():
		}
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("unavailable"))}, nil
	})
	request, stop := context.WithTimeout(ctx, 300*time.Millisecond)
	defer stop()
	w := readView(restarted, request)
	var view marketMapSnapshot
	if w.Code != http.StatusOK || request.Err() != nil || json.Unmarshal(w.Body.Bytes(), &view) != nil {
		t.Fatalf("first response with upstream unavailable: %d %s", w.Code, w.Body)
	}
	q := view.Quotes["BSPB"]
	if len(view.Quotes) != 1 || q.Price != 245 || q.PreviousClose != 250 || q.ChangePct == nil ||
		!view.AsOf.Equal(time.Date(2026, 11, 19, 14, 30, 0, 0, time.UTC)) || !strings.Contains(w.Body.String(), `"restored":true`) {
		t.Fatalf("restored prices, session time or scope: %s", w.Body)
	}
}

func TestMarketMapRefreshSurvivesBrowserDisconnectAndKeepsCachedPrices(t *testing.T) {
	const board = `{
		"securities":{"columns":["SECID","BOARDID","PREVPRICE","PREVDATE"],
			"data":[["BSPB","TQBR",250,"2026-11-18"]]},
		"marketdata":{"columns":["SECID","BOARDID","LAST","NUMTRADES","TIME","UPDATETIME","SYSTIME"],
			"data":[["BSPB","TQBR",245,80,"17:29:51","17:30:00","2026-11-19 17:45:00"]]}
	}`
	lifetime, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	replies := make(chan int)
	upstream := make(chan context.Context, 2)
	transport := behaviorCheckpointTransport(func(r *http.Request) (*http.Response, error) {
		upstream <- r.Context()
		select {
		case status := <-replies:
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(board))}, nil
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	})
	client, err := moex.NewUsingHTTPClient(&http.Client{Transport: transport, Timeout: marketMapRequestTimeout}, datacenter.RetryOpts{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{ctx: lifetime, stocks: []Stock{{Ticker: "BSPB"}}, marketMap: marketMapFeed{client: client}}
	hit := func(ctx context.Context) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		d.apiMarketMapHandler(w, httptest.NewRequest(http.MethodGet, "/api/market-map", nil).WithContext(ctx))
		return w
	}
	upstreamRequest := func() context.Context {
		t.Helper()
		select {
		case ctx := <-upstream:
			return ctx
		case <-lifetime.Done():
			t.Fatal("MOEX request did not start")
			return nil
		}
	}
	finish := func(status int) {
		t.Helper()
		d.marketMap.mu.Lock()
		pending := d.marketMap.refreshing
		d.marketMap.mu.Unlock()
		select {
		case replies <- status:
		case <-lifetime.Done():
			t.Fatal("MOEX request stopped before the response")
		}
		select {
		case <-pending:
		case <-lifetime.Done():
			t.Fatal("MOEX response was not published")
		}
	}
	browser, disconnect := context.WithCancel(lifetime)
	defer disconnect()
	response := make(chan *httptest.ResponseRecorder, 1)
	go func() { response <- hit(browser) }()
	first := upstreamRequest()
	disconnect()
	select {
	case w := <-response:
		if w.Code != http.StatusServiceUnavailable || first.Err() != nil {
			t.Fatalf("browser response %d, MOEX context %v", w.Code, first.Err())
		}
	case <-lifetime.Done():
		t.Fatal("browser request did not end on disconnect")
	}
	finish(http.StatusOK)
	if w := hit(lifetime); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"previousClose":250`) {
		t.Fatalf("cache did not receive the price and reference close: %d %s", w.Code, w.Body)
	}
	d.marketMap.mu.Lock()
	d.marketMap.nextAttempt = time.Time{}
	d.marketMap.mu.Unlock()
	if w := hit(lifetime); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"price":245`) {
		t.Fatalf("refresh hid the cached price: %d %s", w.Code, w.Body)
	}
	upstreamRequest()
	finish(http.StatusServiceUnavailable)
	if w := hit(lifetime); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"price":245`) ||
		!strings.Contains(w.Body.String(), `"refreshFailed":true`) {
		t.Fatalf("upstream failure hid the cached price or its status: %d %s", w.Code, w.Body)
	}
}

func TestMarketMapServesVerifiedClosesBeforePublicBoardResponse(t *testing.T) {
	lifetime, stop := context.WithCancel(context.Background())
	defer stop()
	upstream := make(chan struct{})
	client, err := moex.NewUsingHTTPClient(&http.Client{Transport: behaviorCheckpointTransport(func(r *http.Request) (*http.Response, error) {
		close(upstream)
		<-r.Context().Done()
		return nil, r.Context().Err()
	}), Timeout: marketMapRequestTimeout}, datacenter.RetryOpts{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Truncate(5 * time.Minute)
	prior, future := at.Add(-5*time.Minute), at.Add(5*time.Minute)
	verified := marketMapPrice{Price: 236.59, BarBegin: prior, ClosedAt: &at}
	d := &dashboard{
		ctx: lifetime, marketMap: marketMapFeed{client: client},
		sandboxCycleQuotes: make(chan sandboxQuoteSnapshot, 1),
		stocks:             []Stock{{Ticker: "BSPB"}, {Ticker: "FESH"}, {Ticker: "ROSN"}},
		mapPrices: map[string]marketMapPrice{
			"BSPB": verified, "FESH": {Price: 70, BarBegin: prior},
			"ROSN": {Price: 227, BarBegin: at, ClosedAt: &future}, "FOREIGN": verified,
		},
	}
	readCloses := func() marketMapSnapshot {
		t.Helper()
		request, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		w := httptest.NewRecorder()
		d.apiMarketMapHandler(w, httptest.NewRequest(http.MethodGet, "/api/market-map", nil).WithContext(request))
		var view marketMapSnapshot
		if w.Code != http.StatusOK || request.Err() != nil || json.Unmarshal(w.Body.Bytes(), &view) != nil {
			t.Fatalf("verified close unavailable before public board response: %d %s", w.Code, w.Body)
		}
		price := view.Closes["BSPB"]
		if len(view.Closes) != 1 || price.Price != verified.Price || price.ClosedAt == nil || !price.ClosedAt.Equal(at) ||
			view.CloseAsOf == nil || !view.CloseAsOf.Equal(at) {
			t.Fatalf("invalid candle source, price or scope: %+v", view)
		}
		return view
	}
	if view := readCloses(); !view.AsOf.IsZero() || len(view.Quotes) != 0 {
		t.Fatalf("closed candle was assigned to the public feed: %+v", view)
	}
	select {
	case <-upstream:
	case <-time.After(time.Second):
		t.Fatal("public reference data did not refresh in the background")
	}
	d.marketMap.mu.Lock()
	done := d.marketMap.refreshing
	d.marketMap.mu.Unlock()
	stop()
	<-done

	d.ctx = context.Background()
	d.marketMap.client = nil
	if view := readCloses(); !view.RefreshFailed {
		t.Fatalf("missing public source lost its status: %+v", view)
	}
}

func TestMarketMapPartialRefreshPreservesQuotesAndRejectsRegressions(t *testing.T) {
	const securities = `"securities":{"columns":["SECID","BOARDID","PREVPRICE","PREVDATE"],"data":[
		["BSPB","TQBR",250,"2026-11-18"],["FESH","TQBR",60,"2026-11-18"],["ROSN","TQBR",300,"2026-11-18"]]}`
	responses := []string{
		`["BSPB","TQBR",245,80,"17:29:51","17:30:00","2026-11-19 17:45:00"],
		["FESH","TQBR",61,30,"17:29:52","17:30:00","2026-11-19 17:45:00"],
		["ROSN","TQBR",310,50,"17:30:51","17:31:00","2026-11-19 17:46:00"]`,
		`["BSPB","TQBR",247,82,"17:30:04","17:30:05","2026-11-19 17:45:05"],
		["FESH","TQBR",62,29,"17:29:50","17:30:05","2026-11-19 17:45:05"]`,
		`["BSPB","TQBR",240,80,"17:29:51","17:30:00","2026-11-19 17:45:00"]`,
		`["ROSN","TQBR",312,56,"17:31:51","17:32:00","2026-11-19 17:47:00"]`,
	}
	var body string
	transport := behaviorCheckpointTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	client, err := moex.NewUsingHTTPClient(&http.Client{Transport: transport, Timeout: marketMapRequestTimeout}, datacenter.RetryOpts{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{stocks: []Stock{{Ticker: "BSPB"}, {Ticker: "FESH"}, {Ticker: "ROSN"}}, marketMap: marketMapFeed{client: client}}
	refresh := func(rows string) marketMapSnapshot {
		t.Helper()
		body = `{` + securities + `,"marketdata":{"columns":["SECID","BOARDID","LAST","NUMTRADES","TIME","UPDATETIME","SYSTIME"],"data":[` + rows + `]}}`
		d.marketMap.refreshing = make(chan struct{})
		d.marketMap.refresh(context.Background(), d.stocks)
		w := httptest.NewRecorder()
		d.apiMarketMapHandler(w, httptest.NewRequest(http.MethodGet, "/api/market-map", nil))
		var snapshot marketMapSnapshot
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &snapshot) != nil {
			t.Fatalf("market map response: %d %s", w.Code, w.Body)
		}
		return snapshot
	}
	first := refresh(responses[0])
	second := refresh(responses[1])
	if second.RefreshFailed || !second.AsOf.Equal(first.AsOf) || len(second.Quotes) != 3 ||
		second.Quotes["BSPB"].Price != 247 || second.Quotes["FESH"].Price != 61 || second.Quotes["ROSN"].Price != 310 {
		t.Fatalf("partial snapshot did not advance only the fresh quote: %+v", second)
	}
	third := refresh(responses[2])
	if !third.RefreshFailed || third.Quotes["BSPB"].Price != 247 || len(third.Quotes) != 3 {
		t.Fatalf("regressive response replaced the snapshot: %+v", third)
	}
	d.stocks = []Stock{{Ticker: "BSPB"}, {Ticker: "ROSN"}}
	fourth := refresh(responses[3])
	if fourth.RefreshFailed || !fourth.AsOf.After(third.AsOf) || len(fourth.Quotes) != 2 ||
		fourth.Quotes["BSPB"].Price != 247 || fourth.Quotes["ROSN"].Price != 312 {
		t.Fatalf("recovered snapshot did not respect the current watchlist: %+v", fourth)
	}
}
