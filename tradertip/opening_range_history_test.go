package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/history"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strictjson"
)

type openingRangeRequest struct {
	profitReplayRequest
	Strategy sessionstrategy.OpeningRangeConfig
}

func openingRangePreset() openingRangeRequest {
	r := openingRangeRequest{profitReplayRequest: profitReplayRequest{entryEconomicsRequest: entryEconomicsPreset(),
		ParentCodeID: "b0780687e364d41d321e48ec4ba1e336192cd9fdde48d617234d70711c19d392"}, Strategy: sessionstrategy.DefaultOpeningRangeConfig()}
	r.Schema, r.Arms, r.ReplayArms = "opening-range-history-v1", []string{"orb", "cost_stress"}, []string{"orb"}
	r.MaxPrimary, r.MaxReplay = 6, 3
	r.Parents = []profitReplayParent{
		{"W1", "a3b70768-a965-4ee0-8572-5f23d8b21916", "280f63f074e05bf9d7f1c23af6ec7d78f04470bc85d3d38da6da33c726d009ff", "c173f1fc9585ce53220bcad26d233ea01a51fc8825a110ed5ab8272b9281aacd"},
		{"W2", "4244db83-3499-42c8-b084-ccacd48e1fac", "03d23cdec907911842f0f1053e530300720712f34e32ecc302da0e2e8543a133", "3c8ba92b10a090ff316dcc8b318261407700915b8d32d300352bddf55670c5ba"},
		{"W3", "7fa1540c-85c5-44f2-90c4-79cc5b69c9f0", "b06cf0162c36eba934271c119f1df71e9e1973fb0d51273a7216faa6afd95bac", "478ea47270c8c0e15cc77f6c4431262173403a621da447701d1e5ff8d3a921ca"},
	}
	return r
}

func parseOpeningRangeRequest(raw []byte) (openingRangeRequest, error) {
	var r openingRangeRequest
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return r, fmt.Errorf("invalid OB2 request")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, fmt.Errorf("invalid OB2 schema")
	}
	h, e := hex.DecodeString(r.CodeID)
	if e != nil || len(h) != 32 || hex.EncodeToString(h) != r.CodeID {
		return r, fmt.Errorf("explicit OB2 code ID required")
	}
	expected := openingRangePreset()
	expected.CodeID = r.CodeID
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(expected)
	if !bytes.Equal(a, b) {
		return r, fmt.Errorf("OB2 differs from fixed strategy/data/risk/budget")
	}
	return r, nil
}

func openingRangeParams(base backtest.BasketParams, arm string) (backtest.BasketParams, error) {
	switch arm {
	case "orb":
	case "cost_stress":
		base.Cost.CommissionPct *= 2
		base.Cost.SpreadPct *= 2
		base.Cost.SlippagePct *= 2
	default:
		return base, fmt.Errorf("unregistered OB2 arm")
	}
	return base, nil
}

type openingRangeInputs struct {
	Stocks, Fine       []backtest.BasketStock
	Audits, FineAudits []history.Audit
	Declaration        []byte
	Parsed             basketResearchDeclaration
}

func openingRangeLoad(root string, r openingRangeRequest, parts map[string][]byte) (openingRangeInputs, error) {
	var x openingRangeInputs
	var e error
	x.Stocks, x.Audits, x.Declaration, e = stockHistoryLoad(root, &stockHistoryRequest{Assets: r.Assets})
	if e != nil {
		return x, e
	}
	x.Stocks, e = entryEconomicsLots(x.Stocks, r.Assets)
	if e != nil {
		return x, e
	}
	for _, asset := range r.Assets {
		cfg := asset.Data
		cfg.TargetMinutes = 1
		cs, audit, err := history.LoadCompactGzip(bytes.NewReader(parts["source_"+strings.ToLower(cfg.Ticker)]), cfg)
		x.FineAudits = append(x.FineAudits, audit)
		if err != nil {
			return x, err
		}
		x.Fine = append(x.Fine, backtest.BasketStock{Ticker: cfg.Ticker, Candles: cs, IntervalMinutes: 1})
	}
	if e = json.Unmarshal(x.Declaration, &x.Parsed); e != nil {
		return x, e
	}
	d := x.Parsed.Liquidity
	d.ParticipationWindowMinutes, d.ExecutionIntervalMinutes, d.EntryTTLMinutes, d.CompactParticipationAudit = 5, 1, 5, true
	x.Declaration, e = json.Marshal(x.Parsed)
	return x, e
}

func openingRangeWrite(root, name string, value interface{}) error {
	b, e := json.Marshal(value)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(filepath.Join(root, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	closeError := f.Close()
	if e != nil {
		return e
	}
	return closeError
}

func TestOpeningRangeResearchFixedBudgetAndRisk(t *testing.T) {
	r := openingRangePreset()
	r.CodeID = fmt.Sprintf("%064x", 1)
	raw, _ := json.Marshal(r)
	if _, e := parseOpeningRangeRequest(raw); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*openingRangeRequest){
		func(r *openingRangeRequest) { r.MaxPrimary++ }, func(r *openingRangeRequest) { r.MaxReplay++ },
		func(r *openingRangeRequest) { r.Strategy.MinRelativeVolume = 1 },
		func(r *openingRangeRequest) { r.Parameters.Short = true },
		func(r *openingRangeRequest) { r.Parameters.Risk.MaxPosShare *= 2 },
		func(r *openingRangeRequest) { r.Parents[0].ResultHash = r.CodeID },
	} {
		var c openingRangeRequest
		json.Unmarshal(raw, &c)
		mutate(&c)
		b, _ := json.Marshal(c)
		if _, e := parseOpeningRangeRequest(b); e == nil {
			t.Fatal("unregistered strategy/risk/budget change accepted")
		}
	}
	base := r.Parameters
	stress, _ := openingRangeParams(base, "cost_stress")
	a, _ := json.Marshal(base.Risk)
	b, _ := json.Marshal(stress.Risk)
	if !bytes.Equal(a, b) || stress.Initial != base.Initial || stress.Cost.CommissionPct != 2*base.Cost.CommissionPct {
		t.Fatal("cost stress changed risk/capital")
	}
}

func TestOpeningRangeResearchEmitRequest(t *testing.T) {
	if os.Getenv("OB2_EMIT_REQUEST") != "1" {
		t.Skip("explicit keyless export required")
	}
	raw, e := json.Marshal(openingRangePreset())
	if e != nil {
		t.Fatal(e)
	}
	t.Log("OB2_CONFIG=" + string(raw))
}

func TestOpeningRangeResearchPreflight(t *testing.T) {
	root := os.Getenv("OB2_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit historical inputs required")
	}
	raw, e := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	r, e := parseOpeningRangeRequest(raw)
	if e != nil {
		t.Fatal(e)
	}
	parts, parents, e := profitReplayGather(root, r.profitReplayRequest, raw)
	if e != nil {
		t.Fatal(e)
	}
	store, _ := basketRegistryStore(t)
	a, e := store.Begin("EXECUTION_PORTFOLIO")
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Capture(parts); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Finish("TESTED", []byte(`{}`), ""); e != nil {
		t.Fatal(e)
	}
	x, e := openingRangeLoad(root, r, parts)
	if e != nil {
		t.Fatal(e)
	}
	ind, e := sessionstrategy.NewOpeningRange(r.Strategy)
	if e != nil {
		t.Fatal(e)
	}
	var windows []map[string]interface{}
	for _, w := range r.Windows {
		window, e := entryEconomicsSlice(x.Stocks, x.Fine, w)
		if e != nil {
			t.Fatal(e)
		}
		p := entryEconomicsClock(r.Parameters, x.Parsed.Liquidity)
		prepared, e := prepareBasketSources(x.Parsed, window)
		if e != nil {
			t.Fatal(e)
		}
		cache := backtest.PrecomputeSignals(ind, prepared, p)
		if cache == nil || cache.InputError != "" || cache.Binding == nil {
			t.Fatal("OB2 preflight cache rejected")
		}
		p.Signals = cache
		capture, e := basketAttemptParts(x.Declaration, ind, window, p)
		if e != nil {
			t.Fatal(e)
		}
		total := 0
		for _, b := range capture {
			total += len(b)
		}
		if total+1024 > researchstore.ObjectMaxBytes {
			t.Fatal("OB2 journal exceeds existing capture budget", w.ID, total)
		}
		if researchstore.Hash(capture["parameters"]) != parents[w.ID].ParametersHash || researchstore.Hash(capture["observations"]) != parents[w.ID].ObservationsHash {
			t.Fatal("baseline data/risk differs in preflight")
		}
		windows = append(windows, map[string]interface{}{"window": w.ID, "input_bytes_without_receipt": total, "cache_binding": cache.Binding})
	}
	report := map[string]interface{}{"status": "PASS", "parents": 3, "capture_verified": true, "windows": windows, "financial_runs": 0, "live_authorized": false}
	if e = openingRangeWrite(root, "orb-preflight.json", report); e != nil {
		t.Fatal(e)
	}
	t.Log("OB2_PREFLIGHT=PASS")
}

func TestOpeningRangeResearchRecordedHistory(t *testing.T) {
	root := os.Getenv("OB2_RESEARCH_ROOT")
	if root == "" {
		t.Skip("explicit keyless bounded history required")
	}
	raw, e := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	r, e := parseOpeningRangeRequest(raw)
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
		t.Fatal("OB2 session cannot be resumed", e)
	}
	outer, e := store.Begin("EXECUTION_PORTFOLIO")
	if e != nil {
		t.Fatal(e)
	}
	parts, parents, problem := profitReplayGather(root, r.profitReplayRequest, raw)
	if problem != nil {
		parts = map[string][]byte{"request": raw}
	}
	if e = outer.Capture(parts); e != nil {
		t.Fatal(e)
	}
	var x openingRangeInputs
	if problem == nil {
		x, problem = openingRangeLoad(root, r, parts)
	}
	ind, e := sessionstrategy.NewOpeningRange(r.Strategy)
	if e != nil {
		t.Fatal(e)
	}
	type cell struct {
		Window, Arm               string
		From, Until               time.Time
		Receipt                   *backtest.BasketAttempt
		ResultHash                string
		Capital, Net, MaxDrawdown float64
		Trades                    int
	}
	var cells []cell
	arms, budget := r.Arms, r.MaxPrimary
	replay := os.Getenv("OB2_REPLAY") == "1"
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
			base := entryEconomicsClock(r.Parameters, x.Parsed.Liquidity)
			cache := precomputeDeclaredBasketSignals(store, x.Declaration, ind, window, base)
			if cache == nil || cache.InputError != "" || cache.Attempt == nil || !cache.Attempt.Recorded {
				problem = fmt.Errorf("OB2 cache rejected")
				break
			}
			base.Signals = cache
			for _, arm := range arms {
				if len(cells) >= budget {
					problem = fmt.Errorf("OB2 budget exhausted")
					break
				}
				p, err := openingRangeParams(base, arm)
				if err != nil {
					problem = err
					break
				}
				t.Log("OB2_PHASE=portfolio/" + w.ID + "/" + arm)
				result := runBasketRecordedExperiment(store, x.Declaration, ind, window, p)
				c := cell{Window: w.ID, Arm: arm, From: w.From, Until: w.Until, Receipt: result.Attempt, Capital: result.Full.Capital, Net: result.Full.Capital - p.Initial, MaxDrawdown: result.Full.MaxDrawdown, Trades: len(result.Trades)}
				if result.Attempt != nil {
					i, err := store.Inspect(result.Attempt.ID)
					if err != nil || i.Terminal == nil || i.Inputs == nil {
						problem = fmt.Errorf("OB2 result chain incomplete")
					} else {
						c.ResultHash = i.Terminal.ResultHash
						if i.Inputs.Objects["observations"] != parents[w.ID].ObservationsHash || (arm == "orb" && i.Inputs.Objects["parameters"] != parents[w.ID].ParametersHash) {
							problem = fmt.Errorf("OB2 baseline data/risk changed")
						}
					}
				}
				cells = append(cells, c)
				if result.Full.InputError != "" || result.Attempt == nil || !result.Attempt.Recorded || result.Attempt.State != "TESTED" {
					problem = fmt.Errorf("OB2 portfolio rejected: %s", result.Full.InputError)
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
	status, reason := "TESTED", ""
	if problem != nil {
		status, reason = "REJECTED", problem.Error()
	}
	out := map[string]interface{}{"schema": "opening-range-history-result-v1", "scope": "previously_viewed_development_diagnostic", "code_id": r.CodeID, "request_hash": researchstore.Hash(raw),
		"state": status, "error": reason, "cells": cells, "data_audits": x.Audits, "fine_audits": x.FineAudits, "replay": replay, "validated_oos": false, "live_authorized": false}
	b, e := json.Marshal(out)
	if e != nil {
		t.Fatal(e)
	}
	terminal, e := outer.Finish(status, b, reason)
	if e != nil {
		t.Fatal(e)
	}
	out["outer_attempt"] = &backtest.BasketAttempt{ID: outer.ID(), CodeID: r.CodeID, State: status, TerminalHash: terminal, Recorded: true}
	ids, e = store.List(64)
	if e != nil {
		t.Fatal(e)
	}
	states := map[string]researchstore.Inspection{}
	for _, id := range ids {
		i, e := store.Inspect(id)
		if e != nil {
			t.Fatal(e)
		}
		states[id] = i
	}
	out["inspections"] = states
	b, e = json.Marshal(out)
	if e != nil {
		t.Fatal(e)
	}
	t.Log("OB2_RESULT=" + string(b))
	if problem != nil {
		t.Error(problem)
	}
}
