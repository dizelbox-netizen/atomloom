//go:build go1.25

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"tradertip/internal/broker"
	"tradertip/internal/researchstore"
)

func TestRejectedBookCaptureWaitsForTheRecordedTarget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		journal, path := testDecisionJournal(t)
		b := &waitingBookFixture{started: make(chan struct{}, 1), resume: make(chan struct{})}
		close(b.resume)
		target := time.Now().Add(100 * time.Millisecond).UTC()
		var requested time.Time
		b.read = func(_ context.Context, ticker string) (broker.SandboxBookRead, error) {
			requested = time.Now().UTC()
			book := rejectedOutcomeFixture(102, 103, 2, 5, requested)
			book.Ticker, book.Document.ReceivedAt = ticker, requested
			return *book, nil
		}
		e := &Engine{br: b, decisionAudit: &engineDecisionAudit{journal: journal}}
		if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH"); err != nil {
			t.Fatal(err)
		}
		s := e.decisionAudit.books
		defer s.close()
		entry, _ := rejectedOutcomeSamples()
		row := s.captureRejectedBook(entry.Origin, rejectedBookHorizon, target, target.Add(time.Second))
		if row == nil || row.Status != "received" || row.Book == nil || !requested.Equal(target) {
			t.Fatalf("book request escaped target boundary: requested=%v target=%v row=%+v", requested, target, row)
		}
	})
}

func TestBookSamplingKeepsTheObservationBoundary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &candidateBookSampler{candidateBookSampling: &candidateBookSampling{ctx: context.Background()}}
		target := time.Now().Add(time.Second).UTC()
		reads := 0
		read := func(_ context.Context, ticker string) (broker.SandboxBookRead, error) {
			reads++
			early := target.Add(-time.Nanosecond)
			book := rejectedOutcomeFixture(102, 103, 2, 5, early)
			book.Ticker, book.Document.ReceivedAt = ticker, time.Now().UTC()
			return *book, nil
		}
		if status, issue, book := s.sampleBook("FESH", target, target, read); status != "deadline_elapsed" || issue != "" || book != nil || reads != 0 {
			t.Fatalf("a window ending at the target admitted a read: %s %s %+v, reads=%d", status, issue, book, reads)
		}
		if status, issue, book := s.sampleBook("FESH", target, target.Add(time.Second), read); status != "invalid_receipt" || issue != "book_request_before_target" || book != nil || reads != 1 {
			t.Fatalf("early receipt lost its reason or became valid: %s %s %+v, reads=%d", status, issue, book, reads)
		}
	})
}

func TestRejectedBookRetriesTransientFailureWithinOriginalWindow(t *testing.T) {
	for _, tc := range []struct {
		name      string
		code      codes.Code
		window    time.Duration
		wantReads int
	}{
		{"temporary outage", codes.Unavailable, 2 * time.Second, 2},
		{"permanent denial", codes.PermissionDenied, 2 * time.Second, 1},
		{"window ends before retry", codes.Unavailable, 100 * time.Millisecond, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				journal, path := testDecisionJournal(t)
				b := &waitingBookFixture{started: make(chan struct{}, 2), resume: make(chan struct{})}
				close(b.resume)
				var reads []time.Time
				b.read = func(_ context.Context, ticker string) (broker.SandboxBookRead, error) {
					at := time.Now().UTC()
					reads = append(reads, at)
					if len(reads) == 1 {
						return broker.SandboxBookRead{}, status.Error(tc.code, "fixture")
					}
					book := rejectedOutcomeFixture(102, 103, 2, 5, at)
					book.Ticker, book.Document.ReceivedAt = ticker, at
					return *book, nil
				}
				e := &Engine{br: b, decisionAudit: &engineDecisionAudit{journal: journal}}
				if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH"); err != nil {
					t.Fatal(err)
				}
				s := e.decisionAudit.books
				defer s.close()
				target := time.Now().UTC()
				received := target.Add(-rejectedBookHorizon)
				entry, _ := rejectedOutcomeSamples()
				entry.TargetAt = received.Add(-time.Second)
				entry.FinishedAt = received
				entry.Origin.DecisionAt, entry.Origin.SampleAt = entry.TargetAt, entry.TargetAt
				entry.Origin.EntryDeadline = received.Add(time.Second)
				entry.Origin.PhaseEnd = target.Add(tc.window)
				entry.Book = rejectedOutcomeFixture(99, 100, 5, 2, entry.TargetAt)
				exit := s.awaitRejectedExit(&entry, rejectedBookHorizon)
				if len(reads) != tc.wantReads || exit == nil || !exit.TargetAt.Equal(target) {
					t.Fatalf("wrong read count or observation window: %v, %+v", reads, exit)
				}
				out := rejectedBookResult(&entry, exit, nil)
				if tc.wantReads == 1 {
					if exit.Status != "read_failed" || out.Status != "exit_unavailable" || out.NetRub != nil {
						t.Fatalf("unconfirmed sale became a financial result: %+v", out)
					}
					return
				}
				if !reads[1].After(reads[0]) || !reads[1].Before(entry.Origin.PhaseEnd) ||
					out.Status != "closed" || out.Rules != rejectedOutcomeRules || out.FollowupSHA256 != "" ||
					out.Shares != 20 || out.NetRub == nil || *out.NetRub < 36.57 || *out.NetRub > 36.59 {
					t.Fatalf("same-window retry failed to prove the five-minute close: %+v, reads %v", out, reads)
				}
			})
		})
	}
}

func TestRejectedEntryWaitsForPriorityReadWithinItsOriginalWindow(t *testing.T) {
	for _, test := range []struct {
		name       string
		wait       time.Duration
		wantStatus string
		wantReads  int
	}{
		{"slot clears", 10 * time.Millisecond, "received", 2},
		{"signal expires", 350 * time.Millisecond, "sampler_busy", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				journal, path := testDecisionJournal(t)
				gate := make(chan struct{})
				var calls []string
				br := &waitingBookFixture{started: make(chan struct{}, 3), resume: make(chan struct{})}
				close(br.resume)
				br.read = func(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
					calls = append(calls, ticker)
					if ticker == "FESH" {
						select {
						case <-ctx.Done():
							return broker.SandboxBookRead{}, ctx.Err()
						case <-gate:
						}
					}
					now := time.Now().UTC()
					book := rejectedOutcomeFixture(104, 105, 10, 10, now)
					book.Ticker = ticker
					book.Document.ReceivedAt = now
					return *book, nil
				}
				e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: journal}}
				if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH,ROSN"); err != nil {
					t.Fatal(err)
				}
				s := e.decisionAudit.books
				defer s.close()
				s.horizons = nil
				at := time.Now().UTC()
				s.enqueue(candidateBookOrigin{Ticker: "FESH", DecisionID: "priority", CandidateAt: at,
					BarBegin: at.Add(-5 * time.Minute), EntryDeadline: at.Add(5 * time.Second)})
				synctest.Wait()
				entry, _ := rejectedOutcomeSamples()
				origin := entry.Origin
				origin.Ticker, origin.BuyLimit = "ROSN", 100
				origin.BarBegin, origin.SampleAt, origin.DecisionAt = at.Add(-5*time.Minute), at, at
				origin.EntryDeadline, origin.PhaseEnd = at.Add(300*time.Millisecond), at.Add(time.Hour)
				s.enqueueRejected(origin, nil)
				synctest.Wait()
				if len(calls) != 1 || calls[0] != "FESH" {
					t.Fatalf("rejection acquired the slot ahead of the trading candidate: %v", calls)
				}
				time.Sleep(test.wait)
				close(gate)
				s.jobs.Wait()
				file := filepath.Join(filepath.Dir(path), "rejected-books", rejectedBookID(origin)+"-0.json")
				raw, err := os.ReadFile(file)
				var row rejectedBookSample
				if err != nil || json.Unmarshal(raw, &row) != nil || row.Status != test.wantStatus || !row.TargetAt.Equal(at) ||
					!row.Origin.EntryDeadline.Equal(origin.EntryDeadline) || len(calls) != test.wantReads {
					t.Fatalf("missing bounded entry receipt: %+v, calls=%v, err=%v", row, calls, err)
				}
				if row.Book != nil && (!row.Book.Document.ReceivedAt.Before(origin.EntryDeadline) || calls[1] != "ROSN") {
					t.Fatalf("entry observed at the wrong time or in the wrong order: %+v, %v", row.Book, calls)
				}
			})
		})
	}
}

type rejectedReplayDepthBroker struct {
	statusBroker
	reads int
}

func (b *rejectedReplayDepthBroker) SandboxBookContext(_ context.Context, ticker string) (broker.SandboxBookRead, error) {
	bid, ask, bidLots := 99, 100, 2
	if b.reads > 0 {
		bid, ask, bidLots = 100+b.reads*2, 101+b.reads*2, 1
	}
	b.reads++
	at := time.Now().UTC()
	book := rejectedOutcomeFixture(bid, ask, bidLots, 2, at)
	book.Ticker = ticker
	book.Document.ReceivedAt = at
	return *book, nil
}

func TestRejectedBookSamplerRecordsTheReplayOrderThroughItsExit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		journal, path := testDecisionJournal(t)
		b := &rejectedReplayDepthBroker{}
		e := &Engine{br: b, decisionAudit: &engineDecisionAudit{journal: journal}}
		if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH"); err != nil {
			t.Fatal(err)
		}
		s := e.decisionAudit.books
		defer s.close()
		at := time.Now().UTC()
		begin := at.Truncate(5 * time.Minute).Add(-5 * time.Minute)
		a := decisionTestArguments()
		a.At, a.Free, a.Equity = at, 5000, 5000
		a.Config.MinEntryScore = .9
		a.Config.NoteReject = func(string, string, string) {}
		q := &a.Quotes[0]
		q.Ticker, q.Score, q.BuyLimit = "FESH", .8, 100
		q.EntryMarket = sandboxConfirmationQuote(at, begin).EntryMarket
		instrument := a.Instruments["SBER"]
		instrument.KnownAt = at.Add(-time.Hour)
		a.Instruments = map[string]decisionInstrument{"FESH": instrument}
		env := decisionTestCapture(t, a, decisionDependencies{}, nil)
		trace := &decisionCycleAudit{journal: journal, id: journal.cycleID(), captured: true, envelope: env}
		if err := journal.write(decisionAuditRecord{Cycle: trace.id, Stage: "decision", ActionIndex: -1, Envelope: env}); err != nil {
			t.Fatal(err)
		}
		trace.end()
		bar := sandboxExecBar{begin: begin, observedAt: q.EntryMarket.ObservedAt, receiptID: q.EntryMarket.VolumeReceiptID,
			phaseUntil: at.Add(time.Hour), entryDeadline: at.Add(time.Minute)}
		e.sampleRejectedBook(trace, at, map[string]sandboxExecBar{"FESH": bar})
		s.jobs.Wait()
		if b.reads != 3 || len(s.recentRejected) != 1 {
			t.Fatalf("expected one entry and two exit reads, got %d reads and %d outcomes", b.reads, len(s.recentRejected))
		}
		out := s.recentRejected[0]
		if out.Status != "closed" || out.Shares != 20 || out.Rules != rejectedOutcomeFollow ||
			out.DecisionReplay == nil || out.DecisionReplay.Status != rejectedReplayBuy || out.DecisionReplay.Shares != 10 ||
			out.ReplayFill == nil || out.ReplayFill.Status != "closed" || out.ReplayFill.Shares != 10 || !validRejectedLearningRow(out) {
			t.Fatalf("wrong sizing or depth for the alternative order: %+v", out)
		}
	})
}

func TestRejectedBookPrefersAReplayedBuyBeforeReadingTheBook(t *testing.T) {
	for _, hasReplayBuy := range []bool{false, true} {
		name := "keep rotating pick if both still fail"
		if hasReplayBuy {
			name = "observe the verified alternative"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				journal, path := testDecisionJournal(t)
				b := &rejectedReplayDepthBroker{}
				e := &Engine{br: b, decisionAudit: &engineDecisionAudit{journal: journal}}
				if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH,ROSN"); err != nil {
					t.Fatal(err)
				}
				s := e.decisionAudit.books
				defer s.close()
				at := time.Now().UTC()
				begin := at.Truncate(5 * time.Minute).Add(-5 * time.Minute)
				window := strconv.FormatInt(begin.Unix(), 10)
				first, second := "FESH", "ROSN"
				if researchstore.Hash([]byte(window+":"+first)) > researchstore.Hash([]byte(window+":"+second)) {
					first, second = second, first
				}
				a := decisionTestArguments()
				a.At, a.Free, a.Equity = at, 5000, 5000
				a.Config.AvoidSideways, a.Config.RangeGuard, a.Config.RangeMinScore = true, true, .85
				a.Config.NoteReject = func(string, string, string) {}
				q := a.Quotes[0]
				q.Ticker, q.Score, q.BuyLimit, q.Regime = first, .8, 100, "боковик"
				q.EntryMarket = sandboxConfirmationQuote(at, begin).EntryMarket
				other := q
				other.Ticker = second
				other.EntryMarket = sandboxConfirmationQuote(at, begin).EntryMarket
				if hasReplayBuy {
					other.Score = .9
				}
				a.Quotes = []Quote{q, other}
				instrument := a.Instruments["SBER"]
				instrument.KnownAt = at.Add(-time.Hour)
				a.Instruments = map[string]decisionInstrument{first: instrument, second: instrument}
				env := decisionTestCapture(t, a, decisionDependencies{}, nil)
				if len(env.Output.Candidates) != 2 || len(env.Output.Actions) != 0 {
					t.Fatalf("expected two sideways refusals: %+v", env.Output)
				}
				trace := &decisionCycleAudit{journal: journal, id: journal.cycleID(), captured: true, envelope: env}
				if err := journal.write(decisionAuditRecord{Cycle: trace.id, Stage: "decision", ActionIndex: -1, Envelope: env}); err != nil {
					t.Fatal(err)
				}
				trace.end()
				bar := sandboxExecBar{begin: begin, observedAt: q.EntryMarket.ObservedAt, receiptID: q.EntryMarket.VolumeReceiptID,
					phaseUntil: at.Add(time.Hour), entryDeadline: at.Add(time.Minute)}
				e.sampleRejectedBook(trace, at, map[string]sandboxExecBar{first: bar, second: bar})
				s.jobs.Wait()
				if len(s.recentRejected) != 1 || b.reads != 3 {
					t.Fatalf("expected one series through its exits: reads=%d results=%+v", b.reads, s.recentRejected)
				}
				want, status, selection := first, rejectedReplayBlocked, rejectedBookRotatingPick
				if hasReplayBuy {
					want, status, selection = second, rejectedReplayBuy, rejectedBookReplayedBuy
				}
				out := s.recentRejected[0]
				if out.Origin.Ticker != want || out.Origin.Selection != selection || out.DecisionReplay == nil ||
					out.DecisionReplay.Status != status || !validRejectedLearningRow(out) {
					t.Fatalf("wanted %s %s, got %+v", want, status, out)
				}
			})
		})
	}
}
