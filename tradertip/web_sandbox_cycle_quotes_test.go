//go:build go1.25

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/candlevolume"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

type countedSandboxCycleQuotes struct {
	sandboxDailyQuoteFixture
	reads int
}

func (f *countedSandboxCycleQuotes) ReadBatch(ctx context.Context, ticker string, minutes int, from, through time.Time) (candlevolume.Batch, error) {
	f.reads++
	return f.sandboxDailyQuoteFixture.ReadBatch(ctx, ticker, minutes, from, through)
}

func TestDashboardPublishesCompletedSandboxCycleWithoutAnotherQuoteRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		at := time.Now().Truncate(5 * time.Minute).Add(5*time.Minute + 35*time.Second)
		time.Sleep(time.Until(at))
		bar := at.Truncate(5 * time.Minute).Add(-5 * time.Minute)
		fixture := &countedSandboxCycleQuotes{sandboxDailyQuoteFixture: sandboxDailyQuoteFixture{at: at, candles: []moex.Candle{
			{Begin: bar.Add(-5 * time.Minute), Open: 101, High: 101, Low: 101, Close: 101, Volume: 200},
			{Begin: bar, Open: 102, High: 102, Low: 102, Close: 102, Volume: 200},
		}}}
		ordinary := selectedHistorySource(func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
			t.Error("dashboard issued a duplicate market request")
			return nil, fmt.Errorf("ordinary quote source unavailable")
		})
		br := &workflowTestBroker{cash: 10000}
		e := newExecutionTestEngine(EngineConfig{MaxShare: .005}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
		stocks := []Stock{{Ticker: "A"}}
		ind := mandatoryChoiceIndicator{strategy.Hold}
		d := newDashboard(stocks, ordinary, ind, &Portfolio{Deposit: 10000}, br, nil, e, "", 60, 5, 2, 0, 0, 0, false, false, 0, 0, "")
		d.sandboxCycleQuotes = make(chan sandboxQuoteSnapshot, 1)
		e.onSandboxCycleQuotes = d.enqueueSandboxCycleQuotes
		journal := &m5RangeJournal{queue: make(chan []m5RangeInput, 1)}
		e.onSandboxRangeCandles = journal.enqueue
		subscriber := d.hub.add()
		defer d.hub.remove(subscriber)
		go d.refreshLoop(ctx)
		synctest.Wait()

		read := func() publishedQuote {
			t.Helper()
			w := httptest.NewRecorder()
			d.apiQuotesHandler(w, httptest.NewRequest(http.MethodGet, "/api/quotes", nil))
			var rows []publishedQuote
			if w.Code != http.StatusOK || w.Header().Get("X-TraderTip-Quote-Source") != "sandbox-trading-cycle" ||
				json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 1 {
				t.Fatalf("unexpected quote response: %d %s", w.Code, w.Body.String())
			}
			return rows[0]
		}
		if q := read(); q.Price != 0 || q.LastMapPrice != nil {
			t.Fatal("dashboard advertised a quote before the first completed cycle", q)
		}
		source := &sandboxTradingCandles{intraday: fixture, history: ordinary}
		e.Cycle(ctx, source, ind, stocks, 5, 2, 0, 0)
		synctest.Wait()
		if cycle := e.CycleObservation(); cycle.State != "completed" || cycle.InvalidPrices != 0 || fixture.reads != 1 {
			t.Fatalf("unexpected trading cycle or duplicate read: %+v, %d", cycle, fixture.reads)
		}
		select {
		case input := <-journal.queue:
			if len(input) != 1 || len(input[0].bars) != 2 || input[0].receipt != strings.Repeat("5", 64) || !input[0].observedAt.Equal(at) {
				t.Fatalf("range journal did not receive the same candle observation: %+v", input)
			}
		default:
			t.Fatal("no verified M5 range input from the trading cycle")
		}
		fresh := read()
		if fresh.Price != 102 || fresh.EntryMarket == nil || !fresh.EntryMarket.ObservedAt.Equal(at) || fresh.EntryMarket.VolumeReceiptID != strings.Repeat("5", 64) ||
			fresh.LastMapPrice == nil || !fresh.LastMapPrice.BarBegin.Equal(bar) || fresh.LastMapPrice.Price != 102 ||
			fresh.LastMapPrice.ClosedAt == nil || !fresh.LastMapPrice.ClosedAt.Equal(bar.Add(5*time.Minute)) {
			t.Fatalf("dashboard did not publish the verified cycle quote: %+v", fresh)
		}
		select {
		case event := <-subscriber:
			var rows []publishedQuote
			if event.Event != "quote" || json.Unmarshal([]byte(event.Data), &rows) != nil || len(rows) != 1 ||
				rows[0].Price != 102 || rows[0].LastMapPrice == nil || rows[0].LastMapPrice.ClosedAt == nil ||
				!rows[0].LastMapPrice.ClosedAt.Equal(*fresh.LastMapPrice.ClosedAt) {
				t.Fatalf("stream differs from REST: %+v", event)
			}
		default:
			t.Fatal("missing cycle quote stream event")
		}

		expiresAt := bar.Add(5*time.Minute + trades.EntrySignalTTL)
		time.Sleep(time.Until(expiresAt.Add(time.Second)))
		if q := read(); q.Price != 0 || q.PriceValidUntil != "" || q.PriceDataIssue != "entry_source_bar_expired" ||
			q.LastMapPrice == nil || q.LastMapPrice.Price != 102 || d.quotePrice("A") != 0 {
			t.Fatalf("old quote did not expire outside the market map: %+v", q)
		}
	})
}

func TestDashboardPublishesVerifiedStaleSandboxCloseAsDisplayOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		at := time.Now().Truncate(5 * time.Minute).Add(5*time.Minute + time.Minute)
		time.Sleep(time.Until(at))
		bar := at.Truncate(5 * time.Minute).Add(-10 * time.Minute)
		fixture := &countedSandboxCycleQuotes{sandboxDailyQuoteFixture: sandboxDailyQuoteFixture{
			at: at, candles: []moex.Candle{{Begin: bar, Open: 101, High: 102, Low: 100, Close: 102, Volume: 200}},
		}}
		br := &workflowTestBroker{cash: 10000}
		e := newExecutionTestEngine(EngineConfig{MaxShare: .005}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
		stocks := []Stock{{Ticker: "A"}}
		ind := mandatoryChoiceIndicator{strategy.Buy}
		d := newDashboard(stocks, fixture, ind, &Portfolio{Deposit: 10000}, br, nil, e, "", 60, 5, 2, 0, 0, 0, false, false, 0, 0, "")
		d.sandboxCycleQuotes = make(chan sandboxQuoteSnapshot, 1)
		d.SetSnapshotPath(filepath.Join(t.TempDir(), "snapshot.json"))
		e.onSandboxCycleQuotes = d.enqueueSandboxCycleQuotes
		subscriber := d.hub.add()
		defer d.hub.remove(subscriber)
		go d.refreshLoop(ctx)
		synctest.Wait()
		e.Cycle(ctx, &sandboxTradingCandles{intraday: fixture}, ind, stocks, 5, 2, 0, 0)
		synctest.Wait()
		cycle := e.CycleObservation()
		if cycle.State != "completed" || cycle.ExpiredSourceBars != 1 || cycle.BuySignals != 0 || cycle.PlacementAttempts != 0 || fixture.reads != 1 {
			t.Fatalf("old close entered the trading cycle or was read again: %+v, reads %d", cycle, fixture.reads)
		}
		assertDisplayOnly := func(raw []byte) {
			t.Helper()
			var rows []publishedQuote
			if err := json.Unmarshal(raw, &rows); err != nil || len(rows) != 1 {
				t.Fatalf("invalid quote payload: %s (%v)", raw, err)
			}
			q := rows[0]
			p := q.LastMapPrice
			if q.Price != 0 || q.PriceValidUntil != "" || q.SignalValidUntil != "" || q.Signal == strategy.Buy ||
				q.PriceDataIssue != "entry_source_bar_expired" || p == nil || p.Price != 102 || !p.BarBegin.Equal(bar) ||
				p.ClosedAt == nil || !p.ClosedAt.Equal(bar.Add(5*time.Minute)) {
				t.Fatalf("expected a timestamped close without an eligible quote: %+v", q)
			}
		}
		w := httptest.NewRecorder()
		d.apiQuotesHandler(w, httptest.NewRequest(http.MethodGet, "/api/quotes", nil))
		if w.Code != http.StatusOK || d.quotePrice("A") != 0 {
			t.Fatal("map close was used as the current price")
		}
		assertDisplayOnly(w.Body.Bytes())
		select {
		case event := <-subscriber:
			if event.Event != "quote" {
				t.Fatalf("unexpected quote stream event: %s", event.Event)
			}
			assertDisplayOnly([]byte(event.Data))
		default:
			t.Fatal("no event for the map close")
		}

		// Start the dashboard after the trading window, before a fresh cycle.
		stocks = append(stocks, Stock{Ticker: "NEW"})
		restarted := newDashboard(stocks, fixture, ind, &Portfolio{Deposit: 10000}, br, nil, e, "", 60, 5, 2, 0, 0, 0, false, false, 0, 0, "")
		restarted.sandboxCycleQuotes = make(chan sandboxQuoteSnapshot, 1)
		restarted.SetSnapshotPath(d.snapPath)
		restarted.LoadSnapshot()
		w = httptest.NewRecorder()
		restarted.apiQuotesHandler(w, httptest.NewRequest(http.MethodGet, "/api/quotes", nil))
		var rows []publishedQuote
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != 2 {
			t.Fatalf("unexpected quote response after restart: %s (%v)", w.Body, err)
		}
		p := rows[0].LastMapPrice
		if rows[0].Ticker != "A" || p == nil || p.Price != 102 || p.ClosedAt == nil || !p.ClosedAt.Equal(bar.Add(5*time.Minute)) ||
			rows[1].Ticker != "NEW" || rows[1].LastMapPrice != nil {
			t.Fatalf("restart lost the confirmed close or changed the watchlist: %+v", rows)
		}
		if rows[0].Price != 0 || rows[0].PriceValidUntil != "" || rows[0].SignalValidUntil != "" || rows[0].Signal == strategy.Buy ||
			restarted.quotePrice("A") != 0 || restarted.freeCapital != 0 {
			t.Fatalf("restart turned an archived observation into a trading quote or budget: %+v", rows[0])
		}
	})
}

func TestDashboardKeepsVerifiedSandboxCloseWhenAccountReadFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		at := time.Now().Truncate(5 * time.Minute).Add(5*time.Minute + 35*time.Second)
		time.Sleep(time.Until(at))
		bar := at.Truncate(5 * time.Minute).Add(-5 * time.Minute)
		fixture := &countedSandboxCycleQuotes{sandboxDailyQuoteFixture: sandboxDailyQuoteFixture{at: at, candles: []moex.Candle{
			{Begin: bar, Open: 101, High: 102, Low: 101, Close: 102, Volume: 200},
		}}}
		br := &workflowTestBroker{unavailable: true}
		e := newExecutionTestEngine(EngineConfig{MaxShare: .005}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
		stocks := []Stock{{Ticker: "A"}}
		ind := mandatoryChoiceIndicator{strategy.Buy}
		source := &sandboxTradingCandles{intraday: fixture}
		d := newDashboard(stocks, source, ind, &Portfolio{Deposit: 10000}, br, nil, e, "", 60, 5, 2, 0, 0, 0, false, false, 0, 0, "")
		d.sandboxCycleQuotes = make(chan sandboxQuoteSnapshot, 1)
		d.SetSnapshotPath(filepath.Join(t.TempDir(), "snapshot.json"))
		e.onSandboxCycleQuotes = d.enqueueSandboxCycleQuotes
		subscriber := d.hub.add()
		defer d.hub.remove(subscriber)
		go d.refreshLoop(ctx)
		synctest.Wait()
		e.Cycle(ctx, source, ind, stocks, 5, 2, 0, 0)
		synctest.Wait()
		if cycle := e.CycleObservation(); cycle.State != "blocked" || cycle.Stage != "account" || cycle.PlacementAttempts != 0 || br.requests != 0 || fixture.reads != 1 {
			t.Fatalf("unexpected outcome for blocked cycle: %+v, broker requests %d, candle reads %d", cycle, br.requests, fixture.reads)
		}
		checkMapOnly := func(raw []byte) {
			t.Helper()
			var rows []publishedQuote
			if err := json.Unmarshal(raw, &rows); err != nil || len(rows) != 1 {
				t.Fatalf("invalid quote payload: %s (%v)", raw, err)
			}
			q := rows[0]
			if q.Price != 0 || q.Signal == strategy.Buy || q.SignalValidUntil != "" || q.BuyBudget != 0 ||
				q.LastMapPrice == nil || q.LastMapPrice.Price != 102 || !q.LastMapPrice.BarBegin.Equal(bar) ||
				q.LastMapPrice.ClosedAt == nil || !q.LastMapPrice.ClosedAt.Equal(bar.Add(5*time.Minute)) {
				t.Fatalf("expected only a timestamped map close from a blocked cycle: %+v", q)
			}
		}
		w := httptest.NewRecorder()
		d.apiQuotesHandler(w, httptest.NewRequest(http.MethodGet, "/api/quotes", nil))
		if w.Code != http.StatusOK || d.quotePrice("A") != 0 || d.freeCapital != 0 {
			t.Fatal("the blocked cycle supplied a trading price or budget")
		}
		checkMapOnly(w.Body.Bytes())
		select {
		case event := <-subscriber:
			if event.Event != "quote" {
				t.Fatalf("unexpected stream event: %s", event.Event)
			}
			checkMapOnly([]byte(event.Data))
		default:
			t.Fatal("the map close was not published to subscribers")
		}
		saved, err := LoadSnapshot(d.snapPath)
		if err != nil || saved == nil || saved.MapPrices["A"].Price != 102 || saved.FreeCapital != 0 {
			t.Fatalf("map close did not survive in the dashboard snapshot: %+v, %v", saved, err)
		}
	})
}

func TestDashboardCoalescesPendingSandboxQuotesAndMapCloses(t *testing.T) {
	d := &dashboard{sandboxCycleQuotes: make(chan sandboxQuoteSnapshot, 1)}
	bar := time.Now().Truncate(5 * time.Minute).Add(-10 * time.Minute)
	d.enqueueSandboxCycleQuotes([]Quote{{Ticker: "A"}}, map[string]marketMapPrice{
		"A": {Price: 102, BarBegin: bar},
		"B": {Price: 201, BarBegin: bar},
	})
	d.enqueueSandboxCycleQuotes(nil, map[string]marketMapPrice{
		"A": {Price: 103, BarBegin: bar.Add(5 * time.Minute)},
		"B": {Price: 200, BarBegin: bar.Add(-5 * time.Minute)},
	})
	snapshot := <-d.sandboxCycleQuotes
	if len(snapshot.quotes) != 1 || snapshot.quotes[0].Ticker != "A" || snapshot.mapPrices["A"].Price != 103 || snapshot.mapPrices["B"].Price != 201 {
		t.Fatalf("map update dropped completed quotes or newer closes: %+v", snapshot)
	}
}

func TestSandboxMapClosesRequiresTheSameClosedObservation(t *testing.T) {
	bar := time.Date(2026, 11, 26, 8, 30, 0, 0, time.UTC)
	at := bar.Add(11 * time.Minute)
	market := trades.EntryMarketData{BarBegin: bar, ObservedAt: at, IntervalMinutes: 5, VolumeReceiptID: strings.Repeat("5", 64)}
	for _, tc := range []struct {
		name   string
		change func(*Quote, *trades.EntryMarketData, *moex.Candle)
	}{
		{"receipt missing", func(_ *Quote, m *trades.EntryMarketData, _ *moex.Candle) { m.VolumeReceiptID = "" }},
		{"different bar", func(_ *Quote, _ *trades.EntryMarketData, c *moex.Candle) { c.Begin = bar.Add(-5 * time.Minute) }},
		{"unclosed bar", func(_ *Quote, m *trades.EntryMarketData, _ *moex.Candle) { m.ObservedAt = bar.Add(time.Minute) }},
		{"future receipt", func(_ *Quote, m *trades.EntryMarketData, _ *moex.Candle) { m.ObservedAt = at.Add(time.Second) }},
		{"invalid input", func(q *Quote, _ *trades.EntryMarketData, _ *moex.Candle) {
			q.PriceDataIssue = "entry_data_invalid_ohlcv"
		}},
		{"sanity guard", func(q *Quote, _ *trades.EntryMarketData, _ *moex.Candle) { q.SanityBad = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := market
			q := Quote{Ticker: "ROSN", EntryMarket: &m, PriceDataIssue: "entry_source_bar_expired"}
			c := moex.Candle{Begin: bar, Close: 100}
			tc.change(&q, &m, &c)
			if got := sandboxMapCloses([]Quote{q}, map[string][]moex.Candle{q.Ticker: {c}}, at); len(got) != 0 {
				t.Fatalf("unexpected map close: %+v", got)
			}
		})
	}
}
