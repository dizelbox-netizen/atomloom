package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAccountingChainMissingAdapterGuardPreservesFillAndHoldsNextEntry(t *testing.T) {
	e, _, _, a := kellyFinalEngine(t)
	e.cfg.KellyCap = false
	a.Ticker, a.EntryDecision = "SBER", nil
	a = freshnessAction(t, a, time.Now())
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &missingKellyGuardBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}}
	e.br = b
	e.SetStatePath(path)
	if err := configureDecisionAudit(e, filepath.Join(filepath.Dir(path), "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.closeDecisionAudit() })
	if err := e.place(context.Background(), a, nil); err != nil || len(b.requests) != 1 || b.cash != 9700 || b.quantity != 3 || e.ledger["SBER"].qty != 3 {
		t.Fatal("missing guard lost actual returned cash/position", err, b.cash, b.quantity, e.ledger["SBER"])
	}
	fills, err := readOrderFillJournal(context.Background(), path+".fills.jsonl")
	if err != nil || len(fills.Orders) != 1 {
		t.Fatal("actual fill was lost", err)
	}
	for _, fill := range fills.Orders {
		if !fill.CoverageComplete || !fill.FeesConfirmed || fill.CumulativeShares != 3 || fill.CumulativeNotional != 300 {
			t.Fatal("actual fill amounts changed", fill)
		}
	}
	a.Ticker = "B"
	a = freshnessAction(t, a, time.Now())
	if err := e.place(context.Background(), a, nil); err == nil || len(b.requests) != 1 {
		t.Fatal("missing native adapter guard permitted a further entry", err)
	}
	raw, err := os.ReadFile(path + ".entry-preflights.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readEntryPreflights(bytes.NewReader(raw), maxEntryPreflightJournalBytes); err == nil || !bytes.Contains(raw, []byte("original_final_accounting_checks_invalid")) {
		t.Fatal("missing accounting adapter guard acquired verified coverage")
	}
}

func TestAccountingChainNativeSuccessAndLateDenialsBindCommonRuntime(t *testing.T) {
	for _, mode := range []string{"accounting-success", "accounting-financial", "accounting-uncertain", "accounting-risk"} {
		t.Run(mode, func(t *testing.T) {
			in := runtimeChainFixture(t, true, mode)
			r, err := verifyRuntimeChain(in)
			if err != nil || r.Schema != "recorded-runtime-chain-v6-independent-holds" || !r.ClosingAccountMatched || len(r.AccountingEvidence) != 1 {
				t.Fatal("native original accounting runtime join failed", err, r)
			}
			b := r.AccountingEvidence[0]
			if !b.ContractBound || !b.PositionBound || !b.OriginalSourcesMatched || b.FullHoldProvenance || r.FullProfileReady || r.ExecutionAuthorized || r.LiveApproved {
				t.Fatal("native accounting coverage absent or overstated", b)
			}
			if b.FinalStagesComplete != (mode == "accounting-success") || (r.OrderFills > 0) != (mode == "accounting-success") {
				t.Fatal("unsent/partial guard confused with successful dispatch", mode, r)
			}
			if !containsBinding(r.MissingBindings, "accounting_checkpoint_epoch_and_complete_hold_history") {
				t.Fatal("source join released unresolved history gate")
			}
			exportRuntimeChain(t, in, r, mode)
		})
	}
}

func containsBinding(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func TestAccountingChainCoherentContractAndPositionChangesAreRejected(t *testing.T) {
	original := runtimeChainFixture(t, true, "accounting-success")
	for _, kind := range []string{"remove-flag", "false-flag", "adapter-flag", "drop-all", "drop-last", "position", "epoch", "held-and-position", "foreign-action", "late-clock", "extra-after-denial", "stage"} {
		t.Run(kind, func(t *testing.T) {
			in := original
			in.Preflights = runtimeRehashPreflights(t, in.Preflights, func(r *entryPreflightRecord) {
				switch kind {
				case "remove-flag":
					if r.Phase == "concluded" {
						r.AccountingRequired = nil
					}
				case "false-flag":
					v := false
					r.AccountingRequired = &v
				case "adapter-flag":
					v := false
					r.AccountingAdapterGuardRequired = &v
				case "drop-all":
					r.AccountingChecks = nil
				case "drop-last":
					if r.Phase == "concluded" {
						r.AccountingChecks = r.AccountingChecks[:len(r.AccountingChecks)-1]
					}
				default:
					if r.Phase != "concluded" {
						return
					}
					c := &r.AccountingChecks[len(r.AccountingChecks)-1]
					switch kind {
					case "position":
						c.Position.Life++
					case "epoch":
						c.PositionEpoch++
					case "held-and-position":
						c.Held, c.Position.Quantity = 999, 999
					case "foreign-action":
						c.Action.Ticker = "OTHER"
					case "late-clock":
						c.CompletedAt = r.At.AddDate(0, 0, 1)
					case "extra-after-denial":
						c.State.Issues["*"] = "coherent deny"
						c.Outcome = "entry_denied"
						r.AccountingChecks = append(r.AccountingChecks, *c)
					case "stage":
						c.Stage = "after_broker_evidence"
					}
				}
			})
			if _, err := verifyRuntimeChain(in); err == nil {
				t.Fatal("coherent contract/position corruption accepted", kind)
			}
		})
	}
}

func TestAccountingChainCatalogueSessionAndPinnedSourcesStayRequired(t *testing.T) {
	original := runtimeChainFixture(t, true, "accounting-uncertain")
	for _, kind := range []string{"schema", "session", "changed-journal", "empty-journal", "unknown-field", "no-input", "no-optin"} {
		t.Run(kind, func(t *testing.T) {
			in := original
			var catalogue runtimeAccountingCatalogue
			_ = json.Unmarshal(in.AccountingSources, &catalogue)
			switch kind {
			case "schema":
				catalogue.Schema = "unqualified"
			case "session":
				catalogue.Session = "foreign"
			case "changed-journal":
				catalogue.Journal = strings.Replace(catalogue.Journal, "native-runtime-late-request", "different-request", 1)
			case "empty-journal":
				catalogue.Journal = ""
			case "unknown-field":
				in.AccountingSources = []byte(`{"Schema":"runtime-original-accounting-v1","extra":true}`)
			case "no-input":
				in.AccountingSources = nil
			case "no-optin":
				in.AccountingReplay = false
			}
			if kind != "unknown-field" && kind != "no-input" {
				in.AccountingSources, _ = json.Marshal(catalogue)
			}
			if _, err := verifyRuntimeChain(in); err == nil {
				t.Fatal("unbound original accounting catalogue accepted", kind)
			}
		})
	}
}

func TestAccountingChainLegacyContractCannotAcquireNativePositionCoverage(t *testing.T) {
	in := runtimeChainFixture(t, true, "accounting-success")
	in.Preflights = runtimeRehashPreflights(t, in.Preflights, func(r *entryPreflightRecord) {
		r.AccountingRequired, r.AccountingAdapterGuardRequired = nil, nil
		legacyRunPreflightForTest(r)
		for i := range r.AccountingChecks {
			r.AccountingChecks[i].Schema = "consumed-independent-hold-v1"
			r.AccountingChecks[i].Position, r.AccountingChecks[i].PositionEpoch = nil, 0
			r.AccountingChecks[i].PositionRunID = ""
		}
	})
	r, err := verifyRuntimeChain(in)
	if err != nil || len(r.AccountingEvidence) != 1 || r.AccountingEvidence[0].ContractBound || r.AccountingEvidence[0].PositionBound ||
		!containsBinding(r.MissingBindings, "accounting_original_position_identity_unverified") || r.ExecutionAuthorized {
		t.Fatal("legacy scalar became native position proof", err, r)
	}
}

func TestAccountingChainMissingSourcesAndUnconsumedStreamRemainGaps(t *testing.T) {
	in := runtimeChainFixture(t, true, "accounting-success")
	in.Preflights = runtimeRehashPreflights(t, in.Preflights, func(r *entryPreflightRecord) {
		for i := range r.AccountingChecks {
			r.AccountingChecks[i].Source, r.AccountingChecks[i].SourceIssue = nil, "checkpoint_only"
		}
	})
	r, err := verifyRuntimeChain(in)
	if err != nil || r.AccountingEvidence[0].OriginalSourcesMatched || !containsBinding(r.MissingBindings, "accounting_original_source_unverified") {
		t.Fatal("missing source was invented", err)
	}
	var catalogue runtimeAccountingCatalogue
	_ = json.Unmarshal(in.AccountingSources, &catalogue)
	e, _ := originalHoldEngine(t)
	e.HoldNewEntries("unconsumed independent source")
	journal, _, _ := e.accountingOriginalEvidence()
	catalogue.Journal = string(journal)
	in.AccountingSources, _ = json.Marshal(catalogue)
	if _, err := verifyRuntimeChain(in); err == nil {
		t.Fatal("unconsumed source accepted")
	}
}

func TestAccountingChainResourceBudgetsFailClosed(t *testing.T) {
	in := runtimeChainFixture(t, true, "accounting-success")
	pairs, err := readEntryPreflights(bytes.NewReader(in.Preflights), maxEntryPreflightJournalBytes)
	if err != nil || len(pairs) != 1 {
		t.Fatal("native positive control unavailable", err)
	}
	var catalogue runtimeAccountingCatalogue
	if err := json.Unmarshal(in.AccountingSources, &catalogue); err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{819, 820, 1025} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			requests := map[string]entryPreflightPair{}
			for i := 0; i < count; i++ {
				requests[fmt.Sprint(i)] = pairs[0]
			}
			result := runtimeChainResult{Session: catalogue.Session}
			err := verifyRuntimeAccounting(in, requests, &result, map[string]bool{})
			if count == 819 { // 4095 original reads, inside both request/read budgets.
				if err != nil || len(result.AccountingEvidence) != count {
					t.Fatal("bounded replay positive control refused", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "budget") {
				t.Fatal("unbounded original accounting replay accepted", count, err)
			}
		})
	}
	for _, kind := range []string{"catalogue", "journal"} {
		t.Run(kind, func(t *testing.T) {
			changed := in
			if kind == "catalogue" {
				changed.AccountingSources = bytes.Repeat([]byte{' '}, (32<<20)+1)
			} else {
				catalogue.Journal = strings.Repeat(" ", maxAccountingOriginalBytes+1)
				changed.AccountingSources, _ = json.Marshal(catalogue)
			}
			if err := verifyRuntimeAccounting(changed, nil, &runtimeChainResult{Session: catalogue.Session}, map[string]bool{}); err == nil {
				t.Fatal("oversized accounting input accepted", kind)
			}
		})
	}
}

func TestAccountingChainActualCLIAndUnchangedDefaultReport(t *testing.T) {
	in := runtimeChainFixture(t, true, "accounting-financial")
	expected, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	args := []string{"--code-sha256", in.CodeID, "--accounting-replay"}
	files := map[string][]byte{"audit": in.Events, "profiles": in.Profiles, "preflights": in.Preflights,
		"submissions": in.Submissions, "fills": in.Fills, "checkpoint": in.Checkpoint, "accounting-sources": in.AccountingSources}
	for _, name := range []string{"audit", "profiles", "preflights", "submissions", "fills", "checkpoint", "accounting-sources"} {
		path := filepath.Join(root, name+".json")
		if err := os.WriteFile(path, files[name], 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--"+name, path, "--expected-"+name+"-sha256", adaptiveSourceHash(files[name]))
	}
	var out, stderr bytes.Buffer
	if err := runRuntimeChainCheck(args, &out, &stderr); err != nil {
		t.Fatal(err, stderr.String())
	}
	want, _ := json.Marshal(expected)
	if !bytes.Equal(bytes.TrimSpace(out.Bytes()), want) {
		t.Fatal("CLI common accounting result differs")
	}
	plain := in
	plain.AccountingReplay, plain.AccountingSources = false, nil
	old, err := verifyRuntimeChain(plain)
	if err != nil || old.Schema != "recorded-runtime-chain-v1" || old.AccountingEvidence != nil {
		t.Fatal("new accounting opt-in changed old default report", err)
	}
	for _, flag := range []string{"--trade", "--live", "--sandbox"} {
		out.Reset()
		stderr.Reset()
		if err := runRuntimeChainCheck(append(append([]string(nil), args...), flag), &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("execution flag accepted by readonly join", flag)
		}
	}
}
