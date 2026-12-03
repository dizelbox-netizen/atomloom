//go:build go1.25

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/researchstore"
)

type breadthBookBroker struct {
	statusBroker
	reads int
}

func (b *breadthBookBroker) SandboxBookContext(context.Context, string) (broker.SandboxBookRead, error) {
	b.reads++
	at := time.Now().UTC()
	book := rejectedOutcomeFixture(99, 100, 10, 10, at)
	book.Document.ReceivedAt = at
	return *book, nil
}

func TestRejectedBreadthUsesVerifiedCounterfactualAndSeparateArchive(t *testing.T) {
	for _, tc := range []struct {
		name         string
		tag          string
		missingTrend bool
		weakVolume   bool
		wantPair     bool
	}{
		{name: "turnover and breadth", tag: "обороты", wantPair: true},
		{name: "score and breadth", tag: "min-score", wantPair: true},
		{name: "missing market data", tag: "min-score", missingTrend: true},
		{name: "relative volume still blocks", tag: "обороты", weakVolume: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				journal, path := testDecisionJournal(t)
				br := &breadthBookBroker{}
				e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: journal}}
				if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH"); err != nil {
					t.Fatal(err)
				}
				s := e.decisionAudit.books
				defer s.close()
				at := time.Now().UTC()
				begin := at.Truncate(5 * time.Minute).Add(-5 * time.Minute)
				a := decisionTestArguments()
				a.At, a.Free, a.Equity = at, 5000, 5000
				a.Config.BreadthMin = .35
				a.Config.NoteReject = func(string, string, string) {}
				q := &a.Quotes[0]
				q.Ticker, q.Score, q.BuyLimit = "FESH", .80, 100
				q.EntryMarket = sandboxConfirmationQuote(at, begin).EntryMarket
				q.TrendOK = false
				if !tc.missingTrend {
					q.Indicators = []float64{1}
				}
				if tc.tag == "min-score" {
					a.Config.MinEntryScore = .90
				} else {
					a.Config.MinTurnover, q.TurnoverPM = 1000, 500
				}
				if tc.weakVolume {
					a.Config.RVOLMin, q.RVOL = 1.5, .8
				}
				instrument := a.Instruments["SBER"]
				instrument.KnownAt = at.Add(-time.Hour)
				a.Instruments = map[string]decisionInstrument{"FESH": instrument}
				env := decisionTestCapture(t, a, decisionDependencies{}, nil)
				if len(env.Output.Actions) != 0 || len(env.Output.Candidates) != 1 || env.Output.Candidates[0].Tag != tc.tag {
					t.Fatalf("unexpected original decision: %+v", env.Output)
				}
				trace := &decisionCycleAudit{journal: journal, id: journal.cycleID(), captured: true, envelope: env}
				if err := journal.write(decisionAuditRecord{Cycle: trace.id, Stage: "decision", ActionIndex: -1, Envelope: env}); err != nil {
					t.Fatal(err)
				}
				trace.end()
				bar := sandboxExecBar{begin: begin, observedAt: q.EntryMarket.ObservedAt, receiptID: q.EntryMarket.VolumeReceiptID,
					phaseUntil: at.Add(time.Hour), entryDeadline: at.Add(time.Minute)}
				bars := map[string]sandboxExecBar{"FESH": bar}
				e.sampleRejectedBook(trace, at, bars)
				e.sampleRejectedBook(trace, at, bars)
				s.jobs.Wait()
				if len(s.recentRejected) != 1 || s.recentRejected[0].DecisionReplay.Status != rejectedReplayBlocked {
					t.Fatalf("paired experiment changed the single-filter result: %+v", s.recentRejected)
				}
				if !tc.wantPair {
					if len(s.recentBreadth) != 0 || br.reads != 2 {
						t.Fatalf("unsuitable signal added a second observation: rows=%d, reads=%d", len(s.recentBreadth), br.reads)
					}
					return
				}
				if len(s.recentBreadth) != 1 || br.reads != 4 || s.breadthPending != 0 {
					t.Fatalf("expected one completed pair: rows=%d, reads=%d, pending=%d", len(s.recentBreadth), br.reads, s.breadthPending)
				}
				row := s.recentBreadth[0]
				out := row.Outcome
				if row.PairReplay.BuyLimit != 100 || row.PairReplay.Shares != 10 || out.Status != "closed" || out.Shares != 10 ||
					out.NetRub == nil || *out.NetRub >= 0 || out.Origin.EnvelopeDigest != env.Digest {
					t.Fatalf("paired order was not priced on its replayed terms: %+v", row)
				}
				root := filepath.Join(filepath.Dir(path), rejectedBreadthBookDirectory)
				for name, digest := range map[string]string{out.ID + "-0.json": out.EntrySHA256, out.ID + "-300.json": out.ExitSHA256} {
					data, err := os.ReadFile(filepath.Join(root, name))
					if err != nil || researchstore.Hash(data) != digest {
						t.Fatal("paired sample is missing or differs from its outcome", name, err)
					}
				}
				d := &dashboard{eng: e, br: br}
				req := httptest.NewRequest(http.MethodGet, "/api/research/rejected-entry-outcomes", nil)
				req.RemoteAddr = "127.0.0.1:1234"
				res := httptest.NewRecorder()
				d.apiRejectedEntryOutcomes(res, req)
				var view struct {
					PairedBreadth rejectedBreadthView
					Rows          []rejectedBookOutcome
				}
				if err := json.Unmarshal(res.Body.Bytes(), &view); err != nil || res.Code != http.StatusOK ||
					len(view.PairedBreadth.Rows) != 1 || len(view.Rows) != 1 || view.PairedBreadth.Rows[0].Outcome.ID != out.ID {
					t.Fatalf("paired outcome did not reach the dashboard separately: HTTP %d, %v", res.Code, err)
				}
			})
		})
	}
}

func TestRejectedBreadthRestoresPendingExitAndPublishedHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root := t.TempDir()
		account := filepath.Join(root, "account")
		br := &breadthBookBroker{}
		launch := func(name string) (*Engine, *candidateBookSampler) {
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
			return e, e.decisionAudit.books
		}

		_, first := launch("session-first")
		entry, _ := rejectedOutcomeSamples()
		now := time.Now().UTC()
		origin := entry.Origin
		origin.BarBegin = now.Truncate(5 * time.Minute).Add(-5 * time.Minute)
		origin.DecisionAt, origin.SampleAt = now, now
		origin.EntryDeadline, origin.PhaseEnd = now.Add(time.Minute), now.Add(time.Hour)
		origin.Tag, origin.Reason = "обороты", "Медианный оборот ниже порога"
		blocked := &rejectedDecisionReplay{Status: rejectedReplayBlocked, NextReason: trendBreadthRefusalPrefix + " 0,1"}
		buy := &rejectedDecisionReplay{Status: rejectedReplayBuy, Shares: 10, BuyLimit: 100}
		id := rejectedBookID(origin)
		folder := filepath.Join(filepath.Dir(first.dir), rejectedBreadthBookDirectory)

		first.mu.Lock()
		first.runRejectedBreadth(func() { first.captureRejectedBreadth(origin, blocked, buy) })
		first.mu.Unlock()
		synctest.Wait()
		var retained rejectedBookSample
		if err := readRejectedBookEvidence(filepath.Join(folder, id+"-0.json"), &retained); err != nil || br.reads != 1 {
			t.Fatalf("the original entry was not captured: %v, reads=%d", err, br.reads)
		}
		checkpoints, err := os.ReadDir(first.rejectedRecoveryDir)
		if err != nil || len(checkpoints) != 1 {
			t.Fatalf("expected the paired checkpoint before shutdown: %v, %v", checkpoints, err)
		}
		checkpoint := filepath.Join(first.rejectedRecoveryDir, checkpoints[0].Name())
		checkpointBytes, err := os.ReadFile(checkpoint)
		if err != nil {
			t.Fatal(err)
		}
		first.close()
		if _, err := os.Stat(filepath.Join(folder, id+".json")); !os.IsNotExist(err) {
			t.Fatalf("shutdown published an incomplete outcome: %v", err)
		}

		_, second := launch("session-second")
		defer second.close()
		second.mu.Lock()
		pending := second.breadthPending
		second.mu.Unlock()
		if pending != 1 {
			t.Fatalf("expected one pending paired exit, got %d", pending)
		}
		second.jobs.Wait()
		var result rejectedBreadthOutcome
		if err := readRejectedBookEvidence(filepath.Join(folder, id+".json"), &result); err != nil {
			t.Fatal(err)
		}
		if br.reads != 2 || result.Outcome.Status != "closed" || result.Outcome.EntrySHA256 != rejectedReceiptHash(&retained) ||
			result.Outcome.ExitSHA256 == "" || result.Outcome.NetRub == nil || second.rejectedLearning.hasObservation(origin.BarBegin.Unix()) {
			t.Fatalf("paired result did not retain its separate evidence: %+v, reads=%d", result, br.reads)
		}
		if files, err := os.ReadDir(second.rejectedRecoveryDir); err != nil || len(files) != 0 {
			t.Fatalf("completed paired checkpoint was not released: %v, %v", files, err)
		}
		second.close()

		// A crash after writing the result can leave its original checkpoint.
		if err := researchstore.WriteNew(checkpoint, checkpointBytes); err != nil {
			t.Fatal(err)
		}
		engine, third := launch("session-third")
		defer third.close()
		third.jobs.Wait()
		d := &dashboard{eng: engine, br: br}
		req := httptest.NewRequest(http.MethodGet, "/api/research/rejected-entry-outcomes", nil)
		req.RemoteAddr = "127.0.0.1:1234"
		response := httptest.NewRecorder()
		d.apiRejectedEntryOutcomes(response, req)
		var view struct {
			PairedBreadth rejectedBreadthView
			Rows          []rejectedBookOutcome
		}
		if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil || response.Code != http.StatusOK ||
			view.PairedBreadth.Pending != 0 || len(view.PairedBreadth.Rows) != 1 || view.PairedBreadth.Rows[0].Outcome.ID != id ||
			len(view.Rows) != 0 || br.reads != 2 {
			t.Fatalf("paired history did not survive a second restart: HTTP %d, %v, %s", response.Code, err, response.Body.String())
		}
		if _, err := os.Stat(checkpoint); !os.IsNotExist(err) {
			t.Fatalf("already recorded outcome left a pending checkpoint: %v", err)
		}
	})
}
