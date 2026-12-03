package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
)

func TestRejectedBookRestartsWithinOriginalExitWindows(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		partial    bool
		retry      bool
		expired    bool
		wantStatus string
		wantReads  int
	}{
		{"first exit", false, false, false, "closed", 1},
		{"remaining shares", true, false, false, "closed", 1},
		{"missed first exit", false, true, false, "closed", 1},
		{"missed both exits", false, false, true, "exit_unavailable", 0},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root := t.TempDir()
			account := filepath.Join(root, "account")
			reads := 0
			br := &waitingBookFixture{resume: make(chan struct{}), started: make(chan struct{}, 3)}
			close(br.resume)
			br.read = func(_ context.Context, ticker string) (broker.SandboxBookRead, error) {
				reads++
				at := time.Now().UTC()
				book := rejectedOutcomeFixture(105, 106, 5, 5, at)
				book.Ticker, book.Document.ReceivedAt = ticker, at
				return *book, nil
			}
			launch := func(name string) *candidateBookSampler {
				t.Helper()
				journal, _ := testDecisionJournal(t)
				dir := filepath.Join(root, name, "decisions")
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: journal}}
				if err := e.configureDecisionBookSamples(dir, "FESH"); err != nil {
					t.Fatal(err)
				}
				e.enableRejectedEntryLearning(account)
				s := e.decisionAudit.books
				t.Cleanup(s.close)
				return s
			}
			first := launch("session-first")
			now := time.Now().UTC()
			horizon := rejectedBookHorizon
			if scenario.partial || scenario.retry || scenario.expired {
				horizon = rejectedFollowupHorizon
			}
			target := now.Add(750 * time.Millisecond)
			if scenario.expired {
				target = now.Add(-time.Minute)
			}
			entry, _ := rejectedOutcomeSamples()
			at := target.Add(-horizon - time.Second)
			entry.Origin.BarBegin = at.Truncate(5 * time.Minute).Add(-5 * time.Minute)
			entry.Origin.DecisionAt, entry.Origin.SampleAt = at, at
			entry.Origin.EntryDeadline, entry.Origin.PhaseEnd = at.Add(5*time.Second), target.Add(time.Minute)
			entry.Origin.Selection = rejectedBookReplayedBuy
			entry.TargetAt, entry.FinishedAt = at, at.Add(time.Second)
			entry.Book = rejectedOutcomeFixture(99, 100, 5, 2, at)
			replay := &rejectedDecisionReplay{Status: rejectedReplayBuy, Shares: 20, BuyLimit: 101}
			id := rejectedBookID(entry.Origin)
			checkpoint := first.checkpointRejectedBook(entry.Origin, replay, nil)
			var previousExitHash string
			if checkpoint == "" {
				t.Fatal("entry checkpoint was not written")
			}
			folder := filepath.Join(filepath.Dir(first.dir), "rejected-books")
			if err := saveCandidateBook(filepath.Join(folder, id+"-0.json"), entry); err != nil {
				t.Fatal(err)
			}
			if scenario.partial {
				firstTarget := entry.Book.Document.ReceivedAt.Add(rejectedBookHorizon)
				partial := rejectedBookSample{Schema: rejectedBookSchema, Origin: entry.Origin, Horizon: 300,
					TargetAt: firstTarget, FinishedAt: firstTarget.Add(time.Second), Status: "received",
					Book: rejectedOutcomeFixture(102, 103, 1, 5, firstTarget)}
				previousExitHash = rejectedReceiptHash(&partial)
				if err := saveCandidateBook(filepath.Join(folder, id+"-300.json"), partial); err != nil {
					t.Fatal(err)
				}
			}
			// Cancellation must keep the checkpoint and the original entry.
			first.close()
			first.finishRejectedBookObservation(checkpoint, &entry, replay)
			outcome := filepath.Join(folder, "outcomes", id+".json")
			if _, err := os.Stat(outcome); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("shutdown published an unfinished result: %v", err)
			}
			second := launch("session-second")
			second.jobs.Wait()
			var row rejectedBookOutcome
			if err := readRejectedBookEvidence(outcome, &row); err != nil {
				t.Fatal(err)
			}
			if row.Status != scenario.wantStatus || row.ReplayFill == nil || row.ReplayFill.Status != scenario.wantStatus ||
				row.EntrySHA256 != rejectedReceiptHash(&entry) || reads != scenario.wantReads {
				t.Fatalf("unexpected recovered observation: %+v (broker reads %d)", row, reads)
			}
			if scenario.partial && (row.ExitSHA256 != previousExitHash || row.FollowupSHA256 == "" || len(row.ExitProgress.Fills) != 2) {
				t.Fatalf("restart lost the previous partial exit: %+v", row)
			}
			if scenario.retry && (row.Rules != rejectedOutcomeRetry || row.ExitObserved != "deadline_elapsed" || row.FollowupStatus != "received") {
				t.Fatalf("restart did not keep the missed slot and retry on time: %+v", row)
			}
			if !second.rejectedLearning.hasObservation(entry.Origin.BarBegin.Unix()) {
				t.Fatal("recovered result was not admitted to learning")
			}
			if _, err := os.Stat(checkpoint); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("checkpoint was not released: %v", err)
			}
			third := launch("session-third")
			third.jobs.Wait()
			if len(third.rejectedLearning.rows) != 1 || reads != scenario.wantReads {
				t.Fatalf("repeated launch duplicated observation or broker reads: %d, %d", len(third.rejectedLearning.rows), reads)
			}
		})
	}
}
