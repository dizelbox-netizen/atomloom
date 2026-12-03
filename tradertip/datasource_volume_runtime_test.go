package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/broker"
	"tradertip/internal/candlevolume"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

type runtimeVolumeFixture struct {
	live  bool
	calls atomic.Int32
	bars  []moex.Candle
}

func (s *runtimeVolumeFixture) Live() bool { return s.live }
func (s *runtimeVolumeFixture) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	s.calls.Add(1)
	return s.bars, nil
}

func runtimeVolumePolicyFixture(t *testing.T) (string, *runtimeVolumeFixture, time.Time) {
	t.Helper()
	at := time.Date(2024, 2, 5, 7, 0, 0, 0, time.UTC)
	return runtimeVolumePolicyForTicker(t, "A", at, at.Add(time.Hour)), &runtimeVolumeFixture{bars: []moex.Candle{{Begin: at, Open: 100, High: 102, Low: 99, Close: 101, Volume: 5, VolumeUnit: moex.VolumeLots}}}, at
}

func runtimeVolumePolicyForTicker(t *testing.T, ticker string, at, through time.Time) string {
	t.Helper()
	root := t.TempDir()
	raw, _ := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: ticker, Board: "TQBR", Lot: 10, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: through})
	meta, err := marketmeta.Declared(raw, at.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	metaPath := filepath.Join(root, "metadata.json")
	if err = os.WriteFile(metaPath, meta.Artifact(), 0600); err != nil {
		t.Fatal(err)
	}
	config := runtimeVolumeConfiguration{Schema: "sandbox-candle-volume-configuration-v1", Environment: "SANDBOX", CodeID: strings.Repeat("c", 64), Directory: "receipts", Limits: candlevolume.StoreLimits{MaxBytes: 8 << 20, MaxRecords: 100, CacheBytes: 1 << 20}, Metadata: []runtimeVolumeMetadata{{Path: "metadata.json", SHA256: researchstore.Hash(meta.Artifact())}}}
	raw, _ = json.Marshal(config)
	path := filepath.Join(root, "configuration.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRuntimeVolumeSplitSourceKeepsExactDecisionInputs(t *testing.T) {
	for _, interval := range []int{1, 5} {
		t.Run(fmt.Sprintf("M%d", interval), func(t *testing.T) {
			testRuntimeVolumeSplitSource(t, interval)
		})
	}
}

func testRuntimeVolumeSplitSource(t *testing.T, interval int) {
	t.Helper()
	ctx := context.Background()
	const ticker = "VEON-RX"
	now := time.Now().UTC().Truncate(time.Minute)
	step := time.Duration(interval) * time.Minute
	first := now.Add(-60 * step)
	policy := runtimeVolumePolicyForTicker(t, ticker, first, now.Add(time.Hour))
	native := &runtimeVolumeFixture{}
	for i := 0; i < 60; i++ {
		native.bars = append(native.bars, moex.Candle{
			Begin: first.Add(time.Duration(i) * step),
			Open:  100, High: 101, Low: 99, Close: 100, Volume: 7, VolumeUnit: moex.VolumeLots,
		})
	}
	public := moex.New(time.Second)
	display, tradeSource, close, err := configureRuntimeCandleSources(ctx, public, native, policy, true, interval)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	split, ok := tradeSource.(*sandboxTradingCandles)
	if !ok || display != public || split.forInterval(60) != public || split.forInterval(1440) != public ||
		(interval == 5 && split.forInterval(1) != public) {
		t.Fatal("trading mode changed the display or long history source")
	}
	var historicalReads []int
	split.history = selectedHistorySource(func(_ context.Context, _ string, interval int, _, _ time.Time) ([]moex.Candle, error) {
		historicalReads = append(historicalReads, interval)
		return []moex.Candle{{Begin: now, Open: 100, High: 101, Low: 99, Close: 100, Volume: 70, VolumeUnit: moex.VolumeShares}}, nil
	})
	quotes, contextBars := fetchAllQuotes(ctx, split, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: ticker}},
		interval, 1, 0, 0, 0, 1, 1, 0, false, 0, false)
	q := quotes[0]
	if q.EntryMarket == nil || q.EntryMarket.IntervalMinutes != interval || q.EntryDataIssue != "" || q.PriceDataIssue != "" || !decisionValidHash(q.EntryMarket.VolumeReceiptID) ||
		q.EntryMarket.ValidateFreshness(time.Now()) != nil || len(contextBars[ticker]) != 60 || contextBars[ticker][0].Volume != 70 {
		t.Fatalf("confirmed M%d did not reach the engine: %+v", interval, q)
	}
	if len(historicalReads) != 2 || historicalReads[0] != 60 || historicalReads[1] != 1440 || len(q.EntryMarket.Dependencies) != 2 {
		t.Fatal("engine lost its hourly or daily inputs", historicalReads, q.EntryMarket)
	}
	for _, input := range q.EntryMarket.Dependencies {
		if input.VolumeReceiptID != "" {
			t.Fatal("public history inherited a Sandbox receipt", input)
		}
	}

	native.bars = native.bars[:1]
	bars, id, err := readCandlesWithVolumeReceipt(ctx, split, ticker, 15, first, now)
	if err != nil || len(bars) != 1 || bars[0].Volume != 70 || !decisionValidHash(id) || id == q.EntryMarket.VolumeReceiptID {
		t.Fatal("M15 used the wrong source or receipt", bars, id, err)
	}
	if _, _, err := readCandlesWithVolumeReceipt(ctx, split, "UNKNOWN", interval, first, now); candleReadPriceIssue(err) != "entry_source_lot_unconfirmed" {
		t.Fatal("uncovered lots did not withhold bars with a clear reason", err)
	}
	if native.calls.Load() != 3 || len(historicalReads) != 2 {
		t.Fatal("unverified intraday input fell back to another source", native.calls.Load(), historicalReads)
	}
}

func TestRuntimeVolumeSplitOnlyForSandboxM1OrM5Trading(t *testing.T) {
	path, native, _ := runtimeVolumePolicyFixture(t)
	ctx := context.Background()
	public := moex.New(time.Second)
	for _, mode := range []struct {
		source   CandleSource
		trade    bool
		interval int
	}{{native, false, 1}, {native, false, 5}, {native, true, 60}, {nil, true, 5}, {&runtimeVolumeFixture{live: true}, true, 1}} {
		if _, _, close, err := configureRuntimeCandleSources(ctx, public, mode.source, path, mode.trade, mode.interval); err == nil {
			close()
			t.Fatal("invalid split candle source accepted", mode)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "receipts")); !os.IsNotExist(err) {
		t.Fatal("invalid split setup changed storage", err)
	}
	display, trade, close, err := configureRuntimeCandleSources(ctx, public, native, "", true, 5)
	defer close()
	if err != nil || display != public || trade != public {
		t.Fatal("implicit configuration changed existing MOEX source", err)
	}
}

func TestRuntimeVolumeExpiredSandboxM5SkipsAuxiliaryReads(t *testing.T) {
	ctx := context.Background()
	now := time.Now().Truncate(5 * time.Minute)
	begin := now.Add(-15 * time.Minute)
	const ticker = "A"
	policy := runtimeVolumePolicyForTicker(t, ticker, begin, now.Add(time.Hour))
	native := &runtimeVolumeFixture{bars: []moex.Candle{
		{Begin: begin, Open: 100, High: 101, Low: 99, Close: 100, Volume: 7, VolumeUnit: moex.VolumeLots},
	}}
	_, source, close, err := configureRuntimeCandleSources(ctx, moex.New(time.Second), native, policy, true, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	split := source.(*sandboxTradingCandles)
	var auxiliaryCalls atomic.Int32
	split.history = selectedHistorySource(func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
		auxiliaryCalls.Add(1)
		return nil, nil
	})
	quotes, _ := fetchAllQuotes(ctx, split, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: ticker}},
		5, 1, 0, 0, 0, 1, 1, 0, false, 0, false)
	q := quotes[0]
	if native.calls.Load() != 1 || auxiliaryCalls.Load() != 0 ||
		q.PriceDataIssue != "entry_source_bar_expired" || q.Raw != strategy.Hold ||
		q.EntryMarket == nil || !decisionValidHash(q.EntryMarket.VolumeReceiptID) {
		t.Fatalf("expired primary source must keep its receipt and skip extra reads: %+v", q)
	}
}

func TestRuntimeVolumeDailyTQBRBootstrap(t *testing.T) {
	path, native, _ := runtimeVolumePolicyFixture(t)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var c runtimeVolumeConfiguration
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	c.DailyTQBRDirectory = "lot-days"
	save := func() {
		t.Helper()
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	save()
	ctx := context.Background()
	public := moex.New(time.Second)
	if _, _, close, err := configureRuntimeCandleSources(ctx, public, native, path, true, 5); err == nil {
		close()
		t.Fatal("two competing lot policies were accepted")
	}
	c.Metadata = nil
	save()
	if _, close, err := configureRuntimeCandleVolume(ctx, native, path, false); err == nil {
		close()
		t.Fatal("automatic M5/M15 lot source accepted for arbitrary intervals")
	}
	c.DailyTQBRDirectory = c.Directory
	save()
	if _, _, close, err := configureRuntimeCandleSources(ctx, public, native, path, true, 5); err == nil {
		close()
		t.Fatal("lot snapshots could overwrite the receipt journal")
	}
	c.DailyTQBRDirectory = "lot-days"
	save()
	display, trading, close, err := configureRuntimeCandleSources(ctx, public, native, path, true, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	split, ok := trading.(*sandboxTradingCandles)
	if !ok || display != public {
		t.Fatal("automatic lot policy moved display reads")
	}
	if _, ok := split.intraday.(*candlevolume.DailyTQBRSandbox); !ok || native.calls.Load() != 0 {
		t.Fatal("automatic policy did not wire into the engine or started reading at configure time")
	}
}

func TestRuntimeVolumeBootstrapUsesActualStoreAndPerCallReceipt(t *testing.T) {
	ctx := context.Background()
	path, source, at := runtimeVolumePolicyFixture(t)
	configured, close, err := configureRuntimeCandleVolume(ctx, source, path, false)
	if err != nil {
		t.Fatal(err)
	}
	observation, id, err := readQuoteCandles(ctx, configured, "A", 1, at, at.Add(time.Minute))
	got := observation.Candles
	if err != nil || len(got) != 1 || got[0].Volume != 50 || !decisionValidHash(id) || source.bars[0].Volume != 5 {
		t.Fatal(got, id, err)
	}
	if source.calls.Load() != 1 {
		t.Fatal("extra source fetch", source.calls.Load())
	}
	close()
	store, err := candlevolume.OpenStore(ctx, filepath.Join(filepath.Dir(path), "receipts"), candlevolume.StoreLimits{MaxBytes: 8 << 20, MaxRecords: 100, CacheBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	raw, err := store.Read(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var r candlevolume.Receipt
	json.Unmarshal(raw, &r)
	if r.Original[0].Volume != 5 || r.Canonical[0].Volume != 50 || r.Normalization.Segments[0].Lot != 10 ||
		!observation.ObservedAt.Equal(r.ReceivedAt) || r.ExecutionAuthorized || r.LiveAuthorized {
		t.Fatal("durable bootstrap receipt does not explain exact data", r)
	}
	if got, _, err = readCandlesWithVolumeReceipt(ctx, configured, "A", 1, at, at.Add(time.Minute)); err == nil || got != nil {
		t.Fatal("closed recorder released data", got, err)
	}
}

func TestRuntimeVolumeDailyJournalUsesReceiptDate(t *testing.T) {
	ctx := context.Background()
	path, source, at := runtimeVolumePolicyFixture(t)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config runtimeVolumeConfiguration
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	config.DailyJournal = true
	config.Limits.MaxRecords = 1
	raw, err = json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	configured, close, err := configureRuntimeCandleVolume(ctx, source, path, false)
	if err != nil {
		t.Fatal(err)
	}
	observation, id, err := readQuoteCandles(ctx, configured, "A", 1, at, at.Add(time.Minute))
	if err != nil || !decisionValidHash(id) {
		t.Fatalf("read %s: %v", id, err)
	}
	failed, refusedID, refused := readQuoteCandles(ctx, configured, "A", 1, at, at.Add(time.Minute))
	close()
	if len(failed.Candles) != 0 || refusedID != "" || !errors.Is(refused, candlevolume.ErrStoreCapacity) ||
		candleReadPriceIssue(refused) != "entry_source_volume_receipt_capacity" {
		t.Fatalf("full journal was not reported or released unrecorded data: %s %v", refusedID, refused)
	}
	day := observation.ObservedAt.In(risk.MSK).Format(time.DateOnly)
	store, err := candlevolume.OpenStore(ctx, filepath.Join(filepath.Dir(path), config.Directory, day), config.Limits)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	saved, err := store.Read(ctx, id)
	if err != nil || researchstore.Hash(saved) != id || store.Stats().Records != 1 {
		t.Fatalf("expected original receipt in %s: %v", day, err)
	}
}

func TestRuntimeVolumeBootstrapValidationHasNoStorageOrSourceSideEffects(t *testing.T) {
	for _, kind := range []string{"live", "bad-hash", "bad-code", "unknown-field", "escape", "bad-limits", "linked-metadata"} {
		t.Run(kind, func(t *testing.T) {
			path, source, _ := runtimeVolumePolicyFixture(t)
			raw, _ := os.ReadFile(path)
			var c runtimeVolumeConfiguration
			json.Unmarshal(raw, &c)
			switch kind {
			case "live":
				source.live = true
			case "bad-hash":
				c.Metadata[0].SHA256 = strings.Repeat("f", 64)
			case "bad-code":
				c.CodeID = "synthetic-invalid-code"
			case "escape":
				c.Directory = "../outside"
			case "bad-limits":
				c.Limits.MaxBytes = 0
			case "linked-metadata":
				target := filepath.Join(filepath.Dir(path), "original.json")
				if err := os.Rename(filepath.Join(filepath.Dir(path), "metadata.json"), target); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(filepath.Dir(path), "metadata.json")); err != nil {
					t.Fatal(err)
				}
			}
			raw, _ = json.Marshal(c)
			if kind == "unknown-field" {
				raw = bytes.Replace(raw, []byte(`"Schema":`), []byte(`"unexpected":1,"Schema":`), 1)
			}
			os.WriteFile(path, raw, 0600)
			if configured, close, err := configureRuntimeCandleVolume(context.Background(), source, path, false); err == nil {
				close()
				t.Fatal("unsafe configuration accepted", configured)
			}
			if source.calls.Load() != 0 {
				t.Fatal("configuration triggered market reads")
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), "receipts")); !os.IsNotExist(err) {
				t.Fatal("invalid configuration mutated storage", err)
			}
		})
	}
}

func TestRuntimeVolumeAbsentConfigurationPreservesExistingSource(t *testing.T) {
	source := &runtimeVolumeFixture{}
	got, close, err := configureRuntimeCandleVolume(context.Background(), source, "", false)
	if err != nil || got != source {
		t.Fatal(got, err)
	}
	close()
	var absent *runtimeVolumeFixture
	if _, _, err := configureRuntimeCandleVolume(context.Background(), absent, "unread-policy.json", false); err == nil {
		t.Fatal("typed nil source accepted")
	}
}

func TestRuntimeVolumeActualEngineAndAIConsumeOwnDurableReceipt(t *testing.T) {
	ctx := context.Background()
	path, source, _ := runtimeVolumePolicyFixture(t)
	at := time.Now().UTC().Truncate(5 * time.Minute).Add(-350 * time.Minute)
	source.bars = nil
	for i := 0; i < 350; i++ {
		source.bars = append(source.bars, moex.Candle{Begin: at.Add(time.Duration(i) * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 5, VolumeUnit: moex.VolumeLots})
	}
	metaRaw, _ := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.AddDate(0, 0, 1)})
	meta, err := marketmeta.Declared(metaRaw, at.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	metaPath := filepath.Join(filepath.Dir(path), "metadata.json")
	os.WriteFile(metaPath, meta.Artifact(), 0600)
	raw, _ := os.ReadFile(path)
	var config runtimeVolumeConfiguration
	json.Unmarshal(raw, &config)
	config.Metadata[0].SHA256 = researchstore.Hash(meta.Artifact())
	raw, _ = json.Marshal(config)
	os.WriteFile(path, raw, 0600)
	configured, close, err := configureRuntimeCandleVolume(ctx, source, path, false)
	if err != nil {
		t.Fatal(err)
	}
	quotes, _ := fetchAllQuotes(ctx, configured, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "A"}}, 1, 2, 0, 0, 0, 0, 0, 0, false, 0, false)
	if len(quotes) != 1 || quotes[0].EntryMarket == nil || !decisionValidHash(quotes[0].EntryMarket.VolumeReceiptID) {
		close()
		t.Fatal("actual engine lost source receipt", quotes)
	}
	engineID := quotes[0].EntryMarket.VolumeReceiptID
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	ai.SetRecommendationAudit(true)
	if !pollOnce(ctx, configured, []Stock{{Ticker: "A"}}, ai, 1, 350, time.Now) {
		close()
		t.Fatal("configured collector refused valid conversion")
	}
	recs := ai.Recommendations()
	if len(recs) != 1 || !decisionValidHash(recs[0].SourceVolumeReceiptID) {
		close()
		t.Fatal("actual AI lost source receipt", recs)
	}
	aiID := recs[0].SourceVolumeReceiptID
	source.bars[len(source.bars)-1].VolumeUnit = "unknown"
	if pollOnce(ctx, configured, []Stock{{Ticker: "A"}}, ai, 1, 350, time.Now) {
		close()
		t.Fatal("conversion failure admitted")
	}
	recs = ai.Recommendations()
	if len(recs) != 1 || recs[0].Action != "HOLD" || !decisionValidHash(recs[0].SourceVolumeReceiptID) {
		close()
		t.Fatal("AI refusal not linked to rejected receipt", recs)
	}
	rejectedID := recs[0].SourceVolumeReceiptID
	close()
	store, err := candlevolume.OpenStore(ctx, filepath.Join(filepath.Dir(path), "receipts"), config.Limits)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, id := range []string{engineID, aiID, rejectedID} {
		raw, err := store.Read(ctx, id)
		if err != nil {
			t.Fatal("consumer references unretained observation", err)
		}
		var receipt candlevolume.Receipt
		json.Unmarshal(raw, &receipt)
		if receipt.Ticker != "A" || receipt.Original[0].Volume != 5 || receipt.Original[0].VolumeUnit != moex.VolumeLots {
			t.Fatal("source tape changed")
		}
		if id == rejectedID && receipt.Status != "REJECTED" {
			t.Fatal("refusal used unrelated receipt")
		}
	}
}

func TestRuntimeVolumeSandboxReferenceCannotAuthorizeLiveEntry(t *testing.T) {
	e := &Engine{br: &broker.Tinkoff{}}
	a := Action{EntryDecision: &trades.EntryDecision{Market: &trades.EntryMarketData{VolumeReceiptID: strings.Repeat("a", 64)}}}
	if err := e.checkEntryFreshness(a, time.Now()); err == nil || !strings.Contains(err.Error(), "Sandbox volume") {
		t.Fatal("LIVE entry did not reject Sandbox volume evidence", err)
	}
}
