package main

// Opt-in historical research only. Ordinary tests never open market snapshots.
import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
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

type entryEconomicsWindow struct {
	ID          string
	From, Until time.Time
}
type entryEconomicsRequest struct {
	Schema, Mode, CodeID  string
	Parameters            backtest.BasketParams
	Assets                []stockHistoryAsset
	Windows               []entryEconomicsWindow
	Arms, ReplayArms      []string
	MaxPrimary, MaxReplay int
}

func entryEconomicsPreset() entryEconomicsRequest {
	base := stockHistoryPreset()
	r := entryEconomicsRequest{Schema: "entry-economics-development-v1", Mode: "BACKTEST", Parameters: base.Parameters,
		Assets: base.Assets, Arms: []string{"baseline", "cost_gate", "horizon_target", "cost_gate_and_target", "thin_50_control", "NO_TRADE"},
		ReplayArms: []string{"baseline", "cost_gate_and_target"}, MaxPrimary: 18, MaxReplay: 6}
	date := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, optMSK) }
	r.Windows = []entryEconomicsWindow{{"W1", date(2022, 1, 1), date(2022, 7, 1)}, {"W2", date(2022, 7, 1), date(2023, 1, 1)}, {"W3", date(2023, 1, 1), date(2023, 8, 8)}}
	for i := range r.Assets {
		r.Assets[i].Data.From, r.Assets[i].Data.Until = date(2021, 12, 1), date(2023, 8, 8)
	}
	return r
}

func parseEntryEconomicsRequest(raw []byte) (entryEconomicsRequest, error) {
	var r entryEconomicsRequest
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return r, fmt.Errorf("invalid EQ1 request")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, fmt.Errorf("invalid EQ1 schema")
	}
	h, e := hex.DecodeString(r.CodeID)
	if e != nil || len(h) != 32 || hex.EncodeToString(h) != r.CodeID {
		return r, fmt.Errorf("explicit EQ1 source ID required")
	}
	expected := entryEconomicsPreset()
	expected.CodeID = r.CodeID
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(expected)
	if !bytes.Equal(a, b) {
		return r, fmt.Errorf("EQ1 differs from preregistered matrix")
	}
	return r, nil
}

func entryEconomicsParams(base backtest.BasketParams, arm string) (backtest.BasketParams, error) {
	p := base
	p.EntryQuality = nil
	switch arm {
	case "baseline":
	case "cost_gate", "cost_gate_and_target":
		p.EntryQuality = &backtest.BasketQualityConfig{Rule: "cost_coverage", LookbackBars: 24, HorizonBars: 12, MinCoverage: 2}
	case "horizon_target":
	case "thin_50_control":
		p.EntryQuality = &backtest.BasketQualityConfig{Rule: "thin_control", KeepPermille: 500, Seed: 20261104}
	case "NO_TRADE":
		p.EntryQuality = &backtest.BasketQualityConfig{Rule: "no_trade"}
	default:
		return p, fmt.Errorf("unknown EQ1 arm")
	}
	if arm == "horizon_target" || arm == "cost_gate_and_target" {
		p.ATRTakeK = math.Sqrt(12)
	}
	return p, nil
}

func entryEconomicsClock(p backtest.BasketParams, liquidity *backtest.BasketLiquidity) backtest.BasketParams {
	copy := *liquidity
	p.Liquidity = &copy
	return p
}

func entryEconomicsLots(stocks []backtest.BasketStock, assets []stockHistoryAsset) ([]backtest.BasketStock, error) {
	lots := map[string]int{}
	for _, a := range assets {
		if a.Data.Ticker == "" || a.Lot <= 0 || lots[a.Data.Ticker] != 0 {
			return nil, fmt.Errorf("explicit unique EQ1 asset lots required")
		}
		lots[a.Data.Ticker] = a.Lot
	}
	out := append([]backtest.BasketStock(nil), stocks...)
	for j, s := range out {
		lot := lots[s.Ticker]
		if lot <= 0 || s.Lot != 0 && s.Lot != lot {
			return nil, fmt.Errorf("missing or conflicting EQ1 declared lot")
		}
		out[j].Lot = lot
	}
	return out, nil
}

func TestEntryEconomicsUsesExplicitAssetLots(t *testing.T) {
	stocks := []backtest.BasketStock{{Ticker: "A"}}
	assets := []stockHistoryAsset{{Data: history.Config{Ticker: "A"}, Lot: 10}}
	got, err := entryEconomicsLots(stocks, assets)
	if err != nil || got[0].Lot != 10 || stocks[0].Lot != 0 {
		t.Fatal("declared lot lost or caller mutated", got, err)
	}
	if _, err := entryEconomicsLots(stocks, nil); err == nil {
		t.Fatal("unknown lot guessed")
	}
	stocks[0].Lot = 1
	if _, err := entryEconomicsLots(stocks, assets); err == nil {
		t.Fatal("conflicting lot silently replaced")
	}
}

func TestEntryEconomicsClockIsDeclaredBeforeSignalComputation(t *testing.T) {
	_, stocks, physical := clockResearchFixture(t)
	p := entryEconomicsClock(entryEconomicsPreset().Parameters, physical.Liquidity)
	cache := backtest.PrecomputeSignals(strategy.NewSet(strategy.SetConfig{}), stocks, p)
	if cache == nil || cache.InputError != "" || p.Liquidity == physical.Liquidity {
		t.Fatal("physical history lost its declared clock or reused caller configuration", cache)
	}
}

func entryEconomicsSlice(stocks, fine []backtest.BasketStock, w entryEconomicsWindow) ([]backtest.BasketStock, error) {
	byTicker := map[string]backtest.BasketStock{}
	for _, s := range fine {
		byTicker[s.Ticker] = s
	}
	var out []backtest.BasketStock
	for _, original := range stocks {
		s := original
		first := sort.Search(len(s.Candles), func(i int) bool { return !s.Candles[i].Begin.Before(w.From) })
		end := sort.Search(len(s.Candles), func(i int) bool { return !s.Candles[i].Begin.Before(w.Until) })
		begin := first - 400
		if begin < 0 {
			begin = 0
		}
		if first >= end {
			return nil, fmt.Errorf("empty EQ1 window")
		}
		s.Candles = s.Candles[begin:end:end]
		// No entry signal is permitted on the final warmup candle.
		s.WarmupBars = first - begin + 1
		physical, ok := byTicker[s.Ticker]
		if !ok {
			return nil, fmt.Errorf("missing physical tape")
		}
		lo := sort.Search(len(physical.Candles), func(i int) bool { return !physical.Candles[i].Begin.Before(s.Candles[0].Begin) })
		hi := sort.Search(len(physical.Candles), func(i int) bool { return !physical.Candles[i].Begin.Before(w.Until) })
		s.ExecutionCandles = physical.Candles[lo:hi:hi]
		out = append(out, s)
	}
	return out, nil
}

func TestEntryEconomicsRequestAndRiskInvariants(t *testing.T) {
	r := entryEconomicsPreset()
	r.CodeID = fmt.Sprintf("%064x", 1)
	raw, _ := json.Marshal(r)
	if _, e := parseEntryEconomicsRequest(raw); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*entryEconomicsRequest){
		func(r *entryEconomicsRequest) { r.MaxPrimary++ },
		func(r *entryEconomicsRequest) { r.Parameters.Risk.MaxPosShare = .1 },
		func(r *entryEconomicsRequest) { r.Windows[2].Until = r.Windows[2].Until.AddDate(0, 0, 1) },
		func(r *entryEconomicsRequest) { r.Arms = append(r.Arms, "best_future") },
	} {
		var c entryEconomicsRequest
		json.Unmarshal(raw, &c)
		mutate(&c)
		b, _ := json.Marshal(c)
		if _, e := parseEntryEconomicsRequest(b); e == nil {
			t.Fatal("changed protocol accepted")
		}
	}
	for _, arm := range r.Arms {
		p, e := entryEconomicsParams(r.Parameters, arm)
		if e != nil || !reflect.DeepEqual(p.Risk, r.Parameters.Risk) || p.MinStopPct != r.Parameters.MinStopPct || p.MinExitProfit != r.Parameters.MinExitProfit || p.MaxHoldBars != 12 || p.MaxEntriesPerTickerDay != 2 || p.Cost != r.Parameters.Cost {
			t.Fatal("candidate weakened risk/changed undeclared conditions", arm, e)
		}
		p.EntryQuality = nil
		p.ATRTakeK = r.Parameters.ATRTakeK
		if !reflect.DeepEqual(p, r.Parameters) {
			t.Fatal("candidate changed more than its declared fields", arm)
		}
	}
}

func TestEntryEconomicsWindowExcludesForwardAndWarmupSignals(t *testing.T) {
	r := entryEconomicsPreset()
	if r.Windows[2].Until.After(time.Date(2023, 8, 8, 0, 0, 0, 0, optMSK)) || r.MaxPrimary != len(r.Windows)*len(r.Arms) || r.MaxReplay != len(r.Windows)*len(r.ReplayArms) {
		t.Fatal("history or budget expanded")
	}
	for i, w := range r.Windows {
		if i > 0 && !r.Windows[i-1].Until.Equal(w.From) {
			t.Fatal("windows overlap or gap")
		}
	}
	_, stocks, _ := clockResearchFixture(t)
	w := entryEconomicsWindow{ID: "hand", From: stocks[0].Candles[1].Begin, Until: stocks[0].Candles[2].Begin.Add(5 * time.Minute)}
	fine := []backtest.BasketStock{{Ticker: stocks[0].Ticker, Candles: stocks[0].ExecutionCandles}}
	got, e := entryEconomicsSlice(stocks, fine, w)
	if e != nil || got[0].WarmupBars != 2 || len(got[0].Candles) != 3 {
		t.Fatal("window lost causal warmup", got, e)
	}
}

func TestEntryEconomicsEmitRequest(t *testing.T) {
	if os.Getenv("EQ1_EMIT_REQUEST") != "1" {
		t.Skip("explicit isolated export required")
	}
	raw, e := json.Marshal(entryEconomicsPreset())
	if e != nil {
		t.Fatal(e)
	}
	t.Log("EQ1_CONFIG=" + string(raw))
}

func TestEntryEconomicsDataPreflight(t *testing.T) {
	root := os.Getenv("EQ1_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit keyless data preflight required")
	}
	r := entryEconomicsPreset()
	stocks, audits, declaration, err := stockHistoryLoad(root, &stockHistoryRequest{Assets: r.Assets})
	if err != nil {
		t.Fatal(err)
	}
	stocks, err = entryEconomicsLots(stocks, r.Assets)
	if err != nil {
		t.Fatal(err)
	}
	var fine []backtest.BasketStock
	var fineAudits []history.Audit
	for _, asset := range r.Assets {
		cfg := asset.Data
		cfg.TargetMinutes = 1
		raw, e := researchstore.ReadFile(filepath.Join(root, "data", cfg.Ticker+".json.gz"), history.MaxCompressedBytes)
		if e != nil {
			t.Fatal(e)
		}
		cs, a, e := history.LoadCompactGzip(bytes.NewReader(raw), cfg)
		fineAudits = append(fineAudits, a)
		if e != nil {
			t.Fatal(e)
		}
		fine = append(fine, backtest.BasketStock{Ticker: cfg.Ticker, Candles: cs, IntervalMinutes: 1})
	}
	var d basketResearchDeclaration
	if err = json.Unmarshal(declaration, &d); err != nil {
		t.Fatal(err)
	}
	d.Liquidity.ParticipationWindowMinutes, d.Liquidity.ExecutionIntervalMinutes, d.Liquidity.EntryTTLMinutes = 5, 1, 5
	d.Liquidity.CompactParticipationAudit = true
	declaration, err = json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	type windowAudit struct {
		Window           string
		Audit            backtest.BasketInputAudit
		ObservationBytes int
		ObservationHash  string
	}
	var checks []windowAudit
	for _, w := range r.Windows {
		window, e := entryEconomicsSlice(stocks, fine, w)
		if e != nil {
			t.Fatal(e)
		}
		prepared, p, e := prepareBasketExperiment(declaration, strategy.NewSet(strategy.SetConfig{}), window, entryEconomicsClock(r.Parameters, d.Liquidity))
		if e != nil {
			t.Fatalf("preflight %s: %v", w.ID, e)
		}
		a := backtest.ValidateBasketInputs(prepared, p)
		if a.FatalCount != 0 {
			t.Fatal(w.ID, a.RejectionReason())
		}
		raw, e := json.Marshal(prepared)
		if e != nil {
			t.Fatal(e)
		}
		if len(raw) > researchstore.ObjectMaxBytes-4<<20 {
			t.Fatal("preflight observation capture too large")
		}
		checks = append(checks, windowAudit{w.ID, a, len(raw), researchstore.Hash(raw)})
	}
	report := map[string]interface{}{"schema": "eq1-window-preflight-v1", "status": "PASS", "audits": audits, "fine_audits": fineAudits, "windows": checks, "financial_runs": 0, "live_authorized": false}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(root, "preflight.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write(raw)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	t.Log("EQ1_PREFLIGHT=PASS")
}

func TestEntryEconomicsRecordedHistory(t *testing.T) {
	root := os.Getenv("EQ1_RESEARCH_ROOT")
	if root == "" {
		t.Skip("explicit keyless EQ1 history required")
	}
	raw, e := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	r, e := parseEntryEconomicsRequest(raw)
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
		t.Fatal("EQ1 session cannot be resumed", e)
	}
	outer, e := store.Begin("ENTRY_ECONOMICS")
	if e != nil {
		t.Fatal(e)
	}
	parts := map[string][]byte{"request": raw}
	for _, asset := range r.Assets {
		b, e := researchstore.ReadFile(filepath.Join(root, "data", asset.Data.Ticker+".json.gz"), history.MaxCompressedBytes)
		if e != nil {
			t.Fatal(e)
		}
		if researchstore.Hash(b) != asset.Data.SHA256 {
			t.Fatal("source snapshot changed")
		}
		parts["source_"+strings.ToLower(asset.Data.Ticker)] = b
	}
	if e = outer.Capture(parts); e != nil {
		t.Fatal(e)
	}
	stocks, audits, declaration, problem := stockHistoryLoad(root, &stockHistoryRequest{Assets: r.Assets})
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
	if os.Getenv("EQ1_REPLAY") == "1" {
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
				problem = fmt.Errorf("EQ1 cache rejected: %s", cache.InputError)
				break
			}
			base.Signals = cache
			for _, arm := range arms {
				if len(cells) >= budget {
					problem = fmt.Errorf("EQ1 budget exhausted")
					break
				}
				p, err := entryEconomicsParams(base, arm)
				if err != nil {
					problem = err
					break
				}
				t.Log("EQ1_PHASE=portfolio/" + w.ID + "/" + arm)
				result := runBasketRecordedExperiment(store, declaration, strategy.NewSet(strategy.SetConfig{}), window, p)
				row := cell{Window: w.ID, Arm: arm, From: w.From, Until: w.Until, Receipt: result.Attempt, Capital: result.Full.Capital, Net: result.Full.Capital - p.Initial, MaxDrawdown: result.Full.MaxDrawdown, Trades: len(result.Trades)}
				if result.Attempt != nil {
					inspection, err := store.Inspect(result.Attempt.ID)
					if err != nil {
						problem = err
					} else {
						row.ResultHash = inspection.Terminal.ResultHash
					}
				}
				cells = append(cells, row)
				if result.Full.InputError != "" || result.Attempt == nil || !result.Attempt.Recorded || result.Attempt.State != "TESTED" {
					problem = fmt.Errorf("EQ1 portfolio rejected: %s", result.Full.InputError)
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
	output := map[string]interface{}{"schema": "entry-economics-result-v1", "scope": "previously_viewed_development_diagnostic", "code_id": r.CodeID,
		"request_hash": researchstore.Hash(raw), "state": status, "error": reason, "cells": cells, "data_audits": audits, "fine_audits": fineAudits, "replay": os.Getenv("EQ1_REPLAY") == "1", "validated_oos": false, "live_authorized": false}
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
	t.Log("EQ1_RESULT=" + string(b))
	if problem != nil {
		t.Error(problem)
	}
}
