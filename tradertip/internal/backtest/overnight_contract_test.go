package backtest

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

func overnightManualStock(name string, at time.Time, opens, closes []float64, interval int) BasketStock {
	s := BasketStock{Ticker: name, Lot: 1, IntervalMinutes: interval}
	for i, open := range opens {
		close := closes[i]
		s.Candles = append(s.Candles, moex.Candle{Begin: at.Add(time.Duration(i*interval) * time.Minute), Open: open, Close: close, High: math.Max(open, close), Low: math.Min(open, close)})
	}
	return s
}

func TestOvernightContractRejectsWithinSessionBars(t *testing.T) {
	s := overnightManualStock("A", time.Date(2026, 1, 12, 7, 0, 0, 0, time.UTC), []float64{100, 101}, []float64{100, 101}, 5)
	r := RunOvernight([]BasketStock{s}, 10000, 0)
	if r.NDays != 0 || r.InputError == "" {
		t.Fatal("intraday bar was counted as an overnight session", r.NDays)
	}
}

func TestOvernightContractWeekdayUsesMSK(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	start := time.Date(2026, 1, 11, 0, 0, 0, 0, msk).UTC()
	s := overnightManualStock("A", start, []float64{100, 101}, []float64{100, 101}, 1440)
	r := RunOvernightByWeekday([]BasketStock{s}, 10000, 0)
	if len(r) != 1 || r[0].Weekday != "пн" {
		t.Fatalf("MSK Monday was labelled using UTC: %+v", r)
	}
}

func TestOvernightContractBasketMeanMustPrecedeCompounding(t *testing.T) {
	start := time.Date(2026, 1, 11, 7, 0, 0, 0, time.UTC)
	a := overnightManualStock("A", start, []float64{100, 200}, []float64{100, 100}, 1440)
	b := overnightManualStock("B", start, []float64{100, 100}, []float64{100, 200}, 1440)
	r := RunOvernight([]BasketStock{a, b}, 10000, 0)
	if math.Abs(r.FullCap-15000) > 1e-8 {
		t.Fatalf("basket product-of-means inflated close-to-close index: actual %.12f manual 15000", r.FullCap)
	}
}

func TestOvernightContractCostsUseCashFundedRoundtrip(t *testing.T) {
	s := overnightManualStock("A", time.Date(2026, 1, 11, 7, 0, 0, 0, time.UTC), []float64{100, 100}, []float64{100, 100}, 1440)
	r := RunOvernight([]BasketStock{s}, 10000, .01)
	expected := (0.99/1.01 - 1) * 100
	if math.Abs(r.OverNetPct-expected) > 1e-8 {
		t.Fatalf("roundtrip cost does not reconcile to cash: actual %.12f manual %.12f", r.OverNetPct, expected)
	}
}

func TestOvernightContractFullRangeRetainsLastSession(t *testing.T) {
	s := overnightManualStock("A", time.Date(2026, 1, 11, 7, 0, 0, 0, time.UTC), []float64{100, 100, 100}, []float64{100, 100, 100}, 1440)
	r := RangeSlice([]BasketStock{s}, 0, 1)
	if len(r) != 1 || len(r[0].Candles) != 3 {
		t.Fatal("full chronological range silently dropped last session")
	}
}

func TestOvernightContractRangesShareCalendarBoundary(t *testing.T) {
	start := time.Date(2026, 1, 1, 7, 0, 0, 0, time.UTC)
	a := overnightManualStock("A", start, make([]float64, 10), make([]float64, 10), 1440)
	b := overnightManualStock("B", start.Add(6*24*time.Hour), make([]float64, 4), make([]float64, 4), 1440)
	for _, s := range []*BasketStock{&a, &b} {
		for i := range s.Candles {
			s.Candles[i].Open, s.Candles[i].Close, s.Candles[i].High, s.Candles[i].Low = 100, 100, 100, 100
		}
	}
	early, late := RangeSlice([]BasketStock{a, b}, 0, .5), RangeSlice([]BasketStock{a, b}, .5, 1)
	if len(early) == 0 || len(late) == 0 {
		t.Fatal("manual split lost a whole segment")
	}
	var lastEarly time.Time
	firstLate := start.Add(100 * 24 * time.Hour)
	for _, s := range early {
		for _, c := range s.Candles {
			if c.Begin.After(lastEarly) {
				lastEarly = c.Begin
			}
		}
	}
	for _, s := range late {
		for _, c := range s.Candles {
			if c.Begin.Before(firstLate) {
				firstLate = c.Begin
			}
		}
	}
	if !lastEarly.Before(firstLate) {
		t.Fatal("per-instrument fractions overlap chronological research ranges")
	}
}

func TestOvernightContractNonfiniteInputIsSerializableRejection(t *testing.T) {
	s := overnightManualStock("A", time.Date(2026, 1, 11, 7, 0, 0, 0, time.UTC), []float64{100, 100}, []float64{100, math.NaN()}, 1440)
	r := RunOvernight([]BasketStock{s}, 10000, 0)
	if r.InputError == "" {
		t.Fatal("nonfinite daily input not explicitly rejected")
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal("nonfinite observation produced unserializable financial result", err)
	}
}

func TestOvernightContractUsesSeparateDeclaredExecutionCosts(t *testing.T) {
	s := overnightManualStock("A", time.Date(2026, 1, 11, 7, 0, 0, 0, time.UTC), []float64{100, 110}, []float64{100, 110}, 1440)
	r := AnalyzeDailySessions([]BasketStock{s}, 10000, execution.CostModel{CommissionPct: .01, SpreadPct: .02, SlippagePct: .01})
	// Independent Decimal oracle: 10000/(103*1.01)*106.7*.99.
	if r.InputError != "" || math.Abs(r.OverNetCap-10154.090166298183) > 1e-8 {
		t.Fatalf("separate buy/sell fills and commissions do not reconcile: %+v", r)
	}
	if r.Status != "DIAGNOSTIC_NOT_VALIDATED" || len(r.Limitations) == 0 || r.ExecutionAuthorized || r.ValidatedOOS || r.LiveApproved {
		t.Fatal("descriptive result acquired trading/validation authority")
	}
}

func TestOvernightContractNetDrawdownIncludesBothChargedSessions(t *testing.T) {
	s := overnightManualStock("A", time.Date(2026, 1, 11, 7, 0, 0, 0, time.UTC), []float64{100, 100, 100}, []float64{100, 100, 100}, 1440)
	r := RunOvernight([]BasketStock{s}, 10000, .01)
	expected := math.Pow(.99/1.01, 2)
	if r.InputError != "" || r.OverDD != 0 || r.IntrDD != 0 || math.Abs(r.OverNetDD-(1-expected)) > 1e-10 || math.Abs(r.IntrNetCap-10000*expected) > 1e-8 {
		t.Fatalf("gross and net drawdown confused: %+v", r)
	}
	weekdayProduct := 1.
	for _, day := range r.Weekdays {
		weekdayProduct *= 1 + day.NetPct/100
	}
	if math.Abs(weekdayProduct-expected) > 1e-10 {
		t.Fatal("weekday and full aggregation diverged")
	}
}

func TestOvernightContractRejectsMalformedInputsBeforeAnyResult(t *testing.T) {
	valid := overnightManualStock("A", time.Date(2026, 1, 11, 7, 0, 0, 0, time.UTC), []float64{100, 100}, []float64{100, 100}, 1440)
	for _, problem := range []string{"duplicate_ticker", "duplicate_day", "unordered", "invalid_ohlc", "zero_initial", "nan_initial", "nan_cost", "negative_cost", "impossible_fill"} {
		t.Run(problem, func(t *testing.T) {
			s := valid
			s.Candles = append([]moex.Candle(nil), valid.Candles...)
			stocks, initial, cost := []BasketStock{s}, 10000., execution.CostModel{}
			switch problem {
			case "duplicate_ticker":
				stocks = append(stocks, s)
			case "duplicate_day":
				stocks[0].Candles[1].Begin = stocks[0].Candles[0].Begin.Add(time.Hour)
			case "unordered":
				stocks[0].Candles[0], stocks[0].Candles[1] = stocks[0].Candles[1], stocks[0].Candles[0]
			case "invalid_ohlc":
				stocks[0].Candles[1].High = 99
			case "zero_initial":
				initial = 0
			case "nan_initial":
				initial = math.NaN()
			case "nan_cost":
				cost.CommissionPct = math.NaN()
			case "negative_cost":
				cost.SlippagePct = -.01
			case "impossible_fill":
				cost.SpreadPct, cost.SlippagePct = .5, .5
			}
			r := AnalyzeDailySessions(stocks, initial, cost)
			if r.Status != "REJECTED" || r.InputError == "" || r.NDays != 0 || len(r.Weekdays) != 0 {
				t.Fatal("malformed diagnostic returned partial metrics", r)
			}
			if _, err := json.Marshal(r); err != nil {
				t.Fatal("rejection cannot be recorded", err)
			}
		})
	}
}

func TestOvernightContractRangesCopySelectedObservations(t *testing.T) {
	s := overnightManualStock("A", time.Date(2026, 1, 11, 7, 0, 0, 0, time.UTC), []float64{100, 100, 100, 100}, []float64{100, 100, 100, 100}, 1440)
	s.AI = []float64{1, 2, 3, 4}
	s.ExecutionCandles = append([]moex.Candle(nil), s.Candles...)
	r := RangeSlice([]BasketStock{s}, .5, 1)
	if len(r) != 1 || len(r[0].Candles) != 2 || len(r[0].ExecutionCandles) != 2 || !reflect.DeepEqual(r[0].AI, []float64{3, 4}) {
		t.Fatal("range retained following/preceding observations")
	}
	r[0].Candles[0].Close, r[0].ExecutionCandles[0].Close, r[0].AI[0] = 1, 1, 1
	if s.Candles[2].Close != 100 || s.ExecutionCandles[2].Close != 100 || s.AI[2] != 3 {
		t.Fatal("range aliases caller observations")
	}
	for _, bounds := range [][2]float64{{-.1, 1}, {.5, .5}, {0, 1.1}, {0, math.NaN()}} {
		if RangeSlice([]BasketStock{s}, bounds[0], bounds[1]) != nil {
			t.Fatal("invalid range accepted")
		}
	}
}
