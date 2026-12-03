package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/researchstore"
)

func TestScheduledRejectedPolicyReadsOnlyTheBoundPortfolio(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pilot := filepath.Join(root, "data", "sandbox-tests", "SFB1", "pilot-20261118")
	output, launch := filepath.Join(pilot, "rejected-policy"), "session-fixture"
	id := strings.Repeat("a", 64)
	account := &admissionIdentityBroker{account: "sandbox-fixture"}
	d := &dashboard{eng: &Engine{}, br: account, researchRoot: root}
	get := func(method, remote, suffix string, want int) scheduledPolicyView {
		t.Helper()
		r := httptest.NewRequest(method, "/api/tune/rejected-policy"+suffix, nil)
		r.RemoteAddr = remote
		response := httptest.NewRecorder()
		d.handler().ServeHTTP(response, r)
		if response.Code != want || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected response: %d %s", response.Code, response.Body)
		}
		var view scheduledPolicyView
		if want == http.StatusOK && json.Unmarshal(response.Body.Bytes(), &view) != nil {
			t.Fatal("expected a JSON report view")
		}
		return view
	}
	const local = "127.0.0.1:45678"
	if got := get(http.MethodGet, local, "", http.StatusOK); got.Status != "awaiting_report" {
		t.Fatalf("missing report gave %q", got.Status)
	}
	get(http.MethodPost, local, "", http.StatusMethodNotAllowed)
	get(http.MethodGet, "192.0.2.1:45678", "", http.StatusForbidden)
	get(http.MethodGet, local, "?report=other", http.StatusBadRequest)
	get(http.MethodGet, local, "?ticker=BSPB&ticker=FESH", http.StatusBadRequest)
	get(http.MethodGet, local, "?ticker=..%2F&offset=0", http.StatusBadRequest)
	get(http.MethodGet, local, "?offset=13", http.StatusBadRequest)
	get(http.MethodGet, local, "?day=2026-02-29", http.StatusBadRequest)
	get(http.MethodGet, local, "?day=2026-12-1", http.StatusBadRequest)
	get(http.MethodGet, local, "?day=2026-12-01&day=2026-12-02", http.StatusBadRequest)

	write := func(path string, value any) []byte {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return raw
	}
	captured := time.Now().Add(-time.Second)
	date := decisionAuditDate(captured)
	previous := decisionAuditDate(captured.AddDate(0, 0, -1))
	started := write(filepath.Join(pilot, "dashboard-release", launch, "started.json"), map[string]any{
		"accountSHA256": submissionAccountSHA256(account), "at": captured.Add(-time.Hour),
	})
	report := map[string]any{"schema": "sandbox-rejected-policy-walk-forward-v1", "scope": "sampled_rejections_single_account",
		"status": "collecting_development_dates", "beforeDateMSK": date, "executionAuthorized": false,
		"capitalRub": 1_000_000, "observedDates": map[string]int{previous: 102, date: 25},
		"verifiedBookPairsByDate": map[string]int{previous: 59, date: 6}, "developmentDates": []string{previous},
		"requiredDevelopmentDays": 5, "requiredTestDays": 5, "requiredTestCloses": 12,
	}
	runPath := filepath.Join(output, "runs", id+".json")
	publish := func() {
		body := write(runPath, map[string]any{"schema": scheduledPolicySchema, "inputID": id, "report": report,
			"snapshots": []any{map[string]any{"launch": launch, "through": captured,
				"launchIdentity": map[string]string{"launchSHA256": researchstore.Hash(started)}}}})
		write(filepath.Join(output, "latest.json"), map[string]any{"schema": scheduledPolicySchema, "inputID": id,
			"beforeDateMSK": date, "status": report["status"], "executionAuthorized": false, "reportSHA256": researchstore.Hash(body)})
	}
	publish()
	view := get(http.MethodGet, local, "", http.StatusOK)
	if view.Status != "collecting_development_dates" || view.Observations != 127 || view.BookPairs != 65 ||
		view.ReportID != id || !view.ReadOnly || view.ExecutionAuthorized || view.Rule != nil || len(view.Modes) != 0 {
		t.Fatalf("unexpected collecting view: %+v", view)
	}
	filters := make(map[string]map[string]any)
	for _, filter := range rejectedResearchFilters {
		filters[filter] = map[string]any{"gainRub": "0", "lossRub": "0"}
	}
	filters["режим"] = map[string]any{"observations": 127, "positive": 1, "negative": 2,
		"noEntry": 49, "unresolved": 75, "gainRub": "5.05", "lossRub": "14.73"}
	report["sampledOutcomesByFilter"] = filters
	publish()
	view = get(http.MethodGet, local, "", http.StatusOK)
	if len(view.Filters) != len(rejectedResearchFilters) || view.Filters[0].NoEntry != 49 ||
		view.Filters[0].Unresolved != 75 || view.Filters[0].GainRub != 5.05 || view.Filters[0].LossRub != 14.73 {
		t.Fatalf("unexpected filter outcomes: %+v", view.Filters)
	}
	filters["режим"]["noEntry"] = 50
	publish()
	if got := get(http.MethodGet, local, "", http.StatusOK); got.Status != "unverified_report" {
		t.Fatalf("inconsistent filter counts were displayed: %+v", got)
	}
	filters["режим"]["noEntry"] = 49
	replay := map[string]any{"observations": 40, "excluded": 40, "replaySHA256": strings.Repeat("b", 64),
		"excludedByNextFilter": map[string]int{"боковик-тренд": 37, "режим": 3}}
	report["verifiedHardSidewaysReplay"] = replay
	publish()
	view = get(http.MethodGet, local, "", http.StatusOK)
	if view.SidewaysReplay == nil || view.SidewaysReplay.Excluded != 40 || view.SidewaysReplay.NextFilters["боковик-тренд"] != 37 {
		t.Fatalf("verified replay was not included: %+v", view.SidewaysReplay)
	}
	replay["excluded"] = 39
	publish()
	if got := get(http.MethodGet, local, "", http.StatusOK); got.Status != "unverified_report" || got.SidewaysReplay != nil {
		t.Fatalf("inconsistent replay counts were displayed: %+v", got)
	}
	replay["excluded"] = 40
	counts := map[string]int{"missed_gain": 0, "avoided_loss": 0, "flat": 0, "no_fill": 0,
		"execution_unknown": 0, "other_block": 127, "replay_unknown": 0}
	decisions := make([]scheduledPolicyDecision, 127)
	for i := range decisions {
		ticker := "FESH"
		if i >= 110 {
			ticker = "BSPB"
		}
		at := captured.Add(-time.Duration(i) * time.Minute)
		decisions[i] = scheduledPolicyDecision{
			ID: researchstore.Hash([]byte(at.String())), Ticker: ticker, At: at, Filter: "режим",
			Status: "other_block", OriginalReason: "Фильтр боковика закрыл вход", Reason: "боковик-тренд",
		}
	}
	net := 18.50
	for i := range decisions {
		decisions[i].BookModel = &sampledBookModel{Status: "unresolved", Reason: "entry_book_unavailable"}
	}
	decisions[122].BookModel = &sampledBookModel{Status: "closed", Shares: 20, NetRub: &net}
	partialNet := -0.84
	partial := &sampledPositionExit{SoldShares: 1, RemainingShares: 3, EntryDebitRub: 1024.62,
		ExitCreditRub: 1023.78, NetRub: &partialNet}
	decisions[123].BookModel = &sampledBookModel{Status: "unresolved", Reason: "exit_depth_insufficient", PartialExit: partial}
	report["decisionOutcomes"] = scheduledPolicyDecisionOutcomes{Counts: counts, Decisions: decisions}
	report["decisionReplayCoverage"] = scheduledPolicyReplayCoverage{OtherBlocks: 127}
	publish()
	view = get(http.MethodGet, local, "", http.StatusOK)
	if o := view.DecisionOutcomes; o == nil || len(o.Decisions) != 12 || o.Page.Total != 127 ||
		o.Decisions[0].ID != decisions[0].ID || len(o.Page.Tickers) != 2 || o.Page.Tickers[0] != "BSPB" {
		t.Fatalf("unexpected default decision page: %+v", o)
	}
	view = get(http.MethodGet, local, "?ticker=BSPB&offset=12", http.StatusOK)
	if o := view.DecisionOutcomes; o == nil || len(o.Decisions) != 5 || o.Page.Total != 17 ||
		o.Page.Offset != 12 || o.Page.Ticker != "BSPB" || o.Counts["other_block"] != 127 ||
		o.Page.Summary.Counts["other_block"] != 17 ||
		o.Decisions[0].ID != decisions[122].ID || o.Decisions[0].OriginalReason != "Фильтр боковика закрыл вход" ||
		o.Decisions[0].NetRub != nil || o.Decisions[0].BookModel == nil || o.Decisions[0].BookModel.NetRub == nil ||
		*o.Decisions[0].BookModel.NetRub != net || o.Decisions[0].BookModel.Shares != 20 ||
		o.Decisions[1].BookModel.PartialExit == nil || o.Decisions[1].BookModel.PartialExit.SoldShares != 1 ||
		o.Decisions[1].BookModel.PartialExit.RemainingShares != 3 || o.Decisions[1].BookModel.NetRub != nil {
		t.Fatalf("unexpected ticker decision page: %+v", o)
	}
	chosenDay := decisionAuditDate(decisions[122].At)
	view = get(http.MethodGet, local, "?day="+chosenDay+"&ticker=BSPB", http.StatusOK)
	if o := view.DecisionOutcomes; o == nil || len(o.Decisions) == 0 || o.Page.Day != chosenDay ||
		o.Page.Ticker != "BSPB" || o.Page.Summary.Counts["other_block"] != o.Page.Total {
		t.Fatalf("unexpected day and ticker selection: %+v", o)
	}
	for _, row := range view.DecisionOutcomes.Decisions {
		if row.Ticker != "BSPB" || decisionAuditDate(row.At) != chosenDay {
			t.Fatalf("decision outside the selection: %+v", row)
		}
	}
	decisions[122].BookModel.Reason = "exit_book_unavailable"
	publish()
	if got := get(http.MethodGet, local, "", http.StatusOK); got.Status != "unverified_report" {
		t.Fatalf("closed book model with an unknown exit was displayed: %+v", got)
	}
	decisions[122].BookModel.Reason = ""
	incorrect := partialNet + 1
	partial.NetRub = &incorrect
	publish()
	if got := get(http.MethodGet, local, "", http.StatusOK); got.Status != "unverified_report" {
		t.Fatalf("partial exit with a mismatched cash result was displayed: %+v", got)
	}
	partial.NetRub = &partialNet
	publish()
	view = get(http.MethodGet, local, "?ticker=NORESULT&offset=12", http.StatusOK)
	if o := view.DecisionOutcomes; o == nil || len(o.Decisions) != 0 || o.Page.Total != 0 || o.Page.Offset != 0 ||
		o.Page.Ticker != "NORESULT" {
		t.Fatalf("unexpected empty decision page: %+v", o)
	}
	account.account = "another-sandbox"
	if got := get(http.MethodGet, local, "", http.StatusOK); got.Status != "different_account" || got.ReportID != "" {
		t.Fatalf("different account received a report: %+v", got)
	}
	account.account = "sandbox-fixture"
	account.actualLive = true
	if got := get(http.MethodGet, local, "", http.StatusOK); got.Status != "sandbox_unavailable" || got.ReportID != "" {
		t.Fatalf("live account received a report: %+v", got)
	}
	account.actualLive = false
	write(runPath, map[string]int{"observations": 999})
	if got := get(http.MethodGet, local, "", http.StatusOK); got.Status != "unverified_report" || got.ReportID != "" {
		t.Fatalf("changed report was displayed: %+v", got)
	}
	report["liveApproved"] = true
	publish()
	if got := get(http.MethodGet, local, "", http.StatusOK); got.Status != "unverified_report" {
		t.Fatalf("report with execution claims was displayed: %+v", got)
	}
}

func TestScheduledRejectedPolicySummaryStraddlesMoscowMidnight(t *testing.T) {
	midnight := time.Date(2026, time.November, 30, 21, 0, 0, 0, time.UTC)
	outcomes := scheduledPolicyDecisionOutcomes{Counts: map[string]int{
		"avoided_loss": 2, "missed_gain": 1, "other_block": 13,
	}, GainRub: 12.78, LossRub: 23.35}
	for i := 13; i >= 0; i-- {
		outcomes.Decisions = append(outcomes.Decisions, scheduledPolicyDecision{
			Ticker: "PLZL", At: midnight.Add(time.Duration(i) * time.Minute), Status: "other_block",
		})
	}
	gain, loss, previousLoss := 12.78, -6.52, -16.83
	outcomes.Decisions[0].Status, outcomes.Decisions[0].NetRub = "missed_gain", &gain
	outcomes.Decisions[13].Status, outcomes.Decisions[13].NetRub = "avoided_loss", &loss
	outcomes.Decisions = append(outcomes.Decisions,
		scheduledPolicyDecision{Ticker: "MOEX", At: midnight, Status: "other_block"},
		scheduledPolicyDecision{Ticker: "PLZL", At: midnight.Add(-time.Second), Status: "avoided_loss", NetRub: &previousLoss})

	page := outcomes.page(scheduledPolicyPageQuery{day: "2026-12-01", ticker: "PLZL", offset: 12})
	if len(page.Decisions) != 2 || !page.Decisions[1].At.Equal(midnight) || page.Page.Total != 14 ||
		len(page.Page.Days) != 2 || page.Page.Days[0] != "2026-12-01" || page.Page.Days[1] != "2026-11-30" ||
		len(page.Page.Tickers) != 2 || page.Page.Tickers[0] != "MOEX" {
		t.Fatalf("day and page did not follow Moscow dates: %+v", page.Page)
	}
	summary := page.Page.Summary
	if summary.Counts["missed_gain"] != 1 || summary.Counts["avoided_loss"] != 1 ||
		summary.Counts["other_block"] != 12 || summary.GainRub != gain || summary.LossRub != -loss ||
		page.Counts["avoided_loss"] != 2 || page.LossRub != outcomes.LossRub {
		t.Fatalf("financial summary was paginated, contaminated or replaced globally: %+v", summary)
	}
	older := outcomes.page(scheduledPolicyPageQuery{day: "2026-11-30", offset: 12})
	if older.Page.Total != 1 || older.Page.Offset != 0 || older.Page.Summary.LossRub != -previousLoss {
		t.Fatalf("the previous session lost its final decision: %+v", older.Page)
	}
	empty := outcomes.page(scheduledPolicyPageQuery{day: "2026-11-30", ticker: "MOEX"})
	if len(empty.Decisions) != 0 || empty.Page.Summary.GainRub != 0 || empty.Page.Summary.LossRub != 0 ||
		empty.Page.Summary.Counts["avoided_loss"] != 0 {
		t.Fatalf("empty selection inherited other outcomes: %+v", empty.Page)
	}
}

func TestScheduledRejectedPolicyPreservesAnUnknownPortfolioResult(t *testing.T) {
	readOnly := false
	var p scheduledPolicyReport
	raw := []byte(`{"schema":"sandbox-rejected-policy-walk-forward-v1","scope":"sampled_rejections_single_account",
	  "status":"missing_book_evidence","beforeDateMSK":"2026-11-27","capitalRub":1000000,
	  "observedDates":{"2026-11-26":5},"developmentDates":["2026-11-26"],"currentRuleTestDates":["2026-11-26"],
	  "requiredDevelopmentDays":1,"requiredTestDays":5,"requiredTestCloses":12,
	  "currentRule":{"filter":"min-score","minimumScore":"0.65"},"currentRulePortfolios":{
	  "ordinary":{"entries":2,"closed":1,"fullyClosedNetRub":null,"sampledDrawdownPct":"0.02"},
	  "adaptive":{"entries":1,"closed":1,"fullyClosedNetRub":"-7.11","sampledDrawdownPct":"0.01"},
	  "fixed_2_percent":{"entries":0,"closed":0,"fullyClosedNetRub":"0","sampledDrawdownPct":"0"}}}`)
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	p.ExecutionAuthorized = &readOnly
	p.ReplayCoverage = &scheduledPolicyReplayCoverage{BuyDecisions: 1, OtherBlocks: 2, Unverified: 2}
	view, ok := p.projection(scheduledPolicyView{})
	if !ok || len(view.Modes) != 3 || view.Modes[0].NetRub != nil || view.Modes[1].NetRub == nil || *view.Modes[1].NetRub != -7.11 {
		t.Fatalf("unknown or net P&L changed: %+v", view)
	}
	if view.ReplayCoverage == nil || view.ReplayCoverage.OtherBlocks != 2 {
		t.Fatalf("coverage was lost: %+v", view)
	}
	p.ReplayCoverage.Unverified++
	if _, ok := p.projection(scheduledPolicyView{}); ok {
		t.Fatal("accepted coverage greater than the number of observations")
	}
	p.ReplayCoverage.Unverified--
	p.Status = "missing_replay_evidence"
	missing := 1
	p.TestUnverified = &missing
	if _, ok := p.projection(scheduledPolicyView{}); ok {
		t.Fatal("an incomplete decision replay cannot have a confirmed portfolio total")
	}
	for name, mode := range p.Modes {
		mode.Net = nil
		p.Modes[name] = mode
	}
	view, ok = p.projection(scheduledPolicyView{})
	if !ok || view.Status != p.Status || view.TestUnverified == nil || *view.TestUnverified != 1 ||
		len(view.Modes) != 3 || view.Modes[1].NetRub != nil {
		t.Fatalf("unknown replay result was lost: %+v", view)
	}
	p.Status = "positive_sampled_portfolio_diagnostic"
	if _, ok := p.projection(scheduledPolicyView{}); ok {
		t.Fatal("incomplete decision replay passed the diagnostic")
	}
	p.Status = "insufficient_prospective_evidence"
	view, ok = p.projection(scheduledPolicyView{})
	if !ok || view.Status != p.Status || view.TestDays != 1 || len(view.Modes) != 3 {
		t.Fatalf("expired trial lost its partial result: %+v", view)
	}
	p.Test = []string{"2026-11-27"}
	if _, ok := p.projection(scheduledPolicyView{}); ok {
		t.Fatal("an unfinished date was accepted as test evidence")
	}
}

func TestScheduledRejectedPolicyShowsCostStressAndKeepsUnknownAccountTotal(t *testing.T) {
	raw := `{"schema":"sandbox-rejected-policy-walk-forward-v1","scope":"sampled_rejections_single_account",
	  "status":"collecting_development_dates","beforeDateMSK":"2026-11-28","capitalRub":1000000,
	  "executionAuthorized":false,"observedDates":{"2026-11-26":5,"2026-11-27":1},
	  "verifiedBookPairsByDate":{"2026-11-26":3,"2026-11-27":1},"developmentDates":["2026-11-26","2026-11-27"],
	  "requiredDevelopmentDays":5,"requiredTestDays":5,"requiredTestCloses":12,
	  "sampledCostComparison":{"quotePairs":4,"fromDateMSK":"2026-11-26","throughDateMSK":"2026-11-27","scenarios":{
	  "observed":{"entries":2,"closed":2,"realizedNetRub":"1.20","fullyClosedNetRub":"1.20","sampledDrawdownPct":"0.01"},
	  "double_fee_and_slippage":{"entries":2,"closed":1,"realizedNetRub":"-0.58","fullyClosedNetRub":null,"sampledDrawdownPct":"0.02",
	  "partialExits":{"positions":1,"shares":12,"netRub":"-0.42"}}}}}`
	check := func(body string) (scheduledPolicyView, bool) {
		t.Helper()
		var report scheduledPolicyReport
		if err := json.Unmarshal([]byte(body), &report); err != nil {
			t.Fatal(err)
		}
		return report.projection(scheduledPolicyView{})
	}
	view, ok := check(raw)
	if !ok || view.Rule != nil || view.CostComparison == nil || view.CostComparison.QuotePairs != 4 {
		t.Fatalf("cost comparison was lost or changed admission: %+v", view)
	}
	scenarios := view.CostComparison.Scenarios
	if len(scenarios) != 2 || scenarios[0].NetRub == nil || *scenarios[0].NetRub != 1.20 ||
		scenarios[0].PartialExits != nil || scenarios[1].RealizedNetRub != -.58 || scenarios[1].NetRub != nil ||
		scenarios[1].PartialExits == nil || *scenarios[1].PartialExits != (sampledPartialExits{Positions: 1, Shares: 12, NetRub: -.42}) {
		t.Fatalf("closed trades must not stand in for unknown total: %+v", scenarios)
	}
	for _, change := range [][2]string{
		{`"quotePairs":4`, `"quotePairs":5`},
		{`"fromDateMSK":"2026-11-26"`, `"fromDateMSK":"2026-11-27"`},
		{`"fullyClosedNetRub":null`, `"fullyClosedNetRub":"-0.58"`},
		{`"fullyClosedNetRub":"1.20"`, `"fullyClosedNetRub":"1.21"`},
		{`"realizedNetRub":"1.20"`, `"realizedNetRub":"NaN"`},
		{`"positions":1`, `"positions":2`},
		{`"shares":12`, `"shares":0`},
		{`"positions":1`, `"positions":0`},
		{`"netRub":"-0.42"`, `"netRub":"NaN"`},
	} {
		if _, ok := check(strings.Replace(raw, change[0], change[1], 1)); ok {
			t.Errorf("accepted inconsistent evidence %q", change[1])
		}
	}
}

func TestScheduledRejectedPolicyChecksTheVetoAndTrainingEvidence(t *testing.T) {
	authorized := false
	p := scheduledPolicyReport{
		Schema: "sandbox-rejected-policy-walk-forward-v1", Scope: "sampled_rejections_single_account",
		Status: "collecting_dates_for_current_rule", BeforeDate: "2026-11-28", CapitalRub: 1_000_000,
		ExecutionAuthorized: &authorized, Observed: map[string]int{"2026-11-27": 30},
		Development: []string{"2026-11-27"}, RequiredDevelopment: 1, RequiredTestDays: 5, RequiredTestCloses: 12,
		Rule:                &scheduledPolicyRule{Filter: "режим", Veto: "hard-sideways"},
		ReplayCoverage:      &scheduledPolicyReplayCoverage{BuyDecisions: 25, OtherBlocks: 5},
		DevelopmentEvidence: &scheduledPolicyDevelopmentEvidence{ConfirmedOrders: 24, MaxClosed: 20, RequiredClosures: 20},
	}
	view, ok := p.projection(scheduledPolicyView{})
	if !ok || view.Rule.Veto != "hard-sideways" || view.DevelopmentEvidence.ConfirmedOrders != 24 {
		t.Fatalf("exact rule or evidence lost: %+v", view)
	}
	p.Rule.Veto = "pilot-score"
	if _, ok := p.projection(scheduledPolicyView{}); ok {
		t.Fatal("accepted a veto under the wrong filter")
	}
	p.Rule.Veto = "hard-sideways"
	p.DevelopmentEvidence.MaxClosed = 25
	if _, ok := p.projection(scheduledPolicyView{}); ok {
		t.Fatal("training closures exceeded confirmed orders")
	}
	p.DevelopmentEvidence.MaxClosed = 20
	unselected := p
	unselected.Rule = nil
	unselected.Status = "no_rule_with_complete_positive_development_portfolio"
	unselected.ReplayCoverage = &scheduledPolicyReplayCoverage{BuyDecisions: 23, OtherBlocks: 7}
	if _, ok := unselected.projection(scheduledPolicyView{}); ok {
		t.Fatal("unregistered training counted more orders than the current archive contains")
	}
	p.ReplayCoverage = unselected.ReplayCoverage
	if _, ok := p.projection(scheduledPolicyView{}); !ok {
		t.Fatal("a later report's coverage changed evidence frozen at registration")
	}
	p.DevelopmentEvidence = nil
	if _, ok := p.projection(scheduledPolicyView{}); ok {
		t.Fatal("accepted a new rule without training evidence")
	}
	p.Rule.Veto = ""
	if _, ok := p.projection(scheduledPolicyView{}); !ok {
		t.Fatal("older trial without the optional evidence was rejected")
	}
}

func TestScheduledRejectedDecisionOutcomesRequireMatchingEvidence(t *testing.T) {
	at := time.Now()
	gain, loss := 22.42, -14.73
	outcomes := scheduledPolicyDecisionOutcomes{
		Counts: map[string]int{"missed_gain": 1, "avoided_loss": 1, "flat": 0, "no_fill": 0,
			"execution_unknown": 1, "other_block": 1, "replay_unknown": 1},
		GainRub: gain, LossRub: -loss,
		Decisions: []scheduledPolicyDecision{
			{ID: strings.Repeat("a", 64), At: at, Ticker: "FESH", Filter: "min-score", Status: "replay_unknown"},
			{ID: strings.Repeat("b", 64), At: at.Add(-time.Minute), Ticker: "FESH", Filter: "режим", Status: "other_block", Reason: "боковик-тренд"},
			{ID: strings.Repeat("c", 64), At: at.Add(-2 * time.Minute), Ticker: "LKOH", Filter: "RVOL", Status: "execution_unknown"},
			{ID: strings.Repeat("d", 64), At: at.Add(-3 * time.Minute), Ticker: "FESH", Filter: "обороты", Status: "missed_gain", Shares: 12, NetRub: &gain},
			{ID: strings.Repeat("e", 64), At: at.Add(-4 * time.Minute), Ticker: "RTKM", Filter: "конфликт", Status: "avoided_loss", Shares: 8, NetRub: &loss},
		},
	}
	coverage := &scheduledPolicyReplayCoverage{BuyDecisions: 3, OtherBlocks: 1, Unverified: 1}
	soldNet := 1.25
	outcomes.Decisions[2].Reason = "exit_depth_insufficient"
	outcomes.Decisions[2].PartialExit = &sampledPositionExit{SoldShares: 1, RemainingShares: 3,
		EntryDebitRub: 100.25, ExitCreditRub: 101.50, NetRub: &soldNet}
	if !outcomes.matches(5, coverage) {
		t.Fatal("verified outcomes were rejected")
	}
	outcomes.Decisions[2].NetRub = &soldNet
	if outcomes.matches(5, coverage) {
		t.Fatal("partial sale became a closed position in the financial result")
	}
	outcomes.Decisions[2].NetRub = nil
	outcomes.Decisions[0].NetRub = &gain
	if outcomes.matches(5, coverage) {
		t.Fatal("unverified price movement entered confirmed outcomes")
	}
	outcomes.Decisions[0].NetRub = nil
	outcomes.GainRub += 0.01
	if outcomes.matches(5, coverage) {
		t.Fatal("aggregate gain did not match its executions")
	}
}
