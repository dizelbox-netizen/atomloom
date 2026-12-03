package researchactivity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func priceFixture(t *testing.T, root string, stage bool, mutate func(map[string]any, map[string]any)) Input {
	t.Helper()
	h := strings.Repeat("a", 64)
	code := activityJSON(t, map[string]string{"attribution.py": h})
	cell := map[string]any{"Window": "A", "From": "2023-01-01T00:00:00+03:00", "Until": "2023-05-01T00:00:00+03:00", "Trades": 1, "ObservationsHash": h, "ParametersHash": h, "ResultHash": h}
	reg := map[string]any{"id": "synthetic", "cells": []any{cell}, "rules": map[string]any{"horizons_minutes": []int{15}}}
	r := map[string]any{"schema": "saved-entry-price-markout-v1", "status": "DESCRIPTIVE_DIAGNOSTIC", "research_id": "synthetic", "source_id": Hash(code), "source_go_code_id": h, "saved_cycles": 1, "new_financial_runs": 0, "optimization_passes": 0, "broker_calls": 0, "trader_restarts": 0, "previously_viewed_data": true, "validated_oos": false, "execution_authorized": false, "live_approved": false}
	if stage {
		r["schema"] = "saved-entry-stage-attribution-v1"
		r["prices_are_executable_orders"] = false
		r["horizon_minutes_after_fill"] = 15
		r["means_are_equal_cycle_weighted"] = true
		r["denominator"] = "original_signal_close"
		metrics := map[string]PriceMetric{}
		for key, value := range map[string]string{"request_minus_signal": "100", "open_minus_request": "100", "high_minus_open": "200", "paid_minus_high": "100", "terminal_minus_paid": "500", "terminal_minus_signal": "1000", "paid_minus_close": "200", "high_minus_close": "100", "terminal_minus_fill_close": "700", "paid_minus_signal": "500"} {
			metrics[key] = PriceMetric{value, value}
		}
		r["windows"] = []any{map[string]any{"window": "A", "from_inclusive": cell["From"], "until_exclusive": cell["Until"], "data_id": h, "parameters_id": h, "result_id": h, "cycles": 1, "eligible_cycles": 1, "censored_cycles": 0, "metrics": metrics}}
	} else {
		r["controls_are_executable_strategy"] = false
		r["results"] = []any{map[string]any{"window": "A", "horizon_minutes": 15, "source_data_id": h, "parameters_id": h, "source_result_id": h, "total_cycles": 1, "eligible_cycles": 1, "censored_cycles": 0, "mean_raw_bps": 1, "mean_control_bps": 2, "mean_excess_bps": -1, "confidence": map[string]any{"low_bps": -3, "high_bps": 1, "issue": ""}}}
	}
	if mutate != nil {
		mutate(r, reg)
	}
	rawReg := activityJSON(t, reg)
	previousSource := Hash(code)
	code = activityJSON(t, map[string]string{"attribution.py": h, "registration.json": Hash(rawReg)})
	if r["unbound_code"] == true {
		delete(r, "unbound_code")
		code = activityJSON(t, map[string]string{"attribution.py": h, "registration.json": strings.Repeat("b", 64)})
	}
	if r["source_id"] == previousSource {
		r["source_id"] = Hash(code)
	}
	r["registration_sha256"] = Hash(rawReg)
	return activitySpec(t, root, "DIAGNOSTIC", map[string][]byte{"result": activityJSON(t, r), "code": code, "registration": rawReg}, nil)
}

func TestEntryPriceStudiesSnapshotAndCounts(t *testing.T) {
	for _, stage := range []bool{false, true} {
		t.Run(map[bool]string{false: "markout", true: "stage"}[stage], func(t *testing.T) {
			root := t.TempDir()
			in := priceFixture(t, root, stage, nil)
			e, err := Publish(root, in, time.Now().UTC())
			if err != nil {
				t.Fatal(err)
			}
			if e.Facts.Scope != "SAVED_ENTRY_PRICE_DIAGNOSTICS" || e.Facts.PriceStudy.Cycles != 1 || len(e.Facts.Runs) != 0 || e.State != "RECORDED_DIAGNOSTIC" {
				t.Fatal(e)
			}
			activityWrite(t, root, in.Sources["result"].Path, []byte("changed producer"))
			view, err := Load(root, 0, 10, "DIAGNOSTIC", time.Now().UTC())
			if err != nil || view.State != "RECORDED" || view.ExecutionAuthorized || view.ValidatedOOS || view.LiveApproved || view.Items[0].Facts.PriceStudy.Cycles != 1 {
				t.Fatal(view, err)
			}
		})
	}
}

func TestEntryPriceStudiesRejectInvalidEvidence(t *testing.T) {
	for _, stage := range []bool{false, true} {
		for _, key := range []string{"source", "missing-code", "missing-registration", "unbound-code", "authority", "missing-safety", "run-count", "cycles", "viewed", "foreign-data", "duplicate-window", "wrong-mean"} {
			t.Run(map[bool]string{false: "markout", true: "stage"}[stage]+"/"+key, func(t *testing.T) {
				root := t.TempDir()
				in := priceFixture(t, root, stage, func(r, reg map[string]any) {
					switch key {
					case "unbound-code":
						r["unbound_code"] = true
					case "source":
						r["source_id"] = strings.Repeat("b", 64)
					case "authority":
						r["nested"] = map[string]any{"live_approved": true}
					case "missing-safety":
						delete(r, "broker_calls")
					case "run-count":
						r["new_financial_runs"] = 1
					case "cycles":
						r["saved_cycles"] = 2
					case "viewed":
						r["previously_viewed_data"] = false
					case "duplicate-window":
						reg["cells"] = append(reg["cells"].([]any), reg["cells"].([]any)[0])
					case "foreign-data":
						if stage {
							r["windows"].([]any)[0].(map[string]any)["data_id"] = strings.Repeat("b", 64)
						} else {
							r["results"].([]any)[0].(map[string]any)["source_data_id"] = strings.Repeat("b", 64)
						}
					case "wrong-mean":
						if stage {
							r["windows"].([]any)[0].(map[string]any)["metrics"].(map[string]PriceMetric)["terminal_minus_signal"] = PriceMetric{"999", "1000"}
						} else {
							r["results"].([]any)[0].(map[string]any)["mean_excess_bps"] = 5
						}
					}
				})
				if key == "missing-code" {
					delete(in.Sources, "code")
				}
				if key == "missing-registration" {
					delete(in.Sources, "registration")
				}
				if _, err := Publish(root, in, time.Now().UTC()); err == nil {
					t.Fatal("invalid diagnostic accepted")
				}
			})
		}
	}
}

func TestEntryMarkoutMissingIntervalsAndCensoring(t *testing.T) {
	root := t.TempDir()
	in := priceFixture(t, root, false, func(r, reg map[string]any) {
		row := r["results"].([]any)[0].(map[string]any)
		row["eligible_cycles"] = 0
		row["censored_cycles"] = 1
		row["mean_raw_bps"] = nil
		row["mean_control_bps"] = nil
		row["mean_excess_bps"] = nil
		row["confidence"] = map[string]any{"low_bps": nil, "high_bps": nil, "issue": "insufficient_dates"}
	})
	e, err := Publish(root, in, time.Now().UTC())
	if err != nil || e.Facts.PriceStudy.Markouts[0].Raw != nil || e.Facts.PriceStudy.Markouts[0].Censored != 1 {
		t.Fatal(e, err)
	}
}

func TestEntryMarkoutRejectsUnregisteredHorizon(t *testing.T) {
	root := t.TempDir()
	in := priceFixture(t, root, false, func(r, reg map[string]any) { r["results"].([]any)[0].(map[string]any)["horizon_minutes"] = 30 })
	if _, err := Publish(root, in, time.Now().UTC()); err == nil {
		t.Fatal("unregistered horizon")
	}
}

func TestEntryStageRejectsMissingMetricAndNegativePenalty(t *testing.T) {
	for _, key := range []string{"missing", "negative", "median", "denominator"} {
		t.Run(key, func(t *testing.T) {
			root := t.TempDir()
			in := priceFixture(t, root, true, func(r, reg map[string]any) {
				metrics := r["windows"].([]any)[0].(map[string]any)["metrics"].(map[string]PriceMetric)
				switch key {
				case "missing":
					delete(metrics, "high_minus_open")
				case "negative":
					metrics["paid_minus_high"] = PriceMetric{"-1", "1"}
				case "median":
					metrics["high_minus_open"] = PriceMetric{"200", "NaN"}
				case "denominator":
					r["denominator"] = "paid_price"
				}
			})
			if _, err := Publish(root, in, time.Now().UTC()); err == nil {
				t.Fatal("invalid metric accepted")
			}
		})
	}
}

func TestEntryPriceStudiesActualSavedDiagnostics(t *testing.T) {
	root := os.Getenv("ED3_ACTIVITY_ROOT")
	if root == "" {
		t.Skip("pinned diagnostic fixtures require isolated runner")
	}
	for _, name := range []string{"ed2", "ed3"} {
		raw, err := os.ReadFile(filepath.Join(root, "research/imports", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		in, err := ParseInput(raw)
		if err != nil {
			t.Fatal(err)
		}
		e, err := Publish(root, in, time.Now().UTC())
		if err != nil {
			t.Fatal(name, err)
		}
		d := e.Facts.PriceStudy
		if d.Cycles != 715 || (name == "ed2" && len(d.Markouts) != 8) || (name == "ed3" && len(d.Stages) != 2) || e.Facts.Diagnosis != nil || len(e.Facts.Runs) != 0 {
			t.Fatal(name, e)
		}
		if raw, _ := json.Marshal(e); strings.Contains(string(raw), `"netRub"`) {
			t.Fatal("price study fabricated monetary returns")
		}
	}
}
