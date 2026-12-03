package aistrat

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func forecastIntegritySource(t *testing.T, prices []float64, missing int) (*AIStrategy, time.Time) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, nil)
	s.fnet = nil
	at := time.Date(2026, 9, 21, 10, 0, 0, 0, mskZone)
	dir := filepath.Join(cfg.BaseDir(), "raw", at.Format("2006/01/02"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var lines strings.Builder
	for i, price := range prices {
		if i == missing {
			continue
		}
		r := mkBar(at.Add(time.Duration(i)*time.Minute), price)
		r.Bar.DurationMinutes = 1
		r.Observation = ObservationContext{Schema: DenseFeatureSchema, IntervalMinutes: 1}
		lines.WriteString(encodeLine(r))
	}
	if err := os.WriteFile(filepath.Join(dir, "SBER.txt"), []byte(lines.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return s, at
}

func TestForecastIntegritySourceBarClosesBeforeUse(t *testing.T) {
	at := time.Date(2026, 9, 21, 10, 0, 0, 0, mskZone)
	bars := []BarRecord{{Bar: Bar{Time: at, DurationMinutes: 5, Close: 100}}}
	if got := barsAtOrBefore(bars, at); len(got) != 0 {
		t.Fatal("10:00 candle close used before 10:05")
	}
	if got := barsAtOrBefore(bars, at.Add(5*time.Minute)); len(got) != 1 {
		t.Fatal("closed candle absent at exact availability")
	}
}

func TestForecastIntegrityIncompleteAnalysisBucketAndGapsAreUnavailable(t *testing.T) {
	s, at := forecastIntegritySource(t, []float64{100, 101, 102, 103, 104, 200}, -1)
	if got := s.ForecastAt(at, "SBER", at.Add(3*time.Minute)); len(got) != 0 {
		t.Fatal("three closed minutes were used as a complete five-minute candle")
	}
	if got := s.ForecastAt(at, "SBER", at.Add(5*time.Minute)); len(got) == 0 {
		t.Fatal("complete five-minute candle lost")
	}
	s, at = forecastIntegritySource(t, []float64{100, 101, 102, 103, 104, 200}, 2)
	if got := s.ForecastAt(at, "SBER", at.Add(5*time.Minute)); len(got) != 0 {
		t.Fatal("missing source minute manufactured a complete target candle")
	}
}

func TestForecastIntegrityFutureCloseCannotChangeHistoricalCurve(t *testing.T) {
	a, at := forecastIntegritySource(t, []float64{100, 101, 102, 103, 104, 1000}, -1)
	b, _ := forecastIntegritySource(t, []float64{100, 101, 102, 103, 104, 2}, -1)
	x, y := a.ForecastAt(at, "SBER", at.Add(5*time.Minute)), b.ForecastAt(at, "SBER", at.Add(5*time.Minute))
	if len(x) == 0 || !reflect.DeepEqual(x, y) {
		t.Fatal("future 10:05 candle close changed the 10:05 forecast")
	}
}

func TestForecastIntegrityFutureRecommendationCannotAnchorHistoricalCurve(t *testing.T) {
	s, at := forecastIntegritySource(t, []float64{100, 100, 100, 100, 100, 100}, -1)
	cut := at.Add(5 * time.Minute)
	want := s.forecastAtCompute(at, "SBER", cut)
	s.recs["SBER"] = Recommendation{Ticker: "SBER", Time: cut.Add(time.Hour), DataAvailableAt: cut.Add(time.Hour), Action: "BUY", TargetPrice: 1000}
	if got := s.forecastAtCompute(at, "SBER", cut); len(want) == 0 || !reflect.DeepEqual(got, want) {
		t.Fatal("a later BUY recommendation leaked into historical fallback")
	}
}

func TestForecastIntegrityCachesOwnInputsAndOutputs(t *testing.T) {
	s, _ := forecastIntegritySource(t, []float64{100}, -1)
	key := fcKey{ticker: "SBER"}
	curve := []ForecastPoint{{Price: 100}}
	s.forecastCachePut(key, curve)
	curve[0].Price = 200
	got, ok := s.forecastCacheGet(key)
	if !ok || got[0].Price != 100 {
		t.Error("forecast cache aliases producer")
	}
	got[0].Price = 300
	next, _ := s.forecastCacheGet(key)
	if next[0].Price != 100 {
		t.Error("forecast cache aliases reader")
	}
	plan := &ForecastTradePlan{Signal: "BUY", Points: []ForecastTradePoint{{Price: 100}}}
	s.planCachePut(key, plan)
	plan.Signal = "SELL"
	plan.Points[0].Price = 200
	p, _, ok := s.planCacheGetTouched(key)
	if !ok || p.Signal != "BUY" || p.Points[0].Price != 100 {
		t.Error("plan cache aliases producer")
	}
	p.Signal = "HOLD"
	p.Points[0].Price = 300
	p, _, _ = s.planCacheGetTouched(key)
	if p.Signal != "BUY" || p.Points[0].Price != 100 {
		t.Error("plan cache aliases reader")
	}
}

func TestForecastIntegrityDistinctSubminuteCutoffsAndKnownAnchor(t *testing.T) {
	s, at := forecastIntegritySource(t, []float64{100, 100, 100, 100, 100, 100}, -1)
	available := at.Add(5 * time.Minute)
	s.recs["SBER"] = Recommendation{Ticker: "SBER", BarBegin: at, DataAvailableAt: available, Time: available.Add(30 * time.Second), Action: "BUY", TargetPrice: 200}
	early := s.ForecastAt(at, "SBER", available.Add(10*time.Second))
	late := s.ForecastAt(at, "SBER", available.Add(50*time.Second))
	if len(early) == 0 || len(late) == 0 || reflect.DeepEqual(early, late) {
		t.Fatal("cache mixed distinct observation times or discarded the known anchor")
	}
	if late[len(late)-1].Price <= 190 || early[len(early)-1].Price > 101 {
		t.Fatal("anchor availability was not respected")
	}
	for _, point := range late {
		when, err := time.Parse(time.RFC3339Nano, point.Time)
		if err != nil || !when.After(available.Add(50*time.Second)) {
			t.Fatal("forecast point is not after the requested cutoff")
		}
	}
}

func TestForecastIntegrityConcurrentConsumersCannotPoisonSharedCaches(t *testing.T) {
	s, at := forecastIntegritySource(t, []float64{100, 101, 102, 103, 104, 200}, -1)
	cut := at.Add(5 * time.Minute)
	want := s.ForecastAt(at, "SBER", cut)
	if len(want) == 0 {
		t.Fatal("fixture curve missing")
	}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 12; j++ {
				got := s.ForecastAt(at, "SBER", cut)
				if !reflect.DeepEqual(got, want) {
					t.Error("another reader changed cached curve")
					return
				}
				got[0].Price = 9999
			}
		}()
	}
	wg.Wait()
	if !reflect.DeepEqual(s.ForecastAt(at, "SBER", cut), want) {
		t.Fatal("shared curve poisoned")
	}
}

func TestForecastIntegrityFullDayViewCannotUseFutureRecommendation(t *testing.T) {
	s, at := forecastIntegritySource(t, []float64{100, 100, 100, 100, 100, 100}, -1)
	want := s.forecastAtCompute(at, "SBER", time.Time{})
	s.recs["SBER"] = Recommendation{Ticker: "SBER", BarBegin: at, Time: at.Add(48 * time.Hour), DataAvailableAt: at.Add(5 * time.Minute), Action: "BUY", TargetPrice: 1000}
	if got := s.forecastAtCompute(at, "SBER", time.Time{}); len(want) == 0 || !reflect.DeepEqual(got, want) {
		t.Fatal("full historical day view used a later recommendation")
	}
}

func TestForecastIntegrityReversalPlanNotBeforeObservation(t *testing.T) {
	prices := []float64{}
	for _, price := range []float64{100, 100, 99, 97, 96, 97} {
		for j := 0; j < 5; j++ {
			prices = append(prices, price)
		}
	}
	s, day := forecastIntegritySource(t, prices, -1)
	s.cfg.Reversal = ReversalCfg{Enabled: true, LookbackBars: 4, DeclinePct: .01, BouncePct: .005, ChasePct: .05, LowWindowBars: 3, MinReturnPct: .01, MinMinima: 1}
	at := day.Add(30*time.Minute + 20*time.Second + 500*time.Millisecond)
	plan := s.ReversalPlanAt(day, "SBER", at)
	if plan == nil || plan.Signal != "BUY" {
		t.Fatal("reversal fixture produced no BUY plan")
	}
	entry, err := time.Parse(time.RFC3339Nano, plan.Entry.Time)
	if err != nil || entry.Before(at) {
		t.Fatal("reversal plan entry predates observation time", plan.Entry.Time, at)
	}
	exit, err := time.Parse(time.RFC3339Nano, plan.Exit.Time)
	if err != nil || !exit.After(entry) {
		t.Fatal("reversal exit must follow its entry")
	}
}
