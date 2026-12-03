package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
)

func TestResearchBasketTaskDeclaredLiquidityNativeParity(t *testing.T) {
	for _, family := range []string{"SET", "ORB"} {
		t.Run(family, func(t *testing.T) {
			task, stocks := researchTaskFixture(t, family)
			implicit := task
			implicit.Parameters.Liquidity = nil
			_, implicitArgs := putResearchTaskFixture(t, implicit, stocks)
			if err := runResearchBasketTask(append(append([]string{}, implicitArgs...), "--check-only"), &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
				t.Fatal("declaration-only physical clock failed preflight", err)
			}
			var actual bytes.Buffer
			if err := runResearchBasketTask(implicitArgs, &actual, &bytes.Buffer{}); err != nil {
				t.Fatal("accepted declaration-only physical clock failed execution", err)
			}
			_, explicitArgs := putResearchTaskFixture(t, task, stocks)
			var expected bytes.Buffer
			if err := runResearchBasketTask(explicitArgs, &expected, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			var left, right researchBasketTaskResult
			if err := json.Unmarshal(actual.Bytes(), &left); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(expected.Bytes(), &right); err != nil {
				t.Fatal(err)
			}
			if left.Status != "TESTED" || right.Status != "TESTED" || left.Result == nil || right.Result == nil {
				t.Fatal("native parity returned incomplete evidence")
			}
			if !reflect.DeepEqual(left.Result.Accounting, right.Result.Accounting) || left.Result.Cash != right.Result.Cash ||
				left.Result.EntryExecution.Filled != right.Result.EntryExecution.Filled {
				t.Fatal("declaration-only clock changed the simulated financial path")
			}
			if implicit.Parameters.Liquidity != nil {
				t.Fatal("caller parameters were mutated")
			}
		})
	}
}

func TestBasketCacheDeclaredLiquidityPreservesCapturedInputs(t *testing.T) {
	raw, stocks, params := clockResearchFixture(t)
	params.Liquidity = nil
	store, _ := basketRegistryStore(t)
	cache := precomputeDeclaredBasketSignals(store, raw, strategy.NewSet(strategy.SetConfig{}), stocks, params)
	if cache == nil || cache.InputError != "" || cache.Binding == nil || cache.Attempt == nil || !cache.Attempt.Recorded {
		t.Fatalf("declaration-only cache rejected: %+v", cache)
	}
	state, err := store.Inspect(cache.Attempt.ID)
	if err != nil || state.State != "TESTED" || state.Inputs == nil {
		t.Fatal(state, err)
	}
	captured, err := store.Object(state.Inputs.Objects["parameters"])
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(captured, &values); err != nil {
		t.Fatal(err)
	}
	if string(values["Liquidity"]) != "null" || params.Liquidity != nil {
		t.Fatal("original caller parameters were silently rebound")
	}
	declaration, err := store.Object(state.Inputs.Objects["declaration"])
	if err != nil || !bytes.Equal(declaration, raw) {
		t.Fatal("physical clock declaration was not retained", err)
	}
}

func TestBasketCacheDeclaredLiquidityConflictRetainsRejection(t *testing.T) {
	raw, stocks, params := clockResearchFixture(t)
	conflict := *params.Liquidity
	conflict.ExtraSignalDelayBars++
	params.Liquidity = &conflict
	store, _ := basketRegistryStore(t)
	cache := precomputeDeclaredBasketSignals(store, raw, strategy.NewSet(strategy.SetConfig{}), stocks, params)
	if cache == nil || !strings.Contains(cache.InputError, "conflicting research execution declarations") || cache.Attempt == nil || cache.Attempt.State != "REJECTED" {
		t.Fatalf("conflicting clock accepted or unrecorded: %+v", cache)
	}
	state, err := store.Inspect(cache.Attempt.ID)
	if err != nil || state.State != "REJECTED" || state.Inputs == nil {
		t.Fatal(state, err)
	}
}

// A tiny deterministic ORB tape. Its sole purpose is native lifecycle and
// accounting verification; no market performance claim comes from it.
func researchTaskFixture(t *testing.T, family string) (researchBasketTask, []byte) {
	t.Helper()
	raw, stocks, p := clockResearchFixture(t)
	start := stocks[0].Candles[0].Begin
	var d basketResearchDeclaration
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	d.Calendar = rootCalendar(t, start, 8).Artifact()
	// Keep the metadata effective window aligned with the synthetic session.
	for i := range stocks[0].ExecutionCandles {
		c := &stocks[0].ExecutionCandles[i]
		c.High, c.Low = 100.5, 99.5
		if i >= 5 {
			c.Open, c.Close, c.High, c.Low = 101, 101, 101.1, 100.9
		}
	}
	for i := range stocks[0].Candles {
		c := &stocks[0].Candles[i]
		c.High, c.Low = 100.5, 99.5
		if i >= 1 {
			c.Open, c.Close, c.High, c.Low = 101, 101, 101.1, 100.9
		}
	}
	stocks[0].ExecutionCandles[9].Close = 101.05
	stocks[0].Candles[1].Close = 101.05
	p.Intraday, p.MaxHoldBars, p.MaxEntriesPerTickerDay = true, 1, 2
	p.Risk.MaxDrawdown = d.MaxDrawdown
	p.Cost.CommissionPct = .001
	p.MinStopPct = .01
	config := sessionstrategy.DefaultOpeningRangeConfig()
	config.RangeMinutes, config.EntryStartMinute, config.LastEntryMinute, config.VolumeLookbackBars = 5, 605, 1000, 1
	config.MinRelativeVolume = 1
	configuration, _ := json.Marshal(config)
	if family == "CASH" || family == "SET" {
		configuration = []byte("{}")
	}
	declaration, _ := json.Marshal(d)
	parts, err := basketAttemptParts(declaration, researchCash{}, stocks, p)
	if err != nil {
		t.Fatal(err)
	}
	stockRaw := parts["observations"]
	var captures []basketStockCapture
	json.Unmarshal(stockRaw, &captures)
	for i := range captures {
		captures[i].Metadata = nil
	}
	stockRaw, _ = json.Marshal(captures)
	_, _, code := basketRegistrySource(t)
	no := false
	return researchBasketTask{Schema: researchBasketTaskSchema, Mode: "BACKTEST", PlanID: "synthetic", TaskID: "dev-ORB", CodeID: code,
		From: start, Until: start.Add(15 * time.Minute), StocksSHA256: researchstore.Hash(stockRaw), Candidate: researchCandidate{ID: family, Family: family, Version: 1, Configuration: configuration},
		Declaration: declaration, Parameters: p, ExecutionAuthorized: &no}, stockRaw
}

func putResearchTaskFixture(t *testing.T, task researchBasketTask, stocks []byte) (string, []string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manifest, archive, _ := basketRegistrySource(t)
	raw, _ := json.Marshal(task)
	for name, value := range map[string][]byte{"task.json": raw, "stocks.json": stocks, "source-manifest.json": manifest, "source.tar.gz": archive} {
		if err := os.WriteFile(filepath.Join(root, name), value, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root, []string{"--root", root, "--expected-task-sha256", researchstore.Hash(raw)}
}

func TestResearchBasketTaskNativeCashRunsOnceAndRetainsRegistry(t *testing.T) {
	task, stocks := researchTaskFixture(t, "CASH")
	root, args := putResearchTaskFixture(t, task, stocks)
	var out bytes.Buffer
	if err := runResearchBasketTask(append(append([]string{}, args...), "--check-only"), &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "native")); !os.IsNotExist(err) {
		t.Fatal("read-only preflight wrote task execution")
	}
	out.Reset()
	if err := runResearchBasketTask(args, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var receipt researchBasketTaskResult
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Status != "TESTED" || receipt.Result == nil || receipt.Result.Cash != task.Parameters.Initial || len(receipt.Result.Trades) != 0 || receipt.ExecutionAuthorized || receipt.ValidatedOOS || receipt.LiveApproved {
		t.Fatal("native cash lifecycle failed", out.String())
	}
	saved, err := os.ReadFile(filepath.Join(root, "native/result.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := runResearchBasketTask(args, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("same native task ran twice")
	}
	if now, _ := os.ReadFile(filepath.Join(root, "native/result.json")); !bytes.Equal(now, saved) {
		t.Fatal("repeat overwrote result")
	}
}

func TestResearchBasketTaskBindsObservedTurnover(t *testing.T) {
	task, raw := researchTaskFixture(t, "CASH")
	var stocks []basketStockCapture
	if err := json.Unmarshal(raw, &stocks); err != nil {
		t.Fatal(err)
	}
	for i := range stocks[0].ExecutionCandles {
		c := &stocks[0].ExecutionCandles[i]
		c.TradedValue = c.Open * float64(c.Volume)
	}
	for i := range stocks[0].Candles {
		c := &stocks[0].Candles[i]
		c.TradedValue = c.Open * float64(c.Volume)
	}
	task.Parameters.ObservedTurnoverCurrency = "RUB"
	for _, mismatch := range []bool{false, true} {
		if mismatch {
			stocks[0].ExecutionCandles[0].TradedValue *= 100
		}
		raw, err := json.Marshal(stocks)
		if err != nil {
			t.Fatal(err)
		}
		task.StocksSHA256 = researchstore.Hash(raw)
		_, args := putResearchTaskFixture(t, task, raw)
		var out bytes.Buffer
		err = runResearchBasketTask(args, &out, &bytes.Buffer{})
		if mismatch {
			if err == nil || !strings.Contains(err.Error(), "execution_tape_rejected") {
				t.Fatal("contradictory archived VALUE reached execution", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		var receipt researchBasketTaskResult
		if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
			t.Fatal(err)
		}
		if receipt.Status != "TESTED" || receipt.Result == nil ||
			receipt.Result.InputAudit.ObservedTurnoverCurrency != "RUB" ||
			receipt.ValidatedOOS || receipt.LiveApproved {
			t.Fatal("native research failed to record the cash turnover contract")
		}
	}
}

func TestResearchBasketTaskObservedVWAPRequiresTurnoverAudit(t *testing.T) {
	task, raw := researchTaskFixture(t, "CASH")
	cfg := sessionstrategy.DefaultVWAPReversionConfig()
	cfg.ObservedTurnoverCurrency = "RUB"
	task.Candidate.ID, task.Candidate.Family = "VWAP-observed", "VWAP"
	task.Candidate.Configuration, _ = json.Marshal(cfg)
	if _, err := researchTaskStrategy(task.Candidate); err == nil {
		t.Fatal("version 1 accepted the observed VWAP configuration")
	}
	task.Candidate.Version = 2
	_, args := putResearchTaskFixture(t, task, raw)
	var out bytes.Buffer
	if err := runResearchBasketTask(append(args, "--check-only"), &out, &bytes.Buffer{}); err == nil || out.Len() != 0 {
		t.Fatal("observed VWAP accepted an undeclared tape or exposed a profile", err, out.String())
	}

	var stocks []basketStockCapture
	if err := json.Unmarshal(raw, &stocks); err != nil {
		t.Fatal(err)
	}
	for _, tape := range [][]moex.Candle{stocks[0].Candles, stocks[0].ExecutionCandles} {
		for i := range tape {
			tape[i].TradedValue = tape[i].Open * float64(tape[i].Volume)
		}
	}
	task.Parameters.ObservedTurnoverCurrency = "RUB"
	raw, err := json.Marshal(stocks)
	if err != nil {
		t.Fatal(err)
	}
	task.StocksSHA256 = researchstore.Hash(raw)
	_, args = putResearchTaskFixture(t, task, raw)
	if err := runResearchBasketTask(args, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var receipt researchBasketTaskResult
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Status != "TESTED" || receipt.Result == nil || receipt.Result.InputAudit.ObservedTurnoverCurrency != "RUB" ||
		receipt.Result.InputAudit.Research == nil || receipt.ValidatedOOS || receipt.LiveApproved {
		t.Fatal("native observed-VWAP run lacked its bound input audit")
	}
}

func TestResearchBasketTaskCatalogProducesBoundedExistingStrategies(t *testing.T) {
	for _, family := range []string{"CASH", "SET", "ORB"} {
		task, _ := researchTaskFixture(t, family)
		if _, err := researchTaskStrategy(task.Candidate); err != nil {
			t.Fatal(family, err)
		}
	}
	for _, c := range []researchCandidate{{ID: "A", Family: "EVAL_PYTHON", Version: 1, Configuration: []byte(`{}`)},
		{ID: "A", Family: "SET", Version: 1, Configuration: []byte(`{"AISignal":"anything"}`)},
		{ID: "A", Family: "CASH", Version: 0, Configuration: []byte(`{}`)}} {
		if _, err := researchTaskStrategy(c); err == nil {
			t.Fatal("unregistered capability accepted")
		}
	}
}

func TestResearchBasketTaskRejectsMissingRiskAndCrossingSplitsBeforeWrites(t *testing.T) {
	for _, kind := range []string{"live", "risk", "cost", "overnight", "leverage", "holding", "entries", "future", "from-crosses-bar", "warmup", "stock-hash", "calendar"} {
		t.Run(kind, func(t *testing.T) {
			task, stocks := researchTaskFixture(t, "CASH")
			switch kind {
			case "live":
				task.Mode = "LIVE"
			case "risk":
				task.Parameters.Risk.MaxDailyLoss = 0
			case "cost":
				task.Parameters.Cost.CommissionPct = 0
			case "overnight":
				task.Parameters.HoldOvernight = []string{"A"}
			case "leverage":
				task.Parameters.Leverage = 2
			case "holding":
				task.Parameters.MaxHoldBars = 0
			case "entries":
				task.Parameters.MaxEntriesPerTickerDay = 0
			case "future":
				task.Until = time.Now().Add(time.Hour)
			case "from-crosses-bar":
				task.From = task.From.Add(time.Minute)
			case "warmup":
				task.From = task.From.Add(5 * time.Minute)
			case "stock-hash":
				task.StocksSHA256 = strings.Repeat("a", 64)
			case "calendar":
				var d basketResearchDeclaration
				json.Unmarshal(task.Declaration, &d)
				d.Calendar = nil
				task.Declaration, _ = json.Marshal(d)
			}
			root, args := putResearchTaskFixture(t, task, stocks)
			if err := runResearchBasketTask(args, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
				t.Fatal("unsupported task ran")
			}
			if _, err := os.Stat(filepath.Join(root, "native")); !os.IsNotExist(err) {
				t.Fatal("invalid task created native outputs")
			}
		})
	}
}

func TestResearchBasketTaskUnsafeFlagsAndInputTamperingReject(t *testing.T) {
	task, stocks := researchTaskFixture(t, "CASH")
	root, args := putResearchTaskFixture(t, task, stocks)
	for _, extra := range []string{"--live", "--trade", "--sandbox", "--broker=tinkoff", "--debug"} {
		if err := runResearchBasketTask(append(append([]string{}, args...), extra), &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
			t.Fatal("runtime flag accepted")
		}
	}
	raw, _ := os.ReadFile(filepath.Join(root, "task.json"))
	os.WriteFile(filepath.Join(root, "task.json"), append(raw, ' '), 0600)
	if err := runResearchBasketTask(args, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("changed task accepted")
	}
}

func TestResearchBasketTaskNativeORBPreservesUnliquidatedPosition(t *testing.T) {
	task, stocks := researchTaskFixture(t, "ORB")
	_, args := putResearchTaskFixture(t, task, stocks)
	var out bytes.Buffer
	if err := runResearchBasketTask(args, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var receipt researchBasketTaskResult
	json.Unmarshal(out.Bytes(), &receipt)
	if receipt.Status != "TESTED" || receipt.Result == nil || receipt.Result.Full.InputError != "" {
		t.Fatal(out.String())
	}
	// The 15-minute tape intentionally has no post-hold reduction window.
	// It must preserve that position rather than fabricate liquidation.
	if receipt.Result.EntryExecution.Filled == 0 || len(receipt.Result.Positions) == 0 || receipt.Result.Accounting.PaidCommission <= 0 {
		t.Fatal("native strategy did not reach execution", out.String())
	}
	for _, event := range receipt.Result.EntryEvents {
		if event.Reason == "filled" && event.RequestAt.Before(task.From.Add(10*time.Minute)) {
			t.Fatal("entry before signal close", event)
		}
	}
	if where := os.Getenv("AE1_EXPORT"); where != "" {
		if err := os.MkdirAll(where, 0700); err != nil {
			t.Fatal(err)
		}
		export := map[string]interface{}{"task": task, "stocks": json.RawMessage(stocks), "result": receipt}
		if err := writeResearchTaskJSON(filepath.Join(where, "synthetic.json"), export); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResearchBasketTaskNativeClosedTradeMatchesManualCash(t *testing.T) {
	task, raw := researchTaskFixture(t, "ORB")
	var stocks []basketStockCapture
	json.Unmarshal(raw, &stocks)
	start := task.From.Add(15 * time.Minute)
	for i := 0; i < 5; i++ {
		stocks[0].ExecutionCandles = append(stocks[0].ExecutionCandles, moex.Candle{Begin: start.Add(time.Duration(i) * time.Minute), Open: 103, High: 103, Low: 103, Close: 103, Volume: 200000})
	}
	stocks[0].Candles = append(stocks[0].Candles, moex.Candle{Begin: start, Open: 103, High: 103, Low: 103, Close: 103, Volume: 1000000})
	raw, _ = json.Marshal(stocks)
	task.StocksSHA256 = researchstore.Hash(raw)
	task.Until = task.From.Add(20 * time.Minute)
	_, args := putResearchTaskFixture(t, task, raw)
	var out bytes.Buffer
	if err := runResearchBasketTask(args, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var receipt researchBasketTaskResult
	json.Unmarshal(out.Bytes(), &receipt)
	r := receipt.Result
	if receipt.Status != "TESTED" || r == nil || len(r.Trades) != 1 || len(r.Positions) != 0 {
		t.Fatal(out.String())
	}
	// Nine shares at101.10, exit103.00; fees0.9099+0.9270,
	// net15.2631 and final cash10015.2631, on the entire10000 capital.
	if math.Abs(r.Cash-10015.2631) > 1e-8 || math.Abs(r.Accounting.PaidCommission-1.8369) > 1e-10 || r.Trades[0].Financials.Shares != 9 {
		t.Fatal("manual cash/fees differ", r.Cash, r.Accounting, r.Trades)
	}
	if where := os.Getenv("AE1_EXPORT"); where != "" {
		if err := os.MkdirAll(where, 0700); err != nil {
			t.Fatal(err)
		}
		if err := writeResearchTaskJSON(filepath.Join(where, "closed-synthetic.json"), map[string]interface{}{"task": task, "stocks": json.RawMessage(raw), "result": receipt}); err != nil {
			t.Fatal(err)
		}
	}
}
