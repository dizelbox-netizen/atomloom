package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

type orbBookReaderFunc func(context.Context, string) (broker.SandboxBookRead, error)

func (f orbBookReaderFunc) SandboxBookContext(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
	return f(ctx, ticker)
}

func sandboxORBBookFixture(ticker string, requested, received time.Time) broker.SandboxBookRead {
	return broker.SandboxBookRead{Ticker: ticker, Lot: 10, TickNanoRub: 10_000_000, Document: broker.EvidenceDocument{
		Kind: broker.OrderBookEvidenceMethod, RequestedAt: requested, ReceivedAt: received,
		Request: json.RawMessage(`{"instrumentId":"A","depth":1}`),
		Response: json.RawMessage(fmt.Sprintf(`{"figi":"A","instrumentUid":"book-A","depth":1,"orderbookTs":%q,
			"bids":[{"price":{"units":"100"},"quantity":"5"}],
			"asks":[{"price":{"units":"100","nano":20000000},"quantity":"3"}]}`, received.UTC().Format(time.RFC3339Nano))),
	}}
}

func TestSandboxORBEntryBookUsesDecisionClockAndDevelopmentDates(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	open := time.Date(2026, 11, 30, 10, 0, 0, 0, risk.MSK)
	through := open.Add(time.Hour)
	decisionAt := through.Add(13 * time.Second)
	end := open.Add(8 * time.Hour)
	board := scheduleTestRecord("", end)
	board.Day, board.KnownAt, board.PublishedAt = open.Format(time.DateOnly), open.Add(-time.Hour), open.Add(-time.Hour)
	board.Phases = []sessioncalendar.Phase{{From: open, Until: end, Mode: sessioncalendar.Continuous}}
	instrument := board
	instrument.Ticker = "SBER"
	path := filepath.Join(root, "current.json")
	scheduleTestPublish(t, path, board.KnownAt, end, board, instrument)
	schedule := newRuntimeSessionSchedule(path)
	schedule.refreshAt(decisionAt)
	phase, snapshot := schedule.closedObservationCheckpoint("SBER", through, decisionAt, time.Hour)
	if !phase.Allowed {
		t.Fatal("expected the confirmed development session")
	}
	doc := sandboxORBObservation{Ticker: "SBER", Open: open, Through: through, DecisionAt: decisionAt,
		Calendar: snapshot, CalendarID: phase.CalendarID, RecordID: phase.RecordID, Signals: []sandboxORBSignal{{Buy: true}}}
	now, calls := decisionAt, 0
	f := &sandboxORBFeed{journal: root}
	f.bookReader = orbBookReaderFunc(func(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
		calls++
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > candidateBookTimeout || ticker != "SBER" {
			t.Fatalf("unexpected book request for %s", ticker)
		}
		requested := now
		now = now.Add(100 * time.Millisecond)
		return sandboxORBBookFixture(ticker, requested, now), nil
	})
	clock := func() time.Time { return now }
	const identity = "fixture-observation"
	book := f.recordEntryBook(context.Background(), doc, identity, phase.PhaseUntil, clock)
	if calls != 1 || book == nil || book.Status != "received" || book.Ask != 100.02 || book.Bid != 100 ||
		book.AskLots != 3 || book.BidLots != 5 || book.LotSize != 10 || math.Abs(book.SpreadBP-1.999800019998) > 1e-9 {
		t.Fatalf("wrong observed book: %+v", book)
	}
	if reopened := f.archivedEntryBook(doc, identity); reopened == nil || reopened.Status != book.Status ||
		reopened.Bid != book.Bid || reopened.AskLots != book.AskLots || !reopened.ReceivedAt.Equal(*book.ReceivedAt) {
		t.Fatalf("archive did not bind the book to the same decision: %+v", reopened)
	}
	if invalid := f.archivedEntryBook(doc, "another-observation"); invalid == nil || invalid.Status != "invalid_receipt" {
		t.Fatalf("detached book accepted: %+v", invalid)
	}
	f.schedule = schedule
	path = orbObservationPath(root, doc.Ticker, doc.Through)
	entry, ok := openORBEntryBook(path, doc, identity)
	if !ok || !entry.target.Equal(book.ReceivedAt.Add(5*time.Minute)) {
		t.Fatalf("wrong five-minute target: %+v", entry)
	}
	now = entry.target.Add(-time.Nanosecond)
	f.recordExitBook(context.Background(), entry, clock)
	if view := f.archivedExitBook(doc, identity, now); calls != 1 || view == nil || view.Status != "pending" || view.Net != nil {
		t.Fatalf("exit sampled before its target: %+v", view)
	}
	now = entry.target
	renewedAt := now.Add(-time.Minute)
	board.KnownAt, board.PublishedAt = renewedAt, renewedAt
	instrument.KnownAt, instrument.PublishedAt = renewedAt, renewedAt
	scheduleTestPublish(t, schedule.path, renewedAt, end, board, instrument)
	schedule.refreshAt(now)
	renewed := schedule.closedObservation("SBER", now.Truncate(time.Minute), now, now.Truncate(time.Minute).Sub(open))
	if !renewed.Allowed || renewed.RecordID == entry.decision.RecordID {
		t.Fatalf("fixture did not renew the record for the same phase: %+v", renewed)
	}
	f.recordExitBook(context.Background(), entry, clock)
	if view := f.archivedExitBook(doc, identity, now); calls != 2 || view == nil || view.Status != "received" ||
		view.Net == nil || math.Abs(*view.Net-(-2.30015)) > 1e-8 || view.Bid != 100 || view.BidLots != 5 {
		t.Fatalf("wrong archived net outcome: %+v", view)
	}
	changed := entry
	changed.receiptID = "other-entry-receipt"
	raw, err := researchstore.ReadFile(entry.exitPath(), orbExitBookMaxBytes)
	var exit sandboxORBExitBook
	if err != nil || json.Unmarshal(raw, &exit) != nil {
		t.Fatal("exit receipt unavailable", err)
	}
	if view := exit.view(changed); view.Status != "invalid_receipt" || view.Net != nil {
		t.Fatalf("an exit was attached to a different entry receipt: %+v", view)
	}
	exit.Book.Lot++
	if view := exit.view(entry); view.Status != "invalid_receipt" || view.Net != nil {
		t.Fatalf("changed lot size was accepted: %+v", view)
	}
	now = entry.deadline()
	f.recordExitBook(context.Background(), entry, clock)
	if calls != 2 {
		t.Fatal("read an exit book after the deadline")
	}
	// A real phase change still invalidates the comparison, even if the exit
	// minute remains inside the newly declared phase.
	revisedAt := entry.target.Add(-time.Second)
	board.KnownAt, board.PublishedAt = revisedAt, revisedAt
	instrument.KnownAt, instrument.PublishedAt = revisedAt, revisedAt
	instrument.Phases = []sessioncalendar.Phase{{From: open, Until: end.Add(-time.Hour), Mode: sessioncalendar.Continuous}}
	scheduleTestPublish(t, schedule.path, revisedAt, end, board, instrument)
	now = entry.target
	schedule.refreshAt(now)
	changedPhase := schedule.closedObservation("SBER", now.Truncate(time.Minute), now, now.Truncate(time.Minute).Sub(open))
	if !changedPhase.Allowed || !changedPhase.PhaseUntil.Equal(end.Add(-time.Hour)) {
		t.Fatalf("fixture did not change the phase: %+v", changedPhase)
	}
	revised := entry
	revised.path += "-changed-phase"
	f.recordExitBook(context.Background(), revised, clock)
	raw, err = researchstore.ReadFile(revised.exitPath(), orbExitBookMaxBytes)
	exit = sandboxORBExitBook{}
	if err != nil || json.Unmarshal(raw, &exit) != nil || calls != 2 || exit.view(revised).Status != "calendar_unconfirmed" {
		t.Fatalf("exit accepted changed trading phase: %+v %v", exit, err)
	}
	schedule.mu.Lock()
	schedule.issue = "calendar_unavailable"
	schedule.mu.Unlock()
	entry.path += "-withdrawn-phase"
	now = entry.target
	f.recordExitBook(context.Background(), entry, clock)
	raw, err = researchstore.ReadFile(entry.exitPath(), orbExitBookMaxBytes)
	exit = sandboxORBExitBook{}
	if err != nil || json.Unmarshal(raw, &exit) != nil || calls != 2 || exit.view(entry).Status != "calendar_unconfirmed" {
		t.Fatalf("exit did not stop at the withdrawn phase: %+v %v", exit, err)
	}
	independent := doc
	independent.Through = time.Date(2027, 1, 11, 11, 0, 0, 0, risk.MSK)
	independent.DecisionAt = independent.Through.Add(13 * time.Second)
	now = independent.DecisionAt
	if f.recordEntryBook(context.Background(), independent, identity, independent.Through.Add(time.Hour), clock) != nil || calls != 2 {
		t.Fatal("read broker book during the registered independent window")
	}
	doc.Through, doc.DecisionAt = through.Add(time.Minute), decisionAt.Add(time.Minute)
	now = doc.DecisionAt.Add(candidateBookTimeout)
	if late := f.recordEntryBook(context.Background(), doc, identity, end, clock); late == nil || late.Status != "deadline_elapsed" || calls != 2 {
		t.Fatalf("late book request crossed its decision deadline: %+v", late)
	}
}
