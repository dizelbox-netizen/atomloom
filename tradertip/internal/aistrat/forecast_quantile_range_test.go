package aistrat

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestQuantileRangeMatchesFrozenLightGBM(t *testing.T) {
	var rows []struct {
		Day         string
		StartMinute int
		Bars        [][5]float64
		Features    []float64
		RMS         float64
		Bands       [][2]float64
	}
	raw, err := os.ReadFile("testdata/forecast_quantile_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) < 80 {
		t.Fatalf("only %d parity cases", len(rows))
	}
	model, err := LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range rows {
		day, err := time.ParseInLocation(time.DateOnly, row.Day, mskZone)
		if err != nil {
			t.Fatal(err)
		}
		window := make([]BarRecord, len(row.Bars))
		start := day.Add(time.Duration(row.StartMinute) * time.Minute)
		for j, b := range row.Bars {
			window[j].Bar = Bar{Time: start.Add(time.Duration(j) * priceRangeStep), DurationMinutes: 5,
				Open: b[0], High: b[1], Low: b[2], Close: b[3], Volume: b[4]}
		}
		anchor := start.Add(time.Duration(len(window)) * priceRangeStep)
		scale := recentRangeVolatility(window, model.interval.VolatilityFloor)
		features, ok := quantileRangeFeatures(window, anchor, scale)
		if !ok || math.Abs(scale-row.RMS) > 1e-12 || len(features) != len(row.Features) {
			t.Fatalf("features unavailable for vector %d, %s", i, row.Day)
		}
		for j, v := range row.Features {
			if math.Abs(features[j]-v) > 1e-9 {
				t.Fatalf("vector %d feature %d = %.12g, want %.12g", i, j, features[j], v)
			}
		}
		bands := model.quantiles.bands(features)
		if len(bands) != len(row.Bands) {
			t.Fatalf("vector %d horizon count differs", i)
		}
		for j, band := range bands {
			if band.Minute != 5*(j+1) || band.Lo > band.Hi || math.Abs(band.Lo-row.Bands[j][0]) > 1e-10 || math.Abs(band.Hi-row.Bands[j][1]) > 1e-10 {
				t.Fatalf("vector %d horizon %d = %g...%g, want %v", i, band.Minute, band.Lo, band.Hi, row.Bands[j])
			}
		}
	}
}

func TestQuantileRangeChartCutoffAndVolumeFallback(t *testing.T) {
	model, err := LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(trainingTestConfig(t), nil)
	day := time.Date(2026, 11, 21, 0, 0, 0, 0, mskZone)
	start := day.Add(14 * time.Hour)
	bars := make([]BarRecord, 10)
	for i := range bars {
		price := 100 + float64(i)/9
		bars[i] = BarRecord{Ticker: "FESH", Bar: Bar{Time: start.Add(time.Duration(i) * priceRangeStep),
			DurationMinutes: 5, Open: price, High: price + .4, Low: price - .15, Close: price + .2, Volume: float64(300 + i*20)}}
	}
	at := start.Add(9 * priceRangeStep)
	first, ok := model.PriceRange(s, day, at, bars, false)
	if !ok || first.Source.Scope != quantileRangeScope || len(first.Alternative.Points) != 13 ||
		!strings.Contains(first.Source.Detail, "Ретроспективный расчёт") {
		t.Fatalf("quantile chart unavailable: %+v", first)
	}
	if first.Source.ExecutionAuthorized || len(first.Forecast) != 0 || first.DecisionPlan().Signal != "HOLD" {
		t.Fatal("chart model supplied a trading direction")
	}
	bars[9].Bar.Volume *= 1_000_000
	bars[9].Bar.High *= 4
	changed, ok := model.PriceRange(s, day, at, bars, false)
	if !ok || !reflect.DeepEqual(first.Alternative, changed.Alternative) {
		t.Fatal("the unclosed candle changed the forecast")
	}
	for i := range bars {
		bars[i].Bar.Volume = 0
	}
	fallback, ok := model.PriceRange(s, day, at, bars, false)
	if !ok || fallback.Source.Scope != "research_chart_price_range" || len(fallback.Alternative.Points) != 13 ||
		!strings.Contains(fallback.Source.Detail, "Данных для оценки по цене и объёму недостаточно") {
		t.Fatalf("missing volume lost the price-only range: %+v", fallback)
	}
}
