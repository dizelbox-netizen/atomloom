package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

func researchVolumeFixture(t *testing.T) ([]byte, []backtest.BasketStock, []backtest.BasketStock, backtest.BasketParams) {
	t.Helper()
	raw, shares, p := clockResearchFixture(t)
	d, err := parseBasketResearchDeclaration(raw)
	if err != nil {
		t.Fatal(err)
	}
	at := shares[0].Candles[0].Begin
	declared, _ := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.Add(time.Hour)})
	snapshot, err := marketmeta.Declared(declared, at.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	d.Metadata["A"] = []json.RawMessage{snapshot.Artifact()}
	raw, _ = json.Marshal(d)
	shares[0].Lot = 10
	p.Initial = 100000 // synthetic fixture capital; configured risk fractions stay fixed
	lots := append([]backtest.BasketStock(nil), shares...)
	lots[0].Candles = append([]moex.Candle(nil), shares[0].Candles...)
	lots[0].ExecutionCandles = append([]moex.Candle(nil), shares[0].ExecutionCandles...)
	for _, tape := range [][]moex.Candle{lots[0].Candles, lots[0].ExecutionCandles} {
		for i := range tape {
			tape[i].Volume /= 10
			tape[i].VolumeUnit = moex.VolumeLots
		}
	}
	return raw, lots, shares, p
}

func readResearchVolumeAudit(t *testing.T, store *researchstore.Store, id string) (basketVolumeAudit, []basketStockCapture) {
	t.Helper()
	state, err := store.Inspect(id)
	if err != nil || state.Inputs == nil {
		t.Fatal(state, err)
	}
	auditRaw, err := store.Object(state.Inputs.Objects["volume_normalization"])
	if err != nil {
		t.Fatal(err)
	}
	var audit basketVolumeAudit
	if err := json.Unmarshal(auditRaw, &audit); err != nil {
		t.Fatal(err)
	}
	observations, err := store.Object(state.Inputs.Objects["observations"])
	if err != nil {
		t.Fatal(err)
	}
	var source []basketStockCapture
	if err := json.Unmarshal(observations, &source); err != nil {
		t.Fatal(err)
	}
	return audit, source
}

func TestResearchVolumeRecordedExecutionMatchesSharesAndPreservesRawLots(t *testing.T) {
	raw, lots, shares, p := researchVolumeFixture(t)
	original, _ := json.Marshal(lots)
	store, _ := basketRegistryStore(t)
	got := runBasketRecordedExperiment(store, raw, basketRequestControl{}, lots, p)
	want := runBasketDeclaredExperiment(raw, basketRequestControl{}, shares, p)
	if got.Full.InputError != "" || want.Full.InputError != "" || got.Attempt == nil || !got.Attempt.Recorded ||
		len(got.Trades) == 0 || len(got.Trades) != len(want.Trades) || got.Cash != want.Cash || !reflect.DeepEqual(got.Accounting, want.Accounting) {
		t.Fatalf("converted execution differs from canonical shares: got=%s want=%s trades=%d/%d cash=%v/%v", got.Full.InputError, want.Full.InputError, len(got.Trades), len(want.Trades), got.Cash, want.Cash)
	}
	if got.Full.Research.DataID != want.Full.Research.DataID {
		t.Fatal("normalized signal/portfolio bindings differ")
	}
	audit, source := readResearchVolumeAudit(t, store, got.Attempt.ID)
	if audit.Status != "NORMALIZED" || audit.Reason != "" || len(audit.Stocks) != 1 || audit.Stocks[0].Signal.ConvertedRows != 3 ||
		audit.Stocks[0].Signal.IntervalMinutes != 5 || audit.Stocks[0].Execution == nil || audit.Stocks[0].Execution.ConvertedRows != 15 || audit.Stocks[0].Execution.IntervalMinutes != 1 ||
		source[0].Candles[0].VolumeUnit != moex.VolumeLots || source[0].ExecutionCandles[0].Volume != lots[0].ExecutionCandles[0].Volume {
		t.Fatal("raw tapes or dual-clock conversion receipts missing", audit)
	}
	if audit.SourceIndependentlyAttested || audit.EconomicsValidated || audit.ExecutionAuthorized || audit.LiveAuthorized || audit.Stocks[0].Signal.ExecutionAuthorized || audit.Stocks[0].Execution.LiveAuthorized {
		t.Fatal("software conversion granted authority")
	}
	after, _ := json.Marshal(lots)
	if !bytes.Equal(original, after) {
		t.Fatal("conversion mutated source observations")
	}
}

func TestResearchVolumeUnknownFineTapeIsRecordedAndRejectedBeforeStrategy(t *testing.T) {
	raw, lots, _, p := researchVolumeFixture(t)
	lots[0].ExecutionCandles[len(lots[0].ExecutionCandles)-1].VolumeUnit = "unknown"
	original, _ := json.Marshal(lots)
	store, _ := basketRegistryStore(t)
	calls := 0
	result := runBasketRecordedExperiment(store, raw, basketRequestControl{&calls}, lots, p)
	if calls != 0 || result.Full.InputError == "" || result.Attempt == nil || result.Attempt.State != "REJECTED" || !result.Attempt.Recorded || len(result.Trades) != 0 {
		t.Fatal("unknown fine volume reached the strategy or lost rejection", result.Full.InputError, result.Attempt)
	}
	audit, source := readResearchVolumeAudit(t, store, result.Attempt.ID)
	if audit.Status != "REJECTED" || !strings.Contains(audit.Reason, "execution volume") || len(audit.Stocks) != 0 || source[0].ExecutionCandles[14].VolumeUnit != "unknown" {
		t.Fatal("partial receipts or lost original rejection", audit)
	}
	after, _ := json.Marshal(lots)
	if !bytes.Equal(original, after) {
		t.Fatal("rejection changed input")
	}
}

func TestResearchVolumeCausalCoverageAndClocksAreAtomic(t *testing.T) {
	for _, kind := range []string{"future", "straddling", "ambiguous", "no-fine-clock", "unknown-signal", "unknown-fine", "wrong-ticker"} {
		t.Run(kind, func(t *testing.T) {
			raw, stocks, _, _ := researchVolumeFixture(t)
			d, _ := parseBasketResearchDeclaration(raw)
			at := stocks[0].Candles[0].Begin
			declaration := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.Add(time.Hour)}
			switch kind {
			case "future":
				declaration.KnownAt = at.Add(time.Second)
			case "straddling":
				declaration.EffectiveUntil = at.Add(3 * time.Minute)
			case "no-fine-clock":
				d.Liquidity.ExecutionIntervalMinutes = 0
			case "unknown-signal":
				stocks[0].Candles[1].VolumeUnit = "unknown"
			case "unknown-fine":
				stocks[0].ExecutionCandles[14].VolumeUnit = "unknown"
			case "wrong-ticker":
				declaration.Ticker = "OTHER"
			}
			metaRaw, _ := json.Marshal(declaration)
			meta, err := marketmeta.Declared(metaRaw, at.AddDate(0, 0, 1))
			if err != nil {
				t.Fatal(err)
			}
			d.Metadata["A"] = []json.RawMessage{meta.Artifact()}
			if kind == "ambiguous" {
				d.Metadata["A"] = append(d.Metadata["A"], meta.Artifact())
			}
			original, _ := json.Marshal(stocks)
			out, receipts, err := prepareBasketSourcesWithVolumes(d, stocks)
			if err == nil || out != nil || receipts != nil {
				t.Fatal("invalid conversion admitted partial output", out, receipts, err)
			}
			after, _ := json.Marshal(stocks)
			if !bytes.Equal(original, after) {
				t.Fatal("invalid conversion mutated input")
			}
		})
	}
}

func TestResearchVolumeSignalCacheAndPortfolioSharePreparedData(t *testing.T) {
	raw, lots, shares, p := researchVolumeFixture(t)
	store, _ := basketRegistryStore(t)
	ind := strategy.NewSet(strategy.SetConfig{})
	cache := precomputeDeclaredBasketSignals(store, raw, ind, lots, p)
	canonical := precomputeDeclaredBasketSignals(store, raw, ind, shares, p)
	if cache == nil || canonical == nil || cache.InputError != "" || canonical.InputError != "" || !reflect.DeepEqual(cache.Binding, canonical.Binding) || !reflect.DeepEqual(cache.ByTk, canonical.ByTk) {
		t.Fatal("signal preparation differs by source units", cache, canonical)
	}
	audit, source := readResearchVolumeAudit(t, store, cache.Attempt.ID)
	if audit.Status != "NORMALIZED" || source[0].ExecutionCandles[0].VolumeUnit != moex.VolumeLots {
		t.Fatal("cache lost original unit evidence")
	}
	p.Signals = cache
	result := runBasketRecordedExperiment(store, raw, ind, lots, p)
	if result.Full.InputError != "" || result.Attempt == nil || result.Attempt.State != "TESTED" {
		t.Fatal("portfolio rejected its normalized cache", result.Full.InputError)
	}
	lots[0].ExecutionCandles[0].Volume++
	stale := runBasketRecordedExperiment(store, raw, ind, lots, p)
	if stale.Full.InputError == "" || stale.Attempt == nil || stale.Attempt.State != "REJECTED" {
		t.Fatal("volume normalization rebound a stale cache")
	}
}

func TestResearchVolumeNativeTaskRetainsTaggedInputsThroughPreflightAndRun(t *testing.T) {
	task, raw := researchTaskFixture(t, "CASH")
	var captures []basketStockCapture
	if err := json.Unmarshal(raw, &captures); err != nil {
		t.Fatal(err)
	}
	for _, tape := range [][]moex.Candle{captures[0].Candles, captures[0].ExecutionCandles} {
		for i := range tape {
			tape[i].VolumeUnit = moex.VolumeLots // native fixture declares lot=1
		}
	}
	raw, _ = json.Marshal(captures)
	task.StocksSHA256 = researchstore.Hash(raw)
	stocks, err := researchTaskInputs(task, raw)
	if err != nil || stocks[0].Candles[0].VolumeUnit != moex.VolumeLots || stocks[0].ExecutionCandles[0].VolumeUnit != moex.VolumeLots {
		t.Fatal("task erased original unit tags before recording", err)
	}
	root, args := putResearchTaskFixture(t, task, raw)
	if err := runResearchBasketTask(append(append([]string{}, args...), "--check-only"), &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal("valid lot task failed preflight", err)
	}
	var out bytes.Buffer
	if err := runResearchBasketTask(args, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var result researchBasketTaskResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Status != "TESTED" || result.Result == nil || result.ExecutionAuthorized || result.ValidatedOOS || result.LiveApproved {
		t.Fatal("native lot lifecycle failed", err, out.String())
	}
	manifest, archive, code := basketRegistrySource(t)
	store, err := researchstore.OpenExisting(root+"/native/registry", manifest, archive, code)
	if err != nil {
		t.Fatal(err)
	}
	audit, source := readResearchVolumeAudit(t, store, result.Result.Attempt.ID)
	if audit.Status != "NORMALIZED" || source[0].ExecutionCandles[0].VolumeUnit != moex.VolumeLots {
		t.Fatal("native task registry lost original tape")
	}
}

type researchVolumeDefinitionMutator struct{ mutate func() }

func (c researchVolumeDefinitionMutator) Signal(prices []float64) (strategy.Signal, string) {
	return basketRequestControl{}.Signal(prices)
}
func (c researchVolumeDefinitionMutator) ResearchDefinition() ([]byte, error) {
	c.mutate()
	return basketRequestControl{}.ResearchDefinition()
}

func TestResearchVolumeAuditUsesCapturedBytesAfterDefinitionMutation(t *testing.T) {
	raw, stocks, _, p := researchVolumeFixture(t)
	parts, err := basketAttemptParts(raw, researchVolumeDefinitionMutator{func() {
		stocks[0].ExecutionCandles[0].VolumeUnit = "unknown"
		stocks[0].ExecutionCandles[0].Volume++
	}}, stocks, p)
	if err != nil {
		t.Fatal(err)
	}
	var audit basketVolumeAudit
	if err := json.Unmarshal(parts["volume_normalization"], &audit); err != nil || audit.Status != "NORMALIZED" || len(audit.Stocks) != 1 {
		t.Fatal("audit used mutable caller data instead of saved observations", err, audit)
	}
	frozen, _, err := frozenBasketAttempt(parts)
	if err != nil || frozen[0].ExecutionCandles[0].VolumeUnit != moex.VolumeLots {
		t.Fatal("source capture changed after definition callback", err)
	}
	d, _ := parseBasketResearchDeclaration(raw)
	_, want, err := prepareBasketSourcesWithVolumes(d, frozen)
	if err != nil || !reflect.DeepEqual(audit.Stocks, want) {
		t.Fatal("receipt is not reproducible from the recorded bytes", err)
	}
}

func TestResearchVolumeConversionDoesNotAuthorizeChangingExecutionLot(t *testing.T) {
	raw, stocks, _, p := researchVolumeFixture(t)
	d, _ := parseBasketResearchDeclaration(raw)
	at := stocks[0].Candles[0].Begin
	d.Metadata["A"] = nil
	for _, period := range []struct {
		from, until time.Time
		lot         int
	}{{at, at.Add(10 * time.Minute), 10}, {at.Add(10 * time.Minute), at.Add(time.Hour), 100}} {
		metaRaw, _ := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: period.lot, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: period.from, EffectiveUntil: period.until})
		meta, err := marketmeta.Declared(metaRaw, at.AddDate(0, 0, 1))
		if err != nil {
			t.Fatal(err)
		}
		d.Metadata["A"] = append(d.Metadata["A"], meta.Artifact())
	}
	raw, _ = json.Marshal(d)
	store, _ := basketRegistryStore(t)
	calls := 0
	result := runBasketRecordedExperiment(store, raw, basketRequestControl{&calls}, stocks, p)
	if calls != 0 || !strings.Contains(result.Full.InputError, "metadata_lot_mismatch") || result.Attempt == nil || result.Attempt.State != "REJECTED" {
		t.Fatal("volume conversion bypassed the fixed execution lot contract", result.Full.InputError, result.Attempt)
	}
	audit, _ := readResearchVolumeAudit(t, store, result.Attempt.ID)
	if audit.Status != "NORMALIZED" || len(audit.Stocks) != 1 || len(audit.Stocks[0].Signal.Segments) != 2 {
		t.Fatal("volume conversion failed before the independent execution-lot rejection", audit)
	}
}
