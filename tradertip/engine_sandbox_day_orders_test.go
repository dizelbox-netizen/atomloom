package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/filljournal"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
)

type dayOrderTestBroker struct {
	*identityBroker
	observed        []broker.DayOrder
	selectedAccount string
	reportedAccount string
	live            bool
	reads           int
}

type dayOrderLookupBroker struct {
	*dayOrderTestBroker
	lookup func(broker.OrderRequest) (broker.SubmissionObservation, error)
}

func (b *dayOrderLookupBroker) LookupSubmission(_ context.Context, request broker.OrderRequest) (broker.SubmissionObservation, error) {
	return b.lookup(request)
}

func TestSandboxDayOrdersLooksUpOmittedAdmissionAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := proactiveBudgetFixture(t, path)
	b := &identityBroker{t: t, path: path}
	e.br = &dayOrderTestBroker{identityBroker: b}
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 5, Price: 101}, nil); err != nil {
		t.Fatal(err)
	}
	request := b.requests[0]
	exchangeID := "exchange-" + request.RequestID
	calls := 0
	account := "sandbox-fixture"
	id := exchangeID
	reader := &dayOrderLookupBroker{dayOrderTestBroker: &dayOrderTestBroker{identityBroker: b},
		lookup: func(r broker.OrderRequest) (broker.SubmissionObservation, error) {
			calls++
			if r != request {
				t.Fatal("looked up a different request")
			}
			fee := 0.0
			return broker.SubmissionObservation{RequestID: r.RequestID, AccountID: account, RetrievedAt: time.Now().UTC(),
				Order: broker.Order{ID: id, Ticker: r.Ticker, IsBuy: r.IsBuy, Shares: r.Shares, Price: r.Limit, Status: "отменена", Commission: &fee}}, nil
		}}
	restored := proactiveBudgetFixture(t, path)
	restored.br = reader
	restored.RestoreState()
	before := restored.cfg.Proactive.BudgetState()
	for _, tc := range []struct{ account, id, want, finding string }{
		{"sandbox-fixture", exchangeID, "observed", "zero_filled_zero_reported_fee"},
		{"different-account", exchangeID, "identity_mismatch", ""},
		{"sandbox-fixture", "different-order", "identity_mismatch", ""},
	} {
		account, id = tc.account, tc.id
		report, err := restored.inspectSandboxDayOrders(context.Background())
		if err != nil || len(report.Broker.Rows) != 0 || len(report.Rows) != 1 || report.BudgetVerified {
			t.Fatalf("unexpected day report: %+v, %v", report, err)
		}
		row := report.Rows[0]
		got := row.IndividualLookup
		if row.Finding != "local_request_not_in_broker_list" || got == nil || got.Status != tc.want || got.FillComparison != tc.finding {
			t.Fatalf("omitted order result: %+v, lookup=%+v", row, got)
		}
		if tc.want == "observed" {
			if got.Order == nil || got.Order.ID != exchangeID || got.ObservedAt == nil || got.ObservedAt.Before(report.Broker.Through) {
				t.Fatalf("missing separate point-in-time observation: %+v", got)
			}
		} else if got.Order != nil {
			t.Fatal("published details from a conflicting observation")
		}
	}
	if calls != 3 || len(b.requests) != 1 || restored.cfg.Proactive.BudgetState() != before || before.Entries != 1 {
		t.Fatal("inspection changed execution state")
	}
}

func TestSandboxDayOrdersBoundsLookupsAndTracesCrossDayFill(t *testing.T) {
	at := time.Now().UTC()
	d := at.In(risk.MSK)
	from := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, risk.MSK)
	remote := broker.SandboxDayOrders{From: from, Through: at, ReceivedAt: at,
		AccountSHA256: researchstore.Hash([]byte("sandbox-fixture"))}
	var history []submissionHistoryRecord
	for i := 1; i <= 7; i++ {
		id := fmt.Sprintf("129c53ac-f944-4b51-b76d-fa1a6bad110%d", i)
		created := from
		if i == 1 {
			created = from.Add(-time.Minute)
		}
		history = append(history, submissionHistoryRecord{
			Intent: submissionEvent{ID: id, Ticker: "A", At: created, BrokerBound: true,
				AccountSHA256: remote.AccountSHA256,
				Request:       &broker.OrderRequest{RequestID: id, Ticker: "A", IsBuy: true, Shares: 10}},
			Completion: &submissionEvent{BrokerOrderID: fmt.Sprintf("exchange-%d", i), At: created},
		})
	}
	fills := orderFillJournal{Orders: map[string]localOrderFills{"exchange-1": {
		orderFillEvidence: orderFillEvidence{OrderID: "exchange-1", Ticker: "A", Buy: true,
			RequestedShares: 10, CumulativeShares: 4, CumulativeNotional: 400, CumulativeCommission: 1},
		CoverageComplete: true, FeesConfirmed: true, LastRecordedAt: from,
	}}}
	observations := map[string]filljournal.OrderObservation{"exchange-1": {LatestThrough: from}}
	report := compareDayOrders(remote, history, fills, observations)
	calls := 0
	reader := &dayOrderLookupBroker{lookup: func(r broker.OrderRequest) (broker.SubmissionObservation, error) {
		calls++
		if r.RequestID != history[0].Intent.ID {
			return broker.SubmissionObservation{}, broker.ErrSubmissionNotLocated
		}
		fee := 1.0
		return broker.SubmissionObservation{RequestID: r.RequestID, AccountID: "sandbox-fixture", RetrievedAt: time.Now().UTC(),
			Order: broker.Order{ID: "exchange-1", Ticker: "A", IsBuy: true, Shares: 10, FilledShares: 4,
				FilledPrice: 100, Status: "отменена", Commission: &fee}}, nil
	}}
	enrichUnlistedDayOrders(context.Background(), &report, reader, history, fills, observations)
	if len(report.Rows) != 7 || calls != 5 || report.BudgetVerified {
		t.Fatalf("unexpected lookup scope, rows=%d calls=%d", len(report.Rows), calls)
	}
	for i, row := range report.Rows {
		want := "not_found_unresolved"
		if i == 0 {
			want = "observed"
		}
		if i >= 5 {
			want = "not_checked_limit"
		}
		if row.IndividualLookup == nil || row.IndividualLookup.Status != want {
			t.Fatalf("row %d: %+v", i, row.IndividualLookup)
		}
	}
	crossDay := report.Rows[0]
	if crossDay.Finding != "local_fill_without_day_order" || crossDay.IndividualLookup.FillComparison != "quantities_prices_fees_match_snapshot" {
		t.Fatalf("cross-day partial fill not reconciled: %+v", crossDay.IndividualLookup)
	}
}

func (b *dayOrderTestBroker) Live() bool { return b.live }
func (b *dayOrderTestBroker) SelectedAccountID() string {
	if b.selectedAccount != "" {
		return b.selectedAccount
	}
	return "sandbox-fixture"
}

func (b *dayOrderTestBroker) ReadSandboxDayOrders(ctx context.Context, through time.Time) (broker.SandboxDayOrders, error) {
	b.reads++
	d := through.In(risk.MSK)
	from := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, risk.MSK).UTC()
	account := b.SelectedAccountID()
	if b.reportedAccount != "" {
		account = b.reportedAccount
	}
	return broker.SandboxDayOrders{From: from, Through: through, ReceivedAt: time.Now().UTC(), Rows: b.observed,
		AccountSHA256: researchstore.Hash([]byte(account))}, ctx.Err()
}

func TestSandboxDayOrdersHTTPKeepsAdmittedCancellationInBudget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := proactiveBudgetFixture(t, path)
	b := &dayOrderTestBroker{identityBroker: &identityBroker{t: t, path: path}}
	e.br = b
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 5, Price: 101, ProactMul: .5}, nil); err != nil {
		t.Fatal(err)
	}
	req := b.requests[0]
	id := "exchange-" + req.RequestID
	zero := 0.0
	at := readSubmissionEvents(t, path)[0].At
	venueType := "ORDER_TYPE_MARKET"
	if req.Limit > 0 {
		venueType = "ORDER_TYPE_LIMIT"
	}
	b.observed = []broker.DayOrder{{ID: id, RequestID: req.RequestID, VenueStatus: "EXECUTION_REPORT_STATUS_CANCELLED", VenueType: venueType, CreatedAt: at,
		Order: &broker.Order{ID: id, Ticker: req.Ticker, IsBuy: true, Shares: req.Shares, Price: req.Limit, Commission: &zero, Status: "отменена"}}}
	before := e.cfg.Proactive.BudgetState()
	if ok, _ := e.cfg.Proactive.EntryBudgetAllowed(); ok || before.Entries != 1 {
		t.Fatalf("bad fixture budget %+v", before)
	}
	files := func() map[string]string {
		files := map[string]string{}
		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			files[entry.Name()] = researchstore.Hash(raw)
		}
		return files
	}
	d := &dashboard{eng: e}
	handler := d.handler()
	call := func(method, query string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest(method, "/api/reconciliation/day-orders"+query, nil))
		if r.Code != want || r.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s%s => %d, %s", method, query, r.Code, r.Body.String())
		}
		return r
	}
	initial := files()
	r := call(http.MethodGet, "", 200)
	var report dayOrderReport
	if err := json.Unmarshal(r.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.LocalSubmissionsAvailable || report.SubmissionSHA256 != initial["engine.json.submissions.jsonl"] || report.LocalFillsAvailable ||
		report.BudgetVerified || report.ControllerBudget == nil || *report.ControllerBudget != before || len(report.Rows) != 1 ||
		report.ControllerBudgetReason != "лимит сделок дня" ||
		report.Rows[0].Finding != "zero_filled_zero_reported_fee" || report.Rows[0].ID != id || report.Rows[0].VenueStatus != b.observed[0].VenueStatus {
		t.Fatalf("cancellation evidence missing: %+v", report)
	}
	b.observed[0].RequestID = ""
	var omitted dayOrderReport
	if err := json.Unmarshal(call(http.MethodGet, "", 200).Body.Bytes(), &omitted); err != nil ||
		omitted.BudgetVerified || len(omitted.Broker.Rows) != 1 || omitted.Broker.Rows[0].RequestID != "" ||
		len(omitted.Rows) != 1 || omitted.Rows[0].RequestID != req.RequestID ||
		omitted.Rows[0].RequestSource != "local_completion" || omitted.Rows[0].Finding != "zero_filled_zero_reported_fee" {
		t.Fatalf("omitted request ID was not reconciled through the dashboard: %+v, %v", omitted, err)
	}
	call(http.MethodPost, "", 405)
	call(http.MethodGet, "?account=other", 400)
	d.submissionInspectionMu.Lock()
	call(http.MethodGet, "", 409)
	d.submissionInspectionMu.Unlock()
	b.live = true
	call(http.MethodGet, "", 503)
	b.live = false
	if !reflect.DeepEqual(files(), initial) || b.reads != 2 || len(b.requests) != 1 || b.buys+b.sells+b.cancels != 0 || e.cfg.Proactive.BudgetState() != before {
		t.Fatal("inspection changed execution state")
	}
	if ok, _ := e.cfg.Proactive.EntryBudgetAllowed(); ok {
		t.Fatal("inspection released entry hold")
	}
	for _, file := range []string{path + ".fills.jsonl", path + ".submissions.jsonl"} {
		if err := os.WriteFile(file, []byte("broken"), 0600); err != nil {
			t.Fatal(err)
		}
		call(http.MethodGet, "", 503)
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	if b.reads != 2 {
		t.Fatal("read broker after corrupt journal")
	}
}

func TestSandboxDayOrdersRejectsCrossAccountMatchAndLookup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := proactiveBudgetFixture(t, path)
	b := &dayOrderLookupBroker{dayOrderTestBroker: &dayOrderTestBroker{identityBroker: &identityBroker{t: t, path: path}, selectedAccount: "previous-account"},
		lookup: func(broker.OrderRequest) (broker.SubmissionObservation, error) {
			t.Fatal("sent a lookup for an intent from another account")
			return broker.SubmissionObservation{}, nil
		}}
	e.br = b
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 5, Price: 101}, nil); err != nil {
		t.Fatal(err)
	}
	intent := readSubmissionEvents(t, path)[0]
	if intent.AccountSHA256 != researchstore.Hash([]byte(b.selectedAccount)) {
		t.Fatal("fixture did not persist the original selected account")
	}
	b.selectedAccount = "current-account"
	fee := 0.0
	id := "exchange-" + intent.ID
	order := broker.Order{ID: id, Ticker: intent.Ticker, IsBuy: true, Shares: intent.Request.Shares, Price: intent.Request.Limit, Commission: &fee, Status: "отменена"}
	b.observed = []broker.DayOrder{{ID: id, RequestID: intent.ID, CreatedAt: intent.At, VenueType: "ORDER_TYPE_LIMIT", Order: &order}}
	h := (&dashboard{eng: e}).handler()
	call := func() *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/reconciliation/day-orders", nil))
		return w
	}
	before := inspectionFiles(t, path)
	for _, listed := range []bool{true, false} {
		if !listed {
			b.observed = nil
		}
		w := call()
		var report dayOrderReport
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &report) != nil || len(report.Rows) != 1 ||
			report.Rows[0].Finding != "submission_account_mismatch" || report.Rows[0].IndividualLookup != nil || report.BudgetVerified {
			t.Fatalf("cross-account evidence joined while listed=%t: %d %s", listed, w.Code, w.Body.String())
		}
	}
	b.reportedAccount = "previous-account"
	if w := call(); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("accepted a broker list for the wrong account: %d %s", w.Code, w.Body.String())
	}
	if !reflect.DeepEqual(before, inspectionFiles(t, path)) || len(b.requests) != 1 {
		t.Fatal("read-only comparison changed the order journal")
	}
}

func TestSandboxDayOrdersComparisonDistinguishesEvidence(t *testing.T) {
	at := time.Now().UTC()
	fee := 1.0
	remote := broker.SandboxDayOrders{From: at.Add(-time.Hour), Through: at, AccountSHA256: researchstore.Hash([]byte("sandbox-fixture")), Rows: []broker.DayOrder{
		{ID: "venue", RequestID: "req", VenueType: "ORDER_TYPE_MARKET", Order: &broker.Order{ID: "venue", Ticker: "A", IsBuy: true, Shares: 10, FilledShares: 5, FilledPrice: 100, Commission: &fee}},
	}}
	original := submissionHistoryRecord{Intent: submissionEvent{ID: "req", Ticker: "A", At: at, BrokerBound: true, AccountSHA256: remote.AccountSHA256, Request: &broker.OrderRequest{RequestID: "req", Ticker: "A", IsBuy: true, Shares: 10}},
		Completion: &submissionEvent{BrokerOrderID: "venue", At: at}}
	fill := localOrderFills{orderFillEvidence: orderFillEvidence{OrderID: "venue", Ticker: "A", Buy: true, RequestedShares: 10, CumulativeShares: 5, CumulativeNotional: 500, CumulativeCommission: 1}, CoverageComplete: true, FeesConfirmed: true, LastRecordedAt: at}
	for _, want := range []string{"quantities_prices_fees_match_snapshot", "limit_match", "order_type_unverified", "order_type_mismatch", "limit_reference_unconfirmed", "execution_outside_request_limit", "commission_mismatch", "broker_fee_unavailable", "zero_filled_fee_unknown", "zero_filled_with_reported_fee", "incomplete_or_disputed_local_history", "no_matching_local_request", "exchange_id_conflict", "broker_details_unverified", "request_terms_differ", "local_observation_after_cutoff", "submission_account_unverified", "submission_account_mismatch"} {
		t.Run(want, func(t *testing.T) {
			r := remote
			row := r.Rows[0]
			order := *row.Order
			row.Order = &order
			h := original
			request := *h.Intent.Request
			h.Intent.Request = &request
			rows := []submissionHistoryRecord{h}
			f := fill
			j := orderFillJournal{Orders: map[string]localOrderFills{}}
			observations := map[string]filljournal.OrderObservation{"venue": {LatestThrough: at}}
			switch want {
			case "order_type_unverified":
				row.VenueType = ""
			case "order_type_mismatch":
				request.Limit = 100
			case "limit_reference_unconfirmed", "execution_outside_request_limit", "limit_match":
				request.Limit, order.Price, row.VenueType = 100, 100, "ORDER_TYPE_LIMIT"
				if want == "limit_reference_unconfirmed" {
					order.Price = 101
				} else if want == "execution_outside_request_limit" {
					order.FilledPrice = 101
				} else {
					want = "quantities_prices_fees_match_snapshot"
				}
			case "commission_mismatch":
				f.CumulativeCommission = 2
			case "incomplete_or_disputed_local_history":
				f.CoverageComplete = false
			case "broker_fee_unavailable", "zero_filled_fee_unknown":
				order.Commission = nil
			case "no_matching_local_request":
				rows = nil
			case "exchange_id_conflict":
				other := h
				other.Intent.ID = "other"
				rows = append(rows, other)
			case "broker_details_unverified":
				row.Order = nil
			case "request_terms_differ":
				order.IsBuy = false
			case "local_observation_after_cutoff":
				observations["venue"] = filljournal.OrderObservation{LatestThrough: at, AfterThrough: true}
			case "submission_account_unverified":
				rows[0].Intent.AccountSHA256 = ""
			case "submission_account_mismatch":
				rows[0].Intent.AccountSHA256 = researchstore.Hash([]byte("old-account"))
			}
			if want == "zero_filled_fee_unknown" || want == "zero_filled_with_reported_fee" {
				order.FilledShares = 0
				order.FilledPrice = 0
			} else {
				j.Orders["venue"] = f
			}
			r.Rows = []broker.DayOrder{row}
			res := compareDayOrders(r, rows, j, observations)
			for _, got := range res.Rows {
				if got.RequestID == "req" && got.Finding == want && !res.BudgetVerified {
					return
				}
			}
			t.Fatalf("want %s, got %+v", want, res)
		})
	}
	remote.Rows = nil
	res := compareDayOrders(remote, []submissionHistoryRecord{original}, orderFillJournal{},
		map[string]filljournal.OrderObservation{"previous-day-order": {LatestThrough: at}})
	if len(res.Rows) != 2 || res.Rows[0].Finding != "local_fill_without_day_order" || res.Rows[1].Finding != "local_request_not_in_broker_list" || res.BudgetVerified {
		t.Fatalf("one-sided history %+v", res.Rows)
	}
}

func TestSandboxDayOrdersMayOmitRequestIDAfterConfirmedSubmission(t *testing.T) {
	at := time.Now().UTC()
	account := researchstore.Hash([]byte("sandbox-fixture"))
	fee := 0.75
	intent := submissionEvent{ID: "req", Ticker: "A", At: at.Add(-time.Second), BrokerBound: true, AccountSHA256: account,
		Request: &broker.OrderRequest{RequestID: "req", Ticker: "A", IsBuy: true, Shares: 10, Limit: 100}}
	for _, tc := range []struct {
		name, finding string
		change        func(*broker.SandboxDayOrders, *[]submissionHistoryRecord, *localOrderFills)
		linked        bool
	}{
		{"omitted", "quantities_prices_fees_match_snapshot", nil, true},
		{"different fee", "commission_mismatch", func(_ *broker.SandboxDayOrders, _ *[]submissionHistoryRecord, fill *localOrderFills) {
			fill.CumulativeCommission = 1
		}, true},
		{"foreign account", "exchange_id_conflict", func(_ *broker.SandboxDayOrders, h *[]submissionHistoryRecord, _ *localOrderFills) {
			(*h)[0].Intent.AccountSHA256 = researchstore.Hash([]byte("other"))
		}, false},
		{"ambiguous owner", "exchange_id_conflict", func(_ *broker.SandboxDayOrders, h *[]submissionHistoryRecord, _ *localOrderFills) {
			other := (*h)[0]
			other.Intent.ID = "other"
			*h = append(*h, other)
		}, false},
		{"different supplied ID", "exchange_id_conflict", func(r *broker.SandboxDayOrders, _ *[]submissionHistoryRecord, _ *localOrderFills) {
			r.Rows[0].RequestID = "different"
		}, false},
		{"explicit ID elsewhere", "exchange_id_conflict", func(r *broker.SandboxDayOrders, _ *[]submissionHistoryRecord, _ *localOrderFills) {
			r.Rows = append(r.Rows, broker.DayOrder{ID: "different", RequestID: "req"})
		}, false},
		{"completion after cutoff", "local_observation_after_cutoff", func(_ *broker.SandboxDayOrders, h *[]submissionHistoryRecord, _ *localOrderFills) {
			(*h)[0].Completion.At = at.Add(time.Second)
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			order := broker.Order{ID: "venue", Ticker: "A", IsBuy: true, Shares: 10, FilledShares: 5, Price: 100,
				FilledPrice: 99, Commission: &fee}
			remote := broker.SandboxDayOrders{From: at.Add(-time.Hour), Through: at, ReceivedAt: at, AccountSHA256: account,
				Rows: []broker.DayOrder{{ID: order.ID, VenueType: "ORDER_TYPE_LIMIT", Order: &order}}}
			history := []submissionHistoryRecord{{Intent: intent, Completion: &submissionEvent{BrokerOrderID: "venue", At: at}}}
			fill := localOrderFills{orderFillEvidence: orderFillEvidence{OrderID: "venue", Ticker: "A", Buy: true,
				RequestedShares: 10, CumulativeShares: 5, CumulativeNotional: 495, CumulativeCommission: fee},
				CoverageComplete: true, FeesConfirmed: true, LastRecordedAt: at}
			if tc.change != nil {
				tc.change(&remote, &history, &fill)
			}
			report := compareDayOrders(remote, history, orderFillJournal{Orders: map[string]localOrderFills{"venue": fill}}, nil)
			if report.BudgetVerified || report.Broker.Rows[0].RequestID != remote.Rows[0].RequestID {
				t.Fatal("read-only comparison changed the broker observation or verified the budget")
			}
			for _, row := range report.Rows {
				if row.ID == "venue" && row.Finding == tc.finding &&
					(tc.linked && row.RequestID == intent.ID && row.RequestSource == "local_completion" && len(report.Rows) == 1 ||
						!tc.linked && row.RequestSource == "") {
					return
				}
			}
			t.Fatalf("expected %s with linked=%v, got %+v", tc.finding, tc.linked, report.Rows)
		})
	}
}

func TestSandboxDayOrdersRetainsDayFillWhenOpenOrderHasLaterFill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := proactiveBudgetFixture(t, path)
	b := &dayOrderTestBroker{identityBroker: &identityBroker{t: t, path: path}}
	e.br = b
	now := time.Now().In(risk.MSK)
	opening := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, risk.MSK)
	before, after := opening.Add(-time.Second), opening.AddDate(0, 0, 1)
	prior := evidenceRecord("cross-day", 2, 2, 100, 200, 1, 1)
	today := evidenceRecord("cross-day", 4, 6, 100, 600, 1, 2)
	later := evidenceRecord("cross-day", 4, 10, 100, 1000, 1, 3)
	prior.At, today.At, later.At = before, opening, after
	gapBefore := evidenceRecord("gap", 4, 4, 100, 400, 1, 1)
	gapAfter := evidenceRecord("gap", 6, 10, 100, 1000, 1, 2)
	gapBefore.At, gapAfter.At = before, after
	writeEvidence(t, path+".fills.jsonl", prior, today, later, gapBefore, gapAfter)

	report, err := e.inspectSandboxDayOrders(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Rows) != 1 || report.Rows[0].ID != "cross-day" || report.Rows[0].Finding != "local_fill_without_day_order" || report.BudgetVerified {
		t.Fatalf("day fill missing or empty interval counted as activity: %+v", report)
	}
}
