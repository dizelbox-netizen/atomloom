package strategy

import (
	"bytes"
	"reflect"
	"sync"
	"testing"
)

type providerSelectionRoute struct {
	name string
	run  func(*Set) []Result
}

func providerSelectionRoutes() []providerSelectionRoute {
	work := mkRange(80, 100, .1, 1e6)
	bias := MTFCandles{Working: work, M5: work, M15: work, Daily: work}
	return []providerSelectionRoute{
		{"single", func(s *Set) []Result { return s.EvaluateAllForTicker(work, "SBER") }},
		{"mtf-all", func(s *Set) []Result { return s.EvaluateAllMTFForTicker(work, bias, "SBER") }},
		{"mtf-result", func(s *Set) []Result { _, _, _, rs := s.EvaluateMTFResultForTicker(work, bias, "SBER"); return rs }},
	}
}

func providerSelectionNames() []string {
	return []string{AIStrategyName, AIProgName, AI2StrategyName, AI2ProgName}
}

func providerSelectionAttach(s *Set, name string, callback func(string) Result) {
	switch name {
	case AIStrategyName:
		s.SetAISignal(callback)
	case AIProgName:
		s.SetAIProgSignal(callback)
	case AI2StrategyName:
		s.SetAI2Signal(callback)
	case AI2ProgName:
		s.SetAI2ProgSignal(callback)
	}
}

func TestProviderSelectionDisabledCallbacksCannotInfluenceAnyRoute(t *testing.T) {
	for _, route := range providerSelectionRoutes() {
		for _, explicitFalse := range []bool{false, true} {
			t.Run(route.name+map[bool]string{false: "/omitted", true: "/false"}[explicitFalse], func(t *testing.T) {
				selected := map[string]bool{"композит": true}
				if explicitFalse {
					for _, name := range providerSelectionNames() {
						selected[name] = false
					}
				}
				s := NewSet(SetConfig{Enabled: selected})
				called := 0
				for _, name := range providerSelectionNames() {
					name := name
					providerSelectionAttach(s, name, func(string) Result {
						called++
						return Result{Name: name, Signal: Buy, Score: .9, Fired: true}
					})
				}
				definition := mustStrategyDefinition(t, s)
				if definition.Info().ExternalBindingsRequired {
					t.Fatal("fixture must declare no active external sources")
				}
				rs := route.run(s)
				if called != 0 || len(rs) != 1 || rs[0].Name != "композит" {
					t.Fatalf("disabled providers used despite no binding requirement: calls=%d results=%v", called, rs)
				}
				vector := s.ScoresFrom(rs)
				for _, score := range vector[NStrategies-4:] {
					if score != 0 {
						t.Fatal("disabled provider entered model features", vector)
					}
				}
			})
		}
	}
}

func TestProviderSelectionOnlySelectedExternalSourceAppears(t *testing.T) {
	for _, route := range providerSelectionRoutes() {
		for _, selected := range providerSelectionNames() {
			t.Run(route.name+"/"+selected, func(t *testing.T) {
				s := NewSet(SetConfig{Enabled: map[string]bool{selected: true}})
				calls := map[string]int{}
				for _, name := range providerSelectionNames() {
					name := name
					providerSelectionAttach(s, name, func(ticker string) Result {
						if ticker != "SBER" {
							t.Fatal("ticker changed")
						}
						calls[name]++
						return Result{Name: name, Signal: Buy, Score: .7, Fired: true}
					})
				}
				if !mustStrategyDefinition(t, s).Info().ExternalBindingsRequired {
					t.Fatal("active source binding omitted")
				}
				rs := route.run(s)
				if len(rs) != 1 || rs[0].Name != selected || !reflect.DeepEqual(calls, map[string]int{selected: 1}) {
					t.Fatal("selection diverged from definition", rs, calls)
				}
				if sig, score, _ := s.AggregateFrom(rs); sig != Buy || score != .7 {
					t.Fatal("selected valid source lost its result")
				}
			})
		}
	}
}

func TestProviderSelectionDefaultAndAbsentSourcesPreserveOrder(t *testing.T) {
	for _, route := range providerSelectionRoutes() {
		for _, enabled := range []map[string]bool{nil, {}} {
			s := NewSet(SetConfig{Enabled: enabled})
			if rs := route.run(s); len(rs) != 11 {
				t.Fatal("absent providers fabricated", len(rs))
			}
			for _, name := range providerSelectionNames() {
				name := name
				providerSelectionAttach(s, name, func(string) Result { return Result{Name: name, Signal: Hold} })
			}
			rs := route.run(s)
			if len(rs) != NStrategies {
				t.Fatal("default omitted active providers", len(rs))
			}
			for i, name := range providerSelectionNames() {
				if rs[11+i].Name != name {
					t.Fatal("provider order changed")
				}
			}
		}
	}
}

func TestProviderSelectionOneEvaluationOwnsItsFunctionList(t *testing.T) {
	for _, route := range providerSelectionRoutes() {
		t.Run(route.name, func(t *testing.T) {
			s := NewSet(SetConfig{Enabled: map[string]bool{AIStrategyName: true, AIProgName: true}})
			newProg := func(string) Result {
				return Result{Name: AIProgName, Signal: Sell, Score: -.8, Fired: true, Detail: "next"}
			}
			providerSelectionAttach(s, AIStrategyName, func(string) Result {
				s.SetAIProgSignal(newProg)
				return Result{Name: AIStrategyName, Signal: Hold}
			})
			s.SetAIProgSignal(func(string) Result {
				return Result{Name: AIProgName, Signal: Buy, Score: .8, Fired: true, Detail: "original"}
			})
			current := route.run(s)
			if len(current) != 2 || current[1].Detail != "original" {
				t.Fatal("one evaluation mixed provider revisions", current)
			}
			if next := route.run(s); len(next) != 2 || next[1].Detail != "next" {
				t.Fatal("next evaluation did not adopt the new provider", next)
			}
		})
	}
}

func TestProviderSelectionOwnsCallerMapAndDefinition(t *testing.T) {
	for _, route := range providerSelectionRoutes() {
		selected := map[string]bool{"композит": true}
		s := NewSet(SetConfig{Enabled: selected})
		s.SetAISignal(func(string) Result { return Result{Name: AIStrategyName, Signal: Buy, Score: .8, Fired: true} })
		before := mustStrategyDefinition(t, s)
		selected[AIStrategyName] = true
		delete(selected, "композит")
		after := mustStrategyDefinition(t, s)
		if !bytes.Equal(before.Artifact(), after.Artifact()) || after.Info().ExternalBindingsRequired {
			t.Fatal("caller-owned selection changed a constructed set's identity")
		}
		if rs := route.run(s); len(rs) != 1 || rs[0].Name != "композит" {
			t.Fatal("caller-owned selection changed evaluation", rs)
		}
	}
}

func TestProviderSelectionCallerMapCanChangeWithoutRacingSet(t *testing.T) {
	selected := map[string]bool{"композит": true}
	s := NewSet(SetConfig{Enabled: selected})
	s.SetAISignal(func(string) Result { return Result{Name: AIStrategyName, Signal: Hold} })
	var writers sync.WaitGroup
	writers.Add(1)
	go func() {
		defer writers.Done()
		for i := 0; i < 500; i++ {
			selected[AIStrategyName] = i%2 == 0
		}
	}()
	for i := 0; i < 100; i++ {
		// The caller is changing its own map, never the set's parameter state.
		definition, err := s.SnapshotDefinition()
		if err != nil || definition.Info().ExternalBindingsRequired {
			t.Error("constructed selection changed", err)
			break
		}
	}
	writers.Wait()
}
