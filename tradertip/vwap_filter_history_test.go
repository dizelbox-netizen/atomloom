package main

// Fixed, opt-in, keyless diagnostic cycle. No application/broker startup.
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
	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

type vwapFilterCalibration struct {
	Through                              time.Time
	Opportunities, Allowed, KeepPermille int
	DataID, ValuesID                     string
}
type vwapFilterRequest struct {
	vwapHistoryRequest
	Calibration *vwapFilterCalibration `json:",omitempty"`
}

func vwapFilterPreset() vwapFilterRequest {
	r := vwapFilterRequest{vwapHistoryRequest: vwapHistoryPreset()}
	r.Schema = "causal-vwap-filter-frequency-history-v1"
	r.Parameters.MinExitProfit = 0
	r.Parameters.BlockEntriesOnPendingExit = true
	r.Parameters.VWAPFilter = false
	r.Parameters.EntryQuality = nil
	r.Arms = []string{"baseline", "vwap", "thin_seed1", "thin_seed2", "thin_seed3", "NO_TRADE", "baseline_cost2", "vwap_cost2"}
	r.ReplayArms = []string{"vwap"}
	r.MaxPrimary, r.MaxReplay = 16, 2
	return r
}

func parseVWAPFilterRequest(raw []byte, calibrated bool) (vwapFilterRequest, error) {
	var r vwapFilterRequest
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return r, fmt.Errorf("invalid VW4 request")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&r); err != nil {
		return r, err
	}
	code, err := hex.DecodeString(r.CodeID)
	if err != nil || len(code) != 32 || hex.EncodeToString(code) != r.CodeID {
		return r, fmt.Errorf("explicit VW4 source identity required")
	}
	expected := vwapFilterPreset()
	expected.CodeID = r.CodeID
	expected.Calibration = r.Calibration
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(expected)
	if !bytes.Equal(a, b) {
		return r, fmt.Errorf("VW4 differs from fixed data/risk/strategy/budget")
	}
	if calibrated && r.Calibration == nil {
		return r, fmt.Errorf("frozen training-only frequency calibration required")
	}
	if c := r.Calibration; c != nil {
		if c.Opportunities <= 0 || c.Allowed < 0 || c.Allowed > c.Opportunities || c.KeepPermille != 1000*c.Allowed/c.Opportunities ||
			!c.Through.Equal(r.Windows[0].Until) || len(c.DataID) != 64 || len(c.ValuesID) != 64 {
			return r, fmt.Errorf("invalid VW4 calibration")
		}
	}
	return r, nil
}

func vwapFilterParams(r vwapFilterRequest, arm string) (backtest.BasketParams, error) {
	p := r.Parameters
	if r.Calibration == nil {
		return p, fmt.Errorf("calibration required")
	}
	switch arm {
	case "baseline", "baseline_cost2":
	case "vwap", "vwap_cost2":
		p.VWAPFilter = true
	case "NO_TRADE":
		p.EntryQuality = &backtest.BasketQualityConfig{Rule: "no_trade"}
	case "thin_seed1", "thin_seed2", "thin_seed3":
		keep := r.Calibration.KeepPermille
		seed := uint64(arm[len(arm)-1] - '0')
		if keep == 0 {
			p.EntryQuality = &backtest.BasketQualityConfig{Rule: "no_trade"}
		} else if keep < 1000 {
			p.EntryQuality = &backtest.BasketQualityConfig{Rule: "thin_control", KeepPermille: keep, Seed: seed}
		}
	default:
		return p, fmt.Errorf("unregistered VW4 arm")
	}
	if arm == "baseline_cost2" || arm == "vwap_cost2" {
		p.Cost.CommissionPct *= 2
		p.Cost.SpreadPct *= 2
		p.Cost.SlippagePct *= 2
	}
	return p, nil
}

// No positions, executions, money, exits, labels or second-window outcomes.
func vwapFilterCalibrate(r vwapFilterRequest, stocks []backtest.BasketStock, cache *backtest.SignalCache) (*vwapFilterCalibration, error) {
	if cache == nil || cache.InputError != "" || cache.Binding == nil {
		return nil, fmt.Errorf("valid recorded source signals required")
	}
	c := &vwapFilterCalibration{Through: r.Windows[0].Until, DataID: cache.Binding.DataID, ValuesID: cache.Binding.ValuesID}
	for _, s := range stocks {
		values := cache.ByTk[s.Ticker]
		if len(values) != len(s.Candles) || s.IntervalMinutes != 5 {
			return nil, fmt.Errorf("calibration source alignment invalid")
		}
		for i, bar := range s.Candles {
			at := bar.Begin.Add(5 * time.Minute)
			if bar.Begin.Before(r.Windows[0].From) || !bar.Begin.Before(r.Windows[0].Until) || i+1 < s.WarmupBars {
				continue
			}
			local := at.In(optMSK)
			minute := local.Hour()*60 + local.Minute()
			if minute < 660 || minute > 1000 || values[i].Sig != 1 || values[i].Score < r.Parameters.MinScore {
				continue
			}
			c.Opportunities++
			o := intraday.ProgramVWAP(s.Candles[:i+1], intraday.VWAPContext{IntervalMinutes: 5, AsOf: at, Ticker: s.Ticker, Calendar: r.Parameters.SessionCalendar})
			if o.Available() && bar.Close >= o.Value {
				c.Allowed++
			}
		}
	}
	if c.Opportunities == 0 {
		return nil, fmt.Errorf("no training-window opportunities; frequency comparison unavailable")
	}
	c.KeepPermille = 1000 * c.Allowed / c.Opportunities
	return c, nil
}

func TestVWAPFilterHistoryRiskBudgetAndCalibrationContract(t *testing.T) {
	r := vwapFilterPreset()
	r.CodeID = fmt.Sprintf("%064x", 1)
	r.Calibration = &vwapFilterCalibration{Through: r.Windows[0].Until, Opportunities: 3, Allowed: 2, KeepPermille: 666, DataID: r.CodeID, ValuesID: r.CodeID}
	raw, _ := json.Marshal(r)
	if _, err := parseVWAPFilterRequest(raw, true); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*vwapFilterRequest){
		func(r *vwapFilterRequest) { r.MaxPrimary++ }, func(r *vwapFilterRequest) { r.Parameters.Risk.MaxPosShare *= 2 },
		func(r *vwapFilterRequest) { r.Parameters.Short = true }, func(r *vwapFilterRequest) { r.Parameters.BlockEntriesOnPendingExit = false },
		func(r *vwapFilterRequest) { r.Windows[1].Until = r.Windows[1].Until.AddDate(0, 0, 1) },
		func(r *vwapFilterRequest) { r.Calibration.KeepPermille++ }, func(r *vwapFilterRequest) { r.Calibration.Through = r.Windows[1].Until },
	} {
		var altered vwapFilterRequest
		json.Unmarshal(raw, &altered)
		change(&altered)
		value, _ := json.Marshal(altered)
		if _, err := parseVWAPFilterRequest(value, true); err == nil {
			t.Fatal("unregistered change accepted")
		}
	}
	if len(r.Arms)*len(r.Windows) != 16 || len(r.ReplayArms)*len(r.Windows) != 2 {
		t.Fatal("budget changed")
	}
	for _, arm := range r.Arms {
		p, err := vwapFilterParams(r, arm)
		if err != nil || !reflect.DeepEqual(p.Risk, r.Parameters.Risk) || p.Initial != 1000000 || p.Short || p.MinExitProfit != 0 || !p.BlockEntriesOnPendingExit {
			t.Fatal("risk contract changed", arm, err)
		}
		p.VWAPFilter = false
		p.EntryQuality = nil
		p.Cost = r.Parameters.Cost
		if !reflect.DeepEqual(p, r.Parameters) {
			t.Fatal("undeclared parameter changed", arm)
		}
	}
}

func TestVWAPFilterHistoryCalibrationIgnoresSecondWindowAndHasKnownFraction(t *testing.T) {
	r := vwapFilterPreset()
	at := time.Date(2023, 1, 3, 10, 0, 0, 0, optMSK)
	s := backtest.BasketStock{Ticker: "A", Lot: 1, IntervalMinutes: 5}
	values := []backtest.CachedBar{}
	for i := 0; i < 14; i++ {
		price := 100.
		if i == 12 {
			price = 90
		}
		if i == 13 {
			price = 110
		}
		s.Candles = append(s.Candles, moex.Candle{Begin: at.Add(time.Duration(i) * 5 * time.Minute), Open: price, High: price, Low: price, Close: price, Volume: 100})
		values = append(values, backtest.CachedBar{Sig: 1, Score: 1})
	}
	s.Candles = append(s.Candles, moex.Candle{Begin: r.Windows[1].From.Add(11 * time.Hour), Close: math.NaN()})
	values = append(values, backtest.CachedBar{Sig: 1, Score: 1})
	cache := &backtest.SignalCache{ByTk: map[string][]backtest.CachedBar{"A": values}, Binding: &backtest.SignalCacheBinding{DataID: fmt.Sprintf("%064x", 1), ValuesID: fmt.Sprintf("%064x", 2)}}
	c, err := vwapFilterCalibrate(r, []backtest.BasketStock{s}, cache)
	if err != nil || c.Opportunities != 3 || c.Allowed != 2 || c.KeepPermille != 666 {
		t.Fatal("manual training-only calibration differs", c, err)
	}
	s.Candles[len(s.Candles)-1].Close = 1000000
	d, err := vwapFilterCalibrate(r, []backtest.BasketStock{s}, cache)
	if err != nil || !reflect.DeepEqual(c, d) {
		t.Fatal("second window affected calibration", c, d, err)
	}
	for _, keep := range []int{0, 1000} {
		r.Calibration = c
		r.Calibration.KeepPermille = keep
		p, err := vwapFilterParams(r, "thin_seed1")
		if err != nil || keep == 0 && (p.EntryQuality == nil || p.EntryQuality.Rule != "no_trade") || keep == 1000 && p.EntryQuality != nil {
			t.Fatal("endpoint was replaced by an arbitrary rate", keep, p.EntryQuality, err)
		}
	}
}

func TestVWAPFilterHistoryEmitRequest(t *testing.T) {
	if os.Getenv("VW4_EMIT_REQUEST") != "1" {
		t.Skip("explicit keyless export required")
	}
	raw, _ := json.Marshal(vwapFilterPreset())
	t.Log("VW4_CONFIG=" + string(raw))
}

func TestVWAPFilterHistoryPreflight(t *testing.T) {
	root := os.Getenv("VW4_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit isolated data required")
	}
	raw, err := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseVWAPFilterRequest(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := vwapHistoryLoad(root, r.vwapHistoryRequest, raw)
	if err != nil {
		t.Fatal(err)
	}
	store, _ := basketRegistryStore(t)
	var cells []map[string]interface{}
	var calibration *vwapFilterCalibration
	for index, w := range r.Windows {
		window, err := entryEconomicsSlice(x.Stocks, x.Fine, w)
		if err != nil {
			t.Fatal(err)
		}
		window, err = prepareBasketSources(x.Parsed, window)
		if err != nil {
			t.Fatal(err)
		}
		p := entryEconomicsClock(r.Parameters, x.Parsed.Liquidity)
		cache := precomputeDeclaredBasketSignals(store, x.Declaration, strategy.NewSet(strategy.SetConfig{}), window, p)
		if cache == nil || cache.InputError != "" {
			t.Fatal("VW4 source signals unavailable", cache)
		}
		if index == 0 {
			calRequest := r
			calRequest.Parameters.SessionCalendar = p.SessionCalendar
			// Bind the same captured calendar used by actual admission.
			_, calParams, err := prepareBasketExperiment(x.Declaration, strategy.NewSet(strategy.SetConfig{}), window, p)
			if err != nil {
				t.Fatal(err)
			}
			calRequest.Parameters.SessionCalendar = calParams.SessionCalendar
			calibration, err = vwapFilterCalibrate(calRequest, window, cache)
			if err != nil {
				t.Fatal(err)
			}
			r.Calibration = calibration
		}
		for _, arm := range r.Arms {
			params, err := vwapFilterParams(r, arm)
			if err != nil {
				t.Fatal(err)
			}
			params = entryEconomicsClock(params, x.Parsed.Liquidity)
			params.Signals = cache
			_, _, err = prepareBasketExperiment(x.Declaration, strategy.NewSet(strategy.SetConfig{}), window, params)
			if err != nil {
				t.Fatal(arm, err)
			}
			parts, err := basketAttemptParts(x.Declaration, strategy.NewSet(strategy.SetConfig{}), window, params)
			if err != nil {
				t.Fatal(err)
			}
			total := 0
			for _, value := range parts {
				total += len(value)
			}
			if total+2048 > researchstore.ObjectMaxBytes {
				t.Fatal("capture exceeds store limit")
			}
			cells = append(cells, map[string]interface{}{"window": w.ID, "arm": arm, "input_bytes": total, "observation_hash": researchstore.Hash(parts["observations"]), "parameters_hash": researchstore.Hash(parts["parameters"]), "cache_binding": cache.Binding})
		}
	}
	if err = openingRangeWrite(root, "preflight.json", map[string]interface{}{"status": "PASS", "financial_history_runs": 0, "calibration": calibration, "cells": cells, "audits": x.Audits, "fine_audits": x.FineAudits, "live_authorized": false}); err != nil {
		t.Fatal(err)
	}
}

func TestVWAPFilterHistoryRecordedExperiment(t *testing.T) {
	root := os.Getenv("VW4_RESEARCH_ROOT")
	if root == "" {
		t.Skip("explicit registered isolated history required")
	}
	raw, err := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseVWAPFilterRequest(raw, true)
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
		t.Fatal("VW4 session cannot be reused", err)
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
	calibration := r.Calibration
	// Always independently verify the frozen training-only rate before money.
	var windows [][]backtest.BasketStock
	var caches []*backtest.SignalCache
	if problem == nil {
		for index, w := range r.Windows {
			window, e := entryEconomicsSlice(x.Stocks, x.Fine, w)
			if e != nil {
				problem = e
				break
			}
			window, e = prepareBasketSources(x.Parsed, window)
			if e != nil {
				problem = e
				break
			}
			p := entryEconomicsClock(r.Parameters, x.Parsed.Liquidity)
			cache := precomputeDeclaredBasketSignals(store, x.Declaration, strategy.NewSet(strategy.SetConfig{}), window, p)
			if cache == nil || cache.InputError != "" || cache.Attempt == nil || !cache.Attempt.Recorded {
				problem = fmt.Errorf("VW4 source cache rejected")
				break
			}
			if index == 0 {
				_, bound, e := prepareBasketExperiment(x.Declaration, strategy.NewSet(strategy.SetConfig{}), window, p)
				if e != nil {
					problem = e
					break
				}
				cr := r
				cr.Parameters.SessionCalendar = bound.SessionCalendar
				actual, e := vwapFilterCalibrate(cr, window, cache)
				if e != nil || !reflect.DeepEqual(actual, calibration) {
					problem = fmt.Errorf("VW4 frozen calibration differs from training observations")
					break
				}
			}
			windows = append(windows, window)
			caches = append(caches, cache)
		}
	}
	arms, budget := r.Arms, r.MaxPrimary
	replay := os.Getenv("VW4_REPLAY") == "1"
	if replay {
		arms, budget = r.ReplayArms, r.MaxReplay
	}
	if problem == nil {
		for index, w := range r.Windows {
			for _, arm := range arms {
				if len(cells) >= budget {
					problem = fmt.Errorf("VW4 budget exhausted")
					break
				}
				p, e := vwapFilterParams(r, arm)
				if e != nil {
					problem = e
					break
				}
				p = entryEconomicsClock(p, x.Parsed.Liquidity)
				p.Signals = caches[index]
				t.Log("VW4_PHASE=portfolio/" + w.ID + "/" + arm)
				result := runBasketRecordedExperiment(store, x.Declaration, strategy.NewSet(strategy.SetConfig{}), windows[index], p)
				c := cell{Window: w.ID, Arm: arm, From: w.From, Until: w.Until, Receipt: result.Attempt, Capital: result.Full.Capital, Net: result.Full.Capital - p.Initial, MaxDrawdown: result.Full.MaxDrawdown, Trades: len(result.Trades)}
				if result.Attempt != nil {
					inspection, e := store.Inspect(result.Attempt.ID)
					if e != nil || inspection.Terminal == nil || inspection.Inputs == nil {
						problem = fmt.Errorf("VW4 result evidence incomplete")
					} else {
						c.ResultHash = inspection.Terminal.ResultHash
						c.ObservationsHash = inspection.Inputs.Objects["observations"]
						c.ParametersHash = inspection.Inputs.Objects["parameters"]
					}
				}
				cells = append(cells, c)
				if result.Full.InputError != "" || result.Attempt == nil || !result.Attempt.Recorded || result.Attempt.State != "TESTED" {
					problem = fmt.Errorf("VW4 portfolio rejected: %s", result.Full.InputError)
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
	out := map[string]interface{}{"schema": "causal-vwap-filter-frequency-result-v1", "scope": "viewed_development_declared_metadata_not_full_runtime", "state": state, "error": reason, "code_id": r.CodeID, "request_hash": researchstore.Hash(raw), "cells": cells, "calibration": calibration, "audits": x.Audits, "fine_audits": x.FineAudits, "replay": replay, "validated_oos": false, "live_authorized": false}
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
	t.Log("VW4_RESULT=" + string(encoded))
	if problem != nil {
		t.Error(problem)
	}
}
