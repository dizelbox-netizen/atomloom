package main

// RS1 opt-in finite DEVELOPMENT experiment. No broker or application startup.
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
	"tradertip/internal/marketstrategy"
	"tradertip/internal/researchstore"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strictjson"
)

type relativeHistoryRequest struct {
	vwapHistoryRequest
	Market marketstrategy.Config
}

func relativeHistoryPreset() relativeHistoryRequest {
	r := relativeHistoryRequest{vwapHistoryRequest: reversalHistoryPreset(),
		Market: marketstrategy.DefaultConfig([]string{"SBER", "GAZP", "LKOH"})}
	r.Schema = "relative-strength-development-v1"
	r.Arms = []string{"absolute", "relative", "random41", "random42", "random43", "NO_TRADE", "relative_cost2"}
	r.ReplayArms = []string{"relative"}
	return r
}

func parseRelativeHistoryRequest(raw []byte) (relativeHistoryRequest, error) {
	var r relativeHistoryRequest
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return r, fmt.Errorf("invalid RS1 request")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, fmt.Errorf("invalid RS1 schema")
	}
	code, err := hex.DecodeString(r.CodeID)
	if err != nil || len(code) != 32 || hex.EncodeToString(code) != r.CodeID {
		return r, fmt.Errorf("explicit RS1 code identity required")
	}
	expected := relativeHistoryPreset()
	expected.CodeID = r.CodeID
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(expected)
	if !bytes.Equal(a, b) {
		return r, fmt.Errorf("RS1 differs from frozen data/risk/strategy/budget")
	}
	return r, nil
}

func relativeHistoryArm(r relativeHistoryRequest, arm string) (*marketstrategy.RelativeStrength, backtest.BasketParams, error) {
	p, cfg := r.Parameters, r.Market
	switch arm {
	case "absolute":
		cfg.Control = "absolute"
	case "relative", "relative_cost2", "NO_TRADE":
	case "random41", "random42", "random43":
		cfg.Control = "random"
		fmt.Sscanf(arm, "random%d", &cfg.Seed)
	default:
		return nil, p, fmt.Errorf("unregistered RS1 arm")
	}
	if arm == "NO_TRADE" {
		p.EntryQuality = &backtest.BasketQualityConfig{Rule: "no_trade"}
	}
	if arm == "relative_cost2" {
		p.Cost.CommissionPct *= 2
		p.Cost.SpreadPct *= 2
		p.Cost.SlippagePct *= 2
	}
	ind, err := marketstrategy.NewRelativeStrength(cfg)
	return ind, p, err
}

func TestRelativeHistoryFrozenRiskAndBudget(t *testing.T) {
	r := relativeHistoryPreset()
	r.CodeID = fmt.Sprintf("%064x", 1)
	raw, _ := json.Marshal(r)
	if _, err := parseRelativeHistoryRequest(raw); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*relativeHistoryRequest){
		func(r *relativeHistoryRequest) { r.MaxPrimary++ },
		func(r *relativeHistoryRequest) { r.Parameters.Risk.MaxPosShare *= 2 },
		func(r *relativeHistoryRequest) { r.Parameters.Short = true },
		func(r *relativeHistoryRequest) { r.Market.LookbackBars++ },
		func(r *relativeHistoryRequest) { r.Market.CostMargin += .1 },
		func(r *relativeHistoryRequest) { r.Parameters.BlockEntriesOnPendingExit = false },
		func(r *relativeHistoryRequest) { r.Windows[1].Until = r.Windows[1].Until.AddDate(0, 0, 1) },
	} {
		var changed relativeHistoryRequest
		json.Unmarshal(raw, &changed)
		mutate(&changed)
		value, _ := json.Marshal(changed)
		if _, err := parseRelativeHistoryRequest(value); err == nil {
			t.Fatal("unregistered change accepted")
		}
	}
	for _, arm := range r.Arms {
		ind, p, err := relativeHistoryArm(r, arm)
		if err != nil || ind == nil || p.Short || p.Initial != 1000000 || !reflect.DeepEqual(p.Risk, r.Parameters.Risk) {
			t.Fatal("risk/capital changed", arm, err)
		}
		p.EntryQuality, p.Cost = nil, r.Parameters.Cost
		if !reflect.DeepEqual(p, r.Parameters) {
			t.Fatal("undeclared parameter differs", arm)
		}
	}
	if len(r.Arms)*len(r.Windows) != 14 || len(r.ReplayArms)*len(r.Windows) != 2 {
		t.Fatal("RS1 budget differs")
	}
}

func TestRelativeHistoryEmitRequest(t *testing.T) {
	if os.Getenv("RS1_EMIT_REQUEST") != "1" {
		t.Skip("explicit keyless export required")
	}
	raw, _ := json.Marshal(relativeHistoryPreset())
	t.Log("RS1_CONFIG=" + string(raw))
}

func relativeCacheKey(arm string) string {
	if arm == "NO_TRADE" || strings.HasSuffix(arm, "_cost2") {
		return "relative"
	}
	return arm
}

func TestRelativeHistoryPreflight(t *testing.T) {
	root := os.Getenv("RS1_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit isolated data required")
	}
	raw, err := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseRelativeHistoryRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := vwapHistoryLoad(root, r.vwapHistoryRequest, raw)
	if err != nil {
		t.Fatal(err)
	}
	store, _ := basketRegistryStore(t)
	var cells []map[string]interface{}
	var support []map[string]interface{}
	for _, w := range r.Windows {
		window, err := entryEconomicsSlice(x.Stocks, x.Fine, w)
		if err == nil {
			window, err = prepareBasketSources(x.Parsed, window)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = openingRangeWrite(root, "stocks-"+w.ID+".json", window); err != nil {
			t.Fatal(err)
		}
		caches := map[string]*backtest.SignalCache{}
		for _, arm := range r.Arms {
			ind, p, err := relativeHistoryArm(r, arm)
			if err != nil {
				t.Fatal(err)
			}
			p = entryEconomicsClock(p, x.Parsed.Liquidity)
			key := relativeCacheKey(arm)
			cache := caches[key]
			if cache == nil {
				cache = precomputeDeclaredBasketSignals(store, x.Declaration, ind, window, p)
				if cache == nil || cache.InputError != "" {
					t.Fatal("RS1 cache rejected", w.ID, arm, cache)
				}
				caches[key] = cache
				if err = openingRangeWrite(root, "signals-"+w.ID+"-"+key+".json", cache); err != nil {
					t.Fatal(err)
				}
			}
			p.Signals = cache
			if _, _, err = prepareBasketExperiment(x.Declaration, ind, window, p); err != nil {
				t.Fatal(arm, err)
			}
			parts, err := basketAttemptParts(x.Declaration, ind, window, p)
			if err != nil {
				t.Fatal(err)
			}
			bytes := 0
			for _, value := range parts {
				bytes += len(value)
			}
			if bytes+2048 > researchstore.ObjectMaxBytes {
				t.Fatal("RS1 evidence exceeds store budget")
			}
			cells = append(cells, map[string]interface{}{"window": w.ID, "arm": arm, "input_bytes": bytes,
				"observations_hash": researchstore.Hash(parts["observations"]), "parameters_hash": researchstore.Hash(parts["parameters"]), "cache_binding": cache.Binding})
		}
		// Count each common event once, independent of selected ticker.
		events, multi := map[string]bool{}, map[string]bool{}
		for _, decisions := range caches["relative"].Decisions {
			for _, d := range decisions {
				if d.Market != nil {
					at := d.At.UTC().Format(time.RFC3339Nano)
					events[at] = true
					if len(d.Market.Eligible) > 1 {
						multi[at] = true
					}
				}
			}
		}
		if len(multi) < 1 {
			t.Fatal("RS1 has no supported multi-candidate event; stop without financial search")
		}
		support = append(support, map[string]interface{}{"window": w.ID, "events": len(events), "multi_candidate_events": len(multi)})
	}
	if err = openingRangeWrite(root, "preflight.json", map[string]interface{}{"status": "PASS", "financial_history_runs": 0, "cells": cells,
		"support": support, "audits": x.Audits, "fine_audits": x.FineAudits, "validated_oos": false, "live_authorized": false}); err != nil {
		t.Fatal(err)
	}
}

func TestRelativeHistoryRecordedExperiment(t *testing.T) {
	root := os.Getenv("RS1_RESEARCH_ROOT")
	if root == "" {
		t.Skip("explicit registered isolated history required")
	}
	raw, err := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseRelativeHistoryRequest(raw)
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
		t.Fatal("RS1 session cannot be reused", err)
	}
	outer, err := store.Begin("EXECUTION_PORTFOLIO")
	if err != nil {
		t.Fatal(err)
	}
	x, parts, problem := vwapHistoryLoad(root, r.vwapHistoryRequest, raw)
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
	arms, budget := r.Arms, r.MaxPrimary
	replay := os.Getenv("RS1_REPLAY") == "1"
	if replay {
		arms, budget = r.ReplayArms, r.MaxReplay
	}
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
			caches := map[string]*backtest.SignalCache{}
			for _, arm := range arms {
				if len(cells) >= budget {
					problem = fmt.Errorf("RS1 budget exhausted")
					break
				}
				ind, p, e := relativeHistoryArm(r, arm)
				if e != nil {
					problem = e
					break
				}
				p = entryEconomicsClock(p, x.Parsed.Liquidity)
				key := relativeCacheKey(arm)
				cache := caches[key]
				if cache == nil {
					cache = precomputeDeclaredBasketSignals(store, x.Declaration, ind, window, p)
					if cache == nil || cache.InputError != "" || cache.Attempt == nil || !cache.Attempt.Recorded {
						problem = fmt.Errorf("RS1 source cache rejected")
						break
					}
					caches[key] = cache
				}
				p.Signals = cache
				t.Log("RS1_PHASE=portfolio/" + w.ID + "/" + arm)
				result := runBasketRecordedExperiment(store, x.Declaration, ind, window, p)
				c := cell{Window: w.ID, Arm: arm, From: w.From, Until: w.Until, Receipt: result.Attempt,
					Capital: result.Full.Capital, Net: result.Full.Capital - p.Initial, MaxDrawdown: result.Full.MaxDrawdown, Trades: len(result.Trades)}
				if result.Attempt != nil {
					inspection, e := store.Inspect(result.Attempt.ID)
					if e != nil || inspection.Terminal == nil || inspection.Inputs == nil {
						problem = fmt.Errorf("RS1 result evidence incomplete")
					} else {
						c.ResultHash, c.ObservationsHash, c.ParametersHash = inspection.Terminal.ResultHash, inspection.Inputs.Objects["observations"], inspection.Inputs.Objects["parameters"]
					}
				}
				cells = append(cells, c)
				if result.Full.InputError != "" || result.Attempt == nil || !result.Attempt.Recorded || result.Attempt.State != "TESTED" {
					problem = fmt.Errorf("RS1 portfolio rejected: %s", result.Full.InputError)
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
	out := map[string]interface{}{"schema": "relative-strength-result-v1", "scope": "viewed_development_not_independent_market", "state": state, "error": reason,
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
	t.Log("RS1_RESULT=" + string(encoded))
	if problem != nil {
		t.Error(problem)
	}
}
