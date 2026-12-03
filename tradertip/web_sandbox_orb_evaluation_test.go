package main

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/researchstore"
)

func TestSandboxORBShowsSealedDevelopmentComparisonWhenAllStrategiesFail(t *testing.T) {
	root := t.TempDir()
	at := orbReviewDevelopmentEnd.Add(time.Hour)
	status := orbEvaluationStatusFixture(at, "DEVELOPMENT_REJECTED")
	status["selected"], status["completed"] = "CASH", 4
	writeORBEvaluationFixture(t, root, "status.json", status)
	selection := orbDevelopmentSelectionFixture("CASH")
	writeORBEvaluationFixture(t, root, "selection.json", selection)

	var payload struct {
		DevelopmentResults []orbEvaluationResult `json:"developmentResults"`
	}
	view := readORBEvaluationView(root, at)
	raw, err := json.Marshal(view)
	if err != nil || json.Unmarshal(raw, &payload) != nil || view.Status != "DEVELOPMENT_REJECTED" ||
		len(payload.DevelopmentResults) != 4 || len(view.Results) != 0 || view.PassesScreen != nil {
		t.Fatalf("missing sealed development financials: %s", raw)
	}
	results := payload.DevelopmentResults
	if got := results[0]; got.Candidate != "ORB_IMMEDIATE" || got.Metrics.NetRub == nil ||
		*got.Metrics.NetRub != -11 || len(got.Rejections) != 2 {
		t.Fatalf("entry economics or rejection was lost: %+v", got)
	}
	if got := results[3]; got.Candidate != "CASH" || got.Metrics.NetRub == nil || *got.Metrics.NetRub != 0 {
		t.Fatalf("cash control was lost: %+v", got)
	}

	for _, tc := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"late selection", func(doc map[string]any) { doc["sealedAt"] = orbReviewIndependentFrom }},
		{"future selection", func(doc map[string]any) { doc["sealedAt"] = at.Add(time.Second) }},
		{"missing control", func(doc map[string]any) { doc["development"] = doc["development"].([]map[string]any)[:3] }},
		{"winner differs", func(doc map[string]any) {
			first := doc["development"].([]map[string]any)[0]
			first["metrics"] = orbSettlementFixture(90, 30, 20, "2026-11-30", "2026-11")
			first["rejections"] = []string{}
		}},
		{"incorrect annualization", func(doc map[string]any) {
			doc["development"].([]map[string]any)[0]["metrics"].(map[string]any)["annualizedNetReturn"] = 2.5
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := orbDevelopmentSelectionFixture("CASH")
			tc.edit(doc)
			writeORBEvaluationFixture(t, root, "selection.json", doc)
			if got := readORBEvaluationView(root, at); got.Status != "INVALID_REPORT" || len(got.Results) != 0 {
				t.Fatalf("invalid development selection was accepted: %+v", got)
			}
		})
	}
}

func TestSandboxORBEvaluationShowsSavedStageWithoutBroker(t *testing.T) {
	d := dashboard{researchRoot: t.TempDir()}
	at := time.Now()
	status := orbEvaluationStatusFixture(at, "WAITING_FOR_DEVELOPMENT_DATES")
	writeORBEvaluationFixture(t, d.researchRoot, "status.json", status)
	out := httptest.NewRecorder()
	d.apiSandboxORB(out, httptest.NewRequest(http.MethodGet, "/api/research/sandbox-orb", nil))
	var view sandboxORBView
	if err := json.Unmarshal(out.Body.Bytes(), &view); err != nil || out.Code != http.StatusOK ||
		view.State != "unavailable" || !view.ReadOnly || view.ExecutionAuthorized ||
		view.Evaluation.Status != "WAITING_FOR_DEVELOPMENT_DATES" || view.Evaluation.Stale ||
		view.Evaluation.DevelopmentFrom != "2026-11-30" || view.Evaluation.DevelopmentThrough != "2026-12-25" ||
		view.Evaluation.IndependentFrom != "2027-01-11" || view.Evaluation.IndependentThrough != "2027-01-22" ||
		view.Evaluation.Results != nil || view.Evaluation.PassesScreen != nil {
		t.Fatalf("saved stage unavailable without a broker: %s, %v", out.Body.Bytes(), err)
	}
	if stale := readORBEvaluationView(d.researchRoot, at.Add(11*time.Minute)); !stale.Stale {
		t.Fatal("old worker status was shown as fresh")
	}
}

func TestSandboxORBEvaluationRequiresBoundComparison(t *testing.T) {
	root := t.TempDir()
	at := orbReviewIndependentUntil
	selection := orbDevelopmentSelectionFixture("ORB_IMMEDIATE")
	selectionID := writeORBEvaluationFixture(t, root, "selection.json", selection)
	status := orbEvaluationStatusFixture(at, "INDEPENDENT_EVALUATION_COMPLETE")
	status["selected"], status["completed"] = "ORB_IMMEDIATE", 3
	writeORBEvaluationFixture(t, root, "status.json", status)

	primary := orbSettlementFixture(1800, 15, 10, "2027-01-11", "2027-01")
	rows := []map[string]any{
		{"candidate": "ORB_IMMEDIATE", "resultSHA256": strings.Repeat("b", 64), "metrics": primary, "rejections": []string{}},
		{"candidate": "ORB_FIXED_2_PERCENT", "resultSHA256": strings.Repeat("c", 64),
			"metrics": map[string]any{"status": "UNSETTLED_PORTFOLIO", "sessions": 10, "initialRub": 1_000_000, "completedTrades": 0}, "rejections": []string{"UNSETTLED_PORTFOLIO"}},
		{"candidate": "CASH", "resultSHA256": strings.Repeat("d", 64),
			"metrics": orbSettlementFixture(0, 0, 10, "2027-01-11", "2027-01"), "rejections": []string{}},
	}
	report := orbEvaluationScopeFixture()
	report["independentPlanSHA256"], report["selectionSHA256"], report["selected"] = strings.Repeat("e", 64), selectionID, "ORB_IMMEDIATE"
	report["independent"] = rows
	report["summary"] = map[string]any{"passesIndependentScreen": true}
	writeORBEvaluationFixture(t, root, "evaluation.json", report)
	view := readORBEvaluationView(root, at)
	if view.PassesScreen == nil || !*view.PassesScreen || len(view.Results) != 3 || view.Results[0].Metrics.NetRub == nil ||
		*view.Results[0].Metrics.NetRub != 1800 || view.Results[1].Metrics.NetRub != nil ||
		view.Results[2].Metrics.NetRub == nil || *view.Results[2].Metrics.NetRub != 0 {
		t.Fatalf("unexpected financial comparison: %+v", view)
	}

	for _, tc := range []struct {
		name string
		file string
		edit func()
	}{
		{"unexpected authority", "evaluation.json", func() { report["executionAuthorized"] = true }},
		{"false profitability", "evaluation.json", func() { primary["netRub"] = -1800 }},
		{"annualization differs", "evaluation.json", func() { primary["annualizedNetReturn"] = 3 }},
		{"changed selection", "selection.json", func() { selection["sealedAt"] = orbReviewDevelopmentEnd.Add(time.Minute) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.edit()
			doc := report
			if tc.file == "selection.json" {
				doc = selection
			}
			writeORBEvaluationFixture(t, root, tc.file, doc)
			if view := readORBEvaluationView(root, at); view.Status != "INVALID_REPORT" || view.Results != nil || view.PassesScreen != nil {
				t.Fatalf("invalid financial report reached the dashboard: %+v", view)
			}
			report["executionAuthorized"], primary["netRub"], selection["sealedAt"] = false, 1800, orbReviewDevelopmentEnd
			primary["annualizedNetReturn"] = math.Expm1(math.Log1p(1800.0/1_000_000) * 252 / 10)
			writeORBEvaluationFixture(t, root, tc.file, doc)
		})
	}
}

func orbSettlementFixture(net float64, count, sessions int, date, month string) map[string]any {
	drawdown := 0.0
	var profitFactor any
	factorState := "no_closed_trades"
	if count > 0 {
		drawdown = .01
		factorState = "finite"
		profitFactor = .9
		if net > 0 {
			profitFactor = 1.2
		}
	}
	return map[string]any{
		"status": "SETTLED", "sessions": sessions, "initialRub": 1_000_000, "netRub": net,
		"annualizedNetReturn": math.Expm1(math.Log1p(net/1_000_000) * 252 / float64(sessions)),
		"maxDrawdown":         drawdown, "completedTrades": count, "profitFactor": profitFactor, "profitFactorState": factorState,
		"worstSession": map[string]any{"date": date, "netRub": math.Min(net, 0)},
		"worstMonth":   map[string]any{"month": month, "netRub": math.Min(net, 0)},
	}
}

func orbDevelopmentSelectionFixture(selected string) map[string]any {
	doc := orbEvaluationScopeFixture()
	doc["selected"], doc["sealedAt"], doc["developmentPlanSHA256"] = selected, orbReviewDevelopmentEnd, strings.Repeat("a", 64)
	row := func(name string, net float64, count int, reasons []string) map[string]any {
		return map[string]any{"candidate": name, "resultSHA256": researchstore.Hash([]byte(name)), "rejections": reasons,
			"metrics": orbSettlementFixture(net, count, 20, "2026-11-30", "2026-11")}
	}
	first := row("ORB_IMMEDIATE", -11, 31, []string{"insufficient_net_after_costs", "profit_factor_below_registered_screen"})
	if selected == "ORB_IMMEDIATE" {
		first = row("ORB_IMMEDIATE", 90, 31, []string{})
	}
	doc["development"] = []map[string]any{
		first, row("ORB_DELAY_ONE_BAR", 3, 12, []string{"insufficient_trades"}),
		row("ORB_HOLD_ONE_BAR", 1, 20, []string{"insufficient_trades"}), row("CASH", 0, 0, []string{}),
	}
	return doc
}

func orbEvaluationScopeFixture() map[string]any {
	return map[string]any{"protocolSHA256": orbReviewProtocol, "executionAuthorized": false, "liveApproved": false, "validatedOOS": false}
}

func orbEvaluationStatusFixture(at time.Time, status string) map[string]any {
	doc := orbEvaluationScopeFixture()
	doc["schema"], doc["observedAt"], doc["status"] = "orbcf1-sandbox-evaluation-status-v1", at, status
	return doc
}

func writeORBEvaluationFixture(t *testing.T, root, name string, value map[string]any) string {
	t.Helper()
	dir := filepath.Join(root, orbEvaluationPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return researchstore.Hash(raw)
}
