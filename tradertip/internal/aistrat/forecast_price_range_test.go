package aistrat

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPriceRangeUsesNineClosedCandlesWithoutFutureData(t *testing.T) {
	model, err := LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	if model.interval.Lookback != 9 || len(model.interval.Bands) != 12 {
		t.Fatal("unexpected calibration")
	}
	s := NewAIStrategy(trainingTestConfig(t), nil)
	day := time.Date(2026, 11, 19, 0, 0, 0, 0, mskZone)
	start := day.Add(7 * time.Hour)
	bars := make([]BarRecord, 10)
	for i := range bars {
		price := 100 + float64(i%3)/4
		bars[i] = BarRecord{Ticker: "AFLT", Bar: Bar{Time: start.Add(time.Duration(i) * priceRangeStep), DurationMinutes: 5,
			Open: price, High: price, Low: price, Close: price}}
	}
	anchor := start.Add(9 * priceRangeStep)
	view, ok := model.PriceRange(s, day, anchor, bars, false)
	if !ok || view.Alternative.Method != PriceRangeMethod || len(view.Alternative.Points) != 13 {
		t.Fatalf("calibration unavailable for nine complete candles: %+v", view)
	}
	for i, point := range view.Alternative.Points[1:] {
		target := anchor.Add(time.Duration(i+1) * priceRangeStep).Format(time.RFC3339)
		if point.Time != target || !(point.Lo < point.Price && point.Price < point.Hi) {
			t.Fatalf("invalid interval: %+v", point)
		}
	}
	next := &bars[9].Bar
	next.Open, next.High, next.Low, next.Close = 1000, 1000, 1000, 1000
	changed, ok := model.PriceRange(s, day, anchor, bars, false)
	if !ok || !reflect.DeepEqual(changed.Alternative, view.Alternative) {
		t.Fatal("unclosed future candle changed the interval")
	}
	if len(view.Forecast) != 0 || view.Source.ExecutionAuthorized || view.DecisionPlan().Signal != "HOLD" {
		t.Fatal("a price interval affected trading admission")
	}
	if short, ok := model.PriceRange(s, day, anchor.Add(-time.Minute), bars, false); ok ||
		short.Source.Issue != "forecast_range_window_unavailable" || len(short.ChartBars) != 8 ||
		!strings.Contains(short.Source.Detail, "8 из 9") {
		t.Fatal("an unclosed ninth candle acquired coverage")
	}
	if stale, ok := model.PriceRange(s, day, anchor.Add(priceRangeStep), bars[:9], false); ok ||
		stale.Source.Issue != "forecast_range_window_unavailable" || len(stale.ChartBars) != 9 ||
		!strings.Contains(stale.Source.Detail, "Следующая пятиминутная свеча отсутствует") {
		t.Fatal("a stale complete window did not report the missing next candle")
	}
}
