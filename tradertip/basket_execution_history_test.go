package main

// Explicit offline execution research; ordinary tests do not load history.
import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/history"
	"tradertip/internal/researchstore"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

type executionHistoryRequest struct {
	Schema, Mode, CodeID, ParentCodeID string
	Sources                            []history.Config
	Parents                            []resolutionParentRequest
	Models                             []string
	MaxCases, MaxReplays               int
}

func executionHistoryPreset() executionHistoryRequest {
	parent := resolutionHistoryPreset()
	return executionHistoryRequest{Schema: "ep1-recorded-execution-portfolio-v1", Mode: "BACKTEST", ParentCodeID: parent.ParentCodeID,
		Sources: parent.Sources, Parents: parent.Parents, Models: []string{"coarse_5m", "minute_ttl_5m"}, MaxCases: 6, MaxReplays: 1}
}

func parseExecutionHistoryRequest(raw []byte) (executionHistoryRequest, error) {
	var r executionHistoryRequest
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return r, fmt.Errorf("invalid fixed execution request")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, fmt.Errorf("execution request schema mismatch")
	}
	h, err := hex.DecodeString(r.CodeID)
	if err != nil || len(h) != 32 || hex.EncodeToString(h) != r.CodeID {
		return r, fmt.Errorf("explicit execution source ID required")
	}
	expected := executionHistoryPreset()
	expected.CodeID = r.CodeID
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(expected)
	if !bytes.Equal(a, b) {
		return r, fmt.Errorf("request differs from preregistered EP1 matrix")
	}
	return r, nil
}

func executionHistoryInputs(parent resolutionParentInput, model string, fine []backtest.BasketStock, parts map[string][]byte) ([]backtest.BasketStock, backtest.BasketParams, []byte, error) {
	stocks := append([]backtest.BasketStock(nil), parent.stocks...)
	p := parent.params
	p.Signals, p.ResearchProfile = nil, nil
	liquidity := *p.Liquidity
	p.Liquidity = &liquidity
	var bundle map[string]string
	if err := json.Unmarshal(parts["parent_input_bundle"], &bundle); err != nil {
		return nil, p, nil, err
	}
	key := map[string]string{"base": "base", "double_cost": "cost", "delay_1_bar": "delay"}[parent.scenario]
	var declaration basketResearchDeclaration
	if err := json.Unmarshal([]byte(bundle[key+"_declaration"]), &declaration); err != nil {
		return nil, p, nil, err
	}
	if model == "minute_ttl_5m" {
		liquidity.ParticipationWindowMinutes, liquidity.ExecutionIntervalMinutes, liquidity.EntryTTLMinutes = 5, 1, 5
		liquidity.CompactParticipationAudit = true
		byTicker := map[string]backtest.BasketStock{}
		for _, s := range fine {
			byTicker[s.Ticker] = s
		}
		for i := range stocks {
			physical, ok := byTicker[stocks[i].Ticker]
			if !ok || physical.Lot != stocks[i].Lot {
				return nil, p, nil, fmt.Errorf("physical instrument missing or inconsistent")
			}
			stocks[i].ExecutionCandles = physical.Candles
		}
	} else if model != "coarse_5m" {
		return nil, p, nil, fmt.Errorf("unsupported execution model")
	}
	declaration.Liquidity = &liquidity
	raw, err := json.Marshal(declaration)
	return stocks, p, raw, err
}

// Identity-free economic fields; source/cache receipts remain independently
// checked by the durable store. This comparison never changes a parameter.
func executionHistoryEconomics(r *backtest.BasketResult) []byte {
	raw, _ := json.Marshal(map[string]interface{}{"cash": r.Cash, "equity": r.Full.Capital,
		"trades": r.Trades, "positions": r.Positions, "accounting": r.Accounting,
		"entries": r.EntryEvents, "exits": r.ExitEvents, "entry_audit": r.EntryExecution,
		"exit_audit": r.ExitExecution, "liquidity": r.LiquidityExecution, "clock": r.Clock})
	return raw
}

func executionHistoryEconomicsMatch(a, b *backtest.BasketResult) bool {
	// Amounts at portfolio scale remain float64 in the legacy engine. Admit
	// numerical summation noise only in aggregate balance/reconciliation;
	// every price, share quantity, decision and execution stays exact.
	for _, pair := range [][2]float64{{a.Cash, b.Cash}, {a.Full.Capital, b.Full.Capital}, {a.Accounting.EquityChange, b.Accounting.EquityChange}, {a.Accounting.ReconciliationResidual, b.Accounting.ReconciliationResidual}} {
		if math.IsNaN(pair[0]) || math.IsNaN(pair[1]) || math.IsInf(pair[0], 0) || math.IsInf(pair[1], 0) || math.Abs(pair[0]-pair[1]) > .000001 {
			return false
		}
	}
	copy := *b
	copy.Cash, copy.Full = a.Cash, b.Full
	copy.Full.Capital = a.Full.Capital
	copy.Accounting = b.Accounting
	copy.Accounting.EquityChange = a.Accounting.EquityChange
	copy.Accounting.ReconciliationResidual = a.Accounting.ReconciliationResidual
	left, right := executionHistoryEconomics(a), executionHistoryEconomics(&copy)
	return len(left) > 0 && len(right) > 0 && bytes.Equal(left, right)
}

func TestExecutionHistoryComparatorAllowsOnlyAggregateNumericalNoise(t *testing.T) {
	a := &backtest.BasketResult{Cash: 1000000, EntryEvents: []backtest.BasketEntryEvent{{Shares: 10, Price: 100}}}
	clone := func() *backtest.BasketResult {
		raw, _ := json.Marshal(a)
		var b backtest.BasketResult
		json.Unmarshal(raw, &b)
		return &b
	}
	b := clone()
	b.Cash += .0000000003
	if !executionHistoryEconomicsMatch(a, b) {
		t.Fatal("sub-nanorouble balance noise rejected")
	}
	for _, mutate := range []func(*backtest.BasketResult){
		func(b *backtest.BasketResult) { b.Cash += .000002 },
		func(b *backtest.BasketResult) { b.EntryEvents[0].Shares++ },
		func(b *backtest.BasketResult) { b.EntryEvents[0].Price += .000000001 },
		func(b *backtest.BasketResult) { b.Cash = math.NaN() },
	} {
		b := clone()
		mutate(b)
		if executionHistoryEconomicsMatch(a, b) {
			t.Fatal("material balance or any execution change hidden")
		}
	}
}

func TestExecutionHistoryFixedRequestRejectsChangedBudgetAndData(t *testing.T) {
	r := executionHistoryPreset()
	r.CodeID = fmt.Sprintf("%064x", 1)
	raw, _ := json.Marshal(r)
	if _, err := parseExecutionHistoryRequest(raw); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*executionHistoryRequest){
		func(r *executionHistoryRequest) { r.MaxCases++ },
		func(r *executionHistoryRequest) { r.MaxReplays++ },
		func(r *executionHistoryRequest) { r.Models = []string{"best_future_low"} },
		func(r *executionHistoryRequest) { r.Sources[0].TargetMinutes = 5 },
		func(r *executionHistoryRequest) { r.Parents[0].ResultHash = r.CodeID },
	} {
		var next executionHistoryRequest
		json.Unmarshal(raw, &next)
		change(&next)
		altered, _ := json.Marshal(next)
		if _, err := parseExecutionHistoryRequest(altered); err == nil {
			t.Fatal("changed matrix accepted")
		}
	}
}

func TestExecutionHistoryModelKeepsRiskAndDoesNotMutateParent(t *testing.T) {
	raw, stocks, p := clockResearchFixture(t)
	physical := []backtest.BasketStock{{Ticker: stocks[0].Ticker, Lot: stocks[0].Lot, IntervalMinutes: 1, Candles: stocks[0].ExecutionCandles}}
	stocks[0].ExecutionCandles = nil
	p.Liquidity.ParticipationWindowMinutes, p.Liquidity.ExecutionIntervalMinutes, p.Liquidity.EntryTTLMinutes = 0, 0, 0
	parent := resolutionParentInput{scenario: "base", stocks: stocks, params: p}
	bundle, _ := json.Marshal(map[string]string{"base_declaration": string(raw)})
	parts := map[string][]byte{"parent_input_bundle": bundle}
	fine, cfg, _, err := executionHistoryInputs(parent, "minute_ttl_5m", physical, parts)
	if err != nil || len(fine[0].ExecutionCandles) != 15 || cfg.Liquidity.ExecutionIntervalMinutes != 1 || cfg.Liquidity.EntryTTLMinutes != 5 || !cfg.Liquidity.CompactParticipationAudit || !reflect.DeepEqual(cfg.Risk, p.Risk) || cfg.Cost != p.Cost || cfg.Initial != p.Initial || cfg.MaxEntriesPerTickerDay != p.MaxEntriesPerTickerDay {
		t.Fatal("execution change weakened risk or altered cost", err)
	}
	if p.Liquidity.ExecutionIntervalMinutes != 0 || len(stocks[0].ExecutionCandles) != 0 {
		t.Fatal("parent observations/configuration mutated")
	}
	if _, _, _, err := executionHistoryInputs(parent, "future_best", physical, parts); err == nil {
		t.Fatal("unknown execution model admitted")
	}
}

func TestExecutionHistoryEmitRequest(t *testing.T) {
	if os.Getenv("EP1_EMIT_REQUEST") != "1" {
		t.Skip("explicit offline request export required")
	}
	raw, err := json.Marshal(executionHistoryPreset())
	if err != nil {
		t.Fatal(err)
	}
	t.Log("EP1_CONFIG=" + string(raw))
}

func TestExecutionHistoryRecordedPortfolio(t *testing.T) {
	root := os.Getenv("EP1_RESEARCH_ROOT")
	if root == "" {
		t.Skip("explicit isolated historical portfolio research required")
	}
	raw, err := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseExecutionHistoryRequest(raw)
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
	if err != nil || len(ids) != 0 {
		t.Fatal("EP1 registry cannot be automatically resumed", err)
	}
	outer, err := store.Begin("EXECUTION_PORTFOLIO")
	if err != nil {
		t.Fatal(err)
	}
	parentRequest := resolutionHistoryPreset()
	parentRequest.CodeID = r.CodeID
	parts, parents, problem := resolutionGatherInputs(root, parentRequest, raw)
	if problem != nil {
		parts = map[string][]byte{"request": raw}
	}
	if err := outer.Capture(parts); err != nil {
		_, _ = outer.Finish("FAILED", nil, "execution input capture failed")
		t.Fatal(err)
	}
	var fine []backtest.BasketStock
	var audits []history.Audit
	if problem == nil {
		t.Log("EP1_PHASE=load_captured_minutes")
		fine, audits, problem = resolutionMinuteInputs(parentRequest, parts, parents[0].stocks)
	}
	type cell struct {
		Scenario, Model      string
		Result               *backtest.BasketResult
		ParentEconomicsMatch *bool `json:",omitempty"`
	}
	var cells []cell
	cacheRefs := map[string]*backtest.BasketAttempt{}
	if problem == nil {
		var bundle map[string]string
		var sealed *backtest.SignalCache
		if err := json.Unmarshal(parts["parent_input_bundle"], &bundle); err != nil {
			problem = err
		} else if err := json.Unmarshal([]byte(bundle["signals"]), &sealed); err != nil || sealed == nil || sealed.Binding == nil {
			problem = fmt.Errorf("sealed parent signals unavailable")
		} else {
			for _, model := range r.Models {
				stocks, p, declaration, err := executionHistoryInputs(parents[0], model, fine, parts)
				if err != nil {
					problem = err
					break
				}
				t.Log("EP1_PHASE=recorded_signals/" + model)
				cache := precomputeDeclaredBasketSignals(store, declaration, strategy.NewSet(strategy.SetConfig{}), stocks, p)
				if cache.InputError != "" || cache.Binding == nil || cache.Attempt == nil || !cache.Attempt.Recorded || cache.Attempt.State != "TESTED" || cache.Binding.ValuesID != sealed.Binding.ValuesID || cache.Binding.DefinitionID != sealed.Binding.DefinitionID || !reflect.DeepEqual(cache.ByTk, sealed.ByTk) {
					problem = fmt.Errorf("recorded signal values differ from the sealed parent: %s", cache.InputError)
					break
				}
				cacheRefs[model] = cache.Attempt
				for _, parent := range parents {
					if os.Getenv("EP1_SKIP_REPLAY_CONTROL") == "1" && model == "coarse_5m" && parent.scenario == "base" {
						continue // fixed five-cell replay; first control is preserved separately
					}
					if len(cells) >= r.MaxCases {
						problem = fmt.Errorf("fixed EP1 cell budget exhausted")
						break
					}
					stocks, p, declaration, err = executionHistoryInputs(parent, model, fine, parts)
					if err != nil {
						problem = err
						break
					}
					p.Signals = cache
					t.Log("EP1_PHASE=portfolio/" + model + "/" + parent.scenario)
					result := runBasketRecordedExperiment(store, declaration, strategy.NewSet(strategy.SetConfig{}), stocks, p)
					row := cell{Scenario: parent.scenario, Model: model, Result: result}
					if model == "coarse_5m" {
						match := executionHistoryEconomicsMatch(result, parent.result)
						row.ParentEconomicsMatch = &match
						if !match {
							problem = fmt.Errorf("coarse economic outputs differ from sealed SH1")
						}
					}
					cells = append(cells, row)
					if result.Full.InputError != "" || result.Attempt == nil || result.Attempt.State != "TESTED" || !result.Attempt.Recorded {
						problem = fmt.Errorf("recorded portfolio result rejected: %s", result.Full.InputError)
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
	}
	status, reason := "TESTED", ""
	if problem != nil {
		status, reason = "REJECTED", problem.Error()
	}
	output := map[string]interface{}{"schema": "ep1-execution-portfolio-result-v1", "scope": "previously_viewed_history_execution_diagnostic",
		"code_id": r.CodeID, "request_hash": researchstore.Hash(raw), "state": status, "error": reason,
		"data_audits": audits, "cache_receipts": cacheRefs, "cells": cells, "skip_replay_control": os.Getenv("EP1_SKIP_REPLAY_CONTROL") == "1", "validated_oos": false, "live_authorized": false}
	encoded, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	terminal, err := outer.Finish(status, encoded, reason)
	if err != nil {
		t.Fatal(err)
	}
	output["outer_attempt"] = &backtest.BasketAttempt{ID: outer.ID(), CodeID: r.CodeID, State: status, TerminalHash: terminal, Recorded: true}
	ids, err = store.List(20)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]researchstore.Inspection{}
	for _, id := range ids {
		state, err := store.Inspect(id)
		if err != nil {
			t.Fatal(err)
		}
		states[id] = state
	}
	output["inspections"] = states
	encoded, err = json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("EP1_RESULT=" + string(encoded))
	if status != "TESTED" {
		t.Errorf("EP1 %s: %s", status, reason)
	}
}

func TestExecutionHistoryPreflight(t *testing.T) {
	root := os.Getenv("EP1_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit keyless historical preflight required")
	}
	r := resolutionHistoryPreset()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	parts, parents, err := resolutionGatherInputs(root, r, raw)
	if err != nil {
		t.Fatal(err)
	}
	fine, audits, err := resolutionMinuteInputs(r, parts, parents[0].stocks)
	if err != nil {
		t.Fatal(err)
	}
	lots := map[string]int{}
	for _, s := range fine {
		lots[s.Ticker] = s.Lot
	}
	budget, err := backtest.NewBasketParticipationBudget(backtest.BasketParticipationConfig{
		SourceMinutes: 1, WindowMinutes: 5, Participation: .001, Availability: .5, Lots: lots, Journal: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range fine {
		for _, c := range s.Candles {
			if _, err := budget.Observe(s.Ticker, c.Begin, c.Volume, c.Begin.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
	}
	encoded, err := json.Marshal(budget.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	detailedBytes, detailedHash := len(encoded), researchstore.Hash(encoded)
	budget, err = backtest.NewBasketParticipationBudget(backtest.BasketParticipationConfig{
		SourceMinutes: 1, WindowMinutes: 5, Participation: .001, Availability: .5, Lots: lots, Journal: true, CompactJournal: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range fine {
		for _, c := range s.Candles {
			if _, err := budget.Observe(s.Ticker, c.Begin, c.Volume, c.Begin.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
	}
	encoded, err = json.Marshal(budget.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	packedBytes, packedHash := len(encoded), researchstore.Hash(encoded)
	total := 0
	sizes := map[string]int{}
	for k, v := range parts {
		sizes[k] = len(v)
		total += len(v)
	}
	var parentBundle map[string]string
	if err := json.Unmarshal(parts["parent_input_bundle"], &parentBundle); err != nil {
		t.Fatal(err)
	}
	fineByTicker := map[string]backtest.BasketStock{}
	for _, s := range fine {
		fineByTicker[s.Ticker] = s
	}
	captureBounds := map[string]int{}
	for _, model := range []string{"coarse_5m", "minute_ttl_5m"} {
		stocks := append([]backtest.BasketStock(nil), parents[0].stocks...)
		p := parents[0].params
		liquidity := *p.Liquidity
		p.Liquidity, p.Signals = &liquidity, nil
		var declaration basketResearchDeclaration
		if err := json.Unmarshal([]byte(parentBundle["base_declaration"]), &declaration); err != nil {
			t.Fatal(err)
		}
		if model == "minute_ttl_5m" {
			liquidity.ParticipationWindowMinutes, liquidity.ExecutionIntervalMinutes, liquidity.EntryTTLMinutes = 5, 1, 5
			liquidity.CompactParticipationAudit = true
			for i := range stocks {
				stocks[i].ExecutionCandles = fineByTicker[stocks[i].Ticker].Candles
			}
		}
		declaration.Liquidity = &liquidity
		if audit := backtest.ValidateBasketInputs(stocks, p); audit.FatalCount != 0 {
			t.Fatal(audit.RejectionReason())
		}
		declared, err := json.Marshal(declaration)
		if err != nil {
			t.Fatal(err)
		}
		// Size only: this old cache is not executed or rebound. The actual
		// experiment must compute its own recorded cache and prove equal values.
		if err := json.Unmarshal([]byte(parentBundle["signals"]), &p.Signals); err != nil {
			t.Fatal(err)
		}
		captured, err := basketAttemptParts(declared, strategy.NewSet(strategy.SetConfig{}), stocks, p)
		if err != nil {
			t.Fatal(err)
		}
		count := 2048 // reserve for changed receipt IDs and parameter spelling
		for _, v := range captured {
			count += len(v)
		}
		captureBounds[model] = count
		if count > researchstore.ObjectMaxBytes {
			t.Fatal("declared portfolio input would exceed the unchanged store budget")
		}
	}
	output := map[string]interface{}{"state": "MEASURED", "scope": "input_and_journal_size_no_trading_simulation",
		"parent_parts_bytes": total, "part_sizes": sizes, "detailed_volume_audit_bytes": detailedBytes,
		"detailed_volume_audit_sha256": detailedHash, "packed_volume_audit_bytes": packedBytes, "packed_volume_audit_sha256": packedHash,
		"portfolio_capture_upper_bound_bytes": captureBounds, "object_limit_bytes": researchstore.ObjectMaxBytes,
		"observations": budget.Snapshot().ObservedWindows, "data_audits": audits,
		"new_financial_configurations": 0, "new_portfolio_runs": 0, "live_authorized": false}
	encoded, err = json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "preflight.json"), encoded, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("EP1_PREFLIGHT=" + string(encoded))
}
