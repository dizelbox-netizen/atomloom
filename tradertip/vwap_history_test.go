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
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/history"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

type vwapHistoryRequest struct {
	entryEconomicsRequest
	CalendarSHA256, CalendarID                  string
	CalendarInputsSHA256, CalendarLineageSHA256 string
	Strategy                                    sessionstrategy.VWAPReversionConfig
}

func vwapHistoryPreset() vwapHistoryRequest {
	r := vwapHistoryRequest{entryEconomicsRequest: entryEconomicsPreset(),
		CalendarSHA256:        "9361987ab8443c66457e7d8c303471835f6ff093b20241881b7dc677d1b4bae5",
		CalendarID:            "12e32d71058f58f1b2af5c36be5501a0303b5f373eea0b3b7751ecfff519576c",
		CalendarInputsSHA256:  "26f9babeddc38628b98a3a83d3eb8c517cab3dc78c0315529a9e60bebc38e0c4",
		CalendarLineageSHA256: "ec07be77b559db7394ce98af1eb8e21d8489a5911172c8315de91d2099388578",
		Strategy:              sessionstrategy.DefaultVWAPReversionConfig()}
	r.Schema = "vwap-reversion-history-v1"
	r.Windows = []entryEconomicsWindow{
		{"A", time.Date(2023, 1, 1, 0, 0, 0, 0, optMSK), time.Date(2023, 5, 1, 0, 0, 0, 0, optMSK)},
		{"B", time.Date(2023, 5, 1, 0, 0, 0, 0, optMSK), time.Date(2023, 8, 8, 0, 0, 0, 0, optMSK)},
	}
	r.Arms, r.ReplayArms = []string{"baseline", "baseline_exit0", "vwap", "vwap_cost_stress"}, []string{"vwap"}
	r.MaxPrimary, r.MaxReplay = 8, 2
	return r
}

func parseVWAPHistoryRequest(raw []byte) (vwapHistoryRequest, error) {
	var r vwapHistoryRequest
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return r, fmt.Errorf("invalid VW2 request")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, fmt.Errorf("invalid VW2 schema")
	}
	h, e := hex.DecodeString(r.CodeID)
	if e != nil || len(h) != 32 || hex.EncodeToString(h) != r.CodeID {
		return r, fmt.Errorf("explicit VW2 code identity required")
	}
	expected := vwapHistoryPreset()
	expected.CodeID = r.CodeID
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(expected)
	if !bytes.Equal(a, b) {
		return r, fmt.Errorf("VW2 differs from fixed risk/data/calendar/strategy/budget")
	}
	return r, nil
}

func vwapHistoryParams(base backtest.BasketParams, arm string) (backtest.BasketParams, error) {
	switch arm {
	case "baseline":
	case "baseline_exit0", "vwap", "vwap_cost_stress":
		base.MinExitProfit = 0
	default:
		return base, fmt.Errorf("unregistered VW2 arm")
	}
	if arm == "vwap_cost_stress" {
		base.Cost.CommissionPct *= 2
		base.Cost.SpreadPct *= 2
		base.Cost.SlippagePct *= 2
	}
	return base, nil
}

func vwapHistoryStrategy(r vwapHistoryRequest, arm string) (interface{}, error) {
	switch arm {
	case "baseline", "baseline_exit0":
		return strategy.NewSet(strategy.SetConfig{}), nil
	case "vwap", "vwap_cost_stress":
		return sessionstrategy.NewVWAPReversion(r.Strategy)
	}
	return nil, fmt.Errorf("unregistered VW2 strategy")
}

func vwapHistoryLoad(root string, r vwapHistoryRequest, request []byte) (openingRangeInputs, map[string][]byte, error) {
	parts := map[string][]byte{"request": request}
	for _, asset := range r.Assets {
		raw, e := researchstore.ReadFile(filepath.Join(root, "data", asset.Data.Ticker+".json.gz"), history.MaxCompressedBytes)
		if e != nil || researchstore.Hash(raw) != asset.Data.SHA256 {
			return openingRangeInputs{}, parts, fmt.Errorf("VW2 historical source unavailable or changed")
		}
		parts["source_"+strings.ToLower(asset.Data.Ticker)] = raw
	}
	calendarRaw, e := researchstore.ReadFile(filepath.Join(root, "calendar.json"), 1<<20)
	if e != nil || researchstore.Hash(calendarRaw) != r.CalendarSHA256 {
		return openingRangeInputs{}, parts, fmt.Errorf("VW2 exact calendar unavailable")
	}
	c, e := sessioncalendar.Parse(calendarRaw)
	if e != nil || c.ID() != r.CalendarID {
		return openingRangeInputs{}, parts, fmt.Errorf("VW2 canonical calendar changed")
	}
	parts["calendar"] = calendarRaw
	inputs, e := researchstore.ReadFile(filepath.Join(root, "calendar-inputs.json"), 1<<20)
	if e != nil || researchstore.Hash(inputs) != r.CalendarInputsSHA256 {
		return openingRangeInputs{}, parts, fmt.Errorf("VW2 calendar source bundle changed")
	}
	lineage, e := researchstore.ReadFile(filepath.Join(root, "calendar-lineage.json"), 1<<20)
	if e != nil || researchstore.Hash(lineage) != r.CalendarLineageSHA256 {
		return openingRangeInputs{}, parts, fmt.Errorf("VW2 calendar lineage changed")
	}
	parts["calendar_inputs"], parts["calendar_lineage"] = inputs, lineage
	var sourceInputs struct {
		Files map[string]string `json:"files"`
	}
	if json.Unmarshal(inputs, &sourceInputs) != nil || len(sourceInputs.Files) != 5 {
		return openingRangeInputs{}, parts, fmt.Errorf("VW2 calendar sources unavailable")
	}
	for _, source := range []struct{ Name, Key string }{
		{"annual-2023.pdf", "calendar_primary"}, {"new-year-2023.pdf", "calendar_secondary"},
		{"yearly-notice.txt", "calendar_yearly"}, {"new-year-notice.txt", "calendar_newyear"}, {"main-session-hours.txt", "calendar_hours"},
	} {
		value, err := researchstore.ReadFile(filepath.Join(root, "calendar-sources", source.Name), 2<<20)
		if err != nil || researchstore.Hash(value) != sourceInputs.Files[source.Name] {
			return openingRangeInputs{}, parts, fmt.Errorf("VW2 exact calendar evidence changed")
		}
		parts[source.Key] = value
	}
	o := openingRangeRequest{profitReplayRequest: profitReplayRequest{entryEconomicsRequest: r.entryEconomicsRequest}}
	x, e := openingRangeLoad(root, o, parts)
	if e != nil {
		return x, parts, e
	}
	x.Parsed.Calendar = c.Artifact()
	x.Declaration, e = json.Marshal(x.Parsed)
	return x, parts, e
}

func TestVWAPHistoryFixedBudgetCalendarAndRisk(t *testing.T) {
	r := vwapHistoryPreset()
	r.CodeID = fmt.Sprintf("%064x", 1)
	raw, _ := json.Marshal(r)
	if _, e := parseVWAPHistoryRequest(raw); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*vwapHistoryRequest){
		func(r *vwapHistoryRequest) { r.MaxPrimary++ }, func(r *vwapHistoryRequest) { r.MaxReplay++ },
		func(r *vwapHistoryRequest) { r.Parameters.Risk.MaxPosShare *= 2 },
		func(r *vwapHistoryRequest) { r.Parameters.Short = true },
		func(r *vwapHistoryRequest) { r.CalendarSHA256 = r.CodeID },
		func(r *vwapHistoryRequest) { r.CalendarInputsSHA256 = r.CodeID },
		func(r *vwapHistoryRequest) { r.CalendarLineageSHA256 = r.CodeID },
		func(r *vwapHistoryRequest) { r.Strategy.EntrySigma = 2 },
		func(r *vwapHistoryRequest) { r.Windows[1].Until = r.Windows[1].Until.AddDate(0, 0, 1) },
	} {
		var c vwapHistoryRequest
		json.Unmarshal(raw, &c)
		mutate(&c)
		b, _ := json.Marshal(c)
		if _, e := parseVWAPHistoryRequest(b); e == nil {
			t.Fatal("changed preregistration accepted")
		}
	}
	for _, arm := range r.Arms {
		p, e := vwapHistoryParams(r.Parameters, arm)
		if e != nil || !reflect.DeepEqual(p.Risk, r.Parameters.Risk) || p.Initial != 1000000 || p.MaxHoldBars != 12 || p.Short {
			t.Fatal("candidate changed risk/capital/holding", arm, e)
		}
		if arm != "baseline" && p.MinExitProfit != 0 {
			t.Fatal("target exit retains legacy profit floor")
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
}

func TestVWAPHistoryEmitRequest(t *testing.T) {
	if os.Getenv("VW2_EMIT_REQUEST") != "1" {
		t.Skip("explicit keyless request export required")
	}
	b, _ := json.Marshal(vwapHistoryPreset())
	t.Log("VW2_CONFIG=" + string(b))
}

func TestVWAPHistoryPreflight(t *testing.T) {
	root := os.Getenv("VW2_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit isolated data required")
	}
	raw, e := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	r, e := parseVWAPHistoryRequest(raw)
	if e != nil {
		t.Fatal(e)
	}
	x, parts, e := vwapHistoryLoad(root, r, raw)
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
			t.Log("VW2_PREFLIGHT_PHASE=" + w.ID + "/" + arm)
			ind, e := vwapHistoryStrategy(r, arm)
			if e != nil {
				t.Fatal(e)
			}
			p, e := vwapHistoryParams(entryEconomicsClock(r.Parameters, x.Parsed.Liquidity), arm)
			if e != nil {
				t.Fatal(e)
			}
			_, _, e = prepareBasketExperiment(x.Declaration, ind, window, p)
			if e != nil {
				t.Fatal("preflight declaration rejected", arm, e)
			}
			cache := precomputeDeclaredBasketSignals(store, x.Declaration, ind, window, p)
			if cache == nil {
				t.Fatal("VW2 preflight cache unavailable", arm)
			}
			if cache.InputError != "" || cache.Binding == nil {
				t.Fatal("VW2 preflight cache rejected", arm, cache.InputError)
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
				t.Fatal("VW2 capture exceeds existing budget", w.ID, arm, total)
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
				"observations_hash": hash, "parameters_hash": researchstore.Hash(capture["parameters"]), "cache_binding": cache.Binding})
		}
		if values["baseline"] != values["baseline_exit0"] || values["vwap"] != values["vwap_cost_stress"] || decisions["vwap"] != decisions["vwap_cost_stress"] {
			t.Fatal("control/stress altered signals")
		}
	}
	if e = openingRangeWrite(root, "vwap-preflight.json", map[string]interface{}{"status": "PASS", "capture_verified": true, "cells": cells,
		"audits": x.Audits, "fine_audits": x.FineAudits, "financial_history_runs": 0, "live_authorized": false}); e != nil {
		t.Fatal(e)
	}
	t.Log("VW2_PREFLIGHT=PASS")
}

func TestVWAPHistoryRecordedExperiment(t *testing.T) {
	root := os.Getenv("VW2_RESEARCH_ROOT")
	if root == "" {
		t.Skip("explicit registered keyless history required")
	}
	raw, e := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	r, e := parseVWAPHistoryRequest(raw)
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
		t.Fatal("VW2 session cannot be resumed", e)
	}
	outer, e := store.Begin("EXECUTION_PORTFOLIO")
	if e != nil {
		t.Fatal(e)
	}
	x, parts, problem := vwapHistoryLoad(root, r, raw)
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
	replay := os.Getenv("VW2_REPLAY") == "1"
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
					problem = fmt.Errorf("VW2 budget exhausted")
					break
				}
				ind, err := vwapHistoryStrategy(r, arm)
				if err != nil {
					problem = err
					break
				}
				p, err := vwapHistoryParams(entryEconomicsClock(r.Parameters, x.Parsed.Liquidity), arm)
				if err != nil {
					problem = err
					break
				}
				cache := precomputeDeclaredBasketSignals(store, x.Declaration, ind, window, p)
				if cache == nil || cache.InputError != "" || cache.Attempt == nil || !cache.Attempt.Recorded {
					problem = fmt.Errorf("VW2 recorded cache rejected")
					break
				}
				p.Signals = cache
				t.Log("VW2_PHASE=portfolio/" + w.ID + "/" + arm)
				result := runBasketRecordedExperiment(store, x.Declaration, ind, window, p)
				c := cell{Window: w.ID, Arm: arm, From: w.From, Until: w.Until, Receipt: result.Attempt,
					Capital: result.Full.Capital, Net: result.Full.Capital - p.Initial, MaxDrawdown: result.Full.MaxDrawdown, Trades: len(result.Trades)}
				if result.Attempt != nil {
					i, err := store.Inspect(result.Attempt.ID)
					if err != nil || i.Terminal == nil || i.Inputs == nil {
						problem = fmt.Errorf("VW2 result chain incomplete")
					} else {
						c.ResultHash, c.ObservationsHash, c.ParametersHash = i.Terminal.ResultHash, i.Inputs.Objects["observations"], i.Inputs.Objects["parameters"]
					}
				}
				cells = append(cells, c)
				if result.Full.InputError != "" || result.Attempt == nil || !result.Attempt.Recorded || result.Attempt.State != "TESTED" {
					problem = fmt.Errorf("VW2 portfolio rejected: %s", result.Full.InputError)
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
	out := map[string]interface{}{"schema": "vwap-history-result-v1", "scope": "previously_viewed_development_declared_calendar_diagnostic",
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
	t.Log("VW2_RESULT=" + string(b))
	if problem != nil {
		t.Error(problem)
	}
}
