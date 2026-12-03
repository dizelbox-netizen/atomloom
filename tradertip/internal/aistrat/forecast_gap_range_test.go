package aistrat

import (
	"reflect"
	"testing"
	"time"
)

func TestGapPriceRangeUsesOnlyClosedPricesAndRemainingHorizons(t *testing.T) {
	model, err := LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(trainingTestConfig(t), nil)
	day := time.Date(2026, 11, 19, 0, 0, 0, 0, mskZone)
	noon := day.Add(12 * time.Hour)
	bars := make([]BarRecord, 0, 7)
	for i, minute := range []int{0, 5, 20, 25, 35, 40} {
		value := 100 + float64(i)/5
		bars = append(bars, BarRecord{Ticker: "AFLT", Bar: Bar{Time: noon.Add(time.Duration(minute) * time.Minute), DurationMinutes: 5,
			Open: value, High: value, Low: value, Close: value}})
	}
	anchor := noon.Add(45 * time.Minute)
	if _, ok := model.PriceRange(s, day, anchor, bars, false); ok {
		t.Fatal("the complete-window calibration accepted a sparse window")
	}
	view, ok := model.GapPriceRange(s, day, anchor, bars)
	if !ok || view.Source.Scope != "research_chart_price_range_gaps" ||
		len(view.Alternative.Points) != 7 || view.DecisionPlan().Signal != "HOLD" ||
		view.Source.ExecutionAuthorized || len(view.Forecast) != 0 {
		t.Fatalf("unexpected fresh gap forecast: %+v", view)
	}
	got := view.Alternative.Points
	if got[0].Time != anchor.Format(time.RFC3339) || got[0].Price != 101 ||
		got[len(got)-1].Time != anchor.Add(30*time.Minute).Format(time.RFC3339) {
		t.Fatalf("invalid gap range anchor or horizon: %+v", got)
	}
	lagged := anchor.Add(7 * time.Minute)
	delayed, ok := model.GapPriceRange(s, day, lagged, bars)
	if !ok || len(delayed.Alternative.Points) != 6 ||
		delayed.Alternative.Points[1].Time != anchor.Add(10*time.Minute).Format(time.RFC3339) {
		t.Fatal("a delayed series included an elapsed horizon or lost available horizons")
	}
	withForming := append(bars, BarRecord{Ticker: "AFLT", Bar: Bar{
		Time: anchor.Add(5 * time.Minute), DurationMinutes: 5, Open: 900, High: 900, Low: 900, Close: 900,
	}})
	replayed, ok := model.GapPriceRange(s, day, lagged, withForming)
	if !ok || !reflect.DeepEqual(replayed.Alternative, delayed.Alternative) {
		t.Fatal("a forming candle influenced the gap range")
	}
	if _, ok := model.GapPriceRange(s, day, anchor.Add(10*time.Minute), bars); ok {
		t.Fatal("a close older than the calibrated limit was accepted")
	}
	if _, ok := model.GapPriceRange(s, day, anchor, bars[1:]); ok {
		t.Fatal("fewer than six candles produced a range")
	}
	bars[0].Bar.Time = noon.Add(-20 * time.Minute)
	if _, ok := model.GapPriceRange(s, day, anchor, bars); ok {
		t.Fatal("a gap larger than the calibrated limit was accepted")
	}
}
