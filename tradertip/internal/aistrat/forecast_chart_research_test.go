package aistrat

import (
	"reflect"
	"testing"
	"time"
)

func TestResearchChartForecastRequiresClosedWindowAndStaysOutOfDecisions(t *testing.T) {
	research, err := LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(trainingTestConfig(t), nil)
	day := time.Date(2026, 11, 19, 0, 0, 0, 0, mskZone)
	open := day.Add(10 * time.Hour)
	bars := make([]BarRecord, fnetK+2)
	for i := range bars {
		close := 100 + float64(i%5)/10
		bars[i] = BarRecord{Ticker: "SBER", Bar: Bar{Time: open.Add(time.Duration(i) * 5 * time.Minute),
			Open: close, High: close, Low: close, Close: close, DurationMinutes: 5}}
	}
	last := bars[len(bars)-2].Bar
	anchor := last.Time.Add(5 * time.Minute)
	at := anchor.Add(time.Minute)
	before := s.ForecastTradePlanAt(day, "SBER", at)
	view, ok := research.Chart(s, day, at, bars, false)
	if !ok || view.Alternative == nil || view.Alternative.Method != "network_research" ||
		len(view.Alternative.Points) != 13 || view.Alternative.Points[0].Time != anchor.Format(time.RFC3339) ||
		view.Alternative.Points[0].Price != last.Close ||
		view.Alternative.Points[12].Time != anchor.Add(time.Hour).Format(time.RFC3339) {
		t.Fatalf("unexpected chart from closed candles: %+v", view)
	}
	if len(view.Forecast) != 0 || view.Source.ValidatedOOS || view.Source.ExecutionAuthorized ||
		view.Source.LiveAuthorized || view.DecisionPlan().Signal != "HOLD" ||
		!reflect.DeepEqual(before, s.ForecastTradePlanAt(day, "SBER", at)) {
		t.Fatal("chart affected trading admission")
	}
	end := anchor.Add(2 * time.Hour)
	market := research.MarketPath(s, day, at, end, bars)
	if len(market) < 14 || market[0].Time != anchor.Format(time.RFC3339) ||
		market[len(market)-1].Time != end.Format(time.RFC3339) ||
		!reflect.DeepEqual(before, s.ForecastTradePlanAt(day, "SBER", at)) {
		t.Fatalf("expected the market path to reach the phase close without changing the decision: %+v", market)
	}
	if shortened := research.MarketPath(s, day, at, end.Add(-time.Minute), bars); len(shortened) != len(market)-1 {
		t.Fatal("market path included the candle that closes after the phase", shortened)
	}
	if stale := research.MarketPath(s, day, anchor.Add(5*time.Minute), end, bars[:len(bars)-1]); len(stale) > 0 {
		t.Fatal("market research path accepted an expired input", stale)
	}
	if _, ok := research.Chart(s, day, anchor.Add(-time.Second), bars, false); ok {
		t.Fatal("forming candle accepted")
	}
	if _, ok := research.Chart(s, day, anchor.Add(5*time.Minute), bars[:len(bars)-1], false); ok {
		t.Fatal("stale candle accepted")
	}
	if _, ok := research.Chart(s, day, day.AddDate(0, 0, -8), bars, true); ok {
		t.Fatal("chart accepted time before evaluation")
	}
	bars[len(bars)-1].Bar.Time = anchor.Add(10 * time.Minute)
	later := anchor.Add(16 * time.Minute)
	past, ok := research.Chart(s, day, later, bars, true)
	if !ok || !past.Source.At.Equal(anchor) || !reflect.DeepEqual(past.Alternative, view.Alternative) {
		t.Fatalf("latest complete earlier window not preserved: %+v", past)
	}
	if _, ok := research.Chart(s, day, later, bars, false); ok {
		t.Fatal("explicit time used a past forecast after a gap")
	}
}
