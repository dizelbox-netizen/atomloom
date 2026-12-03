package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
)

func simulationAdmissionFixture(t *testing.T, scenario string) (string, *researchstore.Store, string) {
	t.Helper()
	// Explicit synthetic startup values, registered from the actual CLI
	// declarations. The old simulator ignores even these position limits.
	settings, _ := startupRiskFixture(t)
	settings.String("config", "config.json", "")
	settings.String("raw-dir", simRawRoot, "")
	settings.String("figi-cache", "", "")
	settings.String("account", "", "")
	settings.Float64("commission", .0005, "")
	settings.Float64("spread", .0005, "")
	settings.Float64("slippage", .0005, "")
	settings.Float64("min-stop-pct", .01, "")
	if err := settings.Set("max-positions", "3"); err != nil {
		t.Fatal(err)
	}
	if err := settings.Set("risk-max-drawdown", "0.1"); err != nil {
		t.Fatal(err)
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Error(err)
		}
	})
	data := filepath.Join(work, "output")
	if err := os.MkdirAll(filepath.Join(data, "tune"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sim-history.json", "tune-config-sim.json"} {
		if err := os.WriteFile(filepath.Join(data, "tune", name), []byte("previous verified output\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lot := 1
	if scenario == "object_config" || scenario == "explicit_config_lot" || scenario == "implicit_account_cache" {
		lot = 10
	}
	stocks := []Stock{{Ticker: "A", Lot: lot}}
	if scenario == "implicit_account_cache" {
		stocks[0].Lot = 0
		cache := filepath.Join(data, "fa5065a8-9abe-466c-95a0-4eed6043bc44", "figi_cache.json")
		if err := os.MkdirAll(filepath.Dir(cache), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cache, []byte(`{"A":{"lot":10}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var configuration any = stocks
	if scenario == "object_config" {
		configuration = map[string]any{"stocks": stocks}
	}
	config, err := json.Marshal(configuration)
	if err != nil {
		t.Fatal(err)
	}
	if scenario == "malformed_config" {
		config = []byte(`{"stocks":`)
	}
	if err := os.WriteFile("config.json", config, 0600); err != nil {
		t.Fatal(err)
	}
	loc := time.FixedZone("MSK", 3*3600)
	day := time.Now().In(loc).AddDate(0, 0, -10)
	at := time.Date(day.Year(), day.Month(), day.Day(), 10, 0, 0, 0, loc)
	until := at.Add(500 * 5 * time.Minute)
	decl, err := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: lot, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: until})
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := marketmeta.Declared(decl, until.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	profile := basketResearchDeclaration{Schema: basketResearchRequestSchema, Mode: "BACKTEST", MaxDrawdown: .1,
		Liquidity: &backtest.BasketLiquidity{Participation: .001, Availability: .5, EntryPriceBoundPct: .002},
		Metadata:  map[string][]json.RawMessage{"A": {metadata.Artifact()}}}
	// This engineering-only calendar makes the positive control valid; it
	// makes no statement about actual MOEX trading hours.
	calendar := sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR"}
	for cursor := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, loc); !cursor.After(until); cursor = cursor.AddDate(0, 0, 1) {
		calendar.Records = append(calendar.Records, sessioncalendar.Record{Day: cursor.Format("2006-01-02"), Ticker: "A",
			KnownAt: at.Add(-time.Hour), PublishedAt: at.Add(-2 * time.Hour),
			SourceURL: "https://example.test/synthetic-tsr1-calendar", SourceSHA256: researchstore.Hash([]byte("synthetic TSR1 calendar")),
			Phases: []sessioncalendar.Phase{{From: cursor, Until: cursor.AddDate(0, 0, 1), Mode: sessioncalendar.Continuous}}})
	}
	profile.Calendar, err = json.Marshal(calendar)
	if err != nil {
		t.Fatal(err)
	}
	if scenario == "missing_metadata" {
		profile.Metadata = nil
	}
	raw, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	store, storeRoot := testBasketResearchSession(t, raw)
	if scenario == "store_unavailable" {
		if err := os.Rename(filepath.Join(storeRoot, "objects"), filepath.Join(storeRoot, "saved-objects")); err != nil {
			t.Fatal(err)
		}
	}
	if scenario != "empty_history" && scenario != "malformed_config" {
		files := map[string]*bytes.Buffer{}
		for index := 0; index < 500; index++ {
			stamp := at.Add(time.Duration(index) * 5 * time.Minute)
			name := filepath.Join(simRawRoot, stamp.Format("2006/01/02"), "A.txt")
			if files[name] == nil {
				files[name] = new(bytes.Buffer)
			}
			fmt.Fprintf(files[name], "%s\t100\t101\t99\t100\t200000\t@raw:{\"schema\":\"raw_ohlcv_shares_v2\",\"intervalMinutes\":5}\n", stamp.Format(time.RFC3339))
		}
		for name, content := range files {
			if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(name, content.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return data, store, storeRoot
}

func TestTuneSimulationAdmission(t *testing.T) {
	for _, scenario := range []string{"empty_history", "malformed_config", "missing_metadata", "store_unavailable", "implicit_account_cache", "object_config", "explicit_config_lot", "valid_lot_one"} {
		t.Run(scenario, func(t *testing.T) {
			data, store, _ := simulationAdmissionFixture(t, scenario)
			err := runTuneSim(data, 30)
			positive := scenario == "object_config" || scenario == "explicit_config_lot" || scenario == "valid_lot_one"
			if !positive {
				for _, name := range []string{"sim-history.json", "tune-config-sim.json"} {
					raw, readErr := os.ReadFile(filepath.Join(data, "tune", name))
					if readErr != nil || string(raw) != "previous verified output\n" {
						t.Errorf("rejected run replaced prior %s: %q %v", name, raw, readErr)
					}
				}
				if err == nil {
					t.Fatal("invalid/unrecorded simulation was announced as a completed run")
				}
				if scenario == "missing_metadata" && !strings.Contains(err.Error(), "metadata") {
					t.Fatal("original input rejection reason was lost", err)
				}
				return
			}
			if err != nil {
				t.Fatal("valid explicitly declared synthetic run failed", err)
			}
			ids, err := store.List(10)
			if err != nil || len(ids) != 1 {
				t.Fatal("simulation lacks one recorded attempt", ids, err)
			}
			state, err := store.Inspect(ids[0])
			if err != nil || state.State != "TESTED" || state.Inputs == nil || state.Terminal == nil {
				reason := ""
				if state.Terminal != nil && state.Terminal.ResultHash != "" {
					if saved, readErr := store.Object(state.Terminal.ResultHash); readErr == nil {
						var result backtest.BasketResult
						if json.Unmarshal(saved, &result) == nil {
							reason = result.Full.InputError
						}
					}
				}
				t.Fatal("published simulation has no tested research terminal", state.State, reason, err)
			}
			raw, err := store.Object(state.Inputs.Objects["observations"])
			if err != nil {
				t.Fatal(err)
			}
			var stocks []basketStockCapture
			if json.Unmarshal(raw, &stocks) != nil || len(stocks) != 1 || len(stocks[0].Candles) != 500 {
				t.Fatal("configured history was ignored", string(raw))
			}
			wantLot := 10
			if scenario == "valid_lot_one" {
				wantLot = 1
			}
			if stocks[0].Lot != wantLot {
				t.Fatal("explicit configured lot was replaced", stocks[0].Lot, wantLot)
			}
			summary := loadSimHistory(data)
			if summary == nil || summary.Trades != 0 || summary.PnL != 0 {
				t.Fatal("synthetic flat-price control changed", summary)
			}
		})
	}
}
