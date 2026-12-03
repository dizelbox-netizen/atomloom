package main

// Opt-in, fixed-budget historical research. No application/broker startup.
import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

type vwapReclaimHistoryRequest struct {
	vwapHistoryRequest
	Reclaim sessionstrategy.VWAPReclaimConfig
}

func vwapReclaimHistoryPreset() vwapReclaimHistoryRequest {
	r := vwapReclaimHistoryRequest{vwapHistoryRequest: vwapHistoryPreset(), Reclaim: sessionstrategy.DefaultVWAPReclaimConfig()}
	r.Schema = "vwap-sma-reclaim-history-v1"
	r.Arms, r.ReplayArms = []string{"baseline_exit0", "vwap", "vwap_reclaim", "vwap_reclaim_cost_stress"}, []string{"vwap_reclaim"}
	r.Parameters.BlockEntriesOnPendingExit = true
	return r
}

func parseVWAPReclaimHistoryRequest(raw []byte) (vwapReclaimHistoryRequest, error) {
	var r vwapReclaimHistoryRequest
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return r, fmt.Errorf("invalid VW3 request")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, fmt.Errorf("invalid VW3 schema")
	}
	h, e := hex.DecodeString(r.CodeID)
	if e != nil || len(h) != 32 || hex.EncodeToString(h) != r.CodeID {
		return r, fmt.Errorf("explicit VW3 code identity required")
	}
	expected := vwapReclaimHistoryPreset()
	expected.CodeID = r.CodeID
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(expected)
	if !bytes.Equal(a, b) {
		return r, fmt.Errorf("VW3 differs from fixed risk/data/calendar/strategy/budget")
	}
	return r, nil
}

func vwapReclaimHistoryParams(base backtest.BasketParams, arm string) (backtest.BasketParams, error) {
	if !base.BlockEntriesOnPendingExit {
		return base, fmt.Errorf("VW3 requires independent pending-exit entry guard")
	}
	switch arm {
	case "baseline_exit0", "vwap", "vwap_reclaim", "vwap_reclaim_cost_stress":
		base.MinExitProfit = 0
	default:
		return base, fmt.Errorf("unregistered VW3 arm")
	}
	if arm == "vwap_reclaim_cost_stress" {
		base.Cost.CommissionPct *= 2
		base.Cost.SpreadPct *= 2
		base.Cost.SlippagePct *= 2
	}
	return base, nil
}

func vwapReclaimHistoryStrategy(r vwapReclaimHistoryRequest, arm string) (interface{}, error) {
	switch arm {
	case "baseline_exit0":
		return strategy.NewSet(strategy.SetConfig{}), nil
	case "vwap":
		return sessionstrategy.NewVWAPReversion(r.Strategy)
	case "vwap_reclaim", "vwap_reclaim_cost_stress":
		return sessionstrategy.NewVWAPReclaim(r.Reclaim)
	}
	return nil, fmt.Errorf("unregistered VW3 strategy")
}

func vwapReclaimHistoryLoad(root string, r vwapReclaimHistoryRequest, request []byte) (openingRangeInputs, map[string][]byte, error) {
	// Reuse the exact VW2 loader, calendar, metadata and inputs. No alternative
	// data, risk defaults or broker access are introduced by this hypothesis.
	return vwapHistoryLoad(root, r.vwapHistoryRequest, request)
}

func TestVWAPReclaimHistoryFixedBudgetCalendarAndRisk(t *testing.T) {
	r := vwapReclaimHistoryPreset()
	r.CodeID = fmt.Sprintf("%064x", 1)
	raw, _ := json.Marshal(r)
	if _, e := parseVWAPReclaimHistoryRequest(raw); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*vwapReclaimHistoryRequest){
		func(r *vwapReclaimHistoryRequest) { r.MaxPrimary++ }, func(r *vwapReclaimHistoryRequest) { r.MaxReplay++ },
		func(r *vwapReclaimHistoryRequest) { r.Parameters.Risk.MaxPosShare *= 2 },
		func(r *vwapReclaimHistoryRequest) { r.Parameters.Short = true },
		func(r *vwapReclaimHistoryRequest) { r.CalendarSHA256 = r.CodeID },
		func(r *vwapReclaimHistoryRequest) { r.CalendarInputsSHA256 = r.CodeID },
		func(r *vwapReclaimHistoryRequest) { r.CalendarLineageSHA256 = r.CodeID },
		func(r *vwapReclaimHistoryRequest) { r.Strategy.EntrySigma = 2 },
		func(r *vwapReclaimHistoryRequest) { r.Reclaim.SMABars++ },
		func(r *vwapReclaimHistoryRequest) { r.Reclaim.SetupMaxBars++ },
		func(r *vwapReclaimHistoryRequest) { r.Parameters.BlockEntriesOnPendingExit = false },
		func(r *vwapReclaimHistoryRequest) { r.Windows[1].Until = r.Windows[1].Until.AddDate(0, 0, 1) },
	} {
		var c vwapReclaimHistoryRequest
		json.Unmarshal(raw, &c)
		mutate(&c)
		b, _ := json.Marshal(c)
		if _, e := parseVWAPReclaimHistoryRequest(b); e == nil {
			t.Fatal("changed preregistration accepted")
		}
	}
	for _, arm := range r.Arms {
		p, e := vwapReclaimHistoryParams(r.Parameters, arm)
		if e != nil || !reflect.DeepEqual(p.Risk, r.Parameters.Risk) || p.Initial != 1000000 || p.MaxHoldBars != 12 || p.Short {
			t.Fatal("candidate changed risk/capital/holding", arm, e)
		}
		if !p.BlockEntriesOnPendingExit || p.MinExitProfit != 0 {
			t.Fatal("target exit retains legacy profit floor")
		}
		expectedCost := r.Parameters.Cost
		if arm == "vwap_reclaim_cost_stress" {
			expectedCost.CommissionPct *= 2
			expectedCost.SpreadPct *= 2
			expectedCost.SlippagePct *= 2
		}
		if p.Cost != expectedCost {
			t.Fatal("undeclared cost scenario", arm, p.Cost)
		}
		p.MinExitProfit = r.Parameters.MinExitProfit
		p.Cost = r.Parameters.Cost
		if !reflect.DeepEqual(p, r.Parameters) {
			t.Fatal("arm changed undeclared fields", arm)
		}
	}
	if len(r.Windows)*len(r.Arms) != r.MaxPrimary || len(r.Windows)*len(r.ReplayArms) != r.MaxReplay || !r.Windows[0].Until.Equal(r.Windows[1].From) {
		t.Fatal("window/budget mismatch")
	}
	unguarded := r.Parameters
	unguarded.BlockEntriesOnPendingExit = false
	if _, e := vwapReclaimHistoryParams(unguarded, "vwap_reclaim"); e == nil {
		t.Fatal("unguarded research arm accepted")
	}
	if _, e := vwapReclaimHistoryParams(r.Parameters, "unregistered"); e == nil {
		t.Fatal("unregistered research arm accepted")
	}
	a, _ := vwapReclaimHistoryStrategy(r, "vwap_reclaim")
	b, _ := vwapReclaimHistoryStrategy(r, "vwap_reclaim_cost_stress")
	x, _ := a.(sessionstrategy.Evaluator).ResearchDefinition()
	y, _ := b.(sessionstrategy.Evaluator).ResearchDefinition()
	if !bytes.Equal(x, y) {
		t.Fatal("cost stress changed the signal definition")
	}
}

func TestVWAPReclaimHistoryEmitRequest(t *testing.T) {
	if os.Getenv("VW3_EMIT_REQUEST") != "1" {
		t.Skip("explicit keyless request export required")
	}
	b, _ := json.Marshal(vwapReclaimHistoryPreset())
	t.Log("VW3_CONFIG=" + string(b))
}

func TestVWAPReclaimHistoryPreflight(t *testing.T) {
	root := os.Getenv("VW3_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit isolated data required")
	}
	raw, e := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	r, e := parseVWAPReclaimHistoryRequest(raw)
	if e != nil {
		t.Fatal(e)
	}
	x, parts, e := vwapReclaimHistoryLoad(root, r, raw)
	if e != nil {
		t.Fatal(e)
	}
	store, _ := basketRegistryStore(t)
	outer, e := store.Begin("EXECUTION_PORTFOLIO")
	if e != nil {
		t.Fatal(e)
	}
	if e = outer.Capture(parts); e != nil {
		t.Fatal(e)
	}
	if _, e = outer.Finish("TESTED", []byte(`{}`), ""); e != nil {
		t.Fatal(e)
	}
	var cells []map[string]interface{}
	for _, w := range r.Windows {
		window, e := entryEconomicsSlice(x.Stocks, x.Fine, w)
		if e != nil {
			t.Fatal(e)
		}
		window, e = prepareBasketSources(x.Parsed, window)
		if e != nil {
			t.Fatal(e)
		}
		observations, values, decisions := "", map[string]string{}, map[string]string{}
		for _, arm := range r.Arms {
			t.Log("VW3_PREFLIGHT_PHASE=" + w.ID + "/" + arm)
			ind, e := vwapReclaimHistoryStrategy(r, arm)
			if e != nil {
				t.Fatal(e)
			}
			p, e := vwapReclaimHistoryParams(entryEconomicsClock(r.Parameters, x.Parsed.Liquidity), arm)
			if e != nil {
				t.Fatal(e)
			}
			_, _, e = prepareBasketExperiment(x.Declaration, ind, window, p)
			if e != nil {
				t.Fatal("preflight declaration rejected", arm, e)
			}
			cache := precomputeDeclaredBasketSignals(store, x.Declaration, ind, window, p)
			if cache == nil {
				t.Fatal("VW3 preflight cache unavailable", arm)
			}
			if cache.InputError != "" || cache.Binding == nil {
				t.Fatal("VW3 preflight cache rejected", arm, cache.InputError)
			}
			p.Signals = cache
			capture, e := basketAttemptParts(x.Declaration, ind, window, p)
			if e != nil {
				t.Fatal(e)
			}
			total := 0
			for _, value := range capture {
				total += len(value)
			}
			if total+2048 > researchstore.ObjectMaxBytes {
				t.Fatal("VW3 capture exceeds existing budget", w.ID, arm, total)
			}
			proof, e := store.Begin("EXECUTION_PORTFOLIO")
			if e != nil {
				t.Fatal(e)
			}
			if e = proof.Capture(capture); e != nil {
				t.Fatal(e)
			}
			if _, e = proof.Finish("TESTED", []byte(`{}`), ""); e != nil {
				t.Fatal(e)
			}
			hash := researchstore.Hash(capture["observations"])
			if observations != "" && observations != hash {
				t.Fatal("arms use different observations")
			}
			observations = hash
			values[arm], decisions[arm] = cache.Binding.ValuesID, cache.Binding.DecisionID
			cells = append(cells, map[string]interface{}{"window": w.ID, "arm": arm, "input_bytes_without_receipt": total,
				"observations_hash": hash, "parameters_hash": researchstore.Hash(capture["parameters"]), "cache_binding": cache.Binding, "compatibility": backtest.AssessBasketCompatibility(ind, p)})
		}
		if values["vwap_reclaim"] != values["vwap_reclaim_cost_stress"] || decisions["vwap_reclaim"] != decisions["vwap_reclaim_cost_stress"] {
			t.Fatal("control/stress altered signals")
		}
	}
	if e = openingRangeWrite(root, "vwap-preflight.json", map[string]interface{}{"status": "PASS", "capture_verified": true, "cells": cells,
		"audits": x.Audits, "fine_audits": x.FineAudits, "financial_history_runs": 0, "live_authorized": false}); e != nil {
		t.Fatal(e)
	}
	t.Log("VW3_PREFLIGHT=PASS")
}

func TestVWAPReclaimHistoryRecordedExperiment(t *testing.T) {
	root := os.Getenv("VW3_RESEARCH_ROOT")
	if root == "" {
		t.Skip("explicit registered keyless history required")
	}
	raw, e := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	r, e := parseVWAPReclaimHistoryRequest(raw)
	if e != nil {
		t.Fatal(e)
	}
	manifest, e := researchstore.ReadFile(filepath.Join(root, "go-source.json"), sourcebundle.ManifestMaxBytes)
	if e != nil {
		t.Fatal(e)
	}
	archive, e := researchstore.ReadFile(filepath.Join(root, "go-source.tar.gz"), sourcebundle.ArchiveMaxBytes)
	if e != nil {
		t.Fatal(e)
	}
	store, e := researchstore.Open(filepath.Join(root, "registry"), manifest, archive, r.CodeID)
	if e != nil {
		t.Fatal(e)
	}
	ids, e := store.List(1)
	if e != nil || len(ids) > 0 {
		t.Fatal("VW3 session cannot be resumed", e)
	}
	outer, e := store.Begin("EXECUTION_PORTFOLIO")
	if e != nil {
		t.Fatal(e)
	}
	x, parts, problem := vwapReclaimHistoryLoad(root, r, raw)
	if e = outer.Capture(parts); e != nil {
		t.Fatal(e)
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
	replay := os.Getenv("VW3_REPLAY") == "1"
	if replay {
		arms, budget = r.ReplayArms, r.MaxReplay
	}
	if problem == nil {
		for _, w := range r.Windows {
			window, err := entryEconomicsSlice(x.Stocks, x.Fine, w)
			if err != nil {
				problem = err
				break
			}
			window, err = prepareBasketSources(x.Parsed, window)
			if err != nil {
				problem = err
				break
			}
			for _, arm := range arms {
				if len(cells) >= budget {
					problem = fmt.Errorf("VW3 budget exhausted")
					break
				}
				ind, err := vwapReclaimHistoryStrategy(r, arm)
				if err != nil {
					problem = err
					break
				}
				p, err := vwapReclaimHistoryParams(entryEconomicsClock(r.Parameters, x.Parsed.Liquidity), arm)
				if err != nil {
					problem = err
					break
				}
				cache := precomputeDeclaredBasketSignals(store, x.Declaration, ind, window, p)
				if cache == nil || cache.InputError != "" || cache.Attempt == nil || !cache.Attempt.Recorded {
					problem = fmt.Errorf("VW3 recorded cache rejected")
					break
				}
				p.Signals = cache
				t.Log("VW3_PHASE=portfolio/" + w.ID + "/" + arm)
				result := runBasketRecordedExperiment(store, x.Declaration, ind, window, p)
				c := cell{Window: w.ID, Arm: arm, From: w.From, Until: w.Until, Receipt: result.Attempt,
					Capital: result.Full.Capital, Net: result.Full.Capital - p.Initial, MaxDrawdown: result.Full.MaxDrawdown, Trades: len(result.Trades)}
				if result.Attempt != nil {
					i, err := store.Inspect(result.Attempt.ID)
					if err != nil || i.Terminal == nil || i.Inputs == nil {
						problem = fmt.Errorf("VW3 result chain incomplete")
					} else {
						c.ResultHash, c.ObservationsHash, c.ParametersHash = i.Terminal.ResultHash, i.Inputs.Objects["observations"], i.Inputs.Objects["parameters"]
					}
				}
				cells = append(cells, c)
				if result.Full.InputError != "" || result.Attempt == nil || !result.Attempt.Recorded || result.Attempt.State != "TESTED" {
					problem = fmt.Errorf("VW3 portfolio rejected: %s", result.Full.InputError)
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
	out := map[string]interface{}{"schema": "vwap-sma-reclaim-history-result-v1", "scope": "previously_viewed_development_declared_calendar_diagnostic",
		"state": state, "error": reason, "code_id": r.CodeID, "request_hash": researchstore.Hash(raw), "cells": cells,
		"audits": x.Audits, "fine_audits": x.FineAudits, "replay": replay, "validated_oos": false, "live_authorized": false}
	b, e := json.Marshal(out)
	if e != nil {
		t.Fatal(e)
	}
	terminal, e := outer.Finish(state, b, reason)
	if e != nil {
		t.Fatal(e)
	}
	out["outer_attempt"] = &backtest.BasketAttempt{ID: outer.ID(), CodeID: r.CodeID, State: state, TerminalHash: terminal, Recorded: true}
	b, e = json.Marshal(out)
	if e != nil {
		t.Fatal(e)
	}
	t.Log("VW3_RESULT=" + string(b))
	if problem != nil {
		t.Error(problem)
	}
}
