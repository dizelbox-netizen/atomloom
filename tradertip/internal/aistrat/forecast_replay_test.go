package aistrat

import (
	"encoding/json"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestForecastConsumedReplayUsesExactDetachedMathForEachSource(t *testing.T) {
	for _, method := range []string{"shape", "network", "fallback"} {
		t.Run(method, func(t *testing.T) {
			s, input := forecastClockFixture(t)
			if method != "shape" {
				s.shapes = map[string]*shapeProfile{}
			}
			if method == "fallback" {
				s.fnet = nil
			}
			p := mustAIParameters(t, s)
			want := s.forecastFromInput(input.Day, input.Ticker, input.At, input.Bars)
			actual, err := p.ReplayForecast(input)
			if err != nil || actual.Source.Method != method || !reflect.DeepEqual(actual.Forecast, forecastAfter(want, input.At)) {
				t.Fatal("detached forecast differs", method, err)
			}
			if actual.Source.ValidatedOOS || actual.Source.ExecutionAuthorized || actual.Source.LiveAuthorized {
				t.Fatal("replay acquired authority")
			}
			if method == "shape" && (len(actual.Forecast) < 2 || actual.Forecast[0].Price != 110 || actual.Forecast[1].Price != 120) {
				t.Fatal("one-step hand calculation differs")
			}
			original, _ := json.Marshal(actual)
			s.forecastMu.Lock()
			if s.fnet != nil {
				s.fnet.B2 += .1
			}
			s.recs["SBER"] = Recommendation{Ticker: "SBER", TargetPrice: 999}
			s.forecastMu.Unlock()
			next, err := p.ReplayForecast(input)
			retained, _ := json.Marshal(next)
			if err != nil || string(original) != string(retained) {
				t.Fatal("current provider state changed retained forecast", err)
			}
		})
	}
}

func TestForecastConsumedParametersCompareConsumedFamilies(t *testing.T) {
	for name, mutate := range map[string]func(*AIStrategy){
		"network":       func(s *AIStrategy) { s.fnet.B2 += .1 },
		"shape":         func(s *AIStrategy) { s.shapes["SBER"].mean[0] += .1 },
		"calibration":   func(s *AIStrategy) { s.fCalib.Per["SBER"] = [24]float64{.123} },
		"configuration": func(s *AIStrategy) { s.cfg.Shape.Amplitude += .1 },
		"classifier":    func(s *AIStrategy) { s.mdl.buyBase += .1 },
		"accuracy":      func(s *AIStrategy) { s.accStore.stats["SBER"] = TickerAccStat{Hits: 1, Total: 20} },
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := aiParametersFixture(t)
			before := mustAIParameters(t, s)
			mutate(s)
			after := mustAIParameters(t, s)
			err := before.CheckForecastParameters(after, "SBER")
			wantEqual := name == "classifier" || name == "accuracy"
			if (err == nil) != wantEqual {
				t.Fatal("forecast component comparison", name, err)
			}
		})
	}
}

func TestForecastConsumedInputOwnershipAndConsumptionClocks(t *testing.T) {
	s, input := forecastClockFixture(t)
	p := mustAIParameters(t, s)
	a, err := p.ReplayForecast(input)
	if err != nil {
		t.Fatal(err)
	}
	a.Forecast[0].Price = 999
	b, err := p.ReplayForecast(input)
	if err != nil || b.Forecast[0].Price != 110 {
		t.Fatal("caller mutated retained parameters", err)
	}
	for _, used := range []time.Time{input.At.Add(-time.Nanosecond), input.At.Add(5 * time.Minute)} {
		if p.CheckForecastConsumption(input.At, used) == nil {
			t.Fatal("invalid consumption clock accepted")
		}
	}
	if p.CheckForecastConsumption(input.At, input.At.Add(time.Second)) != nil {
		t.Fatal("valid consumption refused")
	}
	input.Bars[0].Ticker = "OTHER"
	if _, err = p.ReplayForecast(input); err == nil {
		t.Fatal("mixed ticker accepted")
	}
}

func TestForecastConsumedConcurrentReplayIsDetached(t *testing.T) {
	s, input := forecastClockFixture(t)
	p := mustAIParameters(t, s)
	want, _ := p.ReplayForecast(input)
	wantRaw, _ := json.Marshal(want)
	var wg sync.WaitGroup
	for role := 0; role < 3; role++ {
		wg.Add(1)
		go func(role int) {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				if role == 0 {
					s.forecastMu.Lock()
					s.fnet.B2 += .001
					s.forecastMu.Unlock()
					continue
				}
				got, err := p.ReplayForecast(input)
				raw, _ := json.Marshal(got)
				if err != nil || string(raw) != string(wantRaw) {
					t.Error("detached concurrent replay differs", err)
					return
				}
			}
		}(role)
	}
	wg.Wait()
}
