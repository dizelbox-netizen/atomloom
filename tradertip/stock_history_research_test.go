package main

// An explicit keyless research harness, not an application startup path.
// Normal test runs skip the two opt-in entry points and never read market data.
import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/history"
	"tradertip/internal/marketmeta"
	"tradertip/internal/researchstore"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

type stockHistoryAsset struct {
	Data history.Config
	Lot  int
	Tick string
}
type stockHistoryRequest struct {
	Schema, Mode, CodeID string
	Settings             stockResearchSettings
	Parameters           backtest.BasketParams
	Assets               []stockHistoryAsset
}

func stockHistoryPreset() stockHistoryRequest {
	p := gridParamsOf(gridBaseCombo())
	p.Initial = 1000000
	p.Risk.PerTradeRisk = .0025
	p.Risk.MaxDailyLoss = .01
	p.Risk.MaxDrawdown = .1
	p.MaxPositions = 3
	p.MaxEntriesPerTickerDay = 2
	p.LastEntryMinute = 16*60 + 40
	p.IntradayEntryCutoffMin = 365 // 22:45 - 365 minutes = 16:40 MSK.
	p.IntradayProfitExitMin = 345  // 17:00 MSK; no favourable early-exit assumption.
	p.IntradayExitMin = 345
	p.MaxHoldBars = 12
	p.IntraBarStopTake = true
	p.EntryJournal = true
	r := stockHistoryRequest{Schema: "stock-history-request-v1", Mode: "BACKTEST", Parameters: p,
		Settings: stockResearchSettings{Top: 3, Horizon: 12, MaxTrials: 54, MaxMinutes: 20, PortfolioReplay: true}}
	for _, source := range []struct {
		ticker, hash, tick string
		lot                int
	}{
		{"SBER", "c65e5b3088265e8d507026b6843b80f815cf8e2b589f9a752d960a07751d68c2", "0.01", 10},
		{"GAZP", "b2d2ed8eb7d941462981753284b3ad8d3ae363c4a841535fbf5802c12399282e", "0.01", 10},
		{"LKOH", "84c41de3e8771efbf2fda5d58287d4b1482a618a980024787b8c4ee7de136435", "0.5", 1},
	} {
		r.Assets = append(r.Assets, stockHistoryAsset{Data: history.Config{Ticker: source.ticker, SHA256: source.hash,
			VolumeUnit: "shares", Session: history.Session, From: time.Date(2022, 1, 1, 0, 0, 0, 0, optMSK), Until: time.Date(2024, 4, 1, 0, 0, 0, 0, optMSK), TargetMinutes: 5}, Lot: source.lot, Tick: source.tick})
	}
	return r
}

func validateStockHistoryRequest(raw []byte) (*stockHistoryRequest, error) {
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid fixed historical request")
	}
	var r stockHistoryRequest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return nil, fmt.Errorf("historical request schema mismatch")
	}
	h, e := hex.DecodeString(r.CodeID)
	if e != nil || len(h) != 32 || hex.EncodeToString(h) != r.CodeID {
		return nil, fmt.Errorf("explicit source identity required")
	}
	expected := stockHistoryPreset()
	expected.CodeID = r.CodeID
	left, e1 := json.Marshal(r)
	right, e2 := json.Marshal(expected)
	if e1 != nil || e2 != nil || !bytes.Equal(left, right) {
		return nil, fmt.Errorf("request differs from preregistered SH1 configuration")
	}
	return &r, nil
}

func stockHistoryLoad(root string, r *stockHistoryRequest) ([]backtest.BasketStock, []history.Audit, []byte, error) {
	d := basketResearchDeclaration{Schema: basketResearchRequestSchema, Mode: "BACKTEST", MaxDrawdown: .1,
		Liquidity: &backtest.BasketLiquidity{Participation: .001, Availability: .5, EntryPriceBoundPct: .002}, Metadata: map[string][]json.RawMessage{}}
	var stocks []backtest.BasketStock
	var audits []history.Audit
	for _, asset := range r.Assets {
		raw, e := researchstore.ReadFile(filepath.Join(root, "data", asset.Data.Ticker+".json.gz"), history.MaxCompressedBytes)
		if e != nil {
			return nil, audits, nil, fmt.Errorf("declared historical snapshot unavailable")
		}
		cs, a, e := history.LoadCompactGzip(bytes.NewReader(raw), asset.Data)
		audits = append(audits, a)
		if e != nil {
			return nil, audits, nil, e
		}
		md := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: asset.Data.Ticker, Board: "TQBR", Lot: asset.Lot, Tick: asset.Tick,
			KnownAt: asset.Data.From.Add(-time.Minute), EffectiveFrom: asset.Data.From, EffectiveUntil: asset.Data.Until}
		encoded, e := json.Marshal(md)
		if e != nil {
			return nil, audits, nil, e
		}
		declared, e := marketmeta.Declared(encoded, time.Date(2026, 11, 4, 0, 0, 0, 0, optMSK))
		if e != nil {
			return nil, audits, nil, e
		}
		d.Metadata[asset.Data.Ticker] = []json.RawMessage{declared.Artifact()}
		stocks = append(stocks, backtest.BasketStock{Ticker: asset.Data.Ticker, Candles: cs, IntervalMinutes: 5, WarmupBars: 400})
	}
	raw, e := json.Marshal(d)
	return stocks, audits, raw, e
}

func TestStockHistoryFixedRequestRejectsChangesBeforeData(t *testing.T) {
	r := stockHistoryPreset()
	r.CodeID = string(bytes.Repeat([]byte("a"), 64))
	raw, _ := json.Marshal(r)
	if _, e := validateStockHistoryRequest(raw); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*stockHistoryRequest){
		func(r *stockHistoryRequest) { r.Parameters.Risk.MaxPosShare = .1 },
		func(r *stockHistoryRequest) { r.Parameters.Risk.MaxDailyLoss = 0 },
		func(r *stockHistoryRequest) { r.Parameters.MaxEntriesPerTickerDay = 0 },
		func(r *stockHistoryRequest) { r.Parameters.Short = true },
		func(r *stockHistoryRequest) { r.Settings.MaxTrials++ },
		func(r *stockHistoryRequest) { r.Settings.PortfolioReplay = false },
		func(r *stockHistoryRequest) { r.Assets[0].Data.VolumeUnit = "lots" },
		func(r *stockHistoryRequest) { r.Assets[0].Data.Until = r.Assets[0].Data.Until.AddDate(0, 0, 1) },
		func(r *stockHistoryRequest) { r.Assets[0].Data.SHA256 = r.CodeID },
	} {
		var changed stockHistoryRequest
		json.Unmarshal(raw, &changed)
		change(&changed)
		encoded, _ := json.Marshal(changed)
		if _, e := validateStockHistoryRequest(encoded); e == nil {
			t.Fatal("changed fixed request accepted")
		}
	}
}

func TestStockHistoryWindowAndRiskIntersection(t *testing.T) {
	r := stockHistoryPreset()
	p := r.Parameters
	if p.Risk.MaxPosShare != .05 || p.Risk.PerTradeRisk != .0025 || p.Risk.MaxDailyLoss != .01 || p.Risk.MaxDrawdown != .1 || p.MaxPositions != 3 || p.MaxEntriesPerTickerDay != 2 || p.NoEntryFirstMin != 60 || p.Cooldown != 2 || p.LossCooldown != 12 {
		t.Fatal("risk intersection changed")
	}
	if p.Short || p.Leverage > 1 || p.Risk.ShortLeverage > 1 || !p.Intraday || len(p.HoldOvernight) > 0 || p.Proactive != nil || p.Signals != nil || p.EntryPolicy != nil {
		t.Fatal("unsupported context enabled")
	}
	if p.LastEntryMinute != 1000 || 1365-p.IntradayEntryCutoffMin != 1000 || 1365-p.IntradayExitMin != 1020 || p.MaxHoldBars != 12 || !p.IntraBarStopTake {
		t.Fatal("declared intraday timing changed")
	}
	if !reflect.DeepEqual(r.Settings, stockResearchSettings{Top: 3, Horizon: 12, MaxTrials: 54, MaxMinutes: 20, PortfolioReplay: true}) {
		t.Fatal("budget changed")
	}
}

func TestStockHistoryEmitRequest(t *testing.T) {
	if os.Getenv("SH1_EMIT_REQUEST") != "1" {
		t.Skip("explicit keyless request export required")
	}
	raw, e := json.Marshal(stockHistoryPreset())
	if e != nil {
		t.Fatal(e)
	}
	t.Log("SH1_CONFIG=" + string(raw))
}

func TestStockHistoricalRecordedExperiment(t *testing.T) {
	root := os.Getenv("SH1_INPUT_ROOT")
	if root == "" {
		t.Skip("explicit isolated historical experiment directory required")
	}
	raw, e := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	r, e := validateStockHistoryRequest(raw)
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
	if e != nil || len(ids) != 0 {
		t.Fatal("existing historical session cannot be retried automatically", e)
	}
	outer, e := store.Begin("OFFLINE_STOCK_RESEARCH")
	if e != nil {
		t.Fatal(e)
	}
	if e = outer.Capture(map[string][]byte{"request": raw}); e != nil {
		_, _ = outer.Finish("FAILED", nil, "request capture failed")
		t.Fatal(e)
	}
	t.Log("SH1_PHASE=loading_verified_snapshots")
	stocks, audits, declaration, loadError := stockHistoryLoad(root, r)
	var report *stockResearchReport
	if loadError == nil {
		call := 0
		run := func(s *researchstore.Store, d []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams, h int) (*backtest.DiagReport, []backtest.DiagPoint) {
			call++
			t.Logf("SH1_PHASE=diagnostic_%d", call)
			return runStockDiagnostic(s, d, ind, stocks, p, h)
		}
		t.Log("SH1_PHASE=recorded_stock_research")
		report = runStockResearch(store, declaration, stocks, r.Parameters, r.Settings, func() *strategy.Set { return strategy.NewSet(strategy.SetConfig{}) }, run)
	}
	status, reason := "TESTED", ""
	if loadError != nil {
		status, reason = "FAILED", loadError.Error()
	} else if report.Error != "" {
		status, reason = "REJECTED", report.Error
	}
	output := map[string]interface{}{"schema": "sh1-stock-history-result-v1", "scope": "previously_viewed_history_diagnostic_only",
		"code_id": store.CodeID(), "request_hash": researchstore.Hash(raw), "request": r, "data_audits": audits, "result": report,
		"state": status, "error": reason, "validated_oos": false, "live_authorized": false}
	encoded, e := json.Marshal(output)
	if e != nil {
		_, _ = outer.Finish("FAILED", nil, "output serialization failed")
		t.Fatal(e)
	}
	terminal, e := outer.Finish(status, encoded, reason)
	if e != nil {
		t.Fatal(e)
	}
	output["outer_attempt"] = map[string]string{"ID": outer.ID(), "TerminalHash": terminal}
	ids, e = store.List(100)
	if e != nil {
		t.Fatal(e)
	}
	states := map[string]researchstore.Inspection{}
	for _, id := range ids {
		st, e := store.Inspect(id)
		if e != nil {
			t.Fatal(e)
		}
		states[id] = st
	}
	output["inspections"] = states
	encoded, e = json.Marshal(output)
	if e != nil {
		t.Fatal(e)
	}
	t.Log("SH1_RESULT=" + string(encoded))
	if status != "TESTED" {
		t.Errorf("recorded historical experiment %s: %s", status, reason)
	}
}
