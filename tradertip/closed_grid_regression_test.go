package main

import (
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

func TestClosedGridRegressionIncompleteBucketCannotEnterSimulation(t *testing.T) {
	base := time.Date(2018, 1, 10, 10, 0, 0, 0, time.UTC)
	bars := []aistrat.Bar{{Time: base, Open: 100, High: 101, Low: 99, Close: 100, Volume: 100}, {Time: base.Add(4 * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 100}}
	if n := len(aggregate5mBars(bars)); n != 0 {
		t.Fatal("grid accepted a two-minute fragment as a five-minute candle", n)
	}
}
