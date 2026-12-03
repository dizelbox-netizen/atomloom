package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func checkpointConfirmationAction(t *testing.T, e *Engine, at, begin, deadline time.Time, policy string, report *cycleDecisionBuilder) []Action {
	t.Helper()
	q := sandboxConfirmationQuote(at, begin)
	a := sandboxConfirmationAction(t, at, q)
	decision := *a.EntryDecision
	decision.PolicyID = policy
	var err error
	a.EntryDecision, err = trades.SealEntryDecision(decision)
	if err != nil {
		t.Fatal(err)
	}
	bars := map[string]sandboxExecBar{q.Ticker: {begin: begin, observedAt: q.EntryMarket.ObservedAt, receiptID: q.EntryMarket.VolumeReceiptID,
		step: sandboxConfirmationInterval, phaseUntil: deadline.Add(20 * time.Minute), entryDeadline: deadline}}
	return e.applyExecObservation(at, nil, []Action{a}, bars, report, false)
}

func TestSandboxConfirmationHandoffResumesWithConsecutiveFreshCandle(t *testing.T) {
	first := time.Date(2026, 12, 1, 14, 10, 0, 0, risk.MSK)
	deadline := first.Add(3 * time.Hour)
	scope := confirmationHandoffScope{Account: "account", Code: "code", Configuration: "cfg", Pipeline: "pipeline"}
	path := filepath.Join(t.TempDir(), "entry-confirmations.json")
	before := execTestEngine(3, 2*time.Minute)
	checkpointConfirmationAction(t, before, first.Add(5*time.Minute+time.Second), first, deadline, "", nil)
	checkpointConfirmationAction(t, before, first.Add(10*time.Minute+time.Second), first.Add(5*time.Minute), deadline, "", nil)
	saved := first.Add(10*time.Minute + 20*time.Second)
	before.saveConfirmationHandoff(path, scope, saved)
	after := execTestEngine(3, 2*time.Minute)
	after.restoreConfirmationHandoff(path, scope, saved.Add(time.Second))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("restart did not consume the handoff", err)
	}
	if s := after.observedSnapshot(saved.Add(time.Second)); len(s) != 1 || s[0].Streak != 2 || !s[0].Resumed || !s[0].WaitingForBar {
		t.Fatal("observed series was not restored", s)
	}
	if out := checkpointConfirmationAction(t, after, saved.Add(20*time.Second), first.Add(5*time.Minute), deadline, "", nil); len(out) != 0 {
		t.Fatal("counted the previous candle again", out)
	}
	finish := first.Add(15*time.Minute + time.Second)
	out := checkpointConfirmationAction(t, after, finish, first.Add(10*time.Minute), deadline, "", nil)
	if len(out) != 1 || !out[0].EntryDecision.Market.BarBegin.Equal(first.Add(10*time.Minute)) || !out[0].EntryDecision.At.Equal(finish) {
		t.Fatal("confirmation did not use the current decision", out)
	}
	again := execTestEngine(3, 2*time.Minute)
	again.restoreConfirmationHandoff(path, scope, saved.Add(time.Minute))
	if len(again.obs) != 0 {
		t.Fatal("consumed confirmation was read again")
	}
}

func TestSandboxConfirmationHandoffRequiresNewBarEvenAfterHoldElapsed(t *testing.T) {
	first := time.Date(2026, 12, 1, 14, 10, 0, 0, risk.MSK)
	start := first.Add(5*time.Minute + time.Second)
	deadline := first.Add(time.Hour)
	scope := confirmationHandoffScope{Account: "account", Configuration: "cfg"}
	path := filepath.Join(t.TempDir(), "entry-confirmations.json")
	before := execTestEngine(1, time.Minute)
	checkpointConfirmationAction(t, before, start, first, deadline, "", nil)
	before.saveConfirmationHandoff(path, scope, start.Add(time.Second))
	after := execTestEngine(1, time.Minute)
	after.restoreConfirmationHandoff(path, scope, start.Add(time.Minute))
	if out := checkpointConfirmationAction(t, after, start.Add(time.Minute), first, deadline, "", nil); len(out) != 0 {
		t.Fatal("elapsed hold substituted for a post-restart candle", out)
	}
	if out := checkpointConfirmationAction(t, after, start.Add(5*time.Minute), first.Add(5*time.Minute), deadline, "", nil); len(out) != 1 {
		t.Fatal("fresh consecutive candle did not complete the series", out)
	}
}

func TestSandboxConfirmationHandoffRejectsExpiredForeignOrChangedEvidence(t *testing.T) {
	first := time.Date(2026, 12, 1, 14, 10, 0, 0, risk.MSK)
	start := first.Add(5*time.Minute + time.Second)
	deadline := first.Add(2 * time.Hour)
	valid := confirmationHandoffScope{Account: "account", Code: "code", Configuration: "cfg", Pipeline: "pipeline"}
	policy := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, refusal string
		change        func(*confirmationHandoffScope)
		expired       bool
		otherPolicy   bool
		corrupt       bool
	}{
		{name: "different code", refusal: confirmationRestartConfigurationChanged, change: func(scope *confirmationHandoffScope) { scope.Code = "new" }},
		{name: "different account", change: func(scope *confirmationHandoffScope) { scope.Account = "other" }},
		{name: "missed deadline", refusal: confirmationRestartExpired, expired: true},
		{name: "changed live policy", refusal: confirmationRestartConfigurationChanged, otherPolicy: true},
		{name: "corrupt file", corrupt: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "entry-confirmations.json")
			before := execTestEngine(2, time.Minute)
			checkpointConfirmationAction(t, before, start, first, deadline, policy, nil)
			before.saveConfirmationHandoff(path, valid, start.Add(time.Second))
			scope := valid
			if tc.change != nil {
				tc.change(&scope)
			}
			if tc.corrupt {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, bytes.Replace(raw, []byte(`"Streak":1`), []byte(`"Streak":2`), 1), 0600); err != nil {
					t.Fatal(err)
				}
			}
			at, bar := start.Add(5*time.Minute), first.Add(5*time.Minute)
			if tc.expired {
				at, bar = start.Add(10*time.Minute), first.Add(10*time.Minute)
			}
			currentPolicy := policy
			if tc.otherPolicy {
				currentPolicy = strings.Repeat("b", 64)
			}
			after := execTestEngine(2, time.Minute)
			after.restoreConfirmationHandoff(path, scope, at)
			report := newCycleDecisionBuilder(nil, at)
			if out := checkpointConfirmationAction(t, after, at, bar, deadline, currentPolicy, report); len(out) != 0 {
				t.Fatal("unusable evidence advanced confirmation", out)
			}
			ended := report.symbol("SBER").ConfirmationEnds
			if tc.refusal == "" && len(ended) != 0 || tc.refusal != "" && (len(ended) != 1 || ended[0].Outcome != tc.refusal) {
				t.Fatal("unexpected restart outcome", ended)
			}
			if err := validateDecisionAuditConfirmations(decisionAuditRecord{Stage: "execution_candidates", ActionIndex: -1, Confirmations: report.auditConfirmations()}); err != nil {
				t.Fatal("restart reasons must be accepted in the decision journal", err)
			}
			if s := after.observedSnapshot(at); len(s) != 1 || s[0].Streak != 1 || s[0].Resumed {
				t.Fatal("fresh evidence did not start a new series", s)
			}
		})
	}
}

func TestSandboxConfirmationHandoffUsesStandardTradeLoopShutdown(t *testing.T) {
	broker := &cycleCheckpointBroker{workflowTestBroker: &workflowTestBroker{cash: 10_000}, account: "fixture"}
	state := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, state, broker, nil)
	e.decisionAudit = &engineDecisionAudit{journal: &decisionAuditJournal{codeID: strings.Repeat("a", 64)}}
	e.cfg.ExecConfirm, e.cfg.ExecHold = 3, time.Minute
	ind := strategy.NewSet(strategy.SetConfig{})
	src := &sandboxTradingCandles{}
	stocks := []Stock{{Ticker: "SBER"}}
	now := time.Now().In(risk.MSK)
	last := now.Truncate(5 * time.Minute).Add(-5 * time.Minute)
	if last.Day() != now.Day() || !now.After(last.Add(5*time.Minute+time.Second)) {
		t.Skip("requires a closed candle on the current Moscow date")
	}
	checkpointConfirmationAction(t, e, last.Add(5*time.Minute+time.Second), last, last.Add(time.Hour), "", nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runTrade(ctx, src, ind, stocks, e, time.Minute, 5, 2, 0, 0)
	path, scope := e.confirmationHandoff(src, ind, stocks, 5, 2, 0, 0)
	if path == "" || scope.Account == "" || scope.Configuration == "" || scope.Pipeline == "" {
		t.Fatal("standard Sandbox launch did not bind the checkpoint", scope)
	}
	after := execTestEngine(3, time.Minute)
	after.restoreConfirmationHandoff(path, scope, time.Now())
	if s := after.observedSnapshot(time.Now()); len(s) != 1 || s[0].Streak != 1 || !s[0].Resumed || broker.requests != 0 {
		t.Fatal("trade loop shutdown did not hand off observation", s)
	}
}
