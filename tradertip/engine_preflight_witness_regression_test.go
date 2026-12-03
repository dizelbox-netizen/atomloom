package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

type preflightWitnessBroker struct {
	*executionOriginBroker
	accounts, quotes, working int
}

func (b *preflightWitnessBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	b.accounts++
	if b.accounts > 2 {
		b.t.Fatal("evidence collector queried a later replacement account")
	}
	return b.workflowTestBroker.AccountSnapshot()
}
func (b *preflightWitnessBroker) Quote(ticker string) (broker.Quote, error) {
	b.quotes++
	started := time.Now()
	q, err := b.workflowTestBroker.Quote(ticker)
	q.Bid = 99.99
	q.Book = &broker.TopOfBook{Ticker: ticker, FIGI: "FIXTURE-L1", LotSize: 1, Depth: 1, BidLevels: 1, AskLevels: 1,
		BidLots: 17, AskLots: 23, RequestedAt: started, ReceivedAt: time.Now()}
	return q, err
}
func (b *preflightWitnessBroker) WorkingOrders() ([]broker.Order, error) {
	b.working++
	return b.workflowTestBroker.WorkingOrders()
}

func TestPreflightWitnessActualCycleRetainsOriginalFinalInputs(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "engine.json")
	b := &preflightWitnessBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxShare = .1
	if err := configureDecisionAudit(e, filepath.Join(root, "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	if len(b.requests) != 1 || b.accounts != 2 || b.quotes != 1 {
		t.Fatal("fixture did not execute its original native Cycle with one book read", len(b.requests), b.accounts, b.quotes)
	}
	raw, err := os.ReadFile(path + ".entry-preflights.jsonl")
	if err != nil {
		t.Fatal("final consumed account/quotes/reserves/risk inputs were not retained with request", err)
	}
	var first map[string]json.RawMessage
	for i, c := range raw {
		if c == '\n' {
			if err := json.Unmarshal(raw[:i], &first); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if len(first["preflight"]) == 0 || len(first["request"]) == 0 {
		t.Fatal("preflight receipt is missing original financial inputs")
	}
	submissions, err := os.ReadFile(path + ".submissions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	report, err := verifyEntryPreflightBundle(raw, submissions, decisionParametersCode(), maxEntryPreflightJournalBytes)
	if err != nil || len(report.Bindings) != 1 || report.Bindings[0].PreflightQuote == nil || report.Bindings[0].PreflightBookIssue != "" {
		t.Fatalf("original preflight L1 was not replayed: %+v, %v", report, err)
	}
	quote := report.Bindings[0].PreflightQuote
	if quote.Quote.Book == nil || quote.Quote.Book.BidLots != 17 || quote.Quote.Book.AskLots != 23 ||
		quote.Quote.Book.FIGI != "FIXTURE-L1" || quote.CheckedAt.Before(quote.Quote.Book.ReceivedAt) {
		t.Fatalf("wrong preflight book or clocks: %+v", quote)
	}
	pairs, err := readEntryPreflights(bytes.NewReader(raw), maxEntryPreflightJournalBytes)
	if err != nil {
		t.Fatal(err)
	}
	badBook := pairs[0].Prepared.Preflight.Quotes[0].Quote.Book
	badBook.ReceivedAt = quote.CheckedAt.Add(time.Millisecond)
	if err := verifyEntryPreflight(pairs[0].Prepared.Preflight); err == nil {
		t.Fatal("late book bound to preflight")
	}
	fills, err := os.ReadFile(path + ".fills.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--preflights", path + ".entry-preflights.jsonl", "--expected-preflights-sha256", researchstore.Hash(raw),
		"--submissions", path + ".submissions.jsonl", "--expected-submissions-sha256", researchstore.Hash(submissions),
		"--code-sha256", decisionParametersCode(), "--fills", path + ".fills.jsonl"}
	var output, stderr bytes.Buffer
	if err := runEntryPreflightCheck(args, &output, &stderr); err == nil {
		t.Fatal("accepted fills without a pinned identity")
	}
	if err := runEntryPreflightCheck(append(args, "--expected-fills-sha256", researchstore.Hash(fills)), &output, &stderr); err != nil {
		t.Fatal(err)
	}
	var measured entryPreflightResult
	if err := json.Unmarshal(output.Bytes(), &measured); err != nil || measured.FillCoverage == nil || measured.FillCoverage.OrdersWithCosts != 1 ||
		len(measured.Bindings) != 1 || measured.ExecutionAuthorized || measured.LiveApproved {
		t.Fatalf("native journals did not bind an observed cost: %v, %s", err, output.String())
	}
	cost := measured.Bindings[0].ExecutionCosts
	if shares := b.requests[0].Shares; cost == nil || cost.FilledShares != shares || cost.SharesWithoutFill != 0 ||
		cost.DisplayedSideShares != 23 || !sameFillAmount(cost.SpreadRub, float64(shares)*.005) || cost.SlippageRub != 0 || cost.CommissionRub != 0 {
		t.Fatalf("unexpected native entry execution costs: %+v", cost)
	}
	if target := os.Getenv("TRADERTIP_PREFLIGHT_EXPORT"); target != "" {
		if err := os.MkdirAll(target, 0700); err != nil {
			t.Fatal(err)
		}
		for name, source := range map[string]string{"preflights.jsonl": path + ".entry-preflights.jsonl", "submissions.jsonl": path + ".submissions.jsonl", "fills.jsonl": path + ".fills.jsonl", "checkpoint.json": path, "events.jsonl": filepath.Join(root, "audit/events.jsonl")} {
			data, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(target, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(target, "observed-costs.json"), output.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPreflightWitnessAmbiguousSubmissionMoneyCannotSelectLastValue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	if _, err := e.beginSubmission(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, 100); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path + ".submissions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte(`"shares":1`), []byte(`"SHARES":999,"shares":1`), 1)
	if err := os.WriteFile(path+".submissions.jsonl", raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSubmissionHistory(path + ".submissions.jsonl"); err == nil {
		t.Fatal("duplicate financial key was resolved to its favourable last value")
	}
}

func TestPreflightWitnessLegacyOptionalJournalFieldsRetainUncertainty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	if err := os.WriteFile(path+".submissions.jsonl", []byte("{\"id\":\"legacy\",\"ticker\":\"A\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := readSubmissionHistory(path + ".submissions.jsonl")
	if err != nil || len(rows) != 1 || rows[0].Intent.Version != 0 || rows[0].Intent.Request != nil {
		t.Fatal("legacy optional metadata changed the historical parser contract", err)
	}
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	if !e.uncertainTickers["A"] || e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1, Price: 100}) == nil {
		t.Fatal("compatible legacy read erased uncertain execution")
	}
}
