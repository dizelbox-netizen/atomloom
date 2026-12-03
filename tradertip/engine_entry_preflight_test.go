package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/researchstore"
)

func preflightReceiptFixture(t *testing.T) (*Engine, []byte, []entryPreflightPair) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}
	e := recoveryEngine(t, path, b, nil)
	if err := configureDecisionAudit(e, filepath.Join(filepath.Dir(path), "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.closeDecisionAudit(); err != nil {
			t.Error(err)
		}
	})
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100, StopDist: .05}, time.Now()), nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path + ".entry-preflights.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	pairs, err := readEntryPreflights(bytes.NewReader(raw), maxEntryPreflightJournalBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 1 {
		t.Fatal("unexpected receipt count")
	}
	return e, raw, pairs
}
func encodePreflightTestRecords(t *testing.T, records ...entryPreflightRecord) []byte {
	t.Helper()
	var out []byte
	for _, r := range records {
		var err error
		r.Digest, err = preflightRecordDigest(r)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, raw...)
		out = append(out, '\n')
	}
	return out
}
func TestPreflightWitnessRetainsNativeChecksAndExactRequest(t *testing.T) {
	e, _, pairs := preflightReceiptFixture(t)
	p := pairs[0]
	history, err := readSubmissionHistory(e.statePath + ".submissions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || *history[0].Intent.Request != p.Prepared.Request || p.Concluded.Outcome != "adapter_returned_ok" || !p.Concluded.AdapterCalled || len(p.Concluded.Checks) < 3 {
		t.Fatal("original request or native checks missing")
	}
	if p.Prepared.Preflight.Spendable != 10000 || p.Prepared.Preflight.Notional != 100 || p.Prepared.Preflight.CostReserve != .2 {
		t.Fatal("unexpected hand-computed financial basis")
	}
	if e.requiresReconciliation() {
		t.Fatal("healthy receipt introduced accounting hold")
	}
}
func TestPreflightWitnessTamperingCannotPassNativeReplay(t *testing.T) {
	_, raw, _ := preflightReceiptFixture(t)
	for _, kind := range []string{"cash", "reserve", "shares", "quote", "stop-risk", "ledger", "foreign-request", "future-check", "reorder", "duplicate", "missing", "truncated", "unknown-field"} {
		t.Run(kind, func(t *testing.T) {
			var rows []entryPreflightRecord
			for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte{'\n'}) {
				var r entryPreflightRecord
				if err := json.Unmarshal(line, &r); err != nil {
					t.Fatal(err)
				}
				rows = append(rows, r)
			}
			first, last := rows[0], rows[1]
			switch kind {
			case "cash":
				first.Preflight.Spendable++
			case "reserve":
				first.Preflight.Working.Reserve++
			case "shares":
				first.Preflight.Action.Shares++
			case "quote":
				first.Preflight.Quotes[0].Quote.Ask++
			case "stop-risk":
				first.Preflight.StopRisk.Config.PerTradeRisk = .000001
			case "ledger":
				last.Checks[len(last.Checks)-1].PositionEpoch++
			case "foreign-request":
				last.Request.Ticker = "OTHER"
			case "future-check":
				last.Checks[len(last.Checks)-1].At = last.At.Add(time.Millisecond)
				last.Checks[len(last.Checks)-1].StopRisk.At = last.At.Add(time.Millisecond)
			}
			first.Digest, _ = preflightRecordDigest(first)
			last.Previous = first.Digest
			corrupt := encodePreflightTestRecords(t, first, last)
			switch kind {
			case "reorder":
				corrupt = encodePreflightTestRecords(t, last, first)
			case "duplicate":
				corrupt = encodePreflightTestRecords(t, first, last, last)
			case "missing":
				corrupt = encodePreflightTestRecords(t, first)
			case "truncated":
				corrupt = corrupt[:len(corrupt)-1]
			case "unknown-field":
				corrupt = bytes.Replace(corrupt, []byte(`"schema":`), []byte(`"foreign":true,"schema":`), 1)
			}
			if result, err := readEntryPreflights(bytes.NewReader(corrupt), maxEntryPreflightJournalBytes); err == nil || len(result) != 0 {
				t.Fatal("corrupt evidence accepted or partial prefix returned", kind, err)
			}
		})
	}
}
func TestPreflightWitnessWriteFailureCannotReachBroker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}
	e := recoveryEngine(t, path, b, nil)
	if err := os.Mkdir(path+".entry-preflights.jsonl", 0700); err != nil {
		t.Fatal(err)
	}
	err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100}, time.Now()), nil)
	if err == nil || len(b.requests) != 0 || !e.requiresReconciliation() {
		t.Fatal("entry proceeded without original financial evidence", err)
	}
	pending, err := readPendingSubmissions(path + ".submissions.jsonl")
	if err != nil || len(pending) != 0 {
		t.Fatal("unsent own intent remained ambiguous", err)
	}
}
func TestPreflightWitnessRejectsSymlinkAndResourceExhaustion(t *testing.T) {
	_, _, pairs := preflightReceiptFixture(t)
	r := pairs[0].Prepared
	root := t.TempDir()
	target := filepath.Join(root, "source")
	path := filepath.Join(root, "alias")
	if err := os.WriteFile(target, []byte("original\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := appendEntryPreflight(path, r); err == nil {
		t.Fatal("symlink journal accepted")
	}
	if raw, _ := os.ReadFile(target); string(raw) != "original\n" {
		t.Fatal("symlink target modified")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(maxEntryPreflightJournalBytes); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := appendEntryPreflight(path, r); err == nil {
		t.Fatal("full journal accepted")
	}
	if _, err := readEntryPreflights(bytes.NewReader([]byte("{}\n")), 0); err == nil {
		t.Fatal("unbounded read accepted")
	}
}
func TestPreflightWitnessOriginalSnapshotsAreOwned(t *testing.T) {
	e, b, a := evidenceEngine(t, "", true)
	basis, err := e.checkBrokerAccountEvidence(a, false)
	if err != nil {
		t.Fatal(err)
	}
	before, err := json.Marshal(basis.preflight)
	if err != nil {
		t.Fatal(err)
	}
	b.snapshot.Positions[0].Qty = -999
	e.mu.Lock()
	e.ledger["H"].commission = 999
	e.mu.Unlock()
	after, _ := json.Marshal(basis.preflight)
	if !bytes.Equal(before, after) {
		t.Fatal("later provider/accounting mutation rewrote original observation")
	}
}
func TestPreflightWitnessHandComputedWorkingReserveAndCash(t *testing.T) {
	e, b := matchedWorkingEngine(t)
	e.pending[0].Filled = 5
	e.pending[0].Status = statusPartial
	b.working[0].FilledShares = 5
	b.working[0].Status = broker.StatusPartial
	b.working[0].Price = 200
	e.ledger["C"] = &ledgerPos{qty: 5, avg: 100}
	b.snapshot.Positions = []broker.Position{{Ticker: "C", Qty: 5, AvgPrice: 100}}
	b.snapshot.Cash, b.snapshot.AvailableCash = 2000, 1800
	b.snapshot.Equity = 2500 // 2000 cash + five existing shares valued at 100
	e.cost.CommissionPct = .001
	e.cost.SpreadPct = .0002
	e.cost.SlippagePct = .0003
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100, StopDist: .02}, time.Now())
	basis, err := e.checkBrokerAccountEvidence(a, false)
	if err != nil {
		t.Fatal(err)
	}
	o := basis.preflight
	if err := verifyEntryPreflight(o); err != nil {
		t.Fatal(err)
	}
	if math.Abs(o.Working.Reserve-1002) > 1e-9 || math.Abs(o.Reservations.Value-500.75) > 1e-9 || math.Abs(o.Spendable-998) > 1e-9 {
		t.Fatal("cash did not use original accepted working price and overlapping reserve", o.Working.Reserve, o.Reservations.Value, o.Spendable)
	}
	if target := os.Getenv("TRADERTIP_PREFLIGHT_EXPORT"); target != "" {
		if err := os.MkdirAll(target, 0700); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, "hand-preflight.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
func TestPreflightWitnessPostIntentRefusalRetainsUnsentEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e, b, a := evidenceEngine(t, path, false)
	ctx := &intentInterleavingContext{Context: context.Background(), path: path, afterIntent: func() { e.HoldNewEntries("synthetic post-intent hold") }}
	if err := placeAtSubmissionCheckpoints(e, ctx, a); err == nil || b.buys != 0 {
		t.Fatal("post-intent hold failed", err)
	}
	raw, err := os.ReadFile(path + ".entry-preflights.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	pairs, err := readEntryPreflights(bytes.NewReader(raw), maxEntryPreflightJournalBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 1 || pairs[0].Concluded.AdapterCalled || pairs[0].Concluded.Outcome != "not_dispatched" {
		t.Fatal("locally denied request claimed broker execution")
	}
}

// Rejections in the existing legacy fixture still have no fabricated native
// account observation or sidecar. This does not give them LIVE admissibility.
func TestPreflightWitnessLegacyAdapterRemainsExplicitlyUnobserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &identityBroker{t: t, path: path, outcome: "rejected"}
	e := recoveryEngine(t, path, b, nil)
	err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil)
	if err == nil {
		t.Fatal("fixture rejection lost")
	}
	if _, err := os.Stat(path + ".entry-preflights.jsonl"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("legacy account evidence invented", err)
	}
}

func TestPreflightWitnessBundleAndCLIRequirePinnedOriginals(t *testing.T) {
	e, raw, _ := preflightReceiptFixture(t)
	submissions, err := os.ReadFile(e.statePath + ".submissions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	result, err := verifyEntryPreflightBundle(raw, submissions, decisionParametersCode(), maxEntryPreflightJournalBytes)
	if err != nil || len(result.Bindings) != 1 || result.FullProfileReady || result.FullExecutionReady || result.ExecutionAuthorized || result.LiveApproved {
		t.Fatal("native financial replay failed or granted authority", err)
	}
	args := []string{"--preflights", e.statePath + ".entry-preflights.jsonl", "--expected-preflights-sha256", researchstore.Hash(raw), "--submissions", e.statePath + ".submissions.jsonl", "--expected-submissions-sha256", researchstore.Hash(submissions), "--code-sha256", decisionParametersCode()}
	var first, again, stderr bytes.Buffer
	if err := runEntryPreflightCheck(args, &first, &stderr); err != nil {
		t.Fatal(err)
	}
	if err := runEntryPreflightCheck(args, &again, &stderr); err != nil || !bytes.Equal(first.Bytes(), again.Bytes()) {
		t.Fatal("CLI replay was not deterministic", err)
	}
	for _, flag := range []string{"--trade", "--live", "--sandbox"} {
		if err := runEntryPreflightCheck(append(append([]string(nil), args...), flag), &again, &stderr); err == nil {
			t.Fatal("offline reader accepted trading flag", flag)
		}
	}
	if _, err := verifyEntryPreflightBundle(raw, submissions, "", maxEntryPreflightJournalBytes); err == nil {
		t.Fatal("unknown code identity certified")
	}
}

func TestPreflightWitnessInspectionIsReadOnlyAndDisclosesCorruption(t *testing.T) {
	e, _, pairs := preflightReceiptFixture(t)
	beforeIssues := len(e.accountingIssues)
	beforeQty := e.ledger["SBER"].qty
	report, err := e.InspectSubmissionHistory(context.Background(), 0, "all")
	if err != nil || len(report.Items) != 1 || report.Items[0].PreflightStatus != "replayed_code_declared" || report.Items[0].PreflightRecordID != pairs[0].Concluded.Digest || !report.ReadOnly {
		t.Fatal("inspection omitted original financial witness", report, err)
	}
	if err := os.WriteFile(e.statePath+".entry-preflights.jsonl", []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err = e.InspectSubmissionHistory(context.Background(), 0, "all")
	if err != nil || !report.RequiresReconciliation || report.PreflightJournalStatus != "invalid_or_incomplete" || len(report.Items) != 1 || report.Items[0].PreflightStatus != "invalid_or_incomplete" {
		t.Fatal("corrupt sidecar hid original intent or claimed success", report, err)
	}
	if len(e.accountingIssues) != beforeIssues || e.ledger["SBER"].qty != beforeQty {
		t.Fatal("inspection changed financial state or holds")
	}
}

type preflightOutcomeBroker struct {
	*executionOriginBroker
	outcome string
}

func (b *preflightOutcomeBroker) SubmitOrder(request broker.OrderRequest) (*broker.Order, error) {
	switch b.outcome {
	case "uncertain":
		return nil, &broker.UncertainExecutionError{RequestID: request.RequestID, Cause: errors.New("synthetic timeout")}
	case "conclusion-write-failure":
		order, err := b.executionOriginBroker.SubmitOrder(request)
		if err := os.Rename(b.path+".entry-preflights.jsonl", b.path+".prepared-only"); err != nil {
			b.t.Fatal(err)
		}
		if err := os.Mkdir(b.path+".entry-preflights.jsonl", 0700); err != nil {
			b.t.Fatal(err)
		}
		return order, err
	default:
		return b.executionOriginBroker.SubmitOrder(request)
	}
}
func TestPreflightWitnessUnknownResponseAndLateWriteFailurePreserveFinancialFacts(t *testing.T) {
	for _, kind := range []string{"uncertain", "conclusion-write-failure"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &preflightOutcomeBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}, outcome: kind}
			e := recoveryEngine(t, path, b, nil)
			err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100, StopDist: .05}, time.Now()), nil)
			if !e.requiresReconciliation() {
				t.Fatal("unknown result or missing conclusion failed to hold new entries")
			}
			if kind == "uncertain" {
				if err == nil || len(b.requests) != 0 || e.ledger["SBER"] != nil {
					t.Fatal("uncertain result invented an execution", err)
				}
				pending, readErr := readPendingSubmissions(path + ".submissions.jsonl")
				if readErr != nil || len(pending) != 1 {
					t.Fatal("uncertain original request was lost", readErr)
				}
				pairs, readErr := readEntryPreflightFile(context.Background(), path+".entry-preflights.jsonl")
				if readErr != nil || len(pairs) != 1 || pairs[0].Concluded.Outcome != "uncertain_adapter_result" {
					t.Fatal("uncertain receipt mislabeled", readErr)
				}
			} else {
				if err != nil || len(b.requests) != 1 || e.ledger["SBER"].qty != 1 || b.cash != 9900 {
					t.Fatal("diagnostic write failure erased accepted financial facts", err)
				}
			}
		})
	}
}

func TestPreflightWitnessActualResearchBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_PREFLIGHT_BROWSER_NODE"), os.Getenv("TRADERTIP_PREFLIGHT_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_PREFLIGHT_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser required")
	}
	e, raw, _ := preflightReceiptFixture(t)
	source := workflowTestSource{}
	d := &dashboard{eng: e, br: e.br, jn: e.jn, pf: &Portfolio{Deposit: 10000}, ctx: context.Background(), stocks: []Stock{{Ticker: "SBER"}}, client: source, histClient: source, ind: mandatoryChoiceIndicator{}, interval: 1, history: 2, histCache: map[string]histEntry{}, tuneDataDir: filepath.Join(t.TempDir(), "tune")}
	h := d.handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/__fixture/preflight/corrupt" {
			if err := os.WriteFile(e.statePath+".entry-preflights.jsonl", raw[:len(raw)/2], 0600); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read-only fixture", http.StatusMethodNotAllowed)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, srv.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	result, err := cmd.CombinedOutput()
	t.Log(string(result))
	if err != nil {
		t.Fatal("preflight native research browser", err)
	}
	b := e.br.(*executionOriginBroker)
	if len(b.requests) != 1 || b.quantity != 1 || b.cash != 9900 || e.requiresReconciliation() {
		t.Fatal("read-only research view changed financial state")
	}
}

type preflightContextBroker struct {
	*executionOriginBroker
	beforeGuard func()
}

func (b *preflightContextBroker) SubmitOrderContext(ctx context.Context, request broker.OrderRequest) (*broker.Order, error) {
	if b.beforeGuard != nil {
		b.beforeGuard()
	}
	if err := broker.CheckSubmissionGuard(ctx, request); err != nil {
		return nil, err
	}
	return b.executionOriginBroker.SubmitOrder(request)
}
func TestPreflightWitnessAdapterGuardCapturesOriginalLateState(t *testing.T) {
	for _, kind := range []string{"allowed", "late-ledger-change"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &preflightContextBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}}
			e := recoveryEngine(t, path, b, nil)
			if err := configureDecisionAudit(e, filepath.Join(filepath.Dir(path), "audit"), decisionParametersCode(), 8<<20); err != nil {
				t.Fatal(err)
			}
			defer e.closeDecisionAudit()
			if kind == "late-ledger-change" {
				b.beforeGuard = func() {
					e.mu.Lock()
					e.ledger["OTHER"] = &ledgerPos{qty: 1, avg: 100}
					e.positionEpoch++
					e.mu.Unlock()
				}
			}
			err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100, StopDist: .05}, time.Now()), nil)
			if kind == "allowed" && (err != nil || len(b.requests) != 1) {
				t.Fatal("healthy final adapter guard failed", err)
			}
			if kind != "allowed" && (err == nil || len(b.requests) != 0) {
				t.Fatal("changed state passed the actual adapter guard", err)
			}
			raw, readErr := os.ReadFile(path + ".entry-preflights.jsonl")
			if readErr != nil {
				t.Fatal(readErr)
			}
			pairs, readErr := readEntryPreflights(bytes.NewReader(raw), maxEntryPreflightJournalBytes)
			if readErr != nil || len(pairs) != 1 {
				t.Fatal("final adapter check receipt unavailable", readErr)
			}
			last := pairs[0].Concluded.Checks[len(pairs[0].Concluded.Checks)-1]
			if kind == "allowed" {
				if len(pairs[0].Concluded.Checks) < 6 || last.Outcome != "allowed" {
					t.Fatal("final native adapter checks missing")
				}
			} else {
				if last.Outcome != "ledger_changed" || last.Ledger["OTHER"].Quantity != 1 || pairs[0].Concluded.Outcome != "adapter_guard_unsent" {
					t.Fatal("receipt replaced the actual changed ledger with an earlier snapshot")
				}
			}
			if target := os.Getenv("TRADERTIP_PREFLIGHT_GUARDS_EXPORT"); target != "" {
				dir := filepath.Join(target, kind)
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "preflights.jsonl"), raw, 0600); err != nil {
					t.Fatal(err)
				}
				subs, err := os.ReadFile(path + ".submissions.jsonl")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "submissions.jsonl"), subs, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
