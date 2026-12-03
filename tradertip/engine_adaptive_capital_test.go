package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/broker"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

func adaptiveCapitalFixture(t *testing.T, late bool) (*Engine, *preflightContextBroker, []byte, []byte, []entryPreflightPair) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &preflightContextBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxShare = .2
	rc := e.rk.Config()
	rc.MaxPosShare = .1
	e.rk = risk.New(rc)
	n := 1
	if late {
		n = 0
	}
	e.SetAdaptive(adaptiveLosses(n))
	if err := configureDecisionAudit(e, filepath.Join(filepath.Dir(path), "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	quantity := 4
	if late {
		quantity = 9
		b.beforeGuard = func() {
			e.accountAdaptiveOutcome(admittedLearningTrade("capital-late-adapter", -10, time.Now().Add(-time.Second)))
		}
	}
	err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: quantity, Price: 100}, time.Now()), nil)
	if !late && (err != nil || len(b.requests) != 1) {
		t.Fatal("allowed capital fixture failed", err)
	}
	if late && (err == nil || !strings.Contains(err.Error(), "adaptive capital cap") || len(b.requests) != 0) {
		t.Fatal("late loss escaped adapter boundary", err)
	}
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path + ".entry-preflights.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	submissions, err := os.ReadFile(path + ".submissions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	pairs, err := readEntryPreflights(bytes.NewReader(raw), maxEntryPreflightJournalBytes)
	if err != nil || len(pairs) != 1 {
		t.Fatal("native capital receipt invalid", err)
	}
	return e, b, raw, submissions, pairs
}

func TestAdaptiveCapitalActualAllowedAndLateRefusedReceiptsReplay(t *testing.T) {
	for _, late := range []bool{false, true} {
		e, b, raw, submissions, pairs := adaptiveCapitalFixture(t, late)
		p, c := pairs[0].Prepared, pairs[0].Concluded
		if p.Schema != entryAdaptivePreflightRecordSchema || len(c.AdaptiveChecks) < 3 {
			t.Fatal("native capital checks omitted")
		}
		last := c.AdaptiveChecks[len(c.AdaptiveChecks)-1]
		if last.BaseFraction != .1 || last.Capacity != 500 || last.Control.Scale != .5 {
			t.Fatal("wrong native capital basis", last)
		}
		if late {
			if c.Outcome != "adapter_guard_unsent" || last.Outcome != "cap_exceeded" || c.AdaptiveChecks[0].Control.Scale != 1 || e.entryCountSnapshot() != 0 || b.cash != 10000 {
				t.Fatal("refusal invented an execution", c.Outcome, last.Outcome)
			}
		} else if c.Outcome != "adapter_returned_ok" || last.Outcome != "allowed_scaled" || last.Notional != 400 || b.cash != 9600 {
			t.Fatal("allowed capital arithmetic differs")
		}
		result, err := verifyEntryPreflightBundle(raw, submissions, decisionParametersCode(), maxEntryPreflightJournalBytes)
		if err != nil || len(result.Bindings) != 1 || !result.Bindings[0].AdaptiveCapitalVerified || result.Bindings[0].AdaptiveChecks != len(c.AdaptiveChecks) || result.FullExecutionReady || result.ExecutionAuthorized || result.LiveApproved {
			t.Fatal(result, err)
		}
		if root := os.Getenv("TRADERTIP_ADAPTIVE_CAPITAL_EXPORT"); root != "" {
			name := "allowed"
			if late {
				name = "late-refused"
			}
			folder := filepath.Join(root, name)
			if err := os.MkdirAll(folder, 0700); err != nil {
				t.Fatal(err)
			}
			report, _ := json.Marshal(result)
			for file, data := range map[string][]byte{"preflights.jsonl": raw, "submissions.jsonl": submissions, "result.json": append(report, '\n')} {
				if err := os.WriteFile(filepath.Join(folder, file), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func capitalPairRaw(t *testing.T, pair entryPreflightPair) []byte {
	t.Helper()
	var err error
	pair.Prepared.Digest, err = preflightRecordDigest(pair.Prepared)
	if err != nil {
		t.Fatal(err)
	}
	pair.Concluded.Previous = pair.Prepared.Digest
	pair.Concluded.Digest, err = preflightRecordDigest(pair.Concluded)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := json.Marshal(pair.Prepared)
	second, _ := json.Marshal(pair.Concluded)
	return append(append(append(first, '\n'), second...), '\n')
}

func TestAdaptiveCapitalRejectsRehashedInputsMissingChecksAndConclusions(t *testing.T) {
	_, _, _, submissions, pairs := adaptiveCapitalFixture(t, false)
	for name, change := range map[string]func(*entryPreflightPair){
		"equity":         func(p *entryPreflightPair) { p.Concluded.AdaptiveChecks[0].Equity++ },
		"larger basis":   func(p *entryPreflightPair) { p.Concluded.AdaptiveChecks[0].BaseFraction = .2 },
		"upper price":    func(p *entryPreflightPair) { p.Concluded.AdaptiveChecks[0].UpperPrice++ },
		"scale":          func(p *entryPreflightPair) { p.Concluded.AdaptiveChecks[0].Control.Scale = 1 },
		"state":          func(p *entryPreflightPair) { p.Concluded.AdaptiveChecks[0].Control.State = "{}" },
		"capacity":       func(p *entryPreflightPair) { p.Concluded.AdaptiveChecks[0].Capacity++ },
		"notional":       func(p *entryPreflightPair) { p.Concluded.AdaptiveChecks[0].Notional-- },
		"trial":          func(p *entryPreflightPair) { p.Concluded.AdaptiveChecks[0].Trial = true },
		"financial link": func(p *entryPreflightPair) { p.Concluded.AdaptiveChecks[0].BrokerCheck = nil },
		"missing checks": func(p *entryPreflightPair) { p.Concluded.AdaptiveChecks = nil },
		"late completion": func(p *entryPreflightPair) {
			n := len(p.Concluded.AdaptiveChecks) - 1
			p.Concluded.AdaptiveChecks[n].CompletedAt = p.Concluded.At.Add(time.Second)
		},
	} {
		t.Run(name, func(t *testing.T) {
			encoded, _ := json.Marshal(pairs[0])
			var pair entryPreflightPair
			if err := json.Unmarshal(encoded, &pair); err != nil {
				t.Fatal(err)
			}
			change(&pair)
			if _, err := verifyEntryPreflightBundle(capitalPairRaw(t, pair), submissions, decisionParametersCode(), maxEntryPreflightJournalBytes); err == nil {
				t.Fatal("altered adaptive capital evidence accepted")
			}
		})
	}
}

func TestAdaptiveCapitalLegacyRecordsDoNotAcquireCapitalCoverage(t *testing.T) {
	_, _, _, submissions, pairs := adaptiveCapitalFixture(t, false)
	pair := pairs[0]
	pair.Prepared.Schema, pair.Concluded.Schema = entryPreflightRecordSchema, entryPreflightRecordSchema
	if _, err := readEntryPreflights(bytes.NewReader(capitalPairRaw(t, pair)), maxEntryPreflightJournalBytes); err == nil {
		t.Fatal("unversioned capital extension accepted")
	}
	pair.Concluded.AdaptiveChecks = nil
	result, err := verifyEntryPreflightBundle(capitalPairRaw(t, pair), submissions, decisionParametersCode(), maxEntryPreflightJournalBytes)
	if err != nil || result.Bindings[0].AdaptiveCapitalVerified || result.Bindings[0].AdaptiveChecks != 0 || result.FullExecutionReady {
		t.Fatal("legacy receipt claimed new coverage", err)
	}
}

func TestAdaptiveCapitalControlPreservesTrialScaleWithoutDoubleMultiplication(t *testing.T) {
	b := validSnapshotBroker()
	e := recoveryEngine(t, "", b, nil)
	e.cfg.MaxShare, e.cfg.AdvTrialScore, e.cfg.AdvTrialSize = .2, .8, .25
	rc := e.rk.Config()
	rc.MaxPosShare = .1
	e.rk = risk.New(rc)
	a := adaptiveLosses(1)
	e.SetAdaptive(a)
	act := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Trial: true, Shares: 1, Price: 100}, time.Now())
	d := *act.EntryDecision
	d.Score = .9
	var err error
	act.EntryDecision, err = trades.SealEntryDecision(d)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := e.adaptiveEntryControlObserved(act, true)
	if err != nil || control.scale != .125 || !control.trial {
		t.Fatal(control, err)
	}
	if err := e.place(context.Background(), act, nil); err != nil || b.buys != 1 {
		t.Fatal("valid one-share trial rejected or re-scaled", err)
	}
}

func TestAdaptiveCapitalRuntimeChainIncludesRecordedCapAndUnsentIntent(t *testing.T) {
	for _, mode := range []string{"adaptive-capital", "adaptive-late-capital"} {
		in := runtimeChainFixture(t, true, mode)
		result, err := verifyRuntimeChain(in)
		if err != nil || result.Requests != 1 || result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved {
			t.Fatal(mode, err)
		}
		action := result.Cycles[0].Actions[0]
		if !action.AdaptiveCapitalVerified || action.AdaptiveCapitalChecks < 2 {
			t.Fatal("common chain omitted current capital inputs")
		}
		if mode == "adaptive-late-capital" && (result.OrderFills != 0 || action.BrokerOrderID != "") {
			t.Fatal("locally completed unsent intent invented an order")
		}
		exportRuntimeChain(t, in, result, mode)
	}
}

func TestAdaptiveCapitalCommonChainRejectsSeparatelyValidRuleRevision(t *testing.T) {
	in := runtimeChainFixture(t, true, "adaptive-capital")
	in.Preflights = runtimeRehashPreflights(t, in.Preflights, func(r *entryPreflightRecord) {
		for i := range r.AdaptiveChecks {
			var wire struct {
				Version int               `json:"version"`
				Scope   string            `json:"scope"`
				Config  adaptation.Config `json:"config"`
				State   adaptation.State  `json:"state"`
			}
			if err := json.Unmarshal([]byte(r.AdaptiveChecks[i].Control.State), &wire); err != nil {
				t.Fatal(err)
			}
			wire.Config.MinTrades++ // inactive for this ticker, but a different policy
			raw, err := json.Marshal(wire)
			if err != nil {
				t.Fatal(err)
			}
			r.AdaptiveChecks[i].Control.State = string(raw)
		}
	})
	if _, err := verifyEntryPreflightBundle(in.Preflights, in.Submissions, in.CodeID, maxEntryPreflightJournalBytes); err != nil {
		t.Fatal("standalone recorded financial/control observations should remain valid", err)
	}
	if _, err := verifyRuntimeChain(in); err == nil {
		t.Fatal("post-decision rule revision passed the common profile join")
	}
}

var _ broker.Broker = (*preflightContextBroker)(nil)
