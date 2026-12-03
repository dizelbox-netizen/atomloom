package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/strategy"
)

func TestExecutionFailureClassificationPrivacyAndUnknownDominance(t *testing.T) {
	now := time.Now()
	veto := historicalLongEntryVeto("A", &AI2Rec{SchemaVersion: "causal-v2", ExecutionApproval: "approved", NoBuy: true, AsOf: now.Add(-time.Minute), ValidUntil: now.Add(time.Minute), NoBuyReason: "private-error-marker"}, now)
	cases := []struct {
		err  error
		code string
	}{
		{nil, ""}, {veto, "historical_regime"}, {fmt.Errorf("private-error-marker: %w", veto), "historical_regime"},
		{errResearchForecastRelease, "independent_release"}, {errResearchBehaviorRelease, "independent_release"}, {errResearchExperienceRelease, "independent_release"},
		{&broker.UnsentSubmissionError{Cause: veto}, "adapter_guard_refused"},
		{&broker.UncertainExecutionError{RequestID: "synthetic-request", Cause: veto}, "broker_outcome_unknown"},
		{errors.Join(veto, &broker.UncertainExecutionError{Cause: context.Canceled}), "broker_outcome_unknown"},
		{context.Canceled, "operation_cancelled"}, {context.DeadlineExceeded, "operation_deadline"},
		{errors.New("private-error-marker historical long entry veto research forecast"), "execution_unconfirmed"},
	}
	for i, c := range cases {
		f := executionFailureFrom(c.err)
		if c.err == nil {
			if f != nil {
				t.Fatal("success became failure")
			}
			continue
		}
		if f == nil || f.Code != c.code || f.Version != 1 {
			t.Fatal(i, f, c.code)
		}
		raw, _ := json.Marshal(f)
		if strings.Contains(string(raw), "private-error-marker") || strings.Contains(executionFailureReason(f.Code), "private-error-marker") {
			t.Fatal("raw cause leaked")
		}
	}
}

func TestExecutionFailureBoundedConcurrentDiagnosticsWithoutAuthority(t *testing.T) {
	e, _ := lateFailureFixture(t)
	before := e.rk.State()
	beforeOrders := len(e.Orders())
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 30; n++ {
				e.observeExecutionFailure(context.Background(), Action{Ticker: "A", IsBuy: true}, "placement", errors.New("private-error-marker"))
				_ = e.Rejections()
			}
		}()
	}
	wg.Wait()
	rows := e.Rejections()
	observed := 120 - int(e.FailureDiagnosticsDropped())
	retained := observed
	if retained > rejectionHistoryLimit {
		retained = rejectionHistoryLimit
	}
	if observed < 1 || len(rows) != retained {
		t.Fatal("unbounded or unaccounted diagnostics", len(rows), observed)
	}
	rows[0].Reason = "changed display copy"
	if e.Rejections()[0].Reason == rows[0].Reason {
		t.Fatal("caller changed internal diagnostic")
	}
	e.observeExecutionFailure(context.Background(), Action{}, "placement", nil)
	if len(e.Rejections()) != retained || e.rk.State() != before || len(e.Orders()) != beforeOrders {
		t.Fatal("observer changed authority, orders or risk")
	}
	ctx := context.WithValue(context.Background(), decisionCorrelationKey{}, decisionCorrelation{CycleID: "private-error-marker", ActionID: "untrusted"})
	e.observeExecutionFailure(ctx, Action{Ticker: "private-error-marker"}, "placement", errors.New("private-error-marker"))
	row := e.Rejections()[0]
	if row.CycleID != "" || row.ActionID != "" || row.Ticker != "" {
		t.Fatal("observer invented/echoed invalid origin", row)
	}
}

func TestExecutionFailureRealCycleProposalAndAutomaticAreVisible(t *testing.T) {
	for _, manual := range []bool{false, true} {
		br := &workflowTestBroker{cash: 10000}
		e := newExecutionTestEngine(EngineConfig{Manual: manual, MaxShare: .1}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
		e.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
		set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AIStrategyName: true}, AISignal: func(string) strategy.Result {
			return strategy.Result{Name: strategy.AIStrategyName, Signal: strategy.Buy, Score: .99, Fired: true}
		}})
		e.Cycle(context.Background(), workflowTestSource{}, set, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
		rows := e.Rejections()
		phase := "placement"
		if manual {
			phase = "proposal"
		}
		if len(rows) != 1 || rows[0].Code != "independent_release" || rows[0].Phase != phase || br.requests != 0 || len(e.Orders()) != 0 {
			t.Fatal("actual Cycle lost a late failure", manual, e.CycleObservation(), rows, br.requests)
		}
		if rows[0].CycleID != "" || rows[0].ActionID != "" {
			t.Fatal("default recorder-off cycle invented durable identity")
		}
	}
}

func TestExecutionFailureLegacyDigestGolden(t *testing.T) {
	r := decisionAuditRecord{Version: 1, Session: "s", CodeID: strings.Repeat("a", 64), Sequence: 1, At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Stage: "session_start", ActionIndex: -1}
	golden := `{"Version":1,"Session":"s","Cycle":"","CodeID":"` + strings.Repeat("a", 64) + `","Sequence":1,"At":"2026-01-01T00:00:00Z","Stage":"session_start","ActionIndex":-1,"Actions":null,"Envelope":null,"Outcome":"","Previous":"","Digest":""}`
	raw, err := json.Marshal(r)
	if err != nil || string(raw) != golden {
		t.Fatal("nil failure changed legacy bytes", string(raw), err)
	}
	want := sha256.Sum256([]byte(golden))
	got, err := decisionAuditDigest(r)
	if err != nil || got != hex.EncodeToString(want[:]) {
		t.Fatal("legacy digest changed", got, err)
	}
}

func TestExecutionFailureStrictAuditScopeAndRehashedTampering(t *testing.T) {
	e, a := lateFailureFixture(t)
	j, path := testDecisionJournal(t)
	c := &decisionCycleAudit{journal: j, id: j.cycleID()}
	if err := j.write(decisionAuditRecord{Cycle: c.id, Stage: "capture_error", ActionIndex: -1, Outcome: "synthetic_capture_unavailable"}); err != nil {
		t.Fatal(err)
	}
	c.stage("after_rebalance", []Action{a})
	c.stage("execution_candidates", []Action{a})
	_ = c.place(context.Background(), e, 0, a)
	c.end()
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	records, err := readDecisionAudit(bytes.NewReader(raw), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"unknown code", "future version", "success", "wrong stage", "orphan record", "missing action"} {
		changed := append([]decisionAuditRecord(nil), records...)
		found := -1
		for i, r := range changed {
			if r.Failure != nil {
				copy := *r.Failure
				r.Failure = &copy
				changed[i] = r
				found = i
				break
			}
		}
		if found < 0 {
			t.Fatal("positive observation absent")
		}
		r := &changed[found]
		switch kind {
		case "unknown code":
			r.Failure.Code = "private-error-marker"
		case "future version":
			r.Failure.Version = 2
		case "success":
			r.Outcome = "placement_returned_success"
		case "wrong stage":
			r.Stage = "execution_candidates"
		case "orphan record":
			changed[0].Failure = r.Failure
		case "missing action":
			r.Actions = nil
		}
		var out bytes.Buffer
		previous := ""
		for i := range changed {
			changed[i].Previous = previous
			digest, err := decisionAuditDigest(changed[i])
			if err != nil {
				t.Fatal(err)
			}
			changed[i].Digest = digest
			previous = digest
			encoded, _ := json.Marshal(changed[i])
			out.Write(encoded)
			out.WriteByte('\n')
		}
		if got, err := readDecisionAudit(&out, 2<<20); err == nil || got != nil {
			t.Fatal("rehashed malformed failure accepted", kind)
		}
	}
	rows := []decisionAuditRecord{{Stage: "execution_outcome", Outcome: "placement_attempt", ActionIndex: 0, Actions: []Action{a}}, {Stage: "execution_outcome", Outcome: "placement_returned_error", ActionIndex: 0, Actions: []Action{a}, Failure: &executionFailureObservation{Version: 1, Code: "historical_regime"}}}
	if _, err := runtimeActionOutcome(rows); err != nil {
		t.Fatal("valid runtime diagnostic refused", err)
	}
	rows[0].Failure = &executionFailureObservation{Version: 1, Code: "historical_regime"}
	if _, err := runtimeActionOutcome(rows); err == nil {
		t.Fatal("runtime join accepted an orphan failure")
	}
}

func TestExecutionFailureActualReadOnlyBrowser(t *testing.T) {
	driver, output := os.Getenv("TRADERTIP_FAILURE_BROWSER"), os.Getenv("TRADERTIP_FAILURE_OUTPUT")
	if driver == "" || output == "" {
		t.Skip("explicit isolated read-only browser runner required")
	}
	e, a := lateFailureFixture(t)
	cycle := "11111111-1111-4111-8111-111111111111/1"
	ctx := context.WithValue(context.Background(), decisionCorrelationKey{}, decisionCorrelation{CycleID: cycle, ActionID: cycle + "/execution/0"})
	if err := e.placeAutomatic(ctx, a); err == nil {
		t.Fatal("no synthetic veto")
	}
	f := newPositionFlowFixture(t)
	f.d.eng = e
	f.d.br = e.br
	handler := f.d.handler()
	posts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			posts++
			http.Error(w, "read-only synthetic fixture", 405)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	command := exec.Command("/opt/homebrew/bin/node", driver, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := command.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("browser diagnostics failed", err)
	}
	if posts != 0 || len(e.Orders()) != 0 || len(e.Rejections()) != 1 {
		t.Fatal("browser changed trading state")
	}
}

func TestExecutionFailureActualUnknownBrokerOutcome(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path, uncertainAfterPost: true}
	e := recoveryEngine(t, path, b, nil)
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
	err := e.placeAutomatic(context.Background(), a)
	var uncertain *broker.UncertainExecutionError
	if !errors.As(err, &uncertain) || b.effects != 1 || !e.uncertainTickers["A"] {
		t.Fatal("invalid actual unknown-outcome control", err, b.effects)
	}
	rows := e.Rejections()
	if len(rows) != 1 || rows[0].Code != "broker_outcome_unknown" || !strings.Contains(rows[0].Reason, "сверка") {
		t.Fatal("unknown execution presented as a safe no-trade", rows)
	}
	pending, readErr := readPendingSubmissions(path + ".submissions.jsonl")
	if readErr != nil || len(pending) != 1 || pending[0].ID != uncertain.RequestID {
		t.Fatal("diagnostic observer cleared original unknown intent", readErr)
	}
	if err := e.placeAutomatic(context.Background(), a); err == nil || b.effects != 1 {
		t.Fatal("unknown outcome was retried", err, b.effects)
	}
}
