package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func (*fakeBroker) offlineEntryTimingFixture()  {}
func (*paperBroker) offlineEntryTimingFixture() {}

func freshnessDecision(t *testing.T, at time.Time) *trades.EntryDecision {
	t.Helper()
	d, err := trades.SealEntryDecision(trades.EntryDecision{At: at, Ticker: "A", Buy: true, ReferencePrice: 100})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// Explicit synthetic provenance for positive execution tests; not a history migration.
func freshnessAction(t *testing.T, a Action, at time.Time) Action {
	t.Helper()
	d, err := trades.SealEntryDecision(trades.EntryDecision{At: at, Ticker: a.Ticker, Buy: a.IsBuy, ReferencePrice: 100,
		PolicyID: a.PolicyID, PolicyContextID: a.PolicyContextID, Market: &trades.EntryMarketData{BarBegin: at.Add(-time.Second), ObservedAt: at, IntervalMinutes: 5}})
	if err != nil {
		t.Fatal(err)
	}
	a.EntryDecision = d
	return a
}

func TestSignalFreshnessExpiredDecisionBlockedBeforeBroker(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	a := Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, EntryDecision: freshnessDecision(t, time.Now().Add(-5*time.Minute))}
	if err := e.place(context.Background(), a, nil); err == nil || b.buys != 0 {
		t.Fatal("expired decision reached broker", err, b.buys)
	}
}

func TestSignalFreshnessConfirmationCannotRefreshOriginalClock(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	a := Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, EntryDecision: freshnessDecision(t, time.Now().Add(-5*time.Minute))}
	e.propose(a)
	po := e.PendingOrders()[0]
	if err := e.Confirm(context.Background(), po.ID); err == nil || b.buys != 0 {
		t.Fatal("proposal creation refreshed the original signal clock", err, b.buys)
	}
}

type freshnessCancelBroker struct {
	fakeBroker
	cancels int
}

func (b *freshnessCancelBroker) CancelOrder(string) error { b.cancels++; return nil }

func TestSignalFreshnessWorkingEntryExpiresIntraday(t *testing.T) {
	b := &freshnessCancelBroker{}
	e := recoveryEngine(t, "", b, nil)
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.FixedZone("MSK", 10800))
	addWorking(e, "pending", "A", true, 10, 100)
	p := e.pending[0]
	p.EntryDecision = freshnessDecision(t, now.Add(-5*time.Minute))
	p.Created = now // Pending metadata cannot extend an old decision.
	assureCancelledOrderFixture(t, e)
	e.expireWorking(context.Background(), now)
	if b.cancels != 1 || p.Status != statusCanceled {
		t.Fatal("expired entry remained working during the session", b.cancels, p.Status)
	}
}

func TestSignalFreshnessCoversSurviveEveningCleanup(t *testing.T) {
	b := &freshnessCancelBroker{}
	e := recoveryEngine(t, "", b, nil)
	e.ledger["A"] = &ledgerPos{qty: -10, avg: 100}
	addWorking(e, "cover", "A", true, 10, 100)
	p := e.pending[0]
	p.Cover = true
	now := time.Date(2026, 11, 3, 19, 0, 0, 0, time.FixedZone("MSK", 10800))
	e.expireWorking(context.Background(), now)
	if b.cancels != 0 || p.Status != statusWorking {
		t.Fatal("evening entry cleanup canceled a reduce-only cover")
	}
}

type freshnessSource struct{ offset time.Duration }

func (s freshnessSource) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	return []moex.Candle{{Begin: time.Now().Add(s.offset), Open: 100, High: 100, Low: 100, Close: 100, Volume: 100}}, nil
}

func TestSignalFreshnessFutureSourceCannotOfferEntry(t *testing.T) {
	q, _ := fetchAllQuotes(context.Background(), freshnessSource{time.Minute}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0, 0, 0, 0, 0, false, 0, false)
	if len(q) != 1 {
		t.Fatal("fixture missing quote")
	}
	if blocked, _ := entrySessionBlocked(EngineConfig{}, &q[0], time.Now()); !blocked {
		t.Fatal("future candle permitted an entry")
	}
}

func TestSignalFreshnessHistoricalSourceCannotOfferEntry(t *testing.T) {
	q, _ := fetchAllQuotes(context.Background(), freshnessSource{-time.Hour}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0, 0, 0, 0, 0, false, 0, false)
	if len(q) != 1 {
		t.Fatal("fixture missing quote")
	}
	if blocked, _ := entrySessionBlocked(EngineConfig{}, &q[0], time.Now()); !blocked {
		t.Fatal("old candle returned now permitted an entry")
	}
}

func TestSignalFreshnessQuoteReadersKeepOriginalMOEXObservation(t *testing.T) {
	now := time.Now().In(risk.MSK)
	bucket := now.Truncate(5 * time.Minute)
	if bucket.Add(-5*time.Minute).Format(time.DateOnly) != now.Format(time.DateOnly) {
		t.Skip("fixture needs two intraday buckets in the current Moscow day")
	}
	downgrade := false
	httpClient := &http.Client{Timeout: time.Second, Transport: behaviorMOEXTransport(func(r *http.Request) (*http.Response, error) {
		rows := [][]any{}
		if r.URL.Query().Get("start") == "0" {
			if downgrade {
				rows = append(rows, []any{90, 90, 90, 90, 1, bucket.Add(-5 * time.Minute).Format("2006-01-02 15:04:05")})
			} else {
				rows = append(rows, []any{99, 99, 99, 99, 1, bucket.Add(-time.Minute).Format("2006-01-02 15:04:05")},
					[]any{101, 101, 101, 101, 1, bucket.Format("2006-01-02 15:04:05")})
			}
		}
		data, err := json.Marshal(map[string]any{"candles": map[string]any{
			"columns": []string{"open", "close", "high", "low", "volume", "begin"}, "data": rows,
		}})
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(data))), Header: make(http.Header), Request: r}, nil
	})}
	source, err := moex.NewUsingHTTPClient(httpClient, datacenter.RetryOpts{Attempts: 1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	source.EnableRuntimeCandleHistory()
	ctx := context.Background()
	stocks := []Stock{{Ticker: "BSPB"}}
	read := func() (Quote, []moex.Candle) {
		quotes, bars := fetchAllQuotes(ctx, source, mandatoryChoiceIndicator{strategy.Buy}, stocks, 5, 2, 0, 0, 0, 0, 0, 0, false, 0, false)
		return quotes[0], bars["BSPB"]
	}
	first, _ := read()
	if first.EntryMarket == nil || first.Price != 101 {
		t.Fatal("fixture did not publish the newer window", first.Error)
	}
	downgrade = true
	second, contextBars := read()
	if second.EntryMarket == nil || second.Price != first.Price || !second.EntryMarket.ObservedAt.Equal(first.EntryMarket.ObservedAt) {
		t.Fatal("regressed input replaced or renewed the quote", second.EntryMarket, second.Price)
	}
	if len(contextBars) != 1 || !contextBars[0].Begin.Equal(bucket.Add(-5*time.Minute)) {
		t.Fatal("a reused forming candle was counted as closed", contextBars)
	}
	pf, err := NewPortfolio(filepath.Join(t.TempDir(), "portfolio.json"))
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{client: source, stocks: stocks, interval: 5, history: 2, pf: pf, ind: mandatoryChoiceIndicator{strategy.Buy}}
	d.refreshOnce(ctx)
	web := d.snapshotQuotes()[0]
	if web.Price != first.Price || web.EntryMarket == nil || !web.EntryMarket.ObservedAt.Equal(first.EntryMarket.ObservedAt) {
		t.Fatal("dashboard and engine disagreed on the same observed price", web.Price, web.EntryMarket)
	}
	at := first.EntryMarket.ObservedAt.Add(trades.EntrySignalTTL + time.Nanosecond)
	if issue := sourceQuotePriceIssue(second, at, true); issue != "entry_data_observation_expired" {
		t.Fatal("reused data could pass the original receipt deadline", issue)
	}
}

func TestSignalFreshnessProductionNeedsOriginalMarketData(t *testing.T) {
	for _, kind := range []string{"missing decision", "legacy decision", "stale observation"} {
		t.Run(kind, func(t *testing.T) {
			b := validSnapshotBroker()
			e := recoveryEngine(t, "", b, nil)
			a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
			switch kind {
			case "missing decision":
				a.EntryDecision = nil
			case "legacy decision":
				a.EntryDecision = freshnessDecision(t, time.Now())
			case "stale observation":
				d := *a.EntryDecision
				d.Market = trades.CopyEntryMarketData(d.Market)
				d.Market.ObservedAt = d.At.Add(-3 * time.Minute)
				d.Market.BarBegin = d.Market.ObservedAt.Add(-time.Second)
				var err error
				a.EntryDecision, err = trades.SealEntryDecision(d)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := e.place(context.Background(), a, nil); err == nil || b.buys != 0 {
				t.Fatal("missing original timing reached production contract", err)
			}
		})
	}
}

func TestSignalFreshnessInvalidSeriesCannotCreateCurrentData(t *testing.T) {
	now := time.Now()
	good := moex.Candle{Begin: now.Add(-time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 1}
	for _, kind := range []string{"zero time", "future", "duplicate", "unordered", "NaN", "range", "volume", "interval"} {
		t.Run(kind, func(t *testing.T) {
			all := []moex.Candle{good}
			interval := 5
			switch kind {
			case "zero time":
				all[0].Begin = time.Time{}
			case "future":
				all[0].Begin = now.Add(time.Minute)
			case "duplicate":
				all = append(all, good)
			case "unordered":
				next := good
				next.Begin = good.Begin.Add(-time.Minute)
				all = append(all, next)
			case "NaN":
				all[0].Close = math.NaN()
			case "range":
				all[0].Close = 102
			case "volume":
				all[0].Volume = -1
			case "interval":
				interval = 7
			}
			if _, issue := entryMarketFromCandles(all, interval, now); issue == "" {
				t.Fatal("bad source had no exclusion")
			}
		})
	}
}

func TestSignalFreshnessInvalidEntryDataDoesNotSuppressStop(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, avg: 100}
	a := freshnessAction(t, Action{Ticker: "A", Shares: 10, Price: 99}, time.Now().Add(-time.Hour))
	if err := e.place(context.Background(), a, nil); err != nil || b.sells != 1 {
		t.Fatal("expired entry clock suppressed risk reduction", err)
	}
}

func TestSignalFreshnessExpiryAccountsForFinalPartialFill(t *testing.T) {
	fee := 1.0
	b := &cancelStateBroker{state: &broker.OrderState{Status: statusCanceled, FilledShares: 4, Price: 100, Commission: &fee}}
	path := filepath.Join(t.TempDir(), "state.json")
	e := recoveryEngine(t, path, b, nil)
	addWorking(e, "entry", "A", true, 10, 100)
	p := e.pending[0]
	now := time.Now()
	p.EntryDecision = freshnessAction(t, Action{Ticker: "A", IsBuy: true}, now.Add(-5*time.Minute)).EntryDecision
	e.expireWorking(context.Background(), now)
	if b.cancels != 1 || e.ledger["A"].qty != 4 || p.Filled != 4 || p.Status != statusCanceled {
		t.Fatal("final fill was lost on TTL cancellation")
	}
	e.expireWorking(context.Background(), now)
	if b.cancels != 1 || e.ledger["A"].qty != 4 {
		t.Fatal("expiry applied the fill twice")
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if r.ledger["A"].qty != 4 {
		t.Fatal("restart lost the expired order fill")
	}
}

func TestSignalFreshnessUncertainExpiryKeepsPendingAndHold(t *testing.T) {
	b := &cancelStateBroker{cancelErr: errors.New("timeout")}
	e := recoveryEngine(t, "", b, nil)
	addWorking(e, "entry", "A", true, 10, 100)
	p := e.pending[0]
	p.EntryDecision = freshnessDecision(t, time.Now().Add(-5*time.Minute))
	e.expireWorking(context.Background(), time.Now())
	if len(e.pending) != 1 || p.Status != statusWorking || !e.uncertainTickers["A"] {
		t.Fatal("failed TTL cancel lost pending uncertainty")
	}
}

func TestSignalFreshnessManualEntryRequiresFreshSourceWithoutInventedFeatures(t *testing.T) {
	b := validSnapshotBroker()
	e := recoveryEngine(t, "", b, nil)
	// This test covers data provenance, independently of the wall-clock session.
	// Keep all sizing/loss limits; only the offline fixture permits closed hours.
	rc := e.rk.Config()
	rc.TradeOnGap = true
	e.rk = risk.New(rc)
	if err := e.ManualOrder(context.Background(), true, "A", 1, 100, "manual"); err == nil || b.buys != 0 {
		t.Fatal("manual entry invented missing source context")
	}
	at := time.Now()
	m := freshnessAction(t, Action{Ticker: "A", IsBuy: true}, at).EntryDecision.Market
	e.rememberEntryMarkets([]Quote{{Ticker: "A", Price: 100, EntryMarket: m}})
	if err := e.ManualOrder(context.Background(), true, "A", 1, 100, "manual"); err != nil || b.buys != 1 {
		t.Fatal("fresh manual request failed", err)
	}
	d := e.ledger["A"].entryDecision
	if d == nil || d.Market == nil || len(d.Ind) != 0 || d.Strategy != "api-request" {
		t.Fatal("request provenance missing or model indicators invented")
	}
}

func TestSignalFreshnessMarketCacheClearsMissingAndDuplicateTickers(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	m := freshnessAction(t, Action{Ticker: "A", IsBuy: true}, time.Now()).EntryDecision.Market
	q := Quote{Ticker: "A", Price: 100, EntryMarket: m}
	e.rememberEntryMarkets([]Quote{q})
	m.IntervalMinutes = 60
	if e.entryMarkets["A"].IntervalMinutes != 5 {
		t.Fatal("cache aliases source")
	}
	e.rememberEntryMarkets([]Quote{q, q})
	if len(e.entryMarkets) != 0 {
		t.Fatal("duplicate quote remained usable")
	}
	e.rememberEntryMarkets([]Quote{q})
	e.rememberEntryMarkets(nil)
	if len(e.entryMarkets) != 0 {
		t.Fatal("missing quote retained stale cache")
	}
}

type freshnessSecondarySource struct{ secondary time.Time }

func (s *freshnessSecondarySource) Candles(ctx context.Context, ticker string, interval int, from, till time.Time) ([]moex.Candle, error) {
	if interval == 60 {
		s.secondary = time.Now()
	}
	return freshnessSource{}.Candles(ctx, ticker, interval, from, till)
}

func TestSignalFreshnessReceiptPrecedesSecondaryTimeframeFetch(t *testing.T) {
	s := &freshnessSecondarySource{}
	q, _ := fetchAllQuotes(context.Background(), s, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0, 0, 0, 1, 0, false, 0, false)
	if len(q) != 1 || q[0].EntryMarket == nil || s.secondary.IsZero() || !q[0].EntryMarket.ObservedAt.Before(s.secondary) {
		t.Fatal("secondary fetch refreshed primary receipt")
	}
}

func TestSignalFreshnessClosedSandboxM15ContextBetweenCloses(t *testing.T) {
	begin := time.Date(2026, 11, 19, 10, 0, 0, 0, risk.MSK)
	at := begin.Add(26 * time.Minute)
	bars := []moex.Candle{{Begin: begin, Open: 100, High: 101, Low: 99, Close: 100}}
	receipt := strings.Repeat("a", 64)
	market := &trades.EntryMarketData{BarBegin: begin.Add(20 * time.Minute), ObservedAt: at, IntervalMinutes: 5, VolumeReceiptID: receipt}
	if issue := recordEntryMarketDependency(market, bars, 15, at, "", nil); issue != "entry_dependency_entry_source_bar_expired" {
		t.Fatal("legacy M15 candle age was changed", issue)
	}
	if issue := recordEntryMarketDependency(market, bars, 15, at, receipt, nil); issue != "" || market.ValidateFreshness(at) != nil {
		t.Fatal("closed M15 context was lost before the next close", issue, market)
	}
	if want, got := begin.Add(27*time.Minute).UTC().Format(time.RFC3339Nano), marketValidity(market, true); got != want {
		t.Fatal("display and execution disagree on primary expiry", got, want)
	}
	after := begin.Add(30*time.Minute + time.Second)
	updated := trades.CopyEntryMarketData(market)
	updated.ObservedAt, updated.BarBegin = after, begin.Add(25*time.Minute)
	updated.Dependencies[0].ObservedAt = after
	if err := updated.ValidateFreshness(after); err == nil || err.Error() != "entry_dependency_expired_or_future" {
		t.Fatal("same M15 became usable after the next interval closed", err)
	}
	if issue := recordEntryMarketDependency(updated, bars, 15, after, receipt, nil); issue != "entry_dependency_entry_source_bar_expired" {
		t.Fatal("engine appended overdue M15 context", issue)
	}
	updated.Dependencies[0].BarBegin = begin.Add(30 * time.Minute)
	if err := updated.ValidateFreshness(after); err == nil || err.Error() != "entry_dependency_unclosed" {
		t.Fatal("forming M15 was mistaken for closed context", err)
	}
}

type freshnessDelayedAccount struct {
	*snapshotBroker
	read bool
}

func (b *freshnessDelayedAccount) AccountSnapshot() (broker.AccountSnapshot, error) {
	b.read = true
	time.Sleep(1200 * time.Millisecond)
	b.quoteAt = time.Now()
	return b.snapshot, nil
}

func TestSignalFreshnessRecheckedAfterBrokerAccountRead(t *testing.T) {
	b := &freshnessDelayedAccount{snapshotBroker: validSnapshotBroker()}
	e := recoveryEngine(t, "", b, nil)
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now().Add(-trades.EntrySignalTTL+time.Second))
	err := e.place(context.Background(), a, nil)
	if !b.read || err == nil || !strings.Contains(err.Error(), "entry_decision_expired") || b.buys != 0 {
		t.Fatal("slow preflight allowed an expired entry", err, b.read)
	}
}

type freshnessAuxSource struct{ kind string }

func (s freshnessAuxSource) Candles(ctx context.Context, ticker string, interval int, from, till time.Time) ([]moex.Candle, error) {
	if interval != 60 {
		return freshnessSource{}.Candles(ctx, ticker, interval, from, till)
	}
	if s.kind == "read" {
		return nil, errors.New("offline")
	}
	offset := time.Minute
	if s.kind == "old" {
		offset = -2 * time.Hour
	}
	return freshnessSource{offset}.Candles(ctx, ticker, interval, from, till)
}

func TestSignalFreshnessAuxiliaryDataCannotBypassPrimaryClock(t *testing.T) {
	for _, kind := range []string{"read", "future", "old"} {
		t.Run(kind, func(t *testing.T) {
			q, _ := fetchAllQuotes(context.Background(), freshnessAuxSource{kind}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0, 0, 0, 1, 0, false, 0, false)
			if len(q) != 1 || q[0].EntryDataIssue == "" {
				t.Fatal("invalid auxiliary input lacked a reason")
			}
			if blocked, _ := entrySessionBlocked(EngineConfig{}, &q[0], time.Now()); !blocked {
				t.Fatal("fresh primary data hid bad auxiliary data")
			}
		})
	}
}

func TestSignalFreshnessRestoreClearsCurrentDataCache(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	m := freshnessAction(t, Action{Ticker: "A", IsBuy: true}, time.Now()).EntryDecision.Market
	e.rememberEntryMarkets([]Quote{{Ticker: "A", Price: 100, EntryMarket: m}})
	e.RestoreState()
	if len(e.entryMarkets) != 0 {
		t.Fatal("restore retained a current-data cache")
	}
}

func TestSignalFreshnessRejectedConfirmationCannotReappearAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.propose(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100, EntryDecision: freshnessDecision(t, time.Now().Add(-5*time.Minute))})
	e.saveState()
	if err := e.Confirm(context.Background(), e.pending[0].ID); err == nil {
		t.Fatal("expired confirmation accepted")
	}
	if e.pending[0].Status != statusCanceled || e.pending[0].ErrMsg == "" {
		t.Fatal("expired proposal not explained")
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if len(r.pending) != 0 {
		t.Fatal("rejected stale proposal returned after restart")
	}
}

type freshnessUnknownBroker struct{ broker.Broker }

func TestSignalFreshnessUnknownAdapterCannotOmitTimingContract(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", &freshnessUnknownBroker{Broker: b}, nil)
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil); err == nil || b.buys != 0 {
		t.Fatal("unknown adapter silently inherited an offline timing exemption", err)
	}
}
