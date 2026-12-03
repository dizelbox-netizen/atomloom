package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/researchstore"
)

func rejectedOutcomeFixture(bid, ask, bidLots, askLots int, at time.Time) *broker.SandboxBookRead {
	return &broker.SandboxBookRead{Ticker: "FESH", Lot: 10, TickNanoRub: 10000000,
		Document: broker.EvidenceDocument{
			Kind: broker.OrderBookEvidenceMethod, RequestedAt: at, ReceivedAt: at.Add(time.Second),
			Request: json.RawMessage(`{"instrumentId":"figi","depth":1}`),
			Response: json.RawMessage(fmt.Sprintf(`{"figi":"figi","instrumentUid":"uid","depth":1,"orderbookTs":%q,"bids":[{"price":{"units":"%d"},"quantity":"%d"}],"asks":[{"price":{"units":"%d"},"quantity":"%d"}]}`,
				at.Format(time.RFC3339Nano), bid, bidLots, ask, askLots)),
		}}
}

func rejectedOutcomeSamples() (rejectedBookSample, rejectedBookSample) {
	at := time.Date(2026, 11, 27, 13, 0, 10, 0, time.UTC)
	hash := strings.Repeat("a", 64)
	origin := rejectedBookOrigin{Cycle: "test", CodeID: hash, CycleEndDigest: hash, EnvelopeDigest: hash,
		VolumeReceiptID: hash, Ticker: "FESH", Tag: rejectedBookTag, Direction: "long", BuyLimit: 101,
		DecisionAt: at, SampleAt: at, EntryDeadline: at.Add(20 * time.Second), PhaseEnd: at.Add(10 * time.Minute)}
	entry := rejectedBookSample{Schema: rejectedBookSchema, Origin: origin, TargetAt: at,
		FinishedAt: at.Add(time.Second), Status: "received", Book: rejectedOutcomeFixture(99, 100, 5, 2, at)}
	target := entry.Book.Document.ReceivedAt.Add(rejectedBookHorizon)
	exit := rejectedBookSample{Schema: rejectedBookSchema, Origin: origin, Horizon: 300, TargetAt: target,
		FinishedAt: target.Add(time.Second), Status: "received", Book: rejectedOutcomeFixture(102, 103, 2, 5, target)}
	return entry, exit
}

func TestRejectedBookOutcomeUsesLimitClockAndExecutableSize(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*rejectedBookSample, *rejectedBookSample)
		status string
	}{
		{"closed", func(_, _ *rejectedBookSample) {}, "closed"},
		{"expired entry", func(in, _ *rejectedBookSample) { in.Origin.EntryDeadline = in.Book.Document.ReceivedAt }, "entry_unavailable"},
		{"ask at limit", func(in, out *rejectedBookSample) {
			in.Origin.BuyLimit = 100
			out.Origin = in.Origin
		}, "closed"},
		{"ask above limit", func(in, _ *rejectedBookSample) { in.Origin.BuyLimit = 99.99 }, "entry_limit_exceeded"},
		{"missing exit", func(_, out *rejectedBookSample) { out.Status, out.Book = "read_failed", nil }, "exit_unavailable"},
		{"different instrument", func(_, out *rejectedBookSample) {
			out.Book.Document.Response = []byte(strings.ReplaceAll(string(out.Book.Document.Response), `"uid"`, `"other"`))
		}, "exit_unavailable"},
		{"partial exit", func(_, out *rejectedBookSample) { out.Book = rejectedOutcomeFixture(102, 103, 1, 5, out.TargetAt) }, "insufficient_exit_depth"},
		{"stale entry", func(in, _ *rejectedBookSample) {
			d := &in.Book.Document
			d.Response = []byte(strings.ReplaceAll(string(d.Response), in.TargetAt.Format(time.RFC3339Nano),
				in.TargetAt.Add(-time.Minute).Format(time.RFC3339Nano)))
		}, "entry_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry, exit := rejectedOutcomeSamples()
			tc.change(&entry, &exit)
			got := rejectedBookResult(&entry, &exit, nil)
			if got.Status != tc.status {
				t.Fatalf("wrong outcome: %+v", got)
			}
			if tc.status == "closed" {
				buy, sell := math.Min(100.03, entry.Origin.BuyLimit), 101.96
				want := 20 * (sell - buy - (sell+buy)*.0005)
				if got.ModeledBuyRub != buy || got.Shares != 20 || got.NetRub == nil || math.Abs(*got.NetRub-want) > 1e-9 {
					t.Fatalf("incorrect executable net result: %+v", got)
				}
			} else if got.NetRub != nil {
				t.Fatal("incomplete outcome was counted as net P&L")
			}
			if tc.status == "entry_limit_exceeded" && (got.ObservedAsk != 100 ||
				got.ModeledBuyRub != 0 || got.EntryRub != 0) {
				t.Fatalf("limit refusal lost its price evidence or recorded an entry: %+v", got)
			}
		})
	}
}

func TestRejectedBookFollowupAfterTemporaryReadFailure(t *testing.T) {
	entry, exit := rejectedOutcomeSamples()
	entry.Origin.PhaseEnd = entry.Origin.PhaseEnd.Add(time.Hour)
	entry.Origin.BarBegin = entry.Origin.DecisionAt.Truncate(5 * time.Minute).Add(-5 * time.Minute)
	exit.Origin = entry.Origin
	exit.Status, exit.Book = "read_failed", nil
	target := entry.Book.Document.ReceivedAt.Add(rejectedFollowupHorizon)
	followup := rejectedBookSample{Schema: exit.Schema, Origin: exit.Origin, Horizon: 600, TargetAt: target,
		FinishedAt: target.Add(time.Second), Status: "received", Book: rejectedOutcomeFixture(104, 105, 2, 5, target)}
	out := rejectedBookResult(&entry, &exit, &followup)
	buy, sell := 100.03, 103.96
	want := 20 * (sell - buy - (sell+buy)*rejectedOutcomeFee)
	if out.Status != "closed" || out.Rules != rejectedOutcomeRetry || !validRejectedLearningRow(out) ||
		out.Shares != 20 || out.NetRub == nil || math.Abs(*out.NetRub-want) > 1e-9 {
		t.Fatalf("unexpected result after the failed first exit read: %+v", out)
	}
	if p := out.ExitProgress; p == nil || p.Remaining != 0 || len(p.Fills) != 1 ||
		p.Fills[0].Horizon != 600 || p.Fills[0].Shares != 20 || p.Fills[0].PriceRub != sell ||
		!p.Fills[0].ObservedAt.Equal(followup.Book.Document.ReceivedAt) {
		t.Fatalf("failed first read recorded a sale or lost the follow-up: %+v", p)
	}
	exit.Status = "invalid_receipt"
	exit.Issue = "book_request_before_target"
	if retryRejectedExit(&exit) {
		t.Fatal("invalid data must not qualify as a temporary read failure")
	}
	if out = rejectedBookResult(&entry, &exit, &followup); out.Status != "exit_unavailable" || out.NetRub != nil || out.ExitIssue != exit.Issue {
		t.Fatalf("invalid first receipt admitted the retry: %+v", out)
	}
}

func TestRejectedBookFollowupClosesOnlyTheRemainingLots(t *testing.T) {
	for _, secondLots := range []int{1, 8} {
		entry, exit := rejectedOutcomeSamples()
		entry.Origin.PhaseEnd = entry.Origin.PhaseEnd.Add(time.Hour)
		exit.Origin = entry.Origin
		exit.Book = rejectedOutcomeFixture(99, 100, 1, 5, exit.TargetAt)
		target := entry.Book.Document.ReceivedAt.Add(rejectedFollowupHorizon)
		followup := rejectedBookSample{Schema: exit.Schema, Origin: exit.Origin, Horizon: 600, TargetAt: target,
			FinishedAt: target.Add(time.Second), Status: "received", Book: rejectedOutcomeFixture(104, 105, secondLots, 5, target)}
		out := rejectedBookResult(&entry, &exit, &followup)
		buy := 100.03
		credit := 10 * (98.97 + 103.96)
		want := credit*(1-rejectedOutcomeFee) - 20*buy*(1+rejectedOutcomeFee)
		if out.Status != "closed" || out.At != followup.FinishedAt || out.Rules != rejectedOutcomeFollow ||
			out.FollowupSHA256 != rejectedReceiptHash(&followup) || out.NetRub == nil || math.Abs(*out.NetRub-want) > 1e-9 {
			t.Fatalf("unexpected two-exit result for %d offered lots: %+v", secondLots, out)
		}
		if p := out.ExitProgress; p == nil || p.Remaining != 0 || len(p.Fills) != 2 ||
			p.Fills[0].Horizon != 300 || p.Fills[0].Shares != 10 || p.Fills[0].PriceRub != 98.97 ||
			p.Fills[1].Horizon != 600 || p.Fills[1].Shares != 10 || p.Fills[1].PriceRub != 103.96 {
			t.Fatalf("incorrect split of the two sales: %+v", p)
		}
		followup.Book = rejectedOutcomeFixture(104, 105, 5, 5, target)
		followup.Book.TickNanoRub *= 2
		if out = rejectedBookResult(&entry, &exit, &followup); out.Status != "insufficient_exit_depth" || out.NetRub != nil {
			t.Fatalf("mismatched follow-up terms certified a close: %+v", out)
		}
		followup.Book = rejectedOutcomeFixture(104, 105, 5, 5, target)
		followup.Origin.PhaseEnd = followup.Book.Document.ReceivedAt
		entry.Origin, exit.Origin = followup.Origin, followup.Origin
		if out = rejectedBookResult(&entry, &exit, &followup); out.Status != "insufficient_exit_depth" || out.NetRub != nil {
			t.Fatalf("follow-up across phase certified a close: %+v", out)
		}
	}
}

func TestRejectedBookFollowupRetainsPartialSalesAndOutstandingShares(t *testing.T) {
	entry, exit := rejectedOutcomeSamples()
	entry.Origin.PhaseEnd = entry.Origin.PhaseEnd.Add(time.Hour)
	entry.Origin.BarBegin = entry.Origin.DecisionAt.Truncate(5 * time.Minute).Add(-5 * time.Minute)
	entry.Book = rejectedOutcomeFixture(99, 100, 5, 4, entry.TargetAt)
	exit.Origin = entry.Origin
	exit.Book = rejectedOutcomeFixture(102, 103, 1, 2, exit.TargetAt)
	target := entry.Book.Document.ReceivedAt.Add(rejectedFollowupHorizon)
	followup := rejectedBookSample{Schema: exit.Schema, Origin: exit.Origin, Horizon: 600, TargetAt: target,
		FinishedAt: target.Add(time.Second), Status: "received", Book: rejectedOutcomeFixture(104, 105, 2, 5, target)}
	out := rejectedBookResult(&entry, &exit, &followup)
	p := out.ExitProgress
	if out.Status != "insufficient_exit_depth" || out.NetRub != nil || !validRejectedLearningRow(out) ||
		out.Shares != 40 || p == nil || p.Remaining != 10 || len(p.Fills) != 2 ||
		p.Fills[0].Shares != 10 || p.Fills[1].Shares != 20 {
		t.Fatalf("partial sales or remainder were lost: %+v, progress %+v", out, p)
	}
	p.Remaining = 0
	if validRejectedLearningRow(out) {
		t.Fatal("archive accepted a remainder inconsistent with the modeled executions")
	}
	out.ExitProgress = nil
	if !validRejectedLearningRow(out) {
		t.Fatal("legacy outcome does not carry exit progress")
	}

	replay := &rejectedDecisionReplay{Status: rejectedReplayBuy, BuyLimit: 101, Shares: 20}
	alternative := rejectedReplayBookResult(&entry, &exit, &followup, replay)
	if alternative.Status != "closed" || alternative.NetRub == nil || alternative.ExitProgress == nil ||
		alternative.ExitProgress.Remaining != 0 || len(alternative.ExitProgress.Fills) != 2 ||
		alternative.ExitProgress.Fills[1].Shares != 10 {
		t.Fatalf("replay used the observation size rather than the replay size: %+v", alternative)
	}
}

func TestRejectedBookOutcomePersistsEvidenceAndServesOnlyLocalResearch(t *testing.T) {
	j, journal := testDecisionJournal(t)
	br := &researchBookFixture{}
	e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
	if err := e.configureDecisionBookSamples(filepath.Dir(journal), "FESH"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.decisionAudit.books.close)
	s := e.decisionAudit.books
	entry, exit := rejectedOutcomeSamples()
	entry.Origin.BarBegin = entry.Origin.DecisionAt.Truncate(5 * time.Minute).Add(-5 * time.Minute)
	exit.Origin = entry.Origin
	s.rejectedLearning = openRejectedEntryLearning(t.TempDir(), entry.Origin.DecisionAt)
	replay := &rejectedDecisionReplay{Status: rejectedReplayBuy, BuyLimit: 100, Shares: 10}
	s.recordRejectedBookOutcome(&entry, &exit, nil, replay)
	s.recordRejectedBookOutcome(&entry, &exit, nil, nil)
	id := rejectedBookID(entry.Origin)
	root := filepath.Join(filepath.Dir(journal), "rejected-books")
	path := filepath.Join(root, "outcomes", id+".json")
	if err := saveCandidateBook(filepath.Join(root, "entry.json"), entry); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	basis, err := os.ReadFile(filepath.Join(root, "entry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var proof rejectedBookOutcome
	if err := json.Unmarshal(raw, &proof); err != nil || proof.EntrySHA256 != researchstore.Hash(basis) ||
		!validRejectedLearningRow(proof) || proof.Shares != 20 || proof.ReplayFill == nil ||
		proof.ReplayFill.Status != "closed" || proof.ReplayFill.Shares != 10 || proof.ReplayFill.ModeledBuyRub != 100 {
		t.Fatalf("outcome did not bind the saved book bytes: %v", err)
	}
	restored := openRejectedEntryLearning(s.rejectedLearning.dir, exit.FinishedAt).snapshot(exit.FinishedAt)
	if len(restored.recent) != 1 || restored.recent[0].ReplayFill == nil ||
		restored.recent[0].ReplayFill.NetRub == nil || *restored.recent[0].ReplayFill.NetRub != *proof.ReplayFill.NetRub {
		t.Fatalf("replay fill missing after restart: %+v", restored)
	}
	d := &dashboard{eng: e, br: br}
	serve := func(method, peer string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/research/rejected-entry-outcomes", nil)
		r.RemoteAddr = peer
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, r)
		return w
	}
	const local = "127.0.0.1:34567"
	if remote := serve(http.MethodGet, "192.0.2.1:34567"); remote.Code != http.StatusForbidden {
		t.Fatal("nonlocal request exposed research data")
	}
	if post := serve(http.MethodPost, local); post.Code != http.StatusMethodNotAllowed {
		t.Fatal("mutation was not rejected")
	}
	out := serve(http.MethodGet, local)
	var view struct {
		ReadOnly, ExecutionAuthorized bool
		Counts                        map[string]int
		Rows                          []rejectedBookOutcome
	}
	if out.Code != http.StatusOK || json.Unmarshal(out.Body.Bytes(), &view) != nil ||
		!view.ReadOnly || view.ExecutionAuthorized || len(view.Rows) != 1 || view.Counts["closed"] != 1 ||
		view.Rows[0].ReplayFill == nil || view.Rows[0].ReplayFill.Shares != 10 || br.calls != 0 {
		t.Fatalf("unexpected research view: %d %s", out.Code, out.Body.String())
	}
}

func TestRejectedReplayPricesTheOrderInsteadOfTheDiagnosticSize(t *testing.T) {
	entry, exit := rejectedOutcomeSamples()
	exit.Book = rejectedOutcomeFixture(102, 103, 1, 5, exit.TargetAt)
	if baseline := rejectedBookResult(&entry, &exit, nil); baseline.Status != "insufficient_exit_depth" {
		t.Fatalf("diagnostic 20 shares unexpectedly closed at one lot: %+v", baseline)
	}
	replay := &rejectedDecisionReplay{Status: rejectedReplayBuy, BuyLimit: 100, Shares: 19}
	wantSell := 101.96
	wantNet := 10 * (wantSell - 100 - (wantSell+100)*rejectedOutcomeFee)
	fill := rejectedReplayBookResult(&entry, &exit, nil, replay)
	if fill.Status != "closed" || fill.Shares != 10 || fill.ModeledBuyRub != 100 ||
		fill.NetRub == nil || math.Abs(*fill.NetRub-wantNet) > 1e-9 {
		t.Fatalf("unexpected alternative result: %+v", fill)
	}

	replay.BuyLimit = 99.99
	if fill := rejectedReplayBookResult(&entry, &exit, nil, replay); fill.Status != "entry_limit_exceeded" || fill.NetRub != nil {
		t.Fatalf("the alternative could not cross the ask: %+v", fill)
	}
	replay.BuyLimit, replay.Shares = 101, 9
	if fill := rejectedReplayBookResult(&entry, &exit, nil, replay); fill.Status != "insufficient_entry_size" || fill.NetRub != nil {
		t.Fatalf("the alternative could not buy a whole lot: %+v", fill)
	}
	entry.Origin.BuyLimit, replay.Shares = 99.99, 10
	exit.Origin = entry.Origin
	if fill := rejectedReplayBookResult(&entry, &exit, nil, replay); fill.Status != "closed" || fill.Shares != 10 {
		t.Fatalf("the priced alternative inherited the original limit: %+v", fill)
	}
}

func TestRejectedBookOutcomeUsesTheConfirmedCoarseTick(t *testing.T) {
	entry, exit := rejectedOutcomeSamples()
	entry.Book.TickNanoRub, exit.Book.TickNanoRub = 250_000_000, 250_000_000
	entry.Origin.BuyLimit = 100.24
	exit.Origin = entry.Origin
	replay := &rejectedDecisionReplay{Status: rejectedReplayBuy, BuyLimit: 100.25, Shares: 20}
	out := rejectedBookResult(&entry, &exit, nil)
	if out.PriceModel != rejectedBookTickPricing || out.TickNanoRub != 250_000_000 ||
		out.Status != "closed" || out.EntryRub != 100 || out.ExitRub != 101.75 {
		t.Fatalf("original order missed the verified grid or the rounded cap: %+v", out)
	}
	fill := rejectedReplayBookResult(&entry, &exit, nil, replay)
	const want = 20 * (101.75 - 100.25 - (101.75+100.25)*.0005)
	if fill.Status != "closed" || fill.ModeledBuyRub != 100.25 || fill.NetRub == nil || math.Abs(*fill.NetRub-want) > 1e-9 {
		t.Fatalf("replayed price or commission did not use the exchange grid: %+v", fill)
	}
	if price, issue := rejectedBuyOnTick(100.25, 100.24, .25); price != 0 || issue != "entry_limit_exceeded" {
		t.Fatalf("rounding lifted the limit above the original cap: %.4f, %s", price, issue)
	}
}

func TestRejectedLearningRestoresOncePerCandle(t *testing.T) {
	dir := t.TempDir()
	entry, exit := rejectedOutcomeSamples()
	clock := entry.Origin.DecisionAt
	entry.Origin.BarBegin = clock.Truncate(5 * time.Minute).Add(-5 * time.Minute)
	exit.Origin = entry.Origin
	row := rejectedBookResult(&entry, &exit, nil)
	learning := openRejectedEntryLearning(dir, clock)
	learning.record(row)
	restored := openRejectedEntryLearning(dir, clock)
	entry.Origin.CandidateIndex++
	exit.Origin = entry.Origin
	restored.record(rejectedBookResult(&entry, &exit, nil))
	view := restored.snapshot(exit.FinishedAt)
	if view.Status != "separate_vetoes" || view.Samples != 1 || view.Closed != 1 || view.Test.Days != 0 {
		t.Fatalf("unexpected recovered learning status: %+v", view)
	}
}

func TestRejectedLearningKeepsPriorArchiveAndSeparatesFilterEvidence(t *testing.T) {
	entry, exit := rejectedOutcomeSamples()
	entry.Origin.BarBegin = entry.Origin.DecisionAt.Truncate(5 * time.Minute).Add(-5 * time.Minute)
	exit.Origin = entry.Origin
	known := rejectedBookResult(&entry, nil, nil)
	known.Rules, known.Status = rejectedOutcomeLegacy, "entry_limit_exceeded"
	known.PriceModel, known.TickNanoRub = "", 0
	known.Origin.BuyLimit = known.ObservedAsk
	known.EntryRub, known.Shares = 0, 0
	known.ExitProgress = nil
	oldDir, newDir := t.TempDir(), t.TempDir()
	openRejectedEntryLearning(oldDir, exit.FinishedAt).record(known)

	entry.Origin.BarBegin = entry.Origin.BarBegin.Add(-5 * time.Minute)
	entry.Origin.CandidateIndex++
	entry.Origin.Tag, entry.Origin.Reason = "min-score", "Сила сигнала 0.541 при минимуме 0.650"
	entry.Schema = rejectedFilterBookSchema
	out := rejectedBookResult(&entry, nil, nil)
	if out.Status != "exit_unavailable" {
		t.Fatalf("new filter lost the valid entry: %+v", out)
	}
	current := openRejectedEntryLearning(newDir, exit.FinishedAt, oldDir)
	current.record(out)
	view := current.snapshot(exit.FinishedAt)
	if len(view.Filters) != 6 || len(view.recent) != 2 ||
		view.Filters[0].Tag != rejectedBookTag || view.Filters[0].Samples != 1 || view.Filters[0].Closed != 0 ||
		view.Filters[0].Observed.Unresolved != 1 || view.Filters[0].Observed.NoEntry != 0 ||
		view.Filters[1].Tag != "min-score" || view.Filters[1].Samples != 1 || view.Filters[1].Closed != 0 {
		t.Fatalf("mixed or lost per-filter evidence: %+v", view)
	}
	if legacy := openRejectedEntryLearning(oldDir, exit.FinishedAt).snapshot(exit.FinishedAt); len(legacy.recent) != 1 ||
		legacy.recent[0].Status != "entry_limit_exceeded" || legacy.recent[0].reportedStatus() != "exit_unobserved_legacy" {
		t.Fatalf("new-format rows changed the legacy archive: %+v", legacy)
	}
	known.ObservedAsk = 0
	if known.reportedStatus() != "entry_limit_unverified_legacy" {
		t.Fatal("legacy outcome without the observed ask was classified as unfillable")
	}
}

func rejectedLearningFixture(row rejectedBookOutcome) rejectedBookOutcome {
	row.PriceModel = rejectedBookTickPricing
	row.ReplayFill = &rejectedReplayFill{Status: row.Status, NetRub: row.NetRub}
	return row
}

func TestRejectedLearningCannotValidateVetoesByPoolingClosures(t *testing.T) {
	now := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	gain := 10.
	for _, tc := range []struct {
		tag, first, second string
		filterIndex        int
	}{
		{rejectedBookTag, "Фильтр боковика закрыл вход", "Боковик. Сила сигнала 0.81", 0},
		{"min-score", "Сила сигнала 0.81 при минимуме 0.95", "Сила сигнала 0.81 для пилотного входа", 1},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			var pooled []rejectedBookOutcome
			store := &rejectedEntryLearning{rows: make(map[int64]rejectedBookOutcome)}
			for day := -10; day < 0; day++ {
				for sample := 0; sample < 6; sample++ {
					bar := now.AddDate(0, 0, day).Add(time.Duration(-90+sample*5) * time.Minute)
					reason := tc.first
					if sample >= 3 {
						reason = tc.second
					}
					row := rejectedLearningFixture(rejectedBookOutcome{
						Rules: rejectedOutcomeRules, Origin: rejectedBookOrigin{Tag: tc.tag, Reason: reason, BarBegin: bar, Score: .81},
						Status: "closed", At: bar.Add(11 * time.Minute), NetRub: &gain,
						DecisionReplay: &rejectedDecisionReplay{Status: rejectedReplayBuy},
					})
					pooled = append(pooled, row)
					store.rows[bar.Unix()] = row
				}
			}
			if old := evaluateRejectedLearning(pooled, now); old.Status != "positive_diagnostic" {
				t.Fatalf("fixture does not reproduce the pooled false positive: %+v", old)
			}
			// An old observation without an exact reason still belongs to the
			// family totals, but cannot provide evidence for either veto.
			legacy := pooled[0]
			legacy.Origin.BarBegin = legacy.Origin.BarBegin.Add(-5 * time.Minute)
			legacy.Origin.Reason = ""
			store.rows[legacy.Origin.BarBegin.Unix()] = legacy
			filter := store.snapshot(now).Filters[tc.filterIndex]
			if filter.Status != "separate_vetoes" || filter.Closed != 61 || filter.Candidate != "" || len(filter.Vetoes) != 2 {
				t.Fatalf("unexpected family totals: %+v", filter)
			}
			for _, veto := range filter.Vetoes {
				if veto.Closed != 30 || veto.TrainingClosures != 15 || veto.Candidate != "" || veto.Status != "collecting" {
					t.Fatalf("a veto adopted closures from a different rule: %+v", veto)
				}
			}
			for day := 0; day < 10; day++ {
				row := pooled[day*6]
				row.Origin.BarBegin = row.Origin.BarBegin.Add(30 * time.Minute)
				row.At = row.At.Add(30 * time.Minute)
				store.rows[row.Origin.BarBegin.Unix()] = row
			}
			vetoes := store.snapshot(now).Filters[tc.filterIndex].Vetoes
			first, second := vetoes[0], vetoes[1]
			if first.TrainingClosures != 20 || first.Status != "positive_diagnostic" ||
				first.CandidateTest.Closed != 20 || second.Status != "collecting" {
				t.Fatalf("unexpected independent qualification: first=%+v second=%+v", first, second)
			}
		})
	}
}

func TestRejectedLearningChecksOnlySubsequentDaysAndHoldsForMissingExit(t *testing.T) {
	now := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	var rows []rejectedBookOutcome
	gain, loss := 10., -10.
	for day := -10; day <= 0; day++ {
		for sample := 0; sample < 6; sample++ {
			bar := now.AddDate(0, 0, day).Add(time.Duration(-90+sample*5) * time.Minute)
			row := rejectedBookOutcome{Rules: rejectedOutcomeRules, Origin: rejectedBookOrigin{BarBegin: bar, Score: .81},
				Status: "closed", At: bar.Add(11 * time.Minute), NetRub: &gain, DecisionReplay: &rejectedDecisionReplay{Status: rejectedReplayBuy}}
			if sample >= 4 {
				row.Origin.Score, row.NetRub = .70, &loss
			}
			if day == 0 {
				row.NetRub = &loss
			}
			rows = append(rows, rejectedLearningFixture(row))
		}
	}
	view := evaluateRejectedLearning(rows, now)
	if view.Status != "positive_diagnostic" || view.Candidate != "score_080" ||
		view.Test.Days != 5 || view.Test.Closed != 20 || view.Test.NetRub != 200 || view.CandidateTest != view.Test ||
		view.Closed != 66 || view.Observed.Positive != 40 || view.Observed.Negative != 26 ||
		view.Observed.GainRub != 400 || view.Observed.LossRub != 260 {
		t.Fatalf("unexpected chronological evaluation: %+v", view)
	}
	for i := 30; i < 60; i++ {
		rows[i].ReplayFill.NetRub = &loss
	}
	view = evaluateRejectedLearning(rows, now)
	if view.Status == "positive_diagnostic" || view.Test.NetRub >= 0 {
		t.Fatalf("adaptation ignored losses on subsequent dates: %+v", view)
	}
	rows[30].ReplayFill = &rejectedReplayFill{Status: "exit_unavailable"}
	view = evaluateRejectedLearning(rows, now)
	if view.Status != "incomplete_test" || view.Test.Unresolved != 1 {
		t.Fatalf("missing exit silently counted as gain or zero: %+v", view)
	}
}

func TestRejectedLearningRequiresEvidenceForCurrentThreshold(t *testing.T) {
	now := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	var rows []rejectedBookOutcome
	gain, loss, lateGain := 10., -10., 100.
	for day := -10; day < 0; day++ {
		for sample := 0; sample < 7; sample++ {
			bar := now.AddDate(0, 0, day).Add(time.Duration(-90+sample*5) * time.Minute)
			row := rejectedBookOutcome{Rules: rejectedOutcomeRules, Origin: rejectedBookOrigin{BarBegin: bar, Score: .81},
				Status: "closed", At: bar.Add(11 * time.Minute), NetRub: &gain, DecisionReplay: &rejectedDecisionReplay{Status: rejectedReplayBuy}}
			switch {
			case sample == 6:
				row.Status, row.NetRub = "entry_limit_exceeded", nil
			case sample >= 4:
				row.Origin.Score, row.NetRub = .70, &loss
				if day == -1 {
					row.NetRub = &lateGain
				}
			}
			rows = append(rows, rejectedLearningFixture(row))
		}
	}
	view := evaluateRejectedLearning(rows, now)
	if view.Status != "candidate_collecting" || view.Candidate != "score_065" ||
		view.Test.Days != 5 || view.Test.NetRub != 200 || view.Test.NoEntry != 5 ||
		view.CandidateTest.Days != 0 || view.Observed.NoEntry != 10 ||
		view.Observed.GainRub != 600 || view.Observed.LossRub != 180 {
		t.Fatalf("current threshold inherited another rule's validation or incorrect outcomes: %+v", view)
	}
}

func TestRejectedLearningUsesConfirmedFollowupAndRetryOutcomes(t *testing.T) {
	for _, tc := range []struct{ name, rules string }{
		{"partial exit", rejectedOutcomeFollow},
		{"retry after read failure", rejectedOutcomeRetry},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
			gain := 10.
			var rows []rejectedBookOutcome
			for day := -10; day < 0; day++ {
				for sample := 0; sample < 6; sample++ {
					bar := now.AddDate(0, 0, day).Add(time.Duration(sample) * 5 * time.Minute)
					rules := rejectedOutcomeRules
					if sample%2 == 0 {
						rules = tc.rules
					}
					rows = append(rows, rejectedLearningFixture(rejectedBookOutcome{Rules: rules,
						Origin: rejectedBookOrigin{BarBegin: bar, Score: .81, BuyLimit: 101},
						Status: "closed", Shares: 20, At: bar.Add(16 * time.Minute), NetRub: &gain,
						DecisionReplay: &rejectedDecisionReplay{Status: rejectedReplayBuy, Shares: 20, BuyLimit: 101}}))
				}
			}
			view := evaluateRejectedLearning(rows, now)
			if view.Status != "positive_diagnostic" || view.Candidate != "score_080" ||
				view.TrainingDays != 5 || view.TrainingClosures != 30 || view.Test.Closed != 30 ||
				view.Test.NetRub != 300 || view.CandidateTest != view.Test {
				t.Fatalf("verified closures were dropped from training or testing: %+v", view)
			}
			rows[30].ReplayFill = &rejectedReplayFill{Status: "exit_unavailable"}
			view = evaluateRejectedLearning(rows, now)
			if view.Status != "incomplete_test" || view.Test.Unresolved != 1 {
				t.Fatalf("dropping a missing follow-up would inflate the test: %+v", view)
			}
		})
	}
}

func TestRejectedLearningUsesReplayCashFlowAndDoesNotGuessLegacyTerms(t *testing.T) {
	now := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	gain, loss := 10., -100.
	var rows []rejectedBookOutcome
	for day := -10; day < 0; day++ {
		for sample := 0; sample < 6; sample++ {
			bar := now.AddDate(0, 0, day).Add(time.Duration(sample) * 5 * time.Minute)
			rows = append(rows, rejectedBookOutcome{Rules: rejectedOutcomeRules, PriceModel: rejectedBookTickPricing,
				At:     bar.Add(11 * time.Minute),
				Origin: rejectedBookOrigin{BarBegin: bar, Score: .85, BuyLimit: 101},
				Status: "closed", Shares: 20, NetRub: &loss,
				DecisionReplay: &rejectedDecisionReplay{Status: rejectedReplayBuy, Shares: 10, BuyLimit: 100},
				ReplayFill:     &rejectedReplayFill{Status: "closed", Shares: 10, ModeledBuyRub: 100, NetRub: &gain}})
		}
	}
	view := evaluateRejectedLearning(rows, now)
	if view.Status != "positive_diagnostic" || view.TrainingClosures != 30 ||
		view.Test.Closed != 30 || view.Test.NetRub != 300 || view.Observed.NetRub != -6000 {
		t.Fatalf("unexpected mix of diagnostic and replay cash flows: %+v", view)
	}
	rows[30].ReplayFill = nil
	view = evaluateRejectedLearning(rows, now)
	if view.Status != "incomplete_test" || view.Test.Unresolved != 1 {
		t.Fatalf("missing replay fill was silently excluded: %+v", view)
	}
	rows[30].ReplayFill = &rejectedReplayFill{Status: "entry_limit_exceeded"}
	view = evaluateRejectedLearning(rows, now)
	if view.Status != "positive_diagnostic" || view.Test.NoEntry != 1 || view.Test.Unresolved != 0 {
		t.Fatalf("observed no fill was not counted: %+v", view)
	}
}

func TestRejectedLearningKeepsLegacyResultsOutOfNewThresholdChecks(t *testing.T) {
	now := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	var rows []rejectedBookOutcome
	gain := 10.
	for day := -6; day < 0; day++ {
		for sample := 0; sample < 6; sample++ {
			bar := now.AddDate(0, 0, day).Add(time.Duration(sample) * 5 * time.Minute)
			row := rejectedBookOutcome{Rules: rejectedOutcomeLegacy, Origin: rejectedBookOrigin{BarBegin: bar, Score: .81},
				Status: "closed", At: bar.Add(11 * time.Minute), NetRub: &gain, DecisionReplay: &rejectedDecisionReplay{Status: rejectedReplayBuy}}
			if day >= -2 {
				row.Rules = rejectedOutcomeRules
			}
			if day == -1 {
				row = rejectedLearningFixture(row)
			}
			rows = append(rows, row)
		}
	}
	view := evaluateRejectedLearning(rows, now)
	if view.Status != "collecting" || view.Candidate != "" || view.Test.Days != 0 ||
		view.TrainingDays != 1 || view.TrainingClosures != 6 || view.Observed.Closed != 36 {
		t.Fatalf("new threshold inherited legacy execution assumptions: %+v", view)
	}
}

func TestRejectedLearningKeepsUnverifiedSignalsAndCashOnlySessions(t *testing.T) {
	now := time.Date(2026, 11, 28, 18, 0, 0, 0, time.UTC)
	gain := 10.
	var rows []rejectedBookOutcome
	for day := -11; day < 0; day++ {
		for sample := 0; sample < 6; sample++ {
			bar := now.AddDate(0, 0, day).Add(time.Duration(sample) * 5 * time.Minute)
			rows = append(rows, rejectedLearningFixture(rejectedBookOutcome{
				Rules: rejectedOutcomeRules, At: bar.Add(11 * time.Minute),
				Origin: rejectedBookOrigin{BarBegin: bar, Score: .81}, Status: "closed", NetRub: &gain,
				DecisionReplay: &rejectedDecisionReplay{Status: rejectedReplayBuy},
			}))
		}
	}
	if view := evaluateRejectedLearning(rows, now); view.Status != "positive_diagnostic" {
		t.Fatalf("fixture does not pass with all replay results verified: %+v", view)
	}
	frozen := rows[30].DecisionReplay
	rows[30].DecisionReplay = nil
	view := evaluateRejectedLearning(rows, now)
	if view.Status != "incomplete_test" || view.Test.Unresolved != 1 ||
		view.Test.UnverifiedReplays != 1 || view.Observed.Closed != 66 {
		t.Fatalf("missing replay disappeared from the independent test: %+v", view)
	}
	rows[30].Origin.Score = .79
	if view = evaluateRejectedLearning(rows, now); view.Status != "positive_diagnostic" {
		t.Fatalf("unknown signal below the selected threshold blocked its test: %+v", view)
	}
	rows[30].DecisionReplay, rows[30].Origin.Score = frozen, .81
	rows[60].DecisionReplay = &rejectedDecisionReplay{Status: rejectedReplayUnknown}
	view = evaluateRejectedLearning(rows, now)
	if view.Candidate != "" || view.TrainingUnverified != 1 || view.TrainingClosures != 29 {
		t.Fatalf("training ignored a missing replay for a suitable signal: %+v", view)
	}
	rows[60].DecisionReplay = frozen
	for i := 48; i < len(rows); i++ {
		rows[i].DecisionReplay = &rejectedDecisionReplay{Status: rejectedReplayBlocked}
	}
	view = evaluateRejectedLearning(rows, now)
	if view.Status == "positive_diagnostic" || view.TrainingDays != 5 || view.TrainingClosures != 12 ||
		view.Candidate != "" || view.Test.Days != 6 || view.Test.NoEntry != 12 || view.Test.Unresolved != 0 ||
		view.Observed.Closed != 66 {
		t.Fatalf("sessions with confirmed further refusals were treated as missing or skipped: %+v", view)
	}
}
