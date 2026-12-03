package main

import (
	"bytes"
	"os"
	"testing"
	"time"

	"tradertip/internal/strategy"
)

func TestDecisionAuditRetainsUnsentSandboxConfirmations(t *testing.T) {
	journal, path := testDecisionJournal(t)
	engine := execTestEngine(3, 2*time.Minute)
	begin := time.Date(2026, 11, 30, 11, 0, 0, 0, time.UTC)
	for i, signal := range []strategy.Signal{strategy.Buy, strategy.Buy, strategy.Sell, strategy.Buy, strategy.Buy} {
		barBegin := begin.Add(time.Duration(i) * 5 * time.Minute)
		at := barBegin.Add(5*time.Minute + 20*time.Second)
		quote := sandboxConfirmationQuote(at, barBegin)
		quote.Raw = signal
		builder := newCycleDecisionBuilder([]Quote{quote}, at)
		var actions []Action
		if signal == strategy.Buy {
			actions = []Action{sandboxConfirmationAction(t, at, quote)}
		}
		env := decisionTestCapture(t, decisionTestArguments(), decisionDependencies{}, nil)
		trace := &decisionCycleAudit{journal: journal, id: journal.cycleID()}
		if err := journal.write(decisionAuditRecord{Cycle: trace.id, Stage: "decision", ActionIndex: -1, Envelope: env}); err != nil {
			t.Fatal(err)
		}
		trace.stage("after_rebalance", actions)
		var cycleRefusal string
		if i == 4 {
			cycleRefusal = confirmationRiskDenied
		}
		bars := engine.sandboxExecBars(at, []Quote{quote}, cycleRefusal, nil, nil)
		if i == 3 {
			delete(bars, quote.Ticker)
		}
		candidates := engine.applyExecObservation(at, nil, actions, bars, builder, false)
		for _, waiting := range engine.observedSnapshot(at) {
			symbol := builder.symbol(waiting.Ticker)
			symbol.Awaiting = append(symbol.Awaiting, waiting)
		}
		trace.executionCandidates(engine, at, candidates, builder)
		trace.end()
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := readDecisionAudit(bytes.NewReader(raw), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	cycles := 0
	for _, record := range records {
		if record.Stage != "execution_candidates" {
			continue
		}
		cycles++
		if len(record.Actions) != 0 || len(record.Confirmations) != 1 || record.Confirmations[0].Ticker != "SBER" {
			t.Fatalf("cycle %d has unexpected execution evidence: %+v", cycles, record)
		}
		row := record.Confirmations[0]
		switch cycles {
		case 1, 2:
			if len(row.Awaiting) != 1 || row.Awaiting[0].Streak != cycles || row.Awaiting[0].Need != 3 ||
				row.Awaiting[0].NextBarDeadline == "" || len(row.Ended) != 0 {
				t.Fatal("waiting evidence changed", row)
			}
		case 3:
			if len(row.Awaiting) != 0 || len(row.Ended) != 1 || row.Ended[0].Streak != 2 ||
				row.Ended[0].Outcome != "confirmation_signal_reversed" || !row.Ended[0].LastBar.Equal(begin.Add(5*time.Minute)) {
				t.Fatal("missing terminal evidence for the preceding series", row)
			}
		case 4:
			if len(row.Refused) != 1 || row.Refused[0].Outcome != "confirmation_bar_unavailable" ||
				!decisionValidHash(row.Refused[0].EntryDecisionID) {
				t.Fatal("missing refusal before the first confirmation", row)
			}
		case 5:
			if len(row.Refused) != 1 || row.Refused[0].Outcome != confirmationRiskDenied ||
				!decisionValidHash(row.Refused[0].EntryDecisionID) {
				t.Fatal("risk refusal reported as a candle failure", row)
			}
		}
	}
	if cycles != 5 {
		t.Fatalf("archived %d cycles, want 5", cycles)
	}
}

func TestDecisionAuditRejectsMisplacedConfirmationEvidence(t *testing.T) {
	journal, path := testDecisionJournal(t)
	cycle := journal.cycleID()
	if err := journal.write(decisionAuditRecord{Cycle: cycle, Stage: "capture_error", ActionIndex: -1}); err != nil {
		t.Fatal(err)
	}
	record := decisionAuditRecord{Cycle: cycle, Stage: "after_rebalance", ActionIndex: -1,
		Confirmations: []decisionAuditConfirmation{{Ticker: "SBER", Awaiting: []obsInfo{{
			Ticker: "SBER", Kind: "enterLong", Streak: 1, Need: 3, ClosedBars: true,
		}}}}}
	if err := journal.write(record); err != nil {
		t.Fatal(err)
	}
	(&decisionCycleAudit{journal: journal, id: cycle}).end()
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if records, err := readDecisionAudit(f, 2<<20); err == nil || records != nil {
		t.Fatal("accepted chained evidence outside its stage")
	}
}
