package researchactivity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func signalFixture(t *testing.T, root string, mutate func(map[string]any, map[string]any, map[string]SignalGroup)) Input {
	t.Helper()
	i := func(v int) *int { return &v }
	f := func(v float64) *float64 { return &v }
	h := strings.Repeat("a", 64)
	group := func(n, eligible int) SignalGroup {
		g := SignalGroup{Observations: i(n), Eligible: i(eligible), Censored: i(n - eligible), Censoring: map[string]int{}, Dates: i(0), PortfolioReturn: json.RawMessage("null")}
		if n > eligible {
			g.Censoring["target_missing"] = n - eligible
		}
		if eligible > 0 {
			g.Dates = i(1)
			g.Raw = f(1)
			g.Median = f(1)
			g.Control = f(2)
			g.Excess = f(-1)
			g.HurdleFraction = f(.05)
		}
		return g
	}
	groups := map[string]SignalGroup{"all_logged_admissions": group(4, 3), "scheduled": group(3, 2), "rejected_before_schedule": group(1, 1), "scheduled_without_request": group(1, 0), "requested_with_fill": group(1, 1), "requested_without_fill": group(1, 1)}
	reg := map[string]any{"id": "synthetic-signal-cohort", "cells": []any{map[string]any{"Window": "A", "From": "2023-01-01T00:00:00+03:00", "Until": "2023-05-01T00:00:00+03:00", "ObservationsHash": h, "ParametersHash": h, "ResultHash": h, "Trades": 1}}, "rules": map[string]any{"horizon_minutes": 15, "bootstrap_replicates": 4096, "bootstrap_seed": 88941, "nominal_family_tests": 2, "minimum_entry_dates": 30}}
	confidence := SignalConfidence{Issue: "insufficient_dates", Method: "circular-moving-date-block-percentile", Block: 5, Replicates: 4096, Seed: 88941, Family: 2, Coverage: f(.95), Dates: i(1), MarketDates: i(1), Valid: i(0)}
	row := map[string]any{"window": "A", "from_inclusive": "2023-01-01T00:00:00+03:00", "until_exclusive": "2023-05-01T00:00:00+03:00", "data_id": h, "parameters_id": h, "result_id": h, "groups": groups, "primary_confidence": confidence}
	r := map[string]any{"schema": "saved-signal-cohort-markout-v1", "status": "DESCRIPTIVE_DIAGNOSTIC", "research_id": "synthetic-signal-cohort", "source_go_code_id": h, "saved_cycles": 1, "saved_admission_rows": 4, "new_financial_runs": 0, "optimization_passes": 0, "broker_calls": 0, "trader_restarts": 0, "previously_viewed_data": true, "validated_oos": false, "execution_authorized": false, "live_approved": false, "controls_are_executable_strategy": false, "means_are_equal_signal_weighted": true, "horizon_minutes_after_signal": 15, "windows": []any{row}}
	if mutate != nil {
		mutate(r, reg, groups)
	}
	rawReg := activityJSON(t, reg)
	code := activityJSON(t, map[string]string{"cohort.py": h, "registration.json": Hash(rawReg)})
	r["source_id"] = Hash(code)
	r["registration_sha256"] = Hash(rawReg)
	return activitySpec(t, root, "DIAGNOSTIC", map[string][]byte{"result": activityJSON(t, r), "registration": rawReg, "code": code}, nil)
}

func TestSignalCohortSnapshotNeverAddsPortfolioRuns(t *testing.T) {
	root := t.TempDir()
	in := signalFixture(t, root, nil)
	e, err := Publish(root, in, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if e.State != "RECORDED_DIAGNOSTIC" || e.Facts.PriceStudy.Signals != 4 || e.Facts.PriceStudy.Cycles != 1 || e.Facts.PriceStudy.Method != "SIGNAL_COHORT_MARKOUT" || len(e.Facts.Runs) != 0 {
		t.Fatal(e)
	}
	activityWrite(t, root, in.Sources["result"].Path, []byte("producer changed"))
	view, err := Load(root, 0, 10, "DIAGNOSTIC", time.Now().UTC())
	if err != nil || view.State != "RECORDED" || view.Items[0].Facts.PriceStudy.Signals != 4 || view.ValidatedOOS || view.LiveApproved || view.ExecutionAuthorized {
		t.Fatal(view, err)
	}
}

func TestSignalCohortRejectsInvalidProducer(t *testing.T) {
	for _, key := range []string{"group-missing", "unknown-group", "counts", "means", "weighted-partition", "fabricated-return", "object-return", "censoring", "signal-total", "unregistered-horizon", "filled-cycles", "confidence-count", "confidence-seed", "confidence-value", "authority"} {
		t.Run(key, func(t *testing.T) {
			root := t.TempDir()
			in := signalFixture(t, root, func(r, reg map[string]any, groups map[string]SignalGroup) {
				row := r["windows"].([]any)[0].(map[string]any)
				g := groups["requested_with_fill"]
				switch key {
				case "group-missing":
					delete(groups, "scheduled")
				case "unknown-group":
					groups["unexpected"] = g
				case "counts":
					*g.Eligible = 2
				case "means":
					*g.Excess = 99
				case "weighted-partition":
					*g.Raw = 2
					*g.Excess = 0
				case "fabricated-return":
					g.PortfolioReturn = json.RawMessage("5")
					groups["requested_with_fill"] = g
				case "object-return":
					g.PortfolioReturn = json.RawMessage("{}")
					groups["requested_with_fill"] = g
				case "censoring":
					g.Censoring["target_missing"] = 1
				case "signal-total":
					r["saved_admission_rows"] = 5
				case "unregistered-horizon":
					reg["rules"].(map[string]any)["horizon_minutes"] = 30
				case "filled-cycles":
					reg["cells"].([]any)[0].(map[string]any)["Trades"] = 2
					r["saved_cycles"] = 2
				case "authority":
					r["validated_oos"] = true
				case "confidence-count":
					c := row["primary_confidence"].(SignalConfidence)
					*c.Dates = 2
				case "confidence-seed":
					c := row["primary_confidence"].(SignalConfidence)
					c.Seed = 1
					row["primary_confidence"] = c
				case "confidence-value":
					c := row["primary_confidence"].(SignalConfidence)
					v := float64(0)
					c.Low = &v
					row["primary_confidence"] = c
				}
			})
			if _, err := Publish(root, in, time.Now().UTC()); err == nil {
				t.Fatal("invalid signal diagnosis accepted")
			}
		})
	}
}

func TestSignalGroupRequiresExplicitNullReturn(t *testing.T) {
	i := func(v int) *int { return &v }
	g := SignalGroup{Observations: i(0), Eligible: i(0), Censored: i(0), Dates: i(0)}
	if validSignalGroup(g) {
		t.Fatal("absent return is not explicit diagnostic null")
	}
	g.PortfolioReturn = json.RawMessage("null")
	if !validSignalGroup(g) {
		t.Fatal("empty diagnostic group with explicit null rejected")
	}
}

func TestSignalCohortActualSavedReport(t *testing.T) {
	root := os.Getenv("ED4_ACTIVITY_ROOT")
	if root == "" {
		t.Skip("pinned ED4 fixture requires isolated runner")
	}
	raw, err := os.ReadFile(filepath.Join(root, "research/imports/ed4.json"))
	if err != nil {
		t.Fatal(err)
	}
	in, err := ParseInput(raw)
	if err != nil {
		t.Fatal(err)
	}
	e, err := Publish(root, in, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	d := e.Facts.PriceStudy
	if d.Signals != 22502 || d.Cycles != 715 || len(d.SignalWindows) != 2 || len(e.Facts.Runs) != 0 {
		t.Fatal(e)
	}
	if *d.SignalWindows[0].Groups["all_logged_admissions"].Eligible != 11276 || *d.SignalWindows[1].Groups["all_logged_admissions"].Eligible != 9264 {
		t.Fatal("censoring lost", d)
	}
}
