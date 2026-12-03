package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategy"
)

type executionOriginBroker struct {
	*workflowTestBroker
	t        *testing.T
	path     string
	requests []broker.OrderRequest
}

func (*executionOriginBroker) Live() bool { return false }
func (*executionOriginBroker) CachedInstrumentMetadata(string) (broker.InstrumentMetadata, bool) {
	return broker.InstrumentMetadata{Lot: 1, Tick: .01, KnownAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Source: "synthetic"}, true
}
func (b *executionOriginBroker) SubmitOrder(request broker.OrderRequest) (*broker.Order, error) {
	rows := readSubmissionEvents(b.t, b.path)
	if len(rows) == 0 || rows[len(rows)-1].Request == nil || *rows[len(rows)-1].Request != request || rows[len(rows)-1].Done {
		b.t.Fatal("broker received a request without its original durable intent")
	}
	b.requests = append(b.requests, request)
	order, err := b.fill(request.Ticker, request.Shares, request.Limit, request.IsBuy)
	if order != nil {
		order.ID = "exchange-" + request.RequestID
	}
	return order, err
}

func TestExecutionOriginActualCycleSurvivesProposalAndRestart(t *testing.T) {
	for _, mode := range []string{"automatic", "manual", "restart"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "engine.json")
			b := &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}
			e := recoveryEngine(t, path, b, nil)
			e.cfg.MaxShare = .1
			e.SetManual(mode != "automatic")
			if err := configureDecisionAudit(e, filepath.Join(root, "audit"), decisionParametersCode(), 8<<20); err != nil {
				t.Fatal(err)
			}
			expectedCycle := e.decisionAudit.journal.session + "/1"
			e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
			if err := e.closeDecisionAudit(); err != nil {
				t.Fatal(err)
			}
			if mode != "automatic" {
				proposals := e.PendingOrders()
				if len(proposals) != 1 {
					t.Fatal("expected original proposal", proposals)
				}
				raw, _ := json.Marshal(proposals[0])
				var row map[string]json.RawMessage
				if err := json.Unmarshal(raw, &row); err != nil {
					t.Fatal(err)
				}
				var cycle string
				if json.Unmarshal(row["cycleId"], &cycle) != nil || cycle != expectedCycle {
					t.Fatal("actual manual Cycle lost original proposal provenance")
				}
				e.saveState()
				if mode == "restart" {
					e = recoveryEngine(t, path, b, nil)
					e.RestoreState()
					if len(e.PendingOrders()) != 1 || e.PendingOrders()[0].Revision != proposals[0].Revision {
						t.Fatal("restart altered original proposal identity")
					}
				}
				if err := e.Confirm(context.Background(), proposals[0].ID, proposals[0].Revision); err != nil {
					t.Fatal(err)
				}
				if err := e.Confirm(context.Background(), proposals[0].ID, proposals[0].Revision); err == nil {
					t.Fatal("duplicate confirmation accepted")
				}
			}
			rows := readSubmissionEvents(t, path)
			if len(rows) != 2 || rows[0].CycleID != expectedCycle || rows[0].DecisionActionID != expectedCycle+"/execution/0" || len(b.requests) != 1 || rows[1].BrokerOrderID != "exchange-"+b.requests[0].RequestID {
				t.Fatal("actual decision/intent/request/broker join incomplete", rows)
			}
			fills, err := readOrderFillJournal(context.Background(), path+".fills.jsonl")
			if err != nil {
				t.Fatal(err)
			}
			fill, ok := fills.Orders[rows[1].BrokerOrderID]
			if !ok || !fill.CoverageComplete || !fill.FeesConfirmed || fill.CumulativeShares != b.quantity || fill.CumulativeNotional != float64(b.quantity)*100 || e.ledger["SBER"].qty != b.quantity || b.cash != 10000-fill.CumulativeNotional {
				t.Fatal("request/fill/checkpoint/cash join failed", fill)
			}
			if e.requiresReconciliation() {
				t.Fatal("healthy execution acquired a hold")
			}
			if target := os.Getenv("TRADERTIP_EXECUTION_ORIGIN_EXPORT"); target != "" {
				dir := filepath.Join(target, mode)
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				for name, src := range map[string]string{"events.jsonl": filepath.Join(root, "audit/events.jsonl"), "submissions.jsonl": path + ".submissions.jsonl", "fills.jsonl": path + ".fills.jsonl", "checkpoint.json": path} {
					raw, err := os.ReadFile(src)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestExecutionOriginSubmissionRejectsBrokenCorrelation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &identityBroker{t: t, path: path}
	e := recoveryEngine(t, path, b, nil)
	j, _ := testDecisionJournal(t)
	c := &decisionCycleAudit{journal: j, id: j.cycleID()}
	request, err := e.beginSubmission(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, 100, c.context(context.Background(), 0))
	if err != nil {
		t.Fatal(err)
	}
	rows := readSubmissionEvents(t, path)
	if len(rows) != 1 || rows[0].ID != request.RequestID {
		t.Fatal("missing fixture intent")
	}
	for _, kind := range []string{"missing-cycle", "missing-action", "foreign-cycle", "negative-index", "noncanonical-index"} {
		t.Run(kind, func(t *testing.T) {
			row := rows[0]
			switch kind {
			case "missing-cycle":
				row.CycleID = ""
			case "missing-action":
				row.DecisionActionID = ""
			case "foreign-cycle":
				row.DecisionActionID = c.id + "0/execution/0"
			case "negative-index":
				row.DecisionActionID = c.id + "/execution/-1"
			case "noncanonical-index":
				row.DecisionActionID = c.id + "/execution/00"
			}
			if validSubmissionEvent(row) {
				t.Fatal("broken original decision correlation accepted")
			}
		})
	}
	_ = j.Close()
}

func TestExecutionOriginEqualProposalFromNewCycleInvalidatesOldRevision(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	j, _ := testDecisionJournal(t)
	defer j.Close()
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	first := &decisionCycleAudit{journal: j, id: j.cycleID()}
	second := &decisionCycleAudit{journal: j, id: j.cycleID()}
	if err := e.proposeContext(first.context(context.Background(), 0), a); err != nil {
		t.Fatal(err)
	}
	original := e.PendingOrders()[0]
	if err := e.proposeContext(second.context(context.Background(), 0), a); err != nil {
		t.Fatal(err)
	}
	current := e.PendingOrders()
	if len(current) != 1 || current[0].ID != original.ID || current[0].Revision == original.Revision {
		t.Fatal("new original decision reused a stale confirmation revision")
	}
	if err := e.Confirm(context.Background(), original.ID, original.Revision); err == nil {
		t.Fatal("stale decision confirmation accepted")
	}
}
