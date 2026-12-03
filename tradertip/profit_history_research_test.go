package main

// Explicit historical execution recheck; no application/broker startup path.
import (
	"bytes"
	"compress/gzip"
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
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

type profitReplayParent struct{ Window, ID, ResultHash, TerminalHash string }
type profitReplayRequest struct {
	entryEconomicsRequest
	ParentCodeID string
	Parents      []profitReplayParent
}
type profitReplayEvidence struct {
	Baseline        researchstore.Inspection
	Cache           researchstore.Inspection
	CacheParameters json.RawMessage
}
type profitReplayInput struct {
	Result                           *backtest.BasketResult
	Signals                          *backtest.SignalCache
	ParametersHash, ObservationsHash string
}

func profitReplayPreset() profitReplayRequest {
	r := profitReplayRequest{entryEconomicsRequest: entryEconomicsPreset(), ParentCodeID: "e6ca167a52732d521476184d041789c7ac6745011a9abfd6568330b814214579"}
	r.Schema = "profit-policy-historical-recheck-v1"
	r.Arms, r.ReplayArms = []string{"baseline"}, []string{"baseline"}
	r.MaxPrimary, r.MaxReplay = 3, 3
	r.Parents = []profitReplayParent{
		{"W1", "7e93f4c8-94aa-4165-a5f4-23f533a00cd2", "d4c04adf12af13c351ac5a5f616d7cca92e489aa16965094bf7daf9abc1d7cb3", "1d8f3aede01d3a3991b6b9df69513b450a448588259018863da26e7c83d9efc7"},
		{"W2", "467930c1-ba2c-47af-8c86-2844b1d87b44", "c1908650c381377b988a6505a150f97658febef2d69892ff9c8e87de2bccf11d", "8e23dd4f8d5f8bc597b877059bfef5509a05dd5bd5610919fa1c98f6f153a9e5"},
		{"W3", "f974ff5d-fa96-4c49-b03f-de4c21ba1b0a", "d0c674a15d68e3652825e058be08c8ca75b97eeab34d42633a0aa9bd31377448", "d0263c1e39ffc382fc891a38cd1236bc883254468f4b247980637d18f806a8da"},
	}
	return r
}

func parseProfitReplayRequest(raw []byte) (profitReplayRequest, error) {
	var r profitReplayRequest
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return r, fmt.Errorf("invalid PR1 request")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, fmt.Errorf("invalid PR1 schema")
	}
	h, e := hex.DecodeString(r.CodeID)
	if e != nil || len(h) != 32 || hex.EncodeToString(h) != r.CodeID {
		return r, fmt.Errorf("explicit PR1 source ID required")
	}
	expected := profitReplayPreset()
	expected.CodeID = r.CodeID
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(expected)
	if !bytes.Equal(a, b) {
		return r, fmt.Errorf("PR1 differs from fixed parent/configuration/budget")
	}
	return r, nil
}

func profitReplayCompress(raw []byte) ([]byte, error) {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, e := w.Write(raw); e != nil {
		return nil, e
	}
	if e := w.Close(); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}

func profitReplayPartKey(window string) string {
	return map[string]string{"W1": "w_one", "W2": "w_two", "W3": "w_three"}[window]
}

func profitReplayGather(root string, r profitReplayRequest, request []byte) (map[string][]byte, map[string]profitReplayInput, error) {
	manifest, e := researchstore.ReadFile(filepath.Join(root, "parent-go-source.json"), sourcebundle.ManifestMaxBytes)
	if e != nil {
		return nil, nil, e
	}
	archive, e := researchstore.ReadFile(filepath.Join(root, "parent-go-source.tar.gz"), sourcebundle.ArchiveMaxBytes)
	if e != nil {
		return nil, nil, e
	}
	parent, e := researchstore.OpenExisting(filepath.Join(root, "parent-store"), manifest, archive, r.ParentCodeID)
	if e != nil {
		return nil, nil, e
	}
	parts := map[string][]byte{"request": request, "parent_manifest": manifest, "parent_archive": archive}
	for _, asset := range r.Assets {
		raw, e := researchstore.ReadFile(filepath.Join(root, "data", asset.Data.Ticker+".json.gz"), history.MaxCompressedBytes)
		if e != nil {
			return nil, nil, e
		}
		if researchstore.Hash(raw) != asset.Data.SHA256 {
			return nil, nil, fmt.Errorf("PR1 historical source changed")
		}
		parts["source_"+strings.ToLower(asset.Data.Ticker)] = raw
	}
	parents := map[string]profitReplayInput{}
	for _, q := range r.Parents {
		s, e := parent.Inspect(q.ID)
		if e != nil || s.State != "TESTED" || s.Start.Kind != "BASKET" || s.Start.Mode != "BACKTEST" || s.Start.CodeID != r.ParentCodeID || s.Terminal == nil || s.Inputs == nil {
			return nil, nil, fmt.Errorf("PR1 parent record rejected")
		}
		t, e := json.Marshal(s.Terminal)
		if e != nil || researchstore.Hash(t) != q.TerminalHash || s.Terminal.ResultHash != q.ResultHash || s.Start.SourceArchive != researchstore.Hash(archive) {
			return nil, nil, fmt.Errorf("PR1 parent receipt changed")
		}
		resultRaw, e := parent.Object(q.ResultHash)
		if e != nil {
			return nil, nil, e
		}
		signalsRaw, e := parent.Object(s.Inputs.Objects["signals"])
		if e != nil {
			return nil, nil, e
		}
		var result backtest.BasketResult
		var signals backtest.SignalCache
		if json.Unmarshal(resultRaw, &result) != nil || json.Unmarshal(signalsRaw, &signals) != nil || signals.Attempt == nil || signals.Binding == nil || signals.InputError != "" {
			return nil, nil, fmt.Errorf("PR1 parent result/signals rejected")
		}
		cache, e := parent.Inspect(signals.Attempt.ID)
		if e != nil || cache.State != "TESTED" || cache.Start.Kind != "SIGNAL_CACHE" || cache.Start.CodeID != r.ParentCodeID || cache.Inputs == nil || cache.Terminal == nil {
			return nil, nil, fmt.Errorf("PR1 parent cache proof rejected")
		}
		cacheTerminal, e := json.Marshal(cache.Terminal)
		if e != nil || researchstore.Hash(cacheTerminal) != signals.Attempt.TerminalHash {
			return nil, nil, fmt.Errorf("PR1 cache receipt mismatch")
		}
		detached := signals
		detached.Attempt = nil
		cacheRaw, e := json.Marshal(detached)
		if e != nil || researchstore.Hash(cacheRaw) != cache.Terminal.ResultHash {
			return nil, nil, fmt.Errorf("PR1 cached computation changed")
		}
		cacheParams, e := parent.Object(cache.Inputs.Objects["parameters"])
		if e != nil {
			return nil, nil, e
		}
		proof, e := json.Marshal(profitReplayEvidence{Baseline: s, Cache: cache, CacheParameters: cacheParams})
		if e != nil {
			return nil, nil, e
		}
		key := profitReplayPartKey(q.Window)
		parts["proof_"+key] = proof
		parts["parent_"+key], e = profitReplayCompress(resultRaw)
		if e != nil {
			return nil, nil, e
		}
		parts["signals_"+key], e = profitReplayCompress(signalsRaw)
		if e != nil {
			return nil, nil, e
		}
		parents[q.Window] = profitReplayInput{Result: &result, Signals: &signals, ParametersHash: s.Inputs.Objects["parameters"], ObservationsHash: s.Inputs.Objects["observations"]}
	}
	return parts, parents, nil
}

func TestProfitReplayFixedBudgetParentsAndRisk(t *testing.T) {
	r := profitReplayPreset()
	r.CodeID = fmt.Sprintf("%064x", 1)
	raw, _ := json.Marshal(r)
	if _, e := parseProfitReplayRequest(raw); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*profitReplayRequest){
		func(r *profitReplayRequest) { r.MaxPrimary++ }, func(r *profitReplayRequest) { r.MaxReplay++ },
		func(r *profitReplayRequest) { r.Parents[0].ResultHash = r.CodeID }, func(r *profitReplayRequest) { r.Parameters.ManageWinners = false },
		func(r *profitReplayRequest) { r.Parameters.Risk.MaxPosShare = .1 }, func(r *profitReplayRequest) { r.Arms = append(r.Arms, "best_future") },
	} {
		var c profitReplayRequest
		json.Unmarshal(raw, &c)
		mutate(&c)
		b, _ := json.Marshal(c)
		if _, e := parseProfitReplayRequest(b); e == nil {
			t.Fatal("changed preregistration accepted")
		}
	}
	if !reflect.DeepEqual(r.Parameters, entryEconomicsPreset().Parameters) || r.MaxPrimary != 3 || r.MaxReplay != 3 || len(r.Parents) != 3 {
		t.Fatal("baseline risk/configuration changed")
	}
}

func TestProfitReplayEmitRequest(t *testing.T) {
	if os.Getenv("PR1_EMIT_REQUEST") != "1" {
		t.Skip("explicit keyless request export required")
	}
	raw, e := json.Marshal(profitReplayPreset())
	if e != nil {
		t.Fatal(e)
	}
	t.Log("PR1_CONFIG=" + string(raw))
}

func TestProfitReplayCapturedParentNames(t *testing.T) {
	store, _ := basketRegistryStore(t)
	parts := map[string][]byte{"request": {}, "parent_manifest": {}, "parent_archive": {}, "source_sber": {}, "source_gazp": {}, "source_lkoh": {}}
	for _, window := range profitReplayPreset().Windows {
		key := profitReplayPartKey(window.ID)
		if key == "" {
			t.Fatal("missing parent part identity")
		}
		for _, prefix := range []string{"proof_", "parent_", "signals_"} {
			parts[prefix+key] = []byte(`{}`)
		}
	}
	a, e := store.Begin("EXECUTION_PORTFOLIO")
	if e != nil {
		t.Fatal(e)
	}
	if len(parts) != 15 {
		t.Fatal("capture manifest changed")
	}
	if e = a.Capture(parts); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Finish("TESTED", []byte(`{}`), ""); e != nil {
		t.Fatal(e)
	}
	i, e := store.Inspect(a.ID())
	if e != nil || i.State != "TESTED" || len(i.Inputs.Objects) != 15 {
		t.Fatal("parent capture not durable", e)
	}
}

func TestProfitReplayInputPreflight(t *testing.T) {
	root := os.Getenv("PR1_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit parent capture preflight required")
	}
	raw, e := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	r, e := parseProfitReplayRequest(raw)
	if e != nil {
		t.Fatal(e)
	}
	parts, parents, e := profitReplayGather(root, r, raw)
	if e != nil {
		t.Fatal(e)
	}
	sizes := map[string]int{}
	total := 0
	for k, b := range parts {
		sizes[k] = len(b)
		total += len(b)
	}
	if len(parts) > 16 || total > researchstore.ObjectMaxBytes {
		t.Fatal("PR1 parent capture over budget", len(parts), total)
	}
	// Exercise the same capture API used before portfolio computation, not just
	// its byte limit. Invalid part names must fail in preflight.
	store, _ := basketRegistryStore(t)
	attempt, e := store.Begin("EXECUTION_PORTFOLIO")
	if e != nil {
		t.Fatal(e)
	}
	if e = attempt.Capture(parts); e != nil {
		t.Fatal(e)
	}
	if _, e = attempt.Finish("TESTED", []byte(`{}`), ""); e != nil {
		t.Fatal(e)
	}
	report := map[string]interface{}{"status": "PASS", "capture_verified": true, "parts": sizes, "total_bytes": total, "limit_bytes": researchstore.ObjectMaxBytes, "parents": len(parents), "historical_financial_runs": 0, "live_authorized": false}
	b, e := json.Marshal(report)
	if e != nil {
		t.Fatal(e)
	}
	f, e := os.OpenFile(filepath.Join(root, "parent-preflight.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.Write(b)
	closeError := f.Close()
	if e != nil || closeError != nil {
		t.Fatal(e, closeError)
	}
	t.Log("PR1_PREFLIGHT=" + string(b))
}

func TestProfitReplayRecordedHistory(t *testing.T) {
	root := os.Getenv("PR1_RESEARCH_ROOT")
	if root == "" {
		t.Skip("explicit keyless PR1 history required")
	}
	raw, e := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	r, e := parseProfitReplayRequest(raw)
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
		t.Fatal("PR1 session cannot be resumed", e)
	}
	outer, e := store.Begin("EXECUTION_PORTFOLIO")
	if e != nil {
		t.Fatal(e)
	}
	parts, parents, gatherError := profitReplayGather(root, r, raw)
	if gatherError != nil {
		parts = map[string][]byte{"request": raw}
	}
	if e = outer.Capture(parts); e != nil {
		t.Fatal(e)
	}
	stocks, audits, declaration, problem := stockHistoryLoad(root, &stockHistoryRequest{Assets: r.Assets})
	if gatherError != nil {
		problem = gatherError
	}
	if problem == nil {
		stocks, problem = entryEconomicsLots(stocks, r.Assets)
	}
	var fine []backtest.BasketStock
	var fineAudits []history.Audit
	if problem == nil {
		for _, asset := range r.Assets {
			cfg := asset.Data
			cfg.TargetMinutes = 1
			cs, audit, err := history.LoadCompactGzip(bytes.NewReader(parts["source_"+strings.ToLower(cfg.Ticker)]), cfg)
			fineAudits = append(fineAudits, audit)
			if err != nil {
				problem = err
				break
			}
			fine = append(fine, backtest.BasketStock{Ticker: cfg.Ticker, Candles: cs, IntervalMinutes: 1})
		}
	}
	var d basketResearchDeclaration
	if problem == nil {
		problem = json.Unmarshal(declaration, &d)
	}
	if problem == nil {
		d.Liquidity.ParticipationWindowMinutes, d.Liquidity.ExecutionIntervalMinutes, d.Liquidity.EntryTTLMinutes = 5, 1, 5
		d.Liquidity.CompactParticipationAudit = true
		declaration, problem = json.Marshal(d)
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
	if os.Getenv("PR1_REPLAY") == "1" {
		arms, budget = r.ReplayArms, r.MaxReplay
	}
	if problem == nil {
		for _, w := range r.Windows {
			window, err := entryEconomicsSlice(stocks, fine, w)
			if err != nil {
				problem = err
				break
			}
			base := entryEconomicsClock(r.Parameters, d.Liquidity)
			cache := precomputeDeclaredBasketSignals(store, declaration, strategy.NewSet(strategy.SetConfig{}), window, base)
			if cache == nil || cache.InputError != "" || cache.Attempt == nil || !cache.Attempt.Recorded {
				problem = fmt.Errorf("PR1 cache rejected")
				break
			}
			parent := parents[w.ID]
			if parent.Signals == nil || !reflect.DeepEqual(cache.ByTk, parent.Signals.ByTk) || cache.Binding == nil || !reflect.DeepEqual(cache.Binding, parent.Signals.Binding) {
				problem = fmt.Errorf("PR1 signal/data values differ from fixed parent")
				break
			}
			base.Signals = cache
			for _, arm := range arms {
				if len(cells) >= budget {
					problem = fmt.Errorf("PR1 budget exhausted")
					break
				}
				p, err := entryEconomicsParams(base, arm)
				if err != nil {
					problem = err
					break
				}
				t.Log("PR1_PHASE=portfolio/" + w.ID + "/" + arm)
				result := runBasketRecordedExperiment(store, declaration, strategy.NewSet(strategy.SetConfig{}), window, p)
				row := cell{Window: w.ID, Arm: arm, From: w.From, Until: w.Until, Receipt: result.Attempt, Capital: result.Full.Capital, Net: result.Full.Capital - p.Initial, MaxDrawdown: result.Full.MaxDrawdown, Trades: len(result.Trades)}
				if result.Attempt != nil {
					inspection, err := store.Inspect(result.Attempt.ID)
					if err != nil {
						problem = err
					} else {
						row.ResultHash = inspection.Terminal.ResultHash
						if inspection.Inputs.Objects["parameters"] != parent.ParametersHash || inspection.Inputs.Objects["observations"] != parent.ObservationsHash {
							problem = fmt.Errorf("PR1 captured parameters/observations differ from parent")
						}
					}
				}
				cells = append(cells, row)
				if result.Full.InputError != "" || result.Attempt == nil || !result.Attempt.Recorded || result.Attempt.State != "TESTED" {
					problem = fmt.Errorf("PR1 portfolio rejected: %s", result.Full.InputError)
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
	output := map[string]interface{}{"schema": "profit-policy-history-result-v1", "scope": "previously_viewed_development_diagnostic", "code_id": r.CodeID,
		"request_hash": researchstore.Hash(raw), "state": status, "error": reason, "cells": cells, "data_audits": audits, "fine_audits": fineAudits, "replay": os.Getenv("PR1_REPLAY") == "1", "validated_oos": false, "live_authorized": false}
	b, e := json.Marshal(output)
	if e != nil {
		t.Fatal(e)
	}
	terminal, e := outer.Finish(status, b, reason)
	if e != nil {
		t.Fatal(e)
	}
	output["outer_attempt"] = &backtest.BasketAttempt{ID: outer.ID(), CodeID: r.CodeID, State: status, TerminalHash: terminal, Recorded: true}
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
	output["inspections"] = states
	b, e = json.Marshal(output)
	if e != nil {
		t.Fatal(e)
	}
	t.Log("PR1_RESULT=" + string(b))
	if problem != nil {
		t.Error(problem)
	}
}
