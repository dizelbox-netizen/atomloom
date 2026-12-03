package main

// Explicit offline entry point; ordinary tests do not open historical stores.
import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/history"
	"tradertip/internal/researchstore"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strictjson"
)

type resolutionParentRequest struct{ Scenario, ID, ResultHash string }
type resolutionHistoryRequest struct {
	Schema, Mode, CodeID, ParentCodeID string
	Sources                            []history.Config
	Parents                            []resolutionParentRequest
	Modes                              []string
	MaxCases                           int
}

func resolutionHistoryPreset() resolutionHistoryRequest {
	r := resolutionHistoryRequest{Schema: "br1-recorded-resolution-v1", Mode: "BACKTEST", ParentCodeID: "21811991ff8f980a5f728edeb5ee14d5102d69e01f8ad6ebd5dfc79872b80cbf", MaxCases: 6,
		Modes: []string{backtest.BasketResolutionFirstMinute, backtest.BasketResolutionSameHorizon},
		Parents: []resolutionParentRequest{
			{"base", "79445b13-ad16-43ef-adfc-72a10c9d4da0", "26f1340c8757b9b9f206faca46fdc95fac58f2f8a3433641ef6f0d56b217cd63"},
			{"double_cost", "78954d8d-4023-491d-ac88-9dae0bac306d", "58010bd79c11d24177acf9f37ab14c405d41a0cf36990d99caee23a0aa8427fa"},
			{"delay_1_bar", "56186fd7-07f2-42b8-93bc-e4fc137b3f89", "1c80d5957a280ee29429c5bccbcbdf47292d9ccf2c8be483c2215c159cd30c81"},
		}}
	for _, asset := range stockHistoryPreset().Assets {
		d := asset.Data
		d.TargetMinutes = 1
		r.Sources = append(r.Sources, d)
	}
	return r
}
func parseResolutionHistoryRequest(raw []byte) (resolutionHistoryRequest, error) {
	var r resolutionHistoryRequest
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return r, fmt.Errorf("invalid fixed resolution request")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, fmt.Errorf("resolution request schema mismatch")
	}
	h, e := hex.DecodeString(r.CodeID)
	if e != nil || len(h) != 32 || hex.EncodeToString(h) != r.CodeID {
		return r, fmt.Errorf("explicit current source ID required")
	}
	expected := resolutionHistoryPreset()
	expected.CodeID = r.CodeID
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(expected)
	if !bytes.Equal(a, b) {
		return r, fmt.Errorf("request differs from preregistered BR1")
	}
	return r, nil
}
func TestBasketResolutionFixedRequestRejectsSourceModesAndBudgetChanges(t *testing.T) {
	r := resolutionHistoryPreset()
	r.CodeID = fmt.Sprintf("%064x", 1)
	raw, _ := json.Marshal(r)
	if _, e := parseResolutionHistoryRequest(raw); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*resolutionHistoryRequest){
		func(r *resolutionHistoryRequest) { r.Modes = []string{"best_future_low"} },
		func(r *resolutionHistoryRequest) { r.MaxCases++ },
		func(r *resolutionHistoryRequest) { r.Sources[0].VolumeUnit = "lots" },
		func(r *resolutionHistoryRequest) { r.Sources[0].SHA256 = r.CodeID },
		func(r *resolutionHistoryRequest) { r.Parents = r.Parents[:1] },
		func(r *resolutionHistoryRequest) { r.ParentCodeID = r.CodeID },
	} {
		var changed resolutionHistoryRequest
		json.Unmarshal(raw, &changed)
		change(&changed)
		v, _ := json.Marshal(changed)
		if _, e := parseResolutionHistoryRequest(v); e == nil {
			t.Fatal("changed BR1 request admitted")
		}
	}
}
func TestBasketResolutionEmitRequest(t *testing.T) {
	if os.Getenv("BR1_EMIT_REQUEST") != "1" {
		t.Skip("explicit keyless config export required")
	}
	raw, e := json.Marshal(resolutionHistoryPreset())
	if e != nil {
		t.Fatal(e)
	}
	t.Log("BR1_CONFIG=" + string(raw))
}

type resolutionParentInput struct {
	scenario string
	origin   backtest.BasketResolutionOrigin
	result   *backtest.BasketResult
	stocks   []backtest.BasketStock
	params   backtest.BasketParams
}
type resolutionCaseOutput struct {
	Scenario, Mode string
	Report         *backtest.BasketResolutionReport
	Attempt        *backtest.BasketAttempt
}

func resolutionGatherInputs(root string, r resolutionHistoryRequest, raw []byte) (map[string][]byte, []resolutionParentInput, error) {
	parts := map[string][]byte{"request": raw}
	for _, name := range []string{"go-source.json", "go-source.tar.gz"} {
		limit := sourcebundle.ManifestMaxBytes
		if name == "go-source.tar.gz" {
			limit = sourcebundle.ArchiveMaxBytes
		}
		v, e := researchstore.ReadFile(filepath.Join(root, "parent-"+name), limit)
		if e != nil {
			return parts, nil, fmt.Errorf("parent source bundle unavailable")
		}
		if name == "go-source.json" {
			parts["parent_manifest"] = v
		} else {
			parts["parent_archive"] = v
		}
	}
	parentStore, e := researchstore.OpenExisting(filepath.Join(root, "parent-store"), parts["parent_manifest"], parts["parent_archive"], r.ParentCodeID)
	if e != nil {
		return parts, nil, e
	}
	var parents []resolutionParentInput
	proofs := map[string]researchstore.Inspection{}
	bundle := map[string]string{}
	for _, q := range r.Parents {
		state, e := parentStore.Inspect(q.ID)
		if e != nil || state.State != "TESTED" || state.Start.Kind != "BASKET" || state.Start.CodeID != r.ParentCodeID || state.Terminal == nil || state.Terminal.ResultHash != q.ResultHash || state.Inputs == nil || state.LiveAuthorized || state.EconomicsValidated || state.RuntimeAttested {
			return parts, nil, fmt.Errorf("recorded parent BASKET proof mismatch")
		}
		proofs[q.Scenario] = state
		resultRaw, e := parentStore.Object(q.ResultHash)
		if e != nil {
			return parts, nil, e
		}
		var result backtest.BasketResult
		if json.Unmarshal(resultRaw, &result) != nil {
			return parts, nil, fmt.Errorf("parent result decode failed")
		}
		observations, e := parentStore.Object(state.Inputs.Objects["observations"])
		if e != nil {
			return parts, nil, e
		}
		if old, ok := parts["coarse_observations"]; ok && !bytes.Equal(old, observations) {
			return parts, nil, fmt.Errorf("parent scenarios have different observations")
		}
		parts["coarse_observations"] = observations
		params, e := parentStore.Object(state.Inputs.Objects["parameters"])
		if e != nil {
			return parts, nil, e
		}
		declaration, e := parentStore.Object(state.Inputs.Objects["declaration"])
		if e != nil {
			return parts, nil, e
		}
		signals, e := parentStore.Object(state.Inputs.Objects["signals"])
		if e != nil {
			return parts, nil, e
		}
		if v, ok := bundle["signals"]; ok && v != string(signals) {
			return parts, nil, fmt.Errorf("parent signal caches differ")
		}
		bundle["signals"] = string(signals)
		key := map[string]string{"base": "base", "double_cost": "cost", "delay_1_bar": "delay"}[q.Scenario]
		parts["parent_"+key] = resultRaw
		bundle[key+"_parameters"] = string(params)
		bundle[key+"_declaration"] = string(declaration)
		stocks, p, e := frozenBasketAttempt(map[string][]byte{"observations": observations, "parameters": params, "signals": []byte("null")})
		if e != nil {
			return parts, nil, e
		}
		terminal, _ := json.Marshal(state.Terminal)
		origin := backtest.BasketResolutionOrigin{Attempt: backtest.BasketAttempt{ID: q.ID, CodeID: r.ParentCodeID, TerminalHash: researchstore.Hash(terminal), State: "TESTED", Recorded: true}, ResultHash: q.ResultHash}
		parents = append(parents, resolutionParentInput{scenario: q.Scenario, origin: origin, result: &result, stocks: stocks, params: p})
	}
	parts["parent_proofs"], e = json.Marshal(proofs)
	if e != nil {
		return parts, nil, e
	}
	parts["parent_input_bundle"], e = json.Marshal(bundle)
	if e != nil {
		return parts, nil, e
	}
	for _, s := range r.Sources {
		v, e := researchstore.ReadFile(filepath.Join(root, "data", s.Ticker+".json.gz"), history.MaxCompressedBytes)
		if e != nil || researchstore.Hash(v) != s.SHA256 {
			return parts, nil, fmt.Errorf("minute source identity unavailable")
		}
		key := map[string]string{"SBER": "minute_sber", "GAZP": "minute_gazp", "LKOH": "minute_lkoh"}[s.Ticker]
		parts[key] = v
	}
	return parts, parents, nil
}
func resolutionMinuteInputs(r resolutionHistoryRequest, parts map[string][]byte, coarse []backtest.BasketStock) ([]backtest.BasketStock, []history.Audit, error) {
	var out []backtest.BasketStock
	var audits []history.Audit
	for _, cfg := range r.Sources {
		var source backtest.BasketStock
		for _, s := range coarse {
			if s.Ticker == cfg.Ticker {
				source = s
			}
		}
		if len(source.Candles) == 0 {
			return nil, audits, fmt.Errorf("parent instrument unavailable")
		}
		key := map[string]string{"SBER": "minute_sber", "GAZP": "minute_gazp", "LKOH": "minute_lkoh"}[cfg.Ticker]
		candles, a, e := history.LoadCompactGzip(bytes.NewReader(parts[key]), cfg)
		audits = append(audits, a)
		if e != nil {
			return nil, audits, e
		}
		from := source.Candles[0].Begin
		until := source.Candles[len(source.Candles)-1].Begin.Add(5 * time.Minute)
		fine := backtest.BasketStock{Ticker: source.Ticker, Lot: source.Lot, IntervalMinutes: 1, Metadata: source.Metadata}
		for _, c := range candles {
			if !c.Begin.Before(from) && c.Begin.Before(until) {
				fine.Candles = append(fine.Candles, c)
			}
		}
		out = append(out, fine)
	}
	return out, audits, nil
}

func TestBasketResolutionRecordedHistory(t *testing.T) {
	root := os.Getenv("BR1_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit isolated BR1 input required")
	}
	raw, e := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	r, e := parseResolutionHistoryRequest(raw)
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
		t.Fatal("BR1 session cannot automatically resume", e)
	}
	outer, e := store.Begin("EXECUTION_RESOLUTION")
	if e != nil {
		t.Fatal(e)
	}
	parts, parents, problem := resolutionGatherInputs(root, r, raw)
	if problem != nil {
		parts = map[string][]byte{"request": raw}
	}
	if e = outer.Capture(parts); e != nil {
		_, _ = outer.Finish("FAILED", nil, "input capture failed")
		t.Fatal(e)
	}
	var fine []backtest.BasketStock
	var audits []history.Audit
	var cases []resolutionCaseOutput
	if problem == nil {
		t.Log("BR1_PHASE=decode_captured_minutes")
		fine, audits, problem = resolutionMinuteInputs(r, parts, parents[0].stocks)
	}
	if problem == nil {
		for _, parent := range parents {
			for _, mode := range r.Modes {
				if len(cases) >= r.MaxCases {
					problem = fmt.Errorf("BR1 fixed case budget exhausted")
					break
				}
				attempt, e := store.Begin("EXECUTION_RESOLUTION")
				if e != nil {
					t.Fatal(e)
				}
				caseRaw, _ := json.Marshal(map[string]string{"parent": parent.origin.Attempt.ID, "scenario": parent.scenario, "mode": mode})
				inputs := map[string][]byte{}
				for k, v := range parts {
					inputs[k] = v
				}
				inputs["case"] = caseRaw
				if e = attempt.Capture(inputs); e != nil {
					_, _ = attempt.Finish("FAILED", nil, "case input capture failed")
					t.Fatal(e)
				}
				t.Logf("BR1_PHASE=%s/%s", parent.scenario, mode)
				report := backtest.CompareBasketEntryResolution(parent.origin, parent.result, parent.stocks, fine, parent.params, mode)
				status := "TESTED"
				if report.Error != "" {
					status = "REJECTED"
				}
				encoded, e := json.Marshal(report)
				if e != nil {
					t.Fatal(e)
				}
				h, e := attempt.Finish(status, encoded, report.Error)
				if e != nil {
					t.Fatal(e)
				}
				cases = append(cases, resolutionCaseOutput{Scenario: parent.scenario, Mode: mode, Report: report, Attempt: &backtest.BasketAttempt{ID: attempt.ID(), CodeID: r.CodeID, State: status, TerminalHash: h, Recorded: true}})
			}
		}
	}
	status, reason := "TESTED", ""
	if problem != nil {
		status, reason = "FAILED", problem.Error()
	}
	for _, c := range cases {
		if c.Report.Error != "" {
			status, reason = "REJECTED", "one or more calibration cases rejected"
		}
	}
	output := map[string]interface{}{"schema": "br1-recorded-calibration-v1", "code_id": r.CodeID, "request_hash": researchstore.Hash(raw), "state": status, "error": reason, "data_audits": audits, "cases": cases, "portfolio_return_available": false, "validated_oos": false, "live_authorized": false}
	encoded, e := json.Marshal(output)
	if e != nil {
		t.Fatal(e)
	}
	h, e := outer.Finish(status, encoded, reason)
	if e != nil {
		t.Fatal(e)
	}
	output["outer_attempt"] = &backtest.BasketAttempt{ID: outer.ID(), CodeID: r.CodeID, State: status, TerminalHash: h, Recorded: true}
	ids, e = store.List(20)
	if e != nil {
		t.Fatal(e)
	}
	states := map[string]researchstore.Inspection{}
	for _, id := range ids {
		s, e := store.Inspect(id)
		if e != nil {
			t.Fatal(e)
		}
		states[id] = s
	}
	output["inspections"] = states
	encoded, e = json.Marshal(output)
	if e != nil {
		t.Fatal(e)
	}
	t.Log("BR1_RESULT=" + string(encoded))
	if status != "TESTED" {
		t.Errorf("calibration %s: %s", status, reason)
	}
}
