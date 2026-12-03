package main

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/backtest"
)

func TestTuneSimulationConfiguredInputs(t *testing.T) {
	for _, scenario := range []string{"selected_paths_and_limits", "selected_cache", "missing_position_limit", "missing_selected_cache", "explicit_empty_cache"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := "valid_lot_one"
			if scenario == "selected_cache" || scenario == "explicit_empty_cache" {
				fixture = "implicit_account_cache"
			}
			data, store, _ := simulationAdmissionFixture(t, fixture)
			set := func(name, value string) {
				if err := flag.CommandLine.Set(name, value); err != nil {
					t.Fatal(err)
				}
			}
			switch scenario {
			case "selected_paths_and_limits":
				for old, next := range map[string]string{"config.json": "selected.json", simRawRoot: "selected-raw"} {
					if err := os.Rename(old, next); err != nil {
						t.Fatal(err)
					}
				}
				for name, value := range map[string]string{"config": "selected.json", "raw-dir": "selected-raw", "risk-per-trade": ".002", "risk-max-pos-share": ".04", "max-share": ".003", "risk-max-daily-loss": ".01", "commission": ".0007", "spread": ".0006", "slippage": ".0008", "max-positions": "2", "max-order-share": ".015", "risk-use-vol-stop": "false", "risk-stop-pct": ".02", "min-stop-pct": ".02"} {
					set(name, value)
				}
			case "selected_cache":
				set("figi-cache", filepath.Join(data, "fa5065a8-9abe-466c-95a0-4eed6043bc44", "figi_cache.json"))
			case "missing_position_limit":
				set("max-positions", "0")
			case "missing_selected_cache":
				set("figi-cache", "unavailable-cache.json")
			case "explicit_empty_cache":
				set("account", "fa5065a8-9abe-466c-95a0-4eed6043bc44")
				set("figi-cache", "")
			}
			err := runTuneSim(data, 30)
			positive := scenario == "selected_paths_and_limits" || scenario == "selected_cache"
			if !positive {
				if err == nil {
					t.Fatal("unknown settings silently replaced by usable values")
				}
				for _, name := range []string{"sim-history.json", "tune-config-sim.json"} {
					raw, readErr := os.ReadFile(filepath.Join(data, "tune", name))
					if readErr != nil || string(raw) != "previous verified output\n" {
						t.Fatal("failed settings replaced previous output", name, readErr)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			summary := loadSimHistory(data)
			if summary == nil || summary.Status != "TESTED_NOT_VALIDATED_OOS" || summary.InitialCapital != 1_000_000 || summary.Research == nil || summary.Attempt == nil || !summary.Attempt.Recorded || summary.Attempt.State != "TESTED" || summary.Research.AttemptID != summary.Attempt.ID || summary.Attempt.CodeID != store.CodeID() || summary.Research.DeclaredCodeID != store.CodeID() {
				t.Fatal("summary lacks exact research lineage", summary)
			}
			state, err := store.Inspect(summary.Attempt.ID)
			if err != nil || state.Terminal == nil || state.Terminal.Status != "TESTED" || state.EconomicsValidated || state.LiveAuthorized {
				t.Fatal("synthetic software result was promoted", state, err)
			}
			if scenario == "selected_paths_and_limits" {
				raw, err := store.Object(state.Inputs.Objects["parameters"])
				if err != nil {
					t.Fatal(err)
				}
				var parameters backtest.BasketParams
				if json.Unmarshal(raw, &parameters) != nil || parameters.MaxPositions != 2 || parameters.Risk.PerTradeRisk != .002 || parameters.Risk.MaxPosShare != .003 || parameters.Risk.MaxDailyLoss != .01 || parameters.Cost.CommissionPct != .0007 || parameters.Cost.SpreadPct != .0006 || parameters.Cost.SlippagePct != .0008 || parameters.Risk.UseVolStop || parameters.Risk.StopPct != .02 || parameters.MinStopPct != .02 || parameters.MaxOrderShare != .015 {
					t.Fatal("recorded execution/risk settings differ from selected values", string(raw))
				}
			}
		})
	}
}

// The runner supplies a separately built native executable. An ordinary unit
// invocation skips only this subprocess test, never claims it actually ran.
func TestTuneSimulationNativeCLI(t *testing.T) {
	binary := os.Getenv("TRADERTIP_TSR1_BINARY")
	if binary == "" {
		t.Skip("native CLI must be supplied by the isolated TSR1 runner")
	}
	data, store, storeRoot := simulationAdmissionFixture(t, "valid_lot_one")
	if err := os.Rename("config.json", "selected.json"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(simRawRoot, "selected-raw"); err != nil {
		t.Fatal(err)
	}
	manifest, archive, codeID := basketRegistrySource(t)
	request := basketSessionRequest{Schema: "basket-research-session-v1", Mode: "BACKTEST", Store: storeRoot,
		SourceManifest: "source.json", SourceArchive: "source.tar.gz", CodeID: codeID}
	session, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string][]byte{"source.json": manifest, "source.tar.gz": archive, "session.json": session, "profile.json": basketResearchConfig.Snapshot()} {
		if err := os.WriteFile(name, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	asOf := time.Now().Format(time.RFC3339Nano)
	command := exec.CommandContext(ctx, binary, "--tune-sim-days=30", "--config=selected.json", "--raw-dir=selected-raw", "--data="+data,
		"--tune-sim-asof="+asOf,
		"--max-positions=3", "--risk-max-drawdown=0.1", "--risk-config=", "--figi-cache=", "--token-file=unavailable-token-file",
		"--basket-research-profile=profile.json", "--basket-research-session=session.json")
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatal("native isolated BACKTEST CLI failed", err, string(output))
	}
	summary := loadSimHistory(data)
	if summary == nil || summary.Attempt == nil || summary.Research == nil || summary.Status != "TESTED_NOT_VALIDATED_OOS" {
		t.Fatal("CLI ignored selected inputs or lacks research lineage", summary)
	}
	if summary.Window == nil || summary.Evaluation == nil || summary.Window.AsOf.Format(time.RFC3339Nano) != asOf || summary.Window.RequestedDays != 30 || summary.Evaluation.EvaluationRows != 500 {
		t.Fatal("native CLI period/cutoff not bound to publication", summary)
	}
	state, err := store.Inspect(summary.Attempt.ID)
	if err != nil || state.State != "TESTED" || state.LiveAuthorized || state.EconomicsValidated {
		t.Fatal("native result lacks independent inspection", state, err)
	}
	event, err := json.Marshal(map[string]any{"schema": "tsr1-native-cli-software-v1", "exitCode": 0,
		"state": state.State, "configuredRaw": "selected-raw", "configuredStocks": "selected.json",
		"rows": 500, "trades": summary.Trades, "pnl": summary.PnL, "synthetic": true,
		"codeID": store.CodeID(), "attemptID": summary.Attempt.ID, "economicsValidated": false, "liveAuthorized": false,
		"sourceScope": "explicit synthetic fixture source declaration, not binary attestation"})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("TSR1_NATIVE_CLI=" + string(event))
}
