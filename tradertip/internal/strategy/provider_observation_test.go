package strategy

import (
	"encoding/json"
	"math"
	"strings"
	"sync"
	"testing"
)

func TestProviderObservationOwnedSelectedAndNotSerialized(t *testing.T) {
	for _, route := range []string{"ordinary", "mtf"} {
		for _, module := range []bool{false, true} {
			for _, forecast := range []bool{false, true} {
				s := NewSet(SetConfig{Enabled: map[string]bool{AI2StrategyName: module, AI2ProgName: forecast}})
				calls := 0
				s.SetAI2Signals(func(string) (Result, Result) {
					calls++
					m, p := pairResults(.4)
					return WithProviderObservation(m, "PRIVATE_RECEIPT"), WithProviderObservation(p, "PRIVATE_RECEIPT")
				})
				rows := s.EvaluateAllForTicker(nil, "SBER")
				if route == "mtf" {
					calls = 0
					rows = s.EvaluateAllMTFForTicker(nil, MTFCandles{}, "SBER")
				}
				want := 0
				if module || forecast {
					want = 1
				}
				if calls != want || (s.AI2ObservationFrom(rows) != "") != (want == 1) {
					t.Fatal(route, module, forecast, calls, rows)
				}
				raw, _ := json.Marshal(rows)
				if strings.Contains(string(raw), "PRIVATE") {
					t.Fatal("receipt leaked to signal JSON")
				}
			}
		}
	}
}

func TestProviderObservationInvalidResultsAndConflictingReceipts(t *testing.T) {
	s := NewSet(SetConfig{})
	m, p := pairResults(.4)
	if s.AI2ObservationFrom([]Result{WithProviderObservation(m, "a"), WithProviderObservation(p, "b")}) != "" {
		t.Fatal("conflicting pair was certified")
	}
	s.SetAI2Signals(func(string) (Result, Result) {
		m.Score = math.NaN()
		return WithProviderObservation(m, "invalid"), Result{Name: AI2ProgName, Signal: Hold}
	})
	if s.AI2ObservationFrom(s.EvaluateAllForTicker(nil, "SBER")) != "" {
		t.Fatal("invalid result retained evidence")
	}
	s.SetAI2Signals(func(string) (Result, Result) { panic("PRIVATE_FAILURE") })
	if s.AI2ObservationFrom(s.EvaluateAllForTicker(nil, "SBER")) != "" {
		t.Fatal("panic retained evidence")
	}
	m, p = pairResults(.4)
	if s.AI2ObservationFrom([]Result{WithProviderObservation(m, strings.Repeat("x", MaxProviderObservation+1))}) != "" {
		t.Fatal("unbounded evidence retained")
	}
	if WithProviderObservation(Result{Name: AIStrategyName}, "not-ai2").providerObservation != "" {
		t.Fatal("foreign source attached")
	}
}

func TestProviderObservationConcurrentEvaluationsDoNotShareReceipt(t *testing.T) {
	s := NewSet(SetConfig{Enabled: map[string]bool{AI2StrategyName: true, AI2ProgName: true}})
	s.SetAI2Signals(func(ticker string) (Result, Result) {
		m, p := pairResults(.4)
		return WithProviderObservation(m, ticker), WithProviderObservation(p, ticker)
	})
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ticker := strings.Repeat("X", i+1)
			if s.AI2ObservationFrom(s.EvaluateAllForTicker(nil, ticker)) != ticker {
				t.Error("receipt mixed across tickers")
			}
		}(i)
	}
	wg.Wait()
}
