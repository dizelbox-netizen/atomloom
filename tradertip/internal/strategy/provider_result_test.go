package strategy

import (
	"math"
	"strings"
	"testing"
)

func TestProviderResultRejectsMalformedSelectedSource(t *testing.T) {
	bad := map[string]Result{
		"wrong-identity": {Name: "композит", Signal: Buy, Score: .8, Fired: true},
		"nan":            {Name: AIStrategyName, Signal: Buy, Score: math.NaN(), Fired: true},
		"inf":            {Name: AIStrategyName, Signal: Buy, Score: math.Inf(1), Fired: true},
		"range":          {Name: AIStrategyName, Signal: Buy, Score: 1.1, Fired: true},
		"buy-sign":       {Name: AIStrategyName, Signal: Buy, Score: -.8, Fired: true},
		"sell-sign":      {Name: AIStrategyName, Signal: Sell, Score: .8, Fired: true},
		"zero-fired":     {Name: AIStrategyName, Signal: Buy, Score: 0, Fired: true},
		"hold-fired":     {Name: AIStrategyName, Signal: Hold, Score: .8, Fired: true},
		"unfired-buy":    {Name: AIStrategyName, Signal: Buy, Score: .8},
		"unknown-signal": {Name: AIStrategyName, Signal: Signal("unknown"), Score: .8, Fired: true},
		"nan-tp":         {Name: AIStrategyName, Signal: Buy, Score: .8, Fired: true, TP: math.NaN()},
		"negative-sl":    {Name: AIStrategyName, Signal: Buy, Score: .8, Fired: true, SL: -1},
	}
	for _, route := range providerSelectionRoutes() {
		for name, result := range bad {
			t.Run(route.name+"/"+name, func(t *testing.T) {
				s := NewSet(SetConfig{Enabled: map[string]bool{AIStrategyName: true}})
				s.SetAISignal(func(string) Result { return result })
				rs := route.run(s)
				if len(rs) != 1 || rs[0].Name != AIStrategyName || rs[0].Signal != Hold || rs[0].Fired || rs[0].Score != 0 || rs[0].TP != 0 || rs[0].SL != 0 || len(rs[0].Components) != 0 || !strings.Contains(rs[0].Detail, "NO_TRADE") {
					t.Fatalf("malformed provider escaped boundary: %+v", rs)
				}
				if sig, score, _ := s.AggregateFrom(rs); sig != Hold || score != 0 {
					t.Fatal("malformed source influenced aggregate")
				}
				for _, score := range s.ScoresFrom(rs) {
					if score != 0 {
						t.Fatal("malformed source influenced model features")
					}
				}
			})
		}
	}
}

func TestProviderResultPanicIsIsolatedAndDoesNotLeakPayload(t *testing.T) {
	for _, route := range providerSelectionRoutes() {
		t.Run(route.name, func(t *testing.T) {
			s := NewSet(SetConfig{Enabled: map[string]bool{AIStrategyName: true, AIProgName: true}})
			s.SetAISignal(func(string) Result { panic("synthetic-private-panic-marker") })
			s.SetAIProgSignal(func(string) Result { return Result{Name: AIProgName, Signal: Sell, Score: -.6, Fired: true} })
			rs := route.run(s)
			if len(rs) != 2 || rs[0].Name != AIStrategyName || rs[0].Signal != Hold || rs[0].Fired || rs[0].Score != 0 || !strings.Contains(rs[0].Detail, "NO_TRADE") || strings.Contains(rs[0].Detail, "private-panic-marker") {
				t.Fatal("source failure leaked or was not isolated", rs)
			}
			if sig, score, _ := s.AggregateFrom(rs); sig != Sell || score != -.6 {
				t.Fatal("independent healthy source did not retain its result", rs)
			}
		})
	}
}

func TestProviderResultValidSignalsAndLegacyHoldKeepTheirMeaning(t *testing.T) {
	for _, route := range providerSelectionRoutes() {
		for _, name := range providerSelectionNames() {
			for _, result := range []Result{
				{Name: name},
				{Name: name, Signal: Hold, Score: .2},
				{Name: name, Signal: Buy, Score: .8, Fired: true, TP: 105, SL: 99},
				{Name: name, Signal: Sell, Score: -.8, Fired: true},
			} {
				s := NewSet(SetConfig{Enabled: map[string]bool{name: true}})
				providerSelectionAttach(s, name, func(string) Result { return result })
				rs := route.run(s)
				want := result
				if want.Signal == "" {
					want.Signal = Hold
				}
				if len(rs) != 1 || rs[0].Name != want.Name || rs[0].Signal != want.Signal || rs[0].Score != want.Score || rs[0].Fired != want.Fired || rs[0].TP != want.TP || rs[0].SL != want.SL {
					t.Fatal("valid external result changed", rs, want)
				}
			}
		}
	}
}
