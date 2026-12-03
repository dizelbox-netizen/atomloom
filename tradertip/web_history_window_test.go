package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/risk"
)

type selectedHistorySource func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error)

func (f selectedHistorySource) Candles(ctx context.Context, ticker string, minutes int, from, to time.Time) ([]moex.Candle, error) {
	return f(ctx, ticker, minutes, from, to)
}

func TestSelectedHistoryLoadsOnlyTheRequestedMoscowDate(t *testing.T) {
	day := behaviorMidnight(time.Now()).AddDate(0, 0, -3)
	var reads atomic.Int64
	d := &dashboard{}
	d.SetHistoryClient(selectedHistorySource(func(_ context.Context, ticker string, minutes int, from, to time.Time) ([]moex.Candle, error) {
		reads.Add(1)
		if ticker != "FESH" || minutes != 5 || !from.Equal(day) || !to.Equal(day.AddDate(0, 0, 1).Add(-time.Nanosecond)) {
			t.Errorf("wrong day request: %s %d %s %s", ticker, minutes, from, to)
		}
		point := func(at time.Time, price float64) moex.Candle {
			return moex.Candle{Begin: at, Open: price, High: price, Low: price, Close: price, Volume: 100}
		}
		return []moex.Candle{point(day.Add(-5*time.Minute), 70), point(day, 71),
			point(day.Add(5*time.Minute), 72), point(day.AddDate(0, 0, 1), 73)}, nil
	}))
	for i := 0; i < 2; i++ {
		url := "/api/history?ticker=fesh&day=" + day.Format(time.DateOnly)
		response := httptest.NewRecorder()
		d.apiHistoryHandler(response, httptest.NewRequest(http.MethodGet, url, nil))
		var result histResp
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != 200 ||
			result.Day != day.Format(time.DateOnly) || len(result.Ranges) != 1 || result.Best != "" {
			t.Fatal("wrong response", response.Body, err)
		}
		points := result.Ranges["5м"].Points
		if len(points) != 2 || points[0].Close != 71 || points[1].Close != 72 {
			t.Fatal("another day or unrelated price leaked to the chart", points)
		}
	}
	if reads.Load() != 1 {
		t.Fatal("identical day was not cached", reads.Load())
	}
	response := httptest.NewRecorder()
	invalid := httptest.NewRequest(http.MethodGet, "/api/history?ticker=FESH&day=2026-02-29", nil)
	d.apiHistoryHandler(response, invalid)
	if response.Code != 400 || reads.Load() != 1 {
		t.Fatal("invalid calendar date reached the source", response.Code)
	}
}

func TestSlowSelectedHistoryDoesNotBlockAnotherTicker(t *testing.T) {
	day := behaviorMidnight(time.Now().In(risk.MSK)).AddDate(0, 0, -1)
	started := make(chan struct{})
	d := &dashboard{}
	d.SetHistoryClient(selectedHistorySource(func(ctx context.Context, ticker string, _ int, _, _ time.Time) ([]moex.Candle, error) {
		if ticker == "FESH" {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return []moex.Candle{{Begin: day, Open: 20, High: 21, Low: 20, Close: 21, Volume: 100}}, nil
	}))
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = d.cachedHistory(ctx, "FESH", "FESH", day)
	}()
	<-started
	short, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	ready := make(chan histResp, 1)
	go func() {
		result, _ := d.cachedHistory(short, "AFLT", "AFLT", day)
		ready <- result
	}()
	select {
	case result := <-ready:
		if len(result.Ranges["5м"].Points) != 1 {
			t.Fatal("second ticker lost its prices", result)
		}
	case <-short.Done():
		t.Fatal("slow ticker held the history cache lock")
	}
	stop()
	<-done
}
