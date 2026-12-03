package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type waitingBookFixture struct {
	researchBookFixture
	started chan struct{}
	resume  chan struct{}
	read    func(context.Context, string) (broker.SandboxBookRead, error)
}

func (b *waitingBookFixture) SandboxBookContext(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	select {
	case <-b.resume:
		if b.read != nil {
			return b.read(ctx, ticker)
		}
		return b.researchBookFixture.SandboxBookContext(ctx, ticker)
	case <-ctx.Done():
		return broker.SandboxBookRead{}, ctx.Err()
	}
}

func TestCandidateBooksCaptureOneSeriesAndLeaveConfirmationPending(t *testing.T) {
	j, path := testDecisionJournal(t)
	br := &waitingBookFixture{started: make(chan struct{}, 1), resume: make(chan struct{})}
	e := execTestEngine(3, 2*time.Minute)
	e.decisionAudit, e.br = &engineDecisionAudit{journal: j}, br
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH"); err != nil {
		t.Fatal(err)
	}
	sampler := e.decisionAudit.books
	t.Cleanup(sampler.close)
	sampler.horizons = []time.Duration{time.Second}
	at := time.Now()
	begin := at.Add(-sandboxConfirmationInterval - 10*time.Second)
	q := sandboxConfirmationQuote(at, begin)
	q.Ticker = "FESH"
	action := sandboxConfirmationAction(t, at, q)
	bars := map[string]sandboxExecBar{"FESH": {begin: begin, observedAt: q.EntryMarket.ObservedAt,
		phaseUntil: at.Add(time.Hour), entryDeadline: at.Add(10 * time.Minute), receiptID: q.EntryMarket.VolumeReceiptID, step: sandboxConfirmationInterval}}
	before := []Action{action}
	if actions := e.applyExecObservation(at, nil, before, bars, nil, false); len(actions) != 0 {
		t.Fatal("capture fixture should still await confirmation")
	}
	wait := e.observedSnapshot(at)
	trace := &decisionCycleAudit{journal: j, id: j.cycleID()}
	e.sampleCandidateBooks(trace, at, bars, before, wait, nil, nil)
	if len(sampler.seen) != 0 {
		t.Fatal("uncaptured decision scheduled a book read")
	}
	trace.captured = true
	e.sampleCandidateBooks(trace, at, bars, before, wait, nil, nil)
	e.sampleCandidateBooks(trace, at, bars, before, wait, nil, nil)
	select {
	case <-br.started:
	case <-time.After(time.Second):
		t.Fatal("no asynchronous book read")
	}
	close(br.resume)
	done := make(chan struct{})
	go func() { sampler.jobs.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("research marks did not finish")
	}
	if br.calls != 2 || len(sampler.seen) != 1 || len(e.observedSnapshot(at)) != 1 {
		t.Fatal("duplicate capture or changed confirmation state")
	}
	var first time.Time
	for index, suffix := range []string{"-0.json", "-1.json"} {
		raw, err := os.ReadFile(filepath.Join(sampler.dir, action.EntryDecision.ID+suffix))
		if err != nil {
			t.Fatal(err)
		}
		var sample candidateBookSample
		if err := json.Unmarshal(raw, &sample); err != nil || sample.Status != "received" || sample.Origin.Cycle != trace.id ||
			sample.Origin.DecisionID != action.EntryDecision.ID || sample.Origin.Streak != 1 || sample.Origin.RequiredBars != 3 ||
			!sample.Origin.EntryDeadline.Equal(begin.Add(sandboxConfirmationInterval+2*time.Minute)) || sample.Horizon != index || sample.Book == nil {
			t.Fatalf("misbound candidate sample: %+v, %v", sample, err)
		}
		if index == 0 {
			first = sample.Book.Document.ReceivedAt
		} else if !sample.TargetAt.Equal(first.Add(time.Second)) {
			t.Fatal("exit observation is not on the entry receipt clock")
		}
	}
}

func TestCandidateBooksRequireExplicitSandboxAndInstrumentScope(t *testing.T) {
	j, path := testDecisionJournal(t)
	br := &researchBookFixture{}
	e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
	br.live = true
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH"); err == nil {
		t.Fatal("enabled book samples for a live broker")
	}
	br.live = false
	for _, tickers := range []string{"*", "FESH,", "FESH,FESH"} {
		if err := e.configureDecisionBookSamples(filepath.Dir(path), tickers); err == nil {
			t.Fatalf("accepted ambiguous sample scope %q", tickers)
		}
	}
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.decisionAudit.books.close)
	if got := e.decisionAudit.books.horizons; !slices.Equal(got,
		[]time.Duration{15 * time.Second, time.Minute, 3 * time.Minute, 5 * time.Minute}) {
		t.Fatal("entry and outcome observations are not scheduled at the expected horizons", got)
	}
	e.sampleCandidateBooks(&decisionCycleAudit{journal: j, captured: true}, time.Now(),
		map[string]sandboxExecBar{"MOEX": {}}, []Action{{Ticker: "MOEX", IsBuy: true}},
		[]obsInfo{{Ticker: "MOEX", Kind: "enterLong", ClosedBars: true}}, nil, nil)
	if len(e.decisionAudit.books.seen) != 0 {
		t.Fatal("instrument outside sample list was accepted")
	}
}

func TestCandidateBooksCaptureWindowBlockedEntry(t *testing.T) {
	j, path := testDecisionJournal(t)
	e := execTestEngine(3, 2*time.Minute)
	e.decisionAudit, e.br = &engineDecisionAudit{journal: j}, &researchBookFixture{}
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH"); err != nil {
		t.Fatal(err)
	}
	sampler := e.decisionAudit.books
	t.Cleanup(sampler.close)
	sampler.horizons = nil
	at := time.Now()
	begin := at.Add(-sandboxConfirmationInterval - 10*time.Second)
	cutoff := at.Add(time.Minute)
	quote := sandboxConfirmationQuote(at, begin)
	quote.Ticker = "FESH"
	action := sandboxConfirmationAction(t, at, quote)
	acts := []Action{action}
	bars := map[string]sandboxExecBar{"FESH": {begin: begin, observedAt: quote.EntryMarket.ObservedAt,
		phaseUntil: at.Add(time.Hour), entryDeadline: cutoff, receiptID: quote.EntryMarket.VolumeReceiptID, step: sandboxConfirmationInterval}}
	report := newCycleDecisionBuilder([]Quote{quote}, at)
	if out := e.applyExecObservation(at, nil, acts, bars, report, false); len(out) != 0 || len(e.observedSnapshot(at)) != 0 {
		t.Fatal("window-blocked entry remained executable or under observation")
	}
	trace := &decisionCycleAudit{journal: j, id: j.cycleID(), captured: true}
	e.sampleCandidateBooks(trace, at, bars, acts, nil, report.confirmedEntries, report.windowBlockedEntries)
	sampler.jobs.Wait()
	raw, err := os.ReadFile(filepath.Join(sampler.dir, action.EntryDecision.ID+"-0.json"))
	if err != nil {
		t.Fatal(err)
	}
	var row candidateBookSample
	if json.Unmarshal(raw, &row) != nil || row.Status != "received" || row.Origin.Confirmed || row.Origin.Streak != 1 ||
		row.Origin.RequiredBars != 3 || row.Origin.DecisionID != action.EntryDecision.ID || !row.Origin.EntryDeadline.Equal(cutoff) {
		t.Fatalf("window-blocked book did not preserve the original decision and cutoff: %+v", row)
	}
}

func TestCandidateBookEntryFollowupUsesOriginalDeadline(t *testing.T) {
	for _, tc := range []struct {
		name        string
		deadline    time.Duration
		wantReceipt bool
	}{
		{"inside", candidateBookEntryFollowup + time.Second, true},
		{"at_deadline", candidateBookEntryFollowup, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j, path := testDecisionJournal(t)
			br := &researchBookFixture{}
			e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
			if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH"); err != nil {
				t.Fatal(err)
			}
			sampler := e.decisionAudit.books
			t.Cleanup(sampler.close)
			sampler.horizons = []time.Duration{candidateBookEntryFollowup, candidateBookEntryFollowup + time.Second}
			start := time.Now().Add(-candidateBookEntryFollowup + 50*time.Millisecond)
			origin := candidateBookOrigin{Ticker: "FESH", DecisionID: "origin", EntryDeadline: start.Add(tc.deadline),
				PhaseEnd: start.Add(time.Minute)}
			sampler.captureFollowups(origin, start)

			followupPath := filepath.Join(sampler.dir, "entry-followups", "origin-15.json")
			body, err := os.ReadFile(followupPath)
			if tc.wantReceipt {
				var row candidateBookSample
				if err != nil || json.Unmarshal(body, &row) != nil || row.Status != "received" || row.Book == nil ||
					!row.TargetAt.Equal(start.Add(candidateBookEntryFollowup)) || !row.Book.Document.ReceivedAt.Before(origin.EntryDeadline) {
					t.Fatalf("entry follow-up missed its deadline or origin: %+v, %v", row, err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatal("entry follow-up should not be recorded at the deadline", err)
			}
			outcome, err := os.ReadFile(filepath.Join(sampler.dir, "origin-16.json"))
			var row candidateBookSample
			if err != nil || json.Unmarshal(outcome, &row) != nil || row.Status != "received" || row.Book == nil ||
				!row.TargetAt.Equal(start.Add(candidateBookEntryFollowup+time.Second)) {
				t.Fatalf("entry deadline affected the separate outcome: %+v, %v", row, err)
			}
		})
	}
}

func TestCandidateBooksWaitForSharedReadWithinOriginalDeadline(t *testing.T) {
	j, path := testDecisionJournal(t)
	br := &waitingBookFixture{started: make(chan struct{}, 4), resume: make(chan struct{})}
	br.read = func(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
		book, err := br.researchBookFixture.SandboxBookContext(ctx, "FESH")
		book.Ticker = ticker
		return book, err
	}
	e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "ALRS,CHMF,PLZL,FESH"); err != nil {
		t.Fatal(err)
	}
	sampler := e.decisionAudit.books
	t.Cleanup(sampler.close)
	sampler.horizons = nil
	at := time.Now()
	tickers := []string{"ALRS", "CHMF", "PLZL", "FESH"}
	end := at.Add(450 * time.Millisecond)
	for i, ticker := range tickers {
		deadline := at.Add(2 * time.Second)
		if ticker == "FESH" {
			deadline = end
		}
		sampler.enqueue(candidateBookOrigin{Ticker: ticker, DecisionID: ticker, CandidateAt: at,
			BarBegin: at.Add(-sandboxConfirmationInterval), EntryDeadline: deadline})
		if i == 0 {
			select {
			case <-br.started:
			case <-time.After(time.Second):
				t.Fatal("first candidate did not acquire the read slot")
			}
		}
	}
	if len(sampler.seen) != len(tickers) {
		t.Fatal("candidate was dropped instead of waiting for the shared read")
	}
	read := func(ticker string) candidateBookSample {
		t.Helper()
		until := time.Now().Add(time.Second)
		for {
			raw, err := os.ReadFile(filepath.Join(sampler.dir, ticker+"-0.json"))
			if err == nil {
				var row candidateBookSample
				if err := json.Unmarshal(raw, &row); err != nil {
					t.Fatal(err)
				}
				return row
			}
			if !os.IsNotExist(err) || !time.Now().Before(until) {
				t.Fatalf("missing book sample for %s: %v", ticker, err)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	expired := read("FESH")
	if expired.Status != "sampler_busy" || expired.Book != nil || expired.FinishedAt.Before(end) || len(br.started) != 0 {
		t.Fatalf("waiting read ignored the original deadline or overlapped an active read: %+v", expired)
	}
	close(br.resume)
	for _, ticker := range tickers[:3] {
		row := read(ticker)
		if row.Status != "received" || row.Book == nil || row.Book.Ticker != ticker ||
			!row.Book.Document.ReceivedAt.Before(row.Origin.EntryDeadline) {
			t.Fatalf("candidate did not get its own timely book: %+v", row)
		}
	}
	sampler.jobs.Wait()
	if br.calls != 3 {
		t.Fatalf("issued %d broker calls for three candidates before expiry", br.calls)
	}
}

func TestCandidateBooksIncludeConfirmedEntryWhenWaitingSlotsAreFull(t *testing.T) {
	j, path := testDecisionJournal(t)
	br := &waitingBookFixture{started: make(chan struct{}, 1), resume: make(chan struct{})}
	e := execTestEngine(3, 2*time.Minute)
	e.decisionAudit, e.br = &engineDecisionAudit{journal: j}, br
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH"); err != nil {
		t.Fatal(err)
	}
	sampler := e.decisionAudit.books
	t.Cleanup(sampler.close)
	sampler.horizons = nil
	at := time.Now()
	var action Action
	var bars map[string]sandboxExecBar
	var report *cycleDecisionBuilder
	for i := 0; i < 3; i++ {
		now := at.Add(time.Duration(i-2) * sandboxConfirmationInterval)
		begin := now.Add(-sandboxConfirmationInterval - 10*time.Second)
		q := sandboxConfirmationQuote(now, begin)
		q.Ticker = "FESH"
		action = sandboxConfirmationAction(t, now, q)
		bars = map[string]sandboxExecBar{"FESH": {begin: begin, observedAt: q.EntryMarket.ObservedAt,
			phaseUntil: at.Add(time.Hour), entryDeadline: at.Add(time.Minute), receiptID: q.EntryMarket.VolumeReceiptID, step: sandboxConfirmationInterval}}
		report = newCycleDecisionBuilder([]Quote{q}, now)
		acts := e.applyExecObservation(now, nil, []Action{action}, bars, report, false)
		if i < 2 && (len(acts) != 0 || len(report.confirmedEntries) != 0) {
			t.Fatal("entry was reported before the third distinct candle")
		}
		if i == 2 && (len(acts) != 1 || len(report.confirmedEntries) != 1 || report.confirmedEntries[0].streak != 3) {
			t.Fatal("third candle did not produce one confirmed action and observation")
		}
	}
	for _, ticker := range []string{"A", "B", "C", "D"} {
		sampler.enqueue(candidateBookOrigin{Ticker: ticker, DecisionID: ticker, CandidateAt: at,
			BarBegin: bars[action.Ticker].begin, EntryDeadline: at.Add(time.Minute)})
	}
	trace := &decisionCycleAudit{journal: j, id: j.cycleID(), captured: true}
	e.sampleCandidateBooks(trace, at, bars, []Action{action}, e.observedSnapshot(at), report.confirmedEntries, nil)
	e.sampleCandidateBooks(trace, at, bars, []Action{action}, nil, report.confirmedEntries, nil)
	if len(sampler.seen) != 5 {
		t.Fatal("confirmed entry did not get its own slot or was recorded twice")
	}
	close(br.resume)
	sampler.jobs.Wait()
	raw, err := os.ReadFile(filepath.Join(sampler.dir, action.EntryDecision.ID+"-0.json"))
	if err != nil {
		t.Fatal(err)
	}
	var row candidateBookSample
	if json.Unmarshal(raw, &row) != nil || row.Status != "received" || !row.Origin.Confirmed ||
		row.Origin.Streak != 3 || row.Origin.RequiredBars != 3 || row.Origin.DecisionID != action.EntryDecision.ID ||
		!row.Origin.CandidateAt.Equal(at) || row.Book == nil || row.Book.Ticker != "FESH" {
		t.Fatalf("confirmed stage receipt was not bound to the live action: %+v", row)
	}
}
