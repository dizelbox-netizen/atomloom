package main

// RC1 is an opt-in finite DEVELOPMENT experiment. Ordinary tests never read
// history or open a broker. A viewed window cannot become untouched OOS.
import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

func reversalHistoryPreset() vwapHistoryRequest {
	r := vwapFilterPreset().vwapHistoryRequest
	r.Schema = "reversal-confirmation-development-v1"
	r.Arms = []string{"baseline", "confirm_next_close", "delay_next_close", "NO_TRADE",
		"baseline_cost2", "confirm_next_close_cost2", "delay_next_close_cost2"}
	r.ReplayArms = []string{"confirm_next_close"}
	r.MaxPrimary, r.MaxReplay = 14, 2
	return r
}

func parseReversalHistoryRequest(raw []byte) (vwapHistoryRequest, error) {
	var r vwapHistoryRequest
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return r, fmt.Errorf("invalid RC1 request")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, fmt.Errorf("invalid RC1 schema")
	}
	code, err := hex.DecodeString(r.CodeID)
	if err != nil || len(code) != 32 || hex.EncodeToString(code) != r.CodeID {
		return r, fmt.Errorf("explicit RC1 code identity required")
	}
	expected := reversalHistoryPreset()
	expected.CodeID = r.CodeID
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(expected)
	if !bytes.Equal(a, b) {
		return r, fmt.Errorf("RC1 differs from frozen data/risk/strategy/budget")
	}
	return r, nil
}

func reversalHistoryParams(r vwapHistoryRequest, arm string) (backtest.BasketParams, error) {
	p := r.Parameters
	name := strings.TrimSuffix(arm, "_cost2")
	switch name {
	case "baseline":
	case "confirm_next_close":
		p.ReversalExitMode = backtest.ReversalConfirmNextClose
	case "delay_next_close":
		p.ReversalExitMode = backtest.ReversalDelayNextClose
	case "NO_TRADE":
		if arm != name {
			return p, fmt.Errorf("unregistered RC1 cash stress")
		}
		p.EntryQuality = &backtest.BasketQualityConfig{Rule: "no_trade"}
	default:
		return p, fmt.Errorf("unregistered RC1 arm")
	}
	if arm != name {
		p.Cost.CommissionPct *= 2
		p.Cost.SpreadPct *= 2
		p.Cost.SlippagePct *= 2
	}
	return p, nil
}

func TestReversalHistoryFrozenRiskAndBudget(t *testing.T) {
	r := reversalHistoryPreset()
	r.CodeID = fmt.Sprintf("%064x", 1)
	raw, _ := json.Marshal(r)
	if _, err := parseReversalHistoryRequest(raw); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*vwapHistoryRequest){
		func(r *vwapHistoryRequest) { r.MaxPrimary++ },
		func(r *vwapHistoryRequest) { r.Parameters.Risk.MaxPosShare *= 2 },
		func(r *vwapHistoryRequest) { r.Parameters.Short = true },
		func(r *vwapHistoryRequest) { r.Parameters.MinScore += .01 },
		func(r *vwapHistoryRequest) { r.Parameters.BlockEntriesOnPendingExit = false },
		func(r *vwapHistoryRequest) { r.Windows[1].Until = r.Windows[1].Until.AddDate(0, 0, 1) },
	} {
		var changed vwapHistoryRequest
		json.Unmarshal(raw, &changed)
		mutate(&changed)
		value, _ := json.Marshal(changed)
		if _, err := parseReversalHistoryRequest(value); err == nil {
			t.Fatal("unregistered change accepted")
		}
	}
	if len(r.Arms)*len(r.Windows) != 14 || len(r.ReplayArms)*len(r.Windows) != 2 {
		t.Fatal("RC1 budget differs")
	}
	for _, arm := range r.Arms {
		p, err := reversalHistoryParams(r, arm)
		if err != nil || p.Short || p.Initial != 1000000 || !reflect.DeepEqual(p.Risk, r.Parameters.Risk) {
			t.Fatal("risk/capital changed", arm, err)
		}
		p.ReversalExitMode, p.EntryQuality, p.Cost = "", nil, r.Parameters.Cost
		if !reflect.DeepEqual(p, r.Parameters) {
			t.Fatal("undeclared parameter differs", arm)
		}
	}
	if _, err := reversalHistoryParams(r, "confirm_three_closes"); err == nil {
		t.Fatal("extra configuration accepted")
	}
}

func TestReversalHistoryEmitRequest(t *testing.T) {
	if os.Getenv("RC1_EMIT_REQUEST") != "1" {
		t.Skip("explicit keyless export required")
	}
	raw, _ := json.Marshal(reversalHistoryPreset())
	t.Log("RC1_CONFIG=" + string(raw))
}

func TestReversalHistoryPreflight(t *testing.T) {
	root := os.Getenv("RC1_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit isolated data required")
	}
	raw, err := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseReversalHistoryRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := vwapHistoryLoad(root, r, raw)
	if err != nil {
		t.Fatal(err)
	}
	store, _ := basketRegistryStore(t)
	var cells []map[string]interface{}
	for _, w := range r.Windows {
		window, err := entryEconomicsSlice(x.Stocks, x.Fine, w)
		if err != nil {
			t.Fatal(err)
		}
		window, err = prepareBasketSources(x.Parsed, window)
		if err != nil {
			t.Fatal(err)
		}
		base := entryEconomicsClock(r.Parameters, x.Parsed.Liquidity)
		cache := precomputeDeclaredBasketSignals(store, x.Declaration, strategy.NewSet(strategy.SetConfig{}), window, base)
		if cache == nil || cache.InputError != "" {
			t.Fatal("RC1 source signals unavailable", cache)
		}
		for _, arm := range r.Arms {
			p, err := reversalHistoryParams(r, arm)
			if err != nil {
				t.Fatal(err)
			}
			p = entryEconomicsClock(p, x.Parsed.Liquidity)
			p.Signals = cache
			if _, _, err = prepareBasketExperiment(x.Declaration, strategy.NewSet(strategy.SetConfig{}), window, p); err != nil {
				t.Fatal(arm, err)
			}
			parts, err := basketAttemptParts(x.Declaration, strategy.NewSet(strategy.SetConfig{}), window, p)
			if err != nil {
				t.Fatal(err)
			}
			bytes := 0
			for _, value := range parts {
				bytes += len(value)
			}
			if bytes+2048 > researchstore.ObjectMaxBytes {
				t.Fatal("RC1 evidence exceeds store budget")
			}
			cells = append(cells, map[string]interface{}{"window": w.ID, "arm": arm, "input_bytes": bytes,
				"observations_hash": researchstore.Hash(parts["observations"]), "parameters_hash": researchstore.Hash(parts["parameters"]), "cache_binding": cache.Binding})
		}
	}
	if err = openingRangeWrite(root, "preflight.json", map[string]interface{}{"status": "PASS", "financial_history_runs": 0, "cells": cells,
		"audits": x.Audits, "fine_audits": x.FineAudits, "validated_oos": false, "live_authorized": false}); err != nil {
		t.Fatal(err)
	}
}

func TestReversalHistoryRecordedExperiment(t *testing.T) {
	root := os.Getenv("RC1_RESEARCH_ROOT")
	if root == "" {
		t.Skip("explicit registered isolated history required")
	}
	raw, err := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseReversalHistoryRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := researchstore.ReadFile(filepath.Join(root, "go-source.json"), sourcebundle.ManifestMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := researchstore.ReadFile(filepath.Join(root, "go-source.tar.gz"), sourcebundle.ArchiveMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	store, err := researchstore.Open(filepath.Join(root, "registry"), manifest, archive, r.CodeID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := store.List(1)
	if err != nil || len(ids) > 0 {
		t.Fatal("RC1 session cannot be reused", err)
	}
	outer, err := store.Begin("EXECUTION_PORTFOLIO")
	if err != nil {
		t.Fatal(err)
	}
	x, parts, problem := vwapHistoryLoad(root, r, raw)
	if err = outer.Capture(parts); err != nil {
		t.Fatal(err)
	}
	type cell struct {
		Window, Arm                                  string
		From, Until                                  time.Time
		Receipt                                      *backtest.BasketAttempt
		ResultHash, ObservationsHash, ParametersHash string
		Capital, Net, MaxDrawdown                    float64
		Trades                                       int
	}
	var cells []cell
	var windows [][]backtest.BasketStock
	var caches []*backtest.SignalCache
	if problem == nil {
		for _, w := range r.Windows {
			window, e := entryEconomicsSlice(x.Stocks, x.Fine, w)
			if e == nil {
				window, e = prepareBasketSources(x.Parsed, window)
			}
			if e != nil {
				problem = e
				break
			}
			p := entryEconomicsClock(r.Parameters, x.Parsed.Liquidity)
			cache := precomputeDeclaredBasketSignals(store, x.Declaration, strategy.NewSet(strategy.SetConfig{}), window, p)
			if cache == nil || cache.InputError != "" || cache.Attempt == nil || !cache.Attempt.Recorded {
				problem = fmt.Errorf("RC1 source cache rejected")
				break
			}
			windows, caches = append(windows, window), append(caches, cache)
		}
	}
	arms, budget := r.Arms, r.MaxPrimary
	replay := os.Getenv("RC1_REPLAY") == "1"
	if replay {
		arms, budget = r.ReplayArms, r.MaxReplay
	}
	if problem == nil {
		for index, w := range r.Windows {
			for _, arm := range arms {
				if len(cells) >= budget {
					problem = fmt.Errorf("RC1 budget exhausted")
					break
				}
				p, e := reversalHistoryParams(r, arm)
				if e != nil {
					problem = e
					break
				}
				p = entryEconomicsClock(p, x.Parsed.Liquidity)
				p.Signals = caches[index]
				t.Log("RC1_PHASE=portfolio/" + w.ID + "/" + arm)
				result := runBasketRecordedExperiment(store, x.Declaration, strategy.NewSet(strategy.SetConfig{}), windows[index], p)
				c := cell{Window: w.ID, Arm: arm, From: w.From, Until: w.Until, Receipt: result.Attempt,
					Capital: result.Full.Capital, Net: result.Full.Capital - p.Initial, MaxDrawdown: result.Full.MaxDrawdown, Trades: len(result.Trades)}
				if result.Attempt != nil {
					inspection, e := store.Inspect(result.Attempt.ID)
					if e != nil || inspection.Terminal == nil || inspection.Inputs == nil {
						problem = fmt.Errorf("RC1 result evidence incomplete")
					} else {
						c.ResultHash, c.ObservationsHash, c.ParametersHash = inspection.Terminal.ResultHash, inspection.Inputs.Objects["observations"], inspection.Inputs.Objects["parameters"]
					}
				}
				cells = append(cells, c)
				if result.Full.InputError != "" || result.Attempt == nil || !result.Attempt.Recorded || result.Attempt.State != "TESTED" {
					problem = fmt.Errorf("RC1 portfolio rejected: %s", result.Full.InputError)
				}
				if problem != nil {
					break
				}
			}
			if problem != nil {
				break
			}
		}
	}
	state, reason := "TESTED", ""
	if problem != nil {
		state, reason = "REJECTED", problem.Error()
	}
	out := map[string]interface{}{"schema": "reversal-confirmation-result-v1", "scope": "viewed_development_not_independent_market", "state": state, "error": reason,
		"code_id": r.CodeID, "request_hash": researchstore.Hash(raw), "cells": cells, "audits": x.Audits, "fine_audits": x.FineAudits,
		"replay": replay, "validated_oos": false, "live_authorized": false}
	encoded, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	terminal, err := outer.Finish(state, encoded, reason)
	if err != nil {
		t.Fatal(err)
	}
	out["outer_attempt"] = &backtest.BasketAttempt{ID: outer.ID(), CodeID: r.CodeID, State: state, TerminalHash: terminal, Recorded: true}
	encoded, err = json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("RC1_RESULT=" + string(encoded))
	if problem != nil {
		t.Error(problem)
	}
}
