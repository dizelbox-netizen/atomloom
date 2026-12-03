package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/history"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strategy"
)

func TestBasketTradeStreakRegisteredComparison(t *testing.T) {
	root := os.Getenv("TRADERTIP_STREAK_STUDY_ROOT")
	if root == "" {
		t.Skip("explicit registered study directory required")
	}
	read := func(name string, limit int) []byte {
		t.Helper()
		raw, err := researchstore.ReadFile(filepath.Join(root, name), limit)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	write := func(name string, value any) {
		t.Helper()
		raw, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(filepath.Join(root, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, writeErr := f.Write(append(raw, '\n'))
		if err := f.Close(); err != nil || writeErr != nil {
			t.Fatal(err, writeErr)
		}
	}
	protocol := read("protocol.json", 1<<16)
	var plan struct {
		ID                           string
		Windows                      [][2]string
		Universe, Arms               []string
		MaximumFinancialRuns, Streak int
		InitialRub, ReducedScale     float64
		MaxOrderCapitalShare         float64
		ValidatedOOS                 bool
	}
	if err := json.Unmarshal(protocol, &plan); err != nil || plan.ValidatedOOS ||
		!reflect.DeepEqual(plan.Arms, []string{"ordinary", "fixed_2pct", "two_loss_streak"}) ||
		plan.InitialRub != 1000000 || plan.Streak != 2 || plan.ReducedScale != .02 || plan.MaximumFinancialRuns != 6 {
		t.Fatal("study differs from the registered matrix", err)
	}
	date := func(value string) time.Time {
		t.Helper()
		at, err := time.ParseInLocation(time.DateOnly, value, optMSK)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	manifest := read("go-source.json", sourcebundle.ManifestMaxBytes)
	codeID := researchstore.Hash(manifest)
	store, err := researchstore.Open(filepath.Join(root, "registry"), manifest, read("go-source.tar.gz", sourcebundle.ArchiveMaxBytes), codeID)
	if err != nil {
		t.Fatal(err)
	}
	req := entryEconomicsPreset()
	var start, finish string
	switch plan.ID {
	case "trade-streak-sizing-v1":
		start, finish = "2022-06-01", "2023-07-01"
		if !reflect.DeepEqual(plan.Windows, [][2]string{{"2022-07-01", "2022-10-01"}, {"2023-04-01", "2023-07-01"}}) ||
			!reflect.DeepEqual(plan.Universe, []string{"SBER", "GAZP", "LKOH"}) {
			t.Fatal("original series differs from the registered matrix")
		}
	case "trade-streak-affordable-lots-v1", "trade-streak-minimum-position-control-v1", "trade-streak-current-order-limit-v1":
		start, finish = "2025-01-01", "2026-01-01"
		if !reflect.DeepEqual(plan.Windows, [][2]string{{"2025-02-01", "2025-07-01"}, {"2025-07-01", "2026-01-01"}}) ||
			!reflect.DeepEqual(plan.Universe, []string{"AFLT", "ROSN", "TATN", "VTBR"}) {
			t.Fatal("affordable-lot series differs from the registered matrix")
		}
		if err := json.Unmarshal(read("assets.json", 1<<16), &req.Assets); err != nil || len(req.Assets) != len(plan.Universe) {
			t.Fatal("missing affordable-lot assets", err)
		}
		for i, asset := range req.Assets {
			if asset.Data.Ticker != plan.Universe[i] || asset.Data.TargetMinutes != 5 {
				t.Fatal("unexpected asset or signal interval", asset.Data.Ticker, asset.Data.TargetMinutes)
			}
		}
	default:
		t.Fatal("unknown registered sizing study")
	}
	begin, end := date(start), date(finish)
	for i := range req.Assets {
		req.Assets[i].Data.From, req.Assets[i].Data.Until = begin, end
	}
	stocks, audits, declaration, err := stockHistoryLoad(root, &stockHistoryRequest{Assets: req.Assets})
	if err != nil {
		t.Fatal(err)
	}
	stocks, err = entryEconomicsLots(stocks, req.Assets)
	if err != nil {
		t.Fatal(err)
	}
	var minuteTape []backtest.BasketStock
	for _, asset := range req.Assets {
		cfg := asset.Data
		cfg.TargetMinutes = 1
		raw := read("data/"+cfg.Ticker+".json.gz", history.MaxCompressedBytes)
		candles, _, err := history.LoadCompactGzip(bytes.NewReader(raw), cfg)
		if err != nil {
			t.Fatal(err)
		}
		minuteTape = append(minuteTape, backtest.BasketStock{Ticker: cfg.Ticker, Candles: candles, IntervalMinutes: 1})
	}
	d, err := parseBasketResearchDeclaration(declaration)
	if err != nil {
		t.Fatal(err)
	}
	d.Liquidity.ParticipationWindowMinutes, d.Liquidity.ExecutionIntervalMinutes, d.Liquidity.EntryTTLMinutes = 5, 1, 5
	d.Liquidity.CompactParticipationAudit = true
	calendar := sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR"}
	for day := begin; day.Before(end); day = day.AddDate(0, 0, 1) {
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
			continue
		}
		calendar.Records = append(calendar.Records, sessioncalendar.Record{
			Day: day.Format(time.DateOnly), KnownAt: begin.AddDate(0, 0, -1), PublishedAt: begin.AddDate(0, 0, -1),
			SourceURL: "https://tradertip.invalid/trade-streak-sizing/session-scenario", SourceSHA256: researchstore.Hash(protocol),
			Phases: []sessioncalendar.Phase{{From: day.Add(10 * time.Hour), Until: day.Add(18 * time.Hour), Mode: sessioncalendar.Continuous}},
		})
	}
	d.Calendar, err = json.Marshal(calendar)
	if err != nil {
		t.Fatal(err)
	}
	declaration, err = json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	base := entryEconomicsClock(req.Parameters, d.Liquidity)
	base.AdvStreak, base.AdvScale = 0, 0
	if plan.ID == "trade-streak-minimum-position-control-v1" {
		base.MinPositionRub = 0
	}
	if plan.ID == "trade-streak-current-order-limit-v1" {
		if plan.MaxOrderCapitalShare != .005 || base.MinPositionRub != 1000 {
			t.Fatal("unexpected owner order share or minimum notional")
		}
		base.Risk.MaxPosShare = math.Min(base.Risk.MaxPosShare, plan.MaxOrderCapitalShare)
	}
	if base.Initial != plan.InitialRub {
		t.Fatal("research starting capital differs from the protocol")
	}
	write("registration.json", map[string]any{"codeID": codeID, "protocolID": researchstore.Hash(protocol), "parameters": base, "data": audits})
	for _, period := range plan.Windows {
		window := entryEconomicsWindow{period[0], date(period[0]), date(period[1])}
		tape, err := entryEconomicsSlice(stocks, minuteTape, window)
		if err != nil {
			t.Fatal(err)
		}
		for _, arm := range plan.Arms {
			p := base
			p.EvaluationWindow = &backtest.BasketEvaluationWindow{From: window.From, Until: window.Until}
			switch arm {
			case "fixed_2pct":
				p.FixedEntryScale = plan.ReducedScale
			case "two_loss_streak":
				p.AdvStreak, p.AdvScale = plan.Streak, plan.ReducedScale
			}
			key := period[0] + "-" + arm
			write(key+"-started.json", p)
			t.Log(key)
			r := runBasketRecordedExperiment(store, declaration, strategy.NewSet(strategy.SetConfig{}), tape, p)
			if r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State != "TESTED" || r.Full.InputError != "" || r.Evaluation == nil || r.Evaluation.ObservedDays == 0 {
				write(key+"-refused.json", r)
				t.Fatalf("%s: %s (%+v)", key, r.Full.InputError, r.Attempt)
			}
			inspection, err := store.Inspect(r.Attempt.ID)
			if err != nil || r.Accounting.Unattributed != 0 || math.Abs(r.Accounting.ReconciliationResidual) > .001 {
				t.Fatal("economic results do not reconcile", err)
			}
			write(key+"-result.json", map[string]any{"attempt": r.Attempt, "resultID": inspection.Terminal.ResultHash,
				"netRub": r.Full.Capital - p.Initial, "maxDrawdown": r.Full.MaxDrawdown, "trades": len(r.Trades), "observedDays": r.Evaluation.ObservedDays})
		}
	}
}
