package strategy

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func pairResults(score float64) (Result, Result) {
	return Result{Name: AI2StrategyName, Signal: Buy, Score: score, Fired: true}, Result{Name: AI2ProgName, Signal: Buy, Score: score, Fired: true}
}

func TestProviderPairAllRoutesAndEnabledCombinations(t *testing.T) {
	type vector struct {
		Route            string
		Module, Forecast bool
		Calls, Results   int
		Scores           []float64
	}
	var vectors []vector
	for _, route := range []string{"ordinary", "mtf-all", "mtf-aggregate"} {
		for _, module := range []bool{false, true} {
			for _, forecast := range []bool{false, true} {
				s := NewSet(SetConfig{Enabled: map[string]bool{AI2StrategyName: module, AI2ProgName: forecast}})
				calls := 0
				s.SetAI2Signals(func(ticker string) (Result, Result) {
					calls++
					if ticker != "SBER" {
						t.Fatal("paired call lost ticker")
					}
					return pairResults(.4)
				})
				var rows []Result
				switch route {
				case "ordinary":
					rows = s.EvaluateAllForTicker(nil, "SBER")
				case "mtf-all":
					rows = s.EvaluateAllMTFForTicker(nil, MTFCandles{Daily: []Candle{{Close: 100}}}, "SBER")
				case "mtf-aggregate":
					_, _, _, rows = s.EvaluateMTFResultForTicker(nil, MTFCandles{Daily: []Candle{{Close: 100}}}, "SBER")
				}
				want := 0
				if module {
					want++
				}
				if forecast {
					want++
				}
				wantCalls := 0
				if want > 0 {
					wantCalls = 1
				}
				if calls != wantCalls || len(rows) != want {
					t.Fatal(route, module, forecast, calls, rows)
				}
				scores := s.ScoresFrom(rows)
				if (scores[13] != 0) != module || (scores[14] != 0) != forecast {
					t.Fatal("paired selection changed stable feature slots", scores)
				}
				vectors = append(vectors, vector{route, module, forecast, calls, len(rows), scores})
			}
		}
	}
	if root := os.Getenv("TRADERTIP_AI2_PAIR_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(vectors)
		if err := os.WriteFile(filepath.Join(root, "strategy.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProviderPairSelectionFrozenBeforeExternalCallbacks(t *testing.T) {
	s := NewSet(SetConfig{Enabled: map[string]bool{AIStrategyName: true, AI2StrategyName: true, AI2ProgName: true}})
	old, fresh := 0, 0
	s.SetAI2Signals(func(string) (Result, Result) { old++; return pairResults(.3) })
	s.SetAISignal(func(string) Result {
		s.SetAI2Signals(func(string) (Result, Result) { fresh++; return pairResults(.8) })
		return Result{Name: AIStrategyName, Signal: Hold}
	})
	first := s.EvaluateAllForTicker(nil, "SBER")
	second := s.EvaluateAllForTicker(nil, "SBER")
	if old != 1 || fresh != 1 || first[1].Score != .3 || first[2].Score != .3 || second[1].Score != .8 || second[2].Score != .8 {
		t.Fatal("callback replacement changed an in-flight pair", old, fresh, first, second)
	}
}

func TestProviderPairPanicIsBoundedAndRetriesNextEvaluation(t *testing.T) {
	s := NewSet(SetConfig{Enabled: map[string]bool{AI2StrategyName: true, AI2ProgName: true}})
	calls := 0
	s.SetAI2Signals(func(string) (Result, Result) {
		calls++
		if calls == 1 {
			panic("PRIVATE_PAIR_FAILURE")
		}
		return pairResults(.5)
	})
	first := s.EvaluateAllForTicker(nil, "SBER")
	issues := s.ProviderIssuesFrom(first)
	if calls != 1 || len(issues) != 2 {
		t.Fatal("paired failure was retried inside the same evaluation", calls, first)
	}
	for _, r := range first {
		if r.Fired || r.Signal != Hold || strings.Contains(r.Detail, "PRIVATE") {
			t.Fatal(r)
		}
	}
	for _, issue := range issues {
		if issue.Code != "provider_failure" {
			t.Fatal(issue)
		}
	}
	second := s.EvaluateAllForTicker(nil, "SBER")
	if calls != 2 || len(second) != 2 || !second[0].Fired || !second[1].Fired {
		t.Fatal("failed pair was cached across evaluations", calls, second)
	}
	s.SetAI2Signals(func(string) (Result, Result) { m, p := pairResults(.4); m.Score = math.NaN(); return m, p })
	invalid := s.EvaluateAllForTicker(nil, "SBER")
	if invalid[0].Fired || !invalid[1].Fired || len(s.ProviderIssuesFrom(invalid)) != 1 {
		t.Fatal("checked per-source result contract changed", invalid)
	}
}

func TestProviderPairIndividualOverridesAndDefinitionFlags(t *testing.T) {
	for _, module := range []bool{false, true} {
		s := NewSet(SetConfig{Enabled: map[string]bool{AI2StrategyName: true, AI2ProgName: true}})
		s.SetAI2Signals(func(string) (Result, Result) { return pairResults(.4) })
		definition, err := s.SnapshotDefinition()
		if err != nil || !definition.Info().ExternalBindingsRequired {
			t.Fatal("paired provider omitted from definition", err)
		}
		if module {
			s.SetAI2Signal(nil)
		} else {
			s.SetAI2ProgSignal(nil)
		}
		rows := s.EvaluateAllForTicker(nil, "SBER")
		name := AI2StrategyName
		if module {
			name = AI2ProgName
		}
		if len(rows) != 1 || rows[0].Name != name || rows[0].Score != .4 {
			t.Fatal("individual override erased the other paired component", rows)
		}
		s.SetAI2Signals(nil)
		if len(s.EvaluateAllForTicker(nil, "SBER")) != 0 {
			t.Fatal("nil pair did not disable both sources")
		}
	}
}

func TestProviderPairConcurrentEvaluationsDoNotShareObservations(t *testing.T) {
	s := NewSet(SetConfig{Enabled: map[string]bool{AI2StrategyName: true, AI2ProgName: true}})
	var reads atomic.Int32
	s.SetAI2Signals(func(ticker string) (Result, Result) {
		reads.Add(1)
		if ticker == "SBER" {
			return pairResults(.3)
		}
		return pairResults(.7)
	})
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ticker := "SBER"
			score := .3
			if i%2 != 0 {
				ticker, score = "GAZP", .7
			}
			rows := s.EvaluateAllForTicker(nil, ticker)
			if len(rows) != 2 || rows[0].Score != score || rows[1].Score != score {
				t.Errorf("ticker evaluations shared state: %+v", rows)
			}
		}(i)
	}
	wg.Wait()
	if reads.Load() != 64 {
		t.Fatal("observations cached across concurrent evaluations", reads.Load())
	}
}
