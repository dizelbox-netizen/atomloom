package main

import (
	"context"
	"encoding/json"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/simarchive"
	"tradertip/internal/trades"
)

func TestTuneSimulationRequestedWindowRejectsOnlyWarmup(t *testing.T) {
	data, _, _ := simulationAdmissionFixture(t, "valid_lot_one")
	if err := publishTuneSimulationArtifacts(data, []trades.Trade{publicationFixture("2026-01", 5)}, publicationSummary(1, 5)); err != nil {
		t.Fatal(err)
	}
	old, err := simarchive.Read(data)
	if err != nil || old == nil {
		t.Fatal(err)
	}
	err = runTuneSim(data, 1)
	if err == nil || !strings.Contains(err.Error(), "no closed evaluation observations") {
		t.Fatal("warmup-only history was accepted", err)
	}
	current, err := simarchive.Read(data)
	if err != nil || current.Reference != old.Reference {
		t.Fatal("no-evaluation rejection replaced prior report", err)
	}
}

func TestTuneSimulationWindowMSKAndExplicitAsOf(t *testing.T) {
	captured := time.Date(2026, 11, 13, 21, 1, 0, 0, time.UTC)
	set := flag.NewFlagSet("window", flag.ContinueOnError)
	set.String("tune-sim-asof", "", "")
	w, err := makeTuneSimulationWindow(set, 3, captured)
	if err != nil || w.AsOf != captured || w.Evaluation.From.Format(time.RFC3339) != "2026-11-11T00:00:00+03:00" || w.Evaluation.Until.Format(time.RFC3339) != "2026-11-14T00:00:00+03:00" || !w.DataFrom.Equal(w.Evaluation.From.AddDate(0, 0, -40)) {
		t.Fatal("MSK completed-day boundary incorrect", w, err)
	}
	if err := set.Set("tune-sim-asof", "2026-10-31T21:30:00Z"); err != nil {
		t.Fatal(err)
	}
	w, err = makeTuneSimulationWindow(set, 1, captured)
	if err != nil || w.Evaluation.From.Format("2006-01-02") != "2026-10-31" || w.Evaluation.Until.Format("2006-01-02") != "2026-11-01" {
		t.Fatal("explicit asOf ignored", w, err)
	}
	for _, text := range []string{"invalid", "2026-11-14T21:01:00Z"} {
		set.Set("tune-sim-asof", text)
		if _, err := makeTuneSimulationWindow(set, 1, captured); err == nil {
			t.Fatal("invalid/future cutoff accepted", text)
		}
	}
	for _, days := range []int{0, 3661} {
		if _, err := makeTuneSimulationWindow(nil, days, captured); err == nil {
			t.Fatal("invalid days accepted", days)
		}
	}
}

func TestTuneSimulationEvaluationScopeBoundToActualAttempt(t *testing.T) {
	data, store, _ := simulationAdmissionFixture(t, "valid_lot_one")
	captured := time.Now()
	window, err := makeTuneSimulationWindow(flag.CommandLine, 30, captured)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := loadTuneSimulationCandles(context.Background(), simRawRoot, "A", window)
	if err != nil || len(cs) != 500 {
		t.Fatal("synthetic source fixture unavailable", err)
	}
	if err := filepath.WalkDir(simRawRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || entry.Name() != "A.txt" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(filepath.Dir(path), "B.txt"), raw, 0600)
	}); err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal([]Stock{{Ticker: "A", Lot: 1}, {Ticker: "B", Lot: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("config.json", config, 0600); err != nil {
		t.Fatal(err)
	}
	var profile basketResearchDeclaration
	if err := json.Unmarshal(basketResearchConfig.Snapshot(), &profile); err != nil {
		t.Fatal(err)
	}
	first, until := cs[0].Begin, cs[len(cs)-1].Begin.Add(5*time.Minute)
	decl, err := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "B", Board: "TQBR", Lot: 1, Tick: "0.01", KnownAt: first.Add(-time.Hour), EffectiveFrom: first, EffectiveUntil: until})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := marketmeta.Declared(decl, until.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	profile.Metadata["B"] = []json.RawMessage{meta.Artifact()}
	var calendar sessioncalendar.Document
	if err := json.Unmarshal(profile.Calendar, &calendar); err != nil {
		t.Fatal(err)
	}
	priorRecords := append([]sessioncalendar.Record(nil), calendar.Records...)
	for _, record := range priorRecords {
		record.Ticker = "B"
		calendar.Records = append(calendar.Records, record)
	}
	profile.Calendar, err = json.Marshal(calendar)
	if err != nil {
		t.Fatal(err)
	}
	profileRaw, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	store, _ = testBasketResearchSession(t, profileRaw)
	// The unfinished current date must not even be parsed during historical
	// completed-day evaluation. This malformed source is a synthetic sentinel.
	path := filepath.Join(simRawRoot, window.Evaluation.Until.Format("2006/01/02"), "A.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("forbidden unfinished-day fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runTuneSimAt(data, 30, captured); err != nil {
		t.Fatal(err)
	}
	h := loadSimHistory(data)
	if h == nil || h.Error != "" || h.Window == nil || h.Evaluation == nil || !h.Window.AsOf.Equal(captured) || h.Evaluation.EvaluationRows != 1000 || h.Evaluation.WarmupRows != 0 || h.Days != h.Evaluation.ObservedDays || h.Days != 3 {
		t.Fatalf("wrong period in report: %+v", h)
	}
	state, err := store.Inspect(h.Attempt.ID)
	if err != nil || state.Inputs == nil {
		t.Fatal(err)
	}
	raw, err := store.Object(state.Inputs.Objects["parameters"])
	if err != nil {
		t.Fatal(err)
	}
	var p backtest.BasketParams
	if json.Unmarshal(raw, &p) != nil || p.EvaluationWindow == nil || !p.EvaluationWindow.From.Equal(window.Evaluation.From) || !p.EvaluationWindow.Until.Equal(window.Evaluation.Until) {
		t.Fatal("evaluation not bound to recorded config", string(raw))
	}
	observations, err := store.Object(state.Inputs.Objects["observations"])
	if err != nil {
		t.Fatal(err)
	}
	var sources []basketStockCapture
	if json.Unmarshal(observations, &sources) != nil || len(sources) != 2 {
		t.Fatal("two captured source timelines unavailable")
	}
	for _, source := range sources {
		if len(source.Candles) != 500 || source.IntervalMinutes != 5 || source.Candles[len(source.Candles)-1].Begin.Add(5*time.Minute).After(window.Evaluation.Until) {
			t.Fatal("ticker used another cutoff", source.Ticker)
		}
	}
	encoded, _ := json.Marshal(h.Window)
	t.Log("SWR1_WINDOW=" + string(encoded))
}

func TestTuneSimulationEvaluationAccountingAndTerminalBoundary(t *testing.T) {
	for _, kind := range []string{"closed", "open_partial", "terminal_midnight"} {
		t.Run(kind, func(t *testing.T) {
			partial := kind == "open_partial"
			_, stocks, p := simAccountingKernel(t, partial, partial, 20, false)
			for i := 0; i < 20; i++ {
				stocks[0].Candles[i].Begin = stocks[0].Candles[i].Begin.AddDate(0, 0, -1)
			}
			from := stocks[0].Candles[20].Begin
			if kind == "terminal_midnight" {
				from = time.Date(2026, 1, 12, 23, 57, 0, 0, rawMSK)
				for i := 20; i < len(stocks[0].Candles); i++ {
					stocks[0].Candles[i].Begin = from.Add(time.Duration(i-20) * time.Minute)
				}
				stocks[0].Candles[21].Close = 100
				stocks[0].Candles[21].High = 100
				p.Liquidity = &backtest.BasketLiquidity{Participation: .001, Availability: .5, EntryPriceBoundPct: .002}
				p.Risk.MaxDailyLoss = .02
				p.Risk.MaxDrawdown = .1
			}
			p.EvaluationWindow = &backtest.BasketEvaluationWindow{From: from, Until: from.Add(3 * time.Minute)}
			sell := 22
			if partial {
				sell = 0
			}
			r := backtest.RunBasket(simAccountingSignal{21, sell}, stocks, p)
			if r.Full.InputError != "" {
				t.Fatal(r.Full.InputError)
			}
			all, h, _ := simAccountingBuild(t, r, stocks, p.Initial)
			if h.Days != 1 || len(h.Daily) != 1 || h.Evaluation.WarmupRows != 20 || h.Evaluation.EvaluationRows != 3 || h.Evaluation.ObservedDays != 1 {
				t.Fatalf("warmup or terminal date padded summary: %+v", h)
			}
			if partial {
				simAccountingNear(t, "open mark", h.FinalCapital, 10073.45)
				if len(all) != 0 || h.PnL != 0 {
					t.Fatal("open position became closed")
				}
			} else if kind == "closed" {
				simAccountingNear(t, "closed net", h.PnL, 97.9)
			} else if len(all) != 1 || !strings.HasPrefix(all[0].ExitTime, "2026-01-13T00:00:00") || h.Daily[0].Day != "2026-01-12" {
				t.Fatalf("terminal boundary attribution wrong: %+v %+v", all, h)
			}
		})
	}
}
