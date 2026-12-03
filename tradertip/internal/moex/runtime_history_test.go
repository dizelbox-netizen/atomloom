package moex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRuntimeCandleHistoryKeepsClosedDatesAndReloadsCurrentDate(t *testing.T) {
	today := time.Now().In(moscowLoc)
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, moscowLoc)
	yesterday := today.AddDate(0, 0, -1)
	from, till := yesterday.Add(6*time.Hour), today.Add(time.Minute)
	fullCalls, currentCalls := 0, 0
	failTerminal := false
	c := New(time.Second)
	c.http.Transport = candleContractTransport(func(r *http.Request) (*http.Response, error) {
		date := r.URL.Query().Get("from")
		if (date != yesterday.Format(time.DateOnly) && date != today.Format(time.DateOnly)) ||
			r.URL.Query().Get("till") != today.Format(time.DateOnly) || r.URL.Query().Get("interval") != "1" {
			return nil, fmt.Errorf("unexpected civil dates or native interval")
		}
		spansDates := date == yesterday.Format(time.DateOnly)
		close := 101.0
		if spansDates {
			fullCalls++
		} else {
			currentCalls++
			close = 102
		}
		rows := [][]any{}
		if r.URL.Query().Get("start") == "0" {
			if spansDates {
				rows = append(rows, []any{100, 100, 100, 100, 17, date + " 00:00:00"})
			}
			rows = append(rows, []any{close, close, close, close, 17, today.Format(time.DateOnly) + " 00:00:00"})
		} else if spansDates && failTerminal {
			return nil, fmt.Errorf("lost the terminal page")
		}
		raw, err := json.Marshal(contractPage(contractColumns(), rows))
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
	})
	c.EnableRuntimeCandleHistory()
	failTerminal = true
	if got, err := c.Candles(context.Background(), "SBER", 5, from, till); err == nil || got != nil || currentCalls != 0 {
		t.Fatal("partial closed history was accepted", got, err)
	}
	failTerminal = false
	first, err := c.Candles(context.Background(), "SBER", 5, from, till)
	if err != nil || len(first) != 2 || first[0].Close != 100 || first[1].Close != 101 {
		t.Fatal("first complete history", first, err)
	}
	first[0].Close = 500
	second, err := c.Candles(context.Background(), "SBER", 15, from, till)
	if err != nil || len(second) != 2 || second[0].Close != 100 || second[1].Close != 102 ||
		!second[1].Begin.Equal(today) || fullCalls != 4 || currentCalls != 2 {
		t.Fatal("shared native window lost ownership, timestamps or current freshness", second, err, fullCalls, currentCalls)
	}
}

func TestRuntimeCandleHistoryWaiterSurvivesOwnerCancellation(t *testing.T) {
	c := New(time.Second)
	c.EnableRuntimeCandleHistory()
	h := c.runtimeHistory
	key := candleDateRange{"SBER", "2026-11-18", "2026-11-18", 1}
	owner, cancel := context.WithCancel(context.Background())
	defer cancel()
	begun := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		_, err := h.load(owner, key, func() ([]Candle, error) {
			close(begun)
			<-owner.Done()
			return nil, owner.Err()
		})
		firstDone <- err
	}()
	<-begun
	var calls atomic.Int32
	read := func() ([]Candle, error) {
		calls.Add(1)
		return []Candle{{Close: 100}}, nil
	}
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	waited := make(chan struct{})
	go func() {
		defer close(waited)
		got, err := h.load(ctx, key, read)
		if err != nil || len(got) != 1 || got[0].Close != 100 {
			t.Errorf("live waiter lost the shared history: %v %v", got, err)
		}
	}()
	cancel()
	<-waited
	if !errors.Is(<-firstDone, context.Canceled) || calls.Load() != 1 {
		t.Fatal("cancelled owner caused duplicate backend calls", calls.Load())
	}
}

func TestRuntimeCandleObservationUsesOriginalReceiptUntilExpiry(t *testing.T) {
	c := New(time.Second)
	c.EnableRuntimeCandleHistory()
	h := c.runtimeHistory
	bar := time.Date(2026, 11, 19, 16, 55, 0, 0, moscowLoc)
	key := candleDateRange{"BSPB", "2026-11-16", "2026-11-19", 5}
	observed := bar.Add(4*time.Minute + time.Second)
	const limit = 2 * time.Minute
	first := CandleObservation{Candles: []Candle{{Begin: bar, Close: 101}}, ObservedAt: observed}
	latestMinute := bar.Add(4 * time.Minute)
	if got, err := h.observe(key, latestMinute, first, limit); err != nil || got.Reused {
		t.Fatal("initial observation", got, err)
	}
	first.Candles[0].Close = 200
	older := CandleObservation{Candles: []Candle{{Begin: bar, Close: 90}}, ObservedAt: observed.Add(limit)}
	for attempt := 0; attempt < 2; attempt++ {
		got, err := h.observe(key, latestMinute.Add(-time.Minute), older, limit)
		if err != nil || !got.Reused || !got.ObservedAt.Equal(observed) || got.Candles[0].Close != 101 {
			t.Fatal("regression replaced a newer observation or renewed its receipt", got, err)
		}
		got.Candles[0].Close = 300
	}
	older.ObservedAt = older.ObservedAt.Add(time.Nanosecond)
	if got, err := h.observe(key, latestMinute.Add(-time.Minute), older, limit); !errors.Is(err, ErrCandleResponseRegressed) || len(got.Candles) != 0 {
		t.Fatal("regression survived the original freshness deadline", got, err)
	}
	other := key
	other.First = "2026-11-17"
	if got, err := h.observe(other, latestMinute.Add(-time.Minute), older, limit); err != nil || got.Reused || got.Candles[0].Close != 90 {
		t.Fatal("retention crossed requested history ranges", got, err)
	}
	next := key
	next.Last = "2026-11-20"
	older.ObservedAt = older.ObservedAt.AddDate(0, 0, 1)
	older.Candles[0].Begin = bar.AddDate(0, 0, 1)
	if got, err := h.observe(next, latestMinute.AddDate(0, 0, 1), older, limit); err != nil || got.Reused || len(h.observations) != 1 {
		t.Fatal("old observations survived a new Moscow day", got, err)
	}
}

func TestRuntimeCandleObservationRejectsExpiredBarWithRecentReceipt(t *testing.T) {
	c := New(time.Second)
	c.EnableRuntimeCandleHistory()
	h := c.runtimeHistory
	bar := time.Date(2026, 11, 19, 16, 55, 0, 0, moscowLoc)
	key := candleDateRange{"BSPB", "2026-11-16", "2026-11-19", 5}
	first := CandleObservation{Candles: []Candle{{Begin: bar, Close: 101}}, ObservedAt: bar.Add(6*time.Minute + 59*time.Second)}
	if _, err := h.observe(key, bar, first, 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	regressed := CandleObservation{Candles: []Candle{{Begin: bar.Add(-5 * time.Minute), Close: 90}}, ObservedAt: first.ObservedAt.Add(2 * time.Second)}
	if got, err := h.observe(key, regressed.Candles[0].Begin, regressed, 2*time.Minute); !errors.Is(err, ErrCandleResponseRegressed) || len(got.Candles) != 0 {
		t.Fatal("recent receipt extended an expired bar", got, err)
	}
	fresh := CandleObservation{Candles: []Candle{{Begin: bar.Add(5 * time.Minute), Close: 102}}, ObservedAt: regressed.ObservedAt}
	if got, err := h.observe(key, fresh.Candles[0].Begin, fresh, 2*time.Minute); err != nil || got.Reused || got.Candles[0].Close != 102 {
		t.Fatal("new observation cannot recover after regression", got, err)
	}
}

func TestRuntimeCandleHistoryPaginationAcrossWatchlist(t *testing.T) {
	const symbols = 112
	now := time.Now().In(moscowLoc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, moscowLoc)
	yesterday := today.AddDate(0, 0, -1)
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		q := r.URL.Query()
		start, err := strconv.Atoi(q.Get("start"))
		if err != nil || start < 0 {
			http.Error(w, "invalid fixture offset", http.StatusBadRequest)
			return
		}
		rows := [][]any{}
		for _, day := range []time.Time{yesterday, today} {
			date := day.Format(time.DateOnly)
			if date < q.Get("from") || date > q.Get("till") {
				continue
			}
			count := 3
			if day.Equal(today) {
				count = 1
			}
			for i := 0; i < count; i++ {
				stamp := day.Add(time.Duration(i) * time.Minute).Format("2006-01-02 15:04:05")
				rows = append(rows, []any{100, 100, 100, 100, 17, stamp})
			}
		}
		start = min(start, len(rows))
		_ = json.NewEncoder(w).Encode(contractPage(contractColumns(), rows[start:min(start+2, len(rows))]))
	}))
	defer server.Close()
	httpClient := server.Client()
	c := New(3 * time.Second)
	c.http.Transport = candleContractTransport(func(r *http.Request) (*http.Response, error) {
		local := r.Clone(r.Context())
		local.URL.Scheme, local.URL.Host = "http", strings.TrimPrefix(server.URL, "http://")
		return httpClient.Transport.RoundTrip(local)
	})
	ctx := context.Background()
	load := func() [][]Candle {
		t.Helper()
		all := make([][]Candle, symbols)
		for i := range all {
			bars, err := c.Candles(ctx, fmt.Sprintf("T%03d", i), 1, yesterday, today)
			if err != nil || len(bars) != 4 {
				t.Fatalf("fixture candles for symbol %d: %v %v", i, bars, err)
			}
			all[i] = bars
		}
		return all
	}
	baseline := load()
	baselineRequests := reads.Swap(0)
	c.EnableRuntimeCandleHistory()
	cold := load()
	coldRequests := reads.Swap(0)
	warm := load()
	warmRequests := reads.Swap(0)
	for i := range baseline {
		if !slices.Equal(baseline[i], cold[i]) || !slices.Equal(baseline[i], warm[i]) {
			t.Fatalf("cache altered fixture candles for symbol %d", i)
		}
	}
	t.Logf("requests for %d symbols: baseline=%d cold=%d warm=%d", symbols, baselineRequests, coldRequests, warmRequests)
	if baselineRequests != 3*symbols || coldRequests != baselineRequests || warmRequests != 2*symbols {
		t.Fatal("unexpected request counts")
	}
	bounded, err := WithCandleLimits(ctx, CandleLimits{MaxRows: 10, MaxBytes: 1 << 20, MaxRequests: 2})
	if err != nil {
		t.Fatal(err)
	}
	if bars, err := c.Candles(bounded, "T000", 1, yesterday, today); !errors.Is(err, ErrCandleBudget) || bars != nil || reads.Load() != 2 {
		t.Fatal("runtime cache changed bounded candle acquisition", bars, err, reads.Load())
	}
}
