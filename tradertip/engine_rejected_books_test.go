package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/researchstore"
)

func TestRejectedBookRequiresCompletedCycleAndFreshFlatLong(t *testing.T) {
	t.Run("sideways", func(t *testing.T) { testRejectedBookCycle(t, rejectedBookTag, "") })
	t.Run("strategy conflict", func(t *testing.T) {
		testRejectedBookCycle(t, "конфликт", "«Импульс» даёт сигнал на продажу. Сила 0.80 при пороге 0.50")
	})
}

func TestRejectedFollowupReadsOnlyInsideTheSamePhase(t *testing.T) {
	journal, path := testDecisionJournal(t)
	b := &researchBookFixture{}
	e := &Engine{br: b, decisionAudit: &engineDecisionAudit{journal: journal}}
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH"); err != nil {
		t.Fatal(err)
	}
	s := e.decisionAudit.books
	t.Cleanup(s.close)
	entry, _ := rejectedOutcomeSamples()
	target := time.Now().Add(15 * time.Millisecond)
	entry.Book.Document.ReceivedAt = target.Add(-rejectedFollowupHorizon)
	entry.Origin.PhaseEnd = target
	if row := s.awaitRejectedExit(&entry, rejectedFollowupHorizon); row != nil {
		t.Fatal("scheduled a follow-up through the trading phase boundary")
	}
	entry.Origin.PhaseEnd = target.Add(time.Minute)
	row := s.awaitRejectedExit(&entry, rejectedFollowupHorizon)
	if row == nil || row.Status != "received" || row.Horizon != 600 || !row.TargetAt.Equal(target) || b.calls != 1 {
		t.Fatalf("follow-up slot did not use the original entry clock: %+v", row)
	}
	receipt := filepath.Join(filepath.Dir(path), "rejected-books", rejectedBookID(entry.Origin)+"-600.json")
	if raw, err := os.ReadFile(receipt); err != nil || researchstore.Hash(raw) != rejectedReceiptHash(row) {
		t.Fatalf("follow-up proof missing or changed: %v", err)
	}
}

func testRejectedBookCycle(t *testing.T, tag, reason string) {
	j, path := testDecisionJournal(t)
	b := &waitingBookFixture{started: make(chan struct{}, 1), resume: make(chan struct{})}
	e := &Engine{br: b, decisionAudit: &engineDecisionAudit{journal: j}}
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "SBER,FESH,ROSN,TATN"); err != nil {
		t.Fatal(err)
	}
	s := e.decisionAudit.books
	t.Cleanup(s.close)
	at := time.Now()
	begin := at.Add(-5*time.Minute - 5*time.Second)
	q := sandboxConfirmationQuote(at, begin)
	q.Ticker, q.Regime, q.BuyLimit = "FESH", "боковик", 100
	snap := func(q Quote) decisionQuote {
		t.Helper()
		v, err := decisionQuoteSnapshot(q)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	reserved, held, allowed := q, q, q
	reserved.Ticker, held.Ticker, allowed.Ticker = "SBER", "ROSN", "TATN"
	env := &decisionEnvelope{CodeID: j.codeID, Input: decisionInputs{
		At: at, State: decisionState{Positions: map[string]int{"ROSN": 10}},
	}, Output: decisionOutputs{Candidates: []decisionCandidate{
		{Quote: snap(reserved), Direction: "long", Tag: rejectedBookTag, At: at},
		{Quote: snap(held), Direction: "long", Tag: rejectedBookTag, At: at},
		{Quote: snap(q), Direction: "short", Tag: rejectedBookTag, At: at},
		{Quote: snap(q), Direction: "long", Tag: "дедлайн", At: at},
		{Quote: snap(q), Direction: "long", Tag: tag, At: at},
		{Quote: snap(allowed), Direction: "long", Tag: rejectedBookTag, At: at},
	}, Actions: []Action{{Ticker: "TATN", IsBuy: true}}}}
	if reason != "" {
		q.Regime = "тренд"
		env.Output.Candidates[4].Quote = snap(q)
		env.Output.Rejections = []decisionRejection{{Ticker: q.Ticker, Direction: "лонг", Reason: reason}}
	}
	var err error
	env.Digest, err = decisionEnvelopeDigest(env)
	if err != nil {
		t.Fatal(err)
	}
	trace := &decisionCycleAudit{journal: j, id: j.cycleID(), captured: true, envelope: env}
	if err := j.write(decisionAuditRecord{Cycle: trace.id, Stage: "decision", ActionIndex: -1, Envelope: env}); err != nil {
		t.Fatal(err)
	}
	folder := "rejected-filter-books"
	if tag == rejectedBookTag {
		folder = "rejected-books"
	}
	dir := filepath.Join(filepath.Dir(path), folder)
	bar := sandboxExecBar{begin: begin, observedAt: q.EntryMarket.ObservedAt, receiptID: q.EntryMarket.VolumeReceiptID,
		phaseUntil: at.Add(10 * time.Minute), entryDeadline: at.Add(time.Minute)}
	bars := map[string]sandboxExecBar{"FESH": bar, "SBER": bar, "ROSN": bar, "TATN": bar}
	e.sampleRejectedBook(trace, time.Now(), bars)
	if s.lastRejectedBar != 0 {
		t.Fatal("open cycle scheduled a read")
	}
	trace.end()
	e.sampleRejectedBook(trace, at.Add(time.Minute), bars)
	bar.gap = true
	bars["FESH"] = bar
	e.sampleRejectedBook(trace, time.Now(), bars)
	if s.lastRejectedBar != 0 {
		t.Fatal("expired or missing candle or excluded instrument scheduled a read")
	}
	bar.gap = false
	bars["FESH"] = bar
	e.sampleRejectedBook(trace, time.Now(), bars)
	e.sampleRejectedBook(trace, time.Now(), bars)
	if s.lastRejectedBar != begin.Unix() {
		t.Fatal("expected exactly one series")
	}
	select {
	case <-b.started:
	case <-time.After(time.Second):
		t.Fatal("no broker read")
	}
	close(b.resume)
	deadline := time.Now().Add(time.Second)
	for {
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 0 && filepath.Ext(files[0].Name()) == ".json" {
			body, err := os.ReadFile(filepath.Join(dir, files[0].Name()))
			var row rejectedBookSample
			if err != nil || json.Unmarshal(body, &row) != nil || row.Book == nil || row.Status != "received" ||
				row.Schema != rejectedBookSchemaFor(tag) || row.Origin.CandidateIndex != 4 || row.Origin.Ticker != "FESH" ||
				row.Origin.Tag != tag || row.Origin.Reason != reason ||
				row.Origin.BuyLimit != q.BuyLimit || row.Origin.CycleEndDigest != trace.endHash ||
				row.Origin.EnvelopeDigest != env.Digest || row.Origin.VolumeReceiptID != bar.receiptID ||
				!row.Origin.EntryDeadline.Equal(bar.entryDeadline) || row.Horizon != 0 {
				t.Fatalf("incorrect rejection receipt: %+v, %v", row, err)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no persisted rejection receipt")
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.close()
	if b.calls != 1 || len(e.pending) != 0 {
		t.Fatal("diagnostic read changed the order path or repeated a read")
	}
}

func TestRejectedBookYieldsSharedChannelToTradingCandidate(t *testing.T) {
	j, path := testDecisionJournal(t)
	rejected, queuedAhead, candidate := make(chan struct{}), make(chan struct{}), make(chan struct{})
	b := &waitingBookFixture{started: make(chan struct{}, 2), resume: make(chan struct{})}
	firstRejectedRead := true
	b.read = func(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
		if ticker == "ROSN" {
			if firstRejectedRead {
				firstRejectedRead = false
				close(rejected)
				<-ctx.Done()
			}
			return broker.SandboxBookRead{}, ctx.Err()
		}
		if ticker == "TATN" {
			select {
			case <-candidate:
			default:
				close(queuedAhead)
			}
			return broker.SandboxBookRead{}, ctx.Err()
		}
		close(candidate)
		return b.researchBookFixture.SandboxBookContext(ctx, ticker)
	}
	close(b.resume)
	e := &Engine{br: b, decisionAudit: &engineDecisionAudit{journal: j}}
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH,ROSN,TATN"); err != nil {
		t.Fatal(err)
	}
	s := e.decisionAudit.books
	t.Cleanup(s.close)
	s.horizons = nil
	at := time.Now()
	s.enqueueRejected(rejectedBookOrigin{Ticker: "ROSN", SampleAt: at, BarBegin: at, EntryDeadline: at.Add(time.Minute)}, nil)
	select {
	case <-rejected:
	case <-time.After(time.Second):
		t.Fatal("diagnostic did not acquire the shared channel")
	}
	s.enqueueRejected(rejectedBookOrigin{Ticker: "TATN", SampleAt: at, BarBegin: at.Add(5 * time.Minute),
		EntryDeadline: at.Add(time.Minute), CandidateIndex: 1}, nil)
	s.enqueue(candidateBookOrigin{Ticker: "FESH", DecisionID: "candidate", CandidateAt: at, BarBegin: at,
		EntryDeadline: at.Add(time.Minute)})
	select {
	case <-candidate:
	case <-time.After(time.Second):
		t.Fatal("trading candidate waited for the diagnostic deadline")
	}
	s.jobs.Wait()
	select {
	case <-queuedAhead:
		t.Fatal("queued diagnostic reached the broker before the trading candidate")
	default:
	}
	var row candidateBookSample
	body, err := os.ReadFile(filepath.Join(s.dir, "candidate-0.json"))
	if err != nil || json.Unmarshal(body, &row) != nil || row.Status != "received" {
		t.Fatalf("trading read did not complete: %+v, %v", row, err)
	}
}

func TestRejectedBookReadsBetweenCandidateObservations(t *testing.T) {
	j, path := testDecisionJournal(t)
	br := &waitingBookFixture{started: make(chan struct{}, 3), resume: make(chan struct{})}
	close(br.resume)
	br.read = func(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
		if ticker != "ROSN" {
			return br.researchBookFixture.SandboxBookContext(ctx, ticker)
		}
		book := rejectedOutcomeFixture(99, 100, 5, 2, time.Now())
		book.Ticker = ticker
		book.Document.ReceivedAt = time.Now()
		return *book, nil
	}
	e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH,ROSN"); err != nil {
		t.Fatal(err)
	}
	s := e.decisionAudit.books
	t.Cleanup(s.close)
	s.horizons = []time.Duration{candidateBookEntryFollowup}
	now := time.Now()
	s.enqueue(candidateBookOrigin{Ticker: "FESH", DecisionID: "candidate", CandidateAt: now, BarBegin: now,
		EntryDeadline: now.Add(time.Minute), PhaseEnd: now.Add(time.Hour)})
	deadline := time.Now().Add(time.Second)
	for {
		s.mu.Lock()
		awaitingFollowup := s.active == 1 && s.candidateReads == 0
		s.mu.Unlock()
		if awaitingFollowup {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("candidate entry read did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
	entry, _ := rejectedOutcomeSamples()
	origin := entry.Origin
	origin.Ticker = "ROSN"
	target := time.Now()
	row := s.captureRejectedBook(origin, rejectedBookHorizon, target, target.Add(time.Minute))
	if row == nil || row.Status != "received" || row.Book == nil || row.Book.Ticker != "ROSN" {
		t.Fatalf("candidate's timer prevented rejected exit: %+v", row)
	}
}

func TestCandidateFollowupPreemptsRejectedBookRead(t *testing.T) {
	j, path := testDecisionJournal(t)
	rejected, canceled := make(chan struct{}), make(chan struct{})
	br := &waitingBookFixture{started: make(chan struct{}, 3), resume: make(chan struct{})}
	close(br.resume)
	firstRejectedRead := true
	br.read = func(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
		if ticker == "ROSN" {
			if firstRejectedRead {
				firstRejectedRead = false
				close(rejected)
				<-ctx.Done()
				close(canceled)
			}
			return broker.SandboxBookRead{}, ctx.Err()
		}
		return br.researchBookFixture.SandboxBookContext(ctx, ticker)
	}
	e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH,ROSN"); err != nil {
		t.Fatal(err)
	}
	s := e.decisionAudit.books
	t.Cleanup(s.close)
	s.horizons = []time.Duration{candidateBookEntryFollowup}
	now := time.Now()
	s.enqueueRejected(rejectedBookOrigin{Ticker: "ROSN", SampleAt: now, BarBegin: now, EntryDeadline: now.Add(time.Minute)}, nil)
	select {
	case <-rejected:
	case <-time.After(time.Second):
		t.Fatal("diagnostic read did not start")
	}
	s.captureFollowups(candidateBookOrigin{Ticker: "FESH", DecisionID: "candidate", EntryDeadline: now.Add(time.Minute),
		PhaseEnd: now.Add(time.Hour)}, time.Now().Add(-candidateBookEntryFollowup))
	select {
	case <-canceled:
	default:
		t.Fatal("follow-up did not preempt the in-flight diagnostic read")
	}
	var row candidateBookSample
	raw, err := os.ReadFile(filepath.Join(s.dir, "entry-followups", "candidate-15.json"))
	if err != nil || json.Unmarshal(raw, &row) != nil || row.Status != "received" {
		t.Fatalf("priority follow-up lost its receipt: %+v %v", row, err)
	}
}

func TestRejectedExitResumesWithinOriginalWindowAfterTradingRead(t *testing.T) {
	j, path := testDecisionJournal(t)
	reads := make(chan string, 4)
	first := true
	br := &waitingBookFixture{started: make(chan struct{}, 4), resume: make(chan struct{})}
	close(br.resume)
	br.read = func(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
		reads <- ticker
		if ticker == "ROSN" && first {
			first = false
			<-ctx.Done()
			return broker.SandboxBookRead{}, ctx.Err()
		}
		now := time.Now()
		book := rejectedOutcomeFixture(102, 103, 2, 5, now)
		book.Ticker = ticker
		book.Document.ReceivedAt = now
		return *book, nil
	}
	e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH,ROSN"); err != nil {
		t.Fatal(err)
	}
	s := e.decisionAudit.books
	t.Cleanup(s.close)
	s.horizons = nil
	waitRead := func(want string) {
		t.Helper()
		select {
		case got := <-reads:
			if got != want {
				t.Fatalf("wrong read order, wanted %s, got %s", want, got)
			}
		case <-time.After(time.Second):
			t.Fatalf("no read for %s", want)
		}
	}
	entry, _ := rejectedOutcomeSamples()
	target := time.Now()
	start := target.Add(-rejectedBookHorizon)
	entry.Origin.Ticker = "ROSN"
	entry.Origin.SampleAt, entry.Origin.DecisionAt = start.Add(-time.Second), start.Add(-time.Second)
	entry.Origin.EntryDeadline, entry.Origin.PhaseEnd = start.Add(time.Minute), target.Add(time.Minute)
	entry.TargetAt, entry.FinishedAt = entry.Origin.SampleAt, start
	entry.Book = rejectedOutcomeFixture(99, 100, 5, 2, entry.TargetAt)
	entry.Book.Ticker = entry.Origin.Ticker

	result := make(chan *rejectedBookSample, 1)
	go func() { result <- s.awaitRejectedExit(&entry, rejectedBookHorizon) }()
	waitRead("ROSN")
	s.enqueue(candidateBookOrigin{Ticker: "FESH", DecisionID: "priority", CandidateAt: time.Now(),
		BarBegin: target, EntryDeadline: target.Add(time.Minute)})
	waitRead("FESH")
	select {
	case exit := <-result:
		if exit == nil || exit.Status != "received" || exit.Horizon != 300 || !exit.TargetAt.Equal(target) {
			t.Fatalf("priority read discarded the original exit window: %+v", exit)
		}
		if out := rejectedBookResult(&entry, exit, nil); out.Status != "closed" || out.NetRub == nil || out.FollowupSHA256 != "" {
			t.Fatalf("five-minute outcome remained unproven: %+v", out)
		}
	case <-time.After(time.Second):
		t.Fatal("exit did not resume after the trading read")
	}
	waitRead("ROSN")
	s.jobs.Wait()
	if len(reads) != 0 {
		t.Fatal("broker read repeated after the outcome was captured")
	}
}

func TestRejectedExitDoesNotReadAfterTradingPhaseWhileWaitingForPriority(t *testing.T) {
	j, path := testDecisionJournal(t)
	candidateStarted, releaseCandidate := make(chan struct{}), make(chan struct{})
	rejectedRead := make(chan struct{}, 1)
	br := &waitingBookFixture{started: make(chan struct{}, 2), resume: make(chan struct{})}
	close(br.resume)
	br.read = func(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
		if ticker != "FESH" {
			rejectedRead <- struct{}{}
			return broker.SandboxBookRead{}, nil
		}
		close(candidateStarted)
		select {
		case <-releaseCandidate:
			return br.researchBookFixture.SandboxBookContext(ctx, ticker)
		case <-ctx.Done():
			return broker.SandboxBookRead{}, ctx.Err()
		}
	}
	e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH,ROSN"); err != nil {
		t.Fatal(err)
	}
	s := e.decisionAudit.books
	t.Cleanup(s.close)
	s.horizons = nil
	now := time.Now()
	s.enqueue(candidateBookOrigin{Ticker: "FESH", DecisionID: "priority", CandidateAt: now,
		BarBegin: now, EntryDeadline: now.Add(time.Minute)})
	select {
	case <-candidateStarted:
	case <-time.After(time.Second):
		t.Fatal("trading read did not start")
	}
	entry, _ := rejectedOutcomeSamples()
	origin := entry.Origin
	origin.Ticker = "ROSN"
	target := time.Now()
	origin.PhaseEnd = target.Add(75 * time.Millisecond)
	row := s.captureRejectedBook(origin, rejectedBookHorizon, target, origin.PhaseEnd)
	close(releaseCandidate)
	s.jobs.Wait()
	if row == nil || row.Status != "sampler_busy" || row.Book != nil || !row.TargetAt.Equal(target) ||
		row.FinishedAt.Before(origin.PhaseEnd) || len(rejectedRead) != 0 {
		t.Fatalf("expired exit window produced a broker read or an invalid receipt: %+v", row)
	}
}

func TestRejectedBookSamplesAtMostOneTickerPerCandle(t *testing.T) {
	j, path := testDecisionJournal(t)
	br := &researchBookFixture{}
	e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
	if err := e.configureDecisionBookSamples(filepath.Dir(path), "FESH,ROSN"); err != nil {
		t.Fatal(err)
	}
	s := e.decisionAudit.books
	t.Cleanup(s.close)

	entry, exit := rejectedOutcomeSamples()
	entry.Origin.BarBegin = entry.Origin.DecisionAt.Truncate(5 * time.Minute).Add(-5 * time.Minute)
	exit.Origin = entry.Origin
	dir := t.TempDir()
	now := exit.FinishedAt
	openRejectedEntryLearning(dir, now).record(rejectedBookResult(&entry, &exit, nil))
	s.rejectedLearning = openRejectedEntryLearning(dir, now)
	s.enqueueRejected(rejectedBookOrigin{Ticker: "ROSN", BarBegin: entry.Origin.BarBegin}, nil)
	if s.lastRejectedBar != 0 {
		t.Fatal("candle already in the archive was scheduled again")
	}

	at := time.Now()
	origin := rejectedBookOrigin{Ticker: "FESH", BarBegin: entry.Origin.BarBegin.Add(5 * time.Minute),
		SampleAt: at, EntryDeadline: at.Add(time.Minute), Tag: rejectedBookTag}
	s.enqueueRejected(origin, nil)
	s.jobs.Wait()
	origin.Ticker = "ROSN"
	s.enqueueRejected(origin, nil)
	s.jobs.Wait()
	if br.calls != 1 || s.lastRejectedBar != origin.BarBegin.Unix() {
		t.Fatalf("candle was sampled for multiple tickers: calls=%d last=%d", br.calls, s.lastRejectedBar)
	}
}

func TestRejectedBookContinuesPastRecentReportLimit(t *testing.T) {
	j, path := testDecisionJournal(t)
	br := &researchBookFixture{}
	e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
	dir := filepath.Dir(path)
	if err := e.configureDecisionBookSamples(dir, "FESH,ROSN"); err != nil {
		t.Fatal(err)
	}
	s := e.decisionAudit.books
	t.Cleanup(s.close)
	learningDir := t.TempDir()
	s.rejectedLearning = openRejectedEntryLearning(learningDir, time.Now())
	entry, _ := rejectedOutcomeSamples()
	origin := entry.Origin
	origin.BuyLimit = 1 // An entry receipt is enough to decide this scenario.
	firstBar := time.Now().Truncate(5 * time.Minute).Add(-5 * time.Minute * (rejectedBookLimit + 2))
	for i := 0; i <= rejectedBookLimit; i++ {
		at := time.Now()
		origin.BarBegin = firstBar.Add(time.Duration(i) * 5 * time.Minute)
		origin.DecisionAt, origin.SampleAt = at, at
		origin.EntryDeadline, origin.PhaseEnd = at.Add(time.Minute), at.Add(10*time.Minute)
		origin.CandidateIndex = i
		s.enqueueRejected(origin, nil)
		s.jobs.Wait()
	}
	if br.calls != rejectedBookLimit+1 || len(s.recentRejected) != rejectedBookLimit ||
		s.recentRejected[len(s.recentRejected)-1].ID != rejectedBookID(origin) {
		t.Fatalf("recent-report limit stopped sampling: calls=%d recent=%d", br.calls, len(s.recentRejected))
	}
	restored := openRejectedEntryLearning(learningDir, time.Now()).snapshot(time.Now())
	if restored.Samples != rejectedBookLimit+1 || len(restored.recent) != rejectedBookLimit {
		t.Fatalf("recent-report limit truncated the learning archive: %d", restored.Samples)
	}
	nextDir := filepath.Join(dir, "next")
	if err := os.Mkdir(nextDir, 0700); err != nil {
		t.Fatal(err)
	}
	next, err := newCandidateBookSampler(nextDir, br, s.allowed, s.candidateBookSampling)
	if err != nil {
		t.Fatal(err)
	}
	origin.Ticker = "ROSN"
	next.enqueueRejected(origin, nil)
	next.jobs.Wait()
	if br.calls != rejectedBookLimit+1 {
		t.Fatal("rotation sampled the same completed candle again")
	}
}

func TestRejectedBookOverlapsAdjacentCandlesAcrossRotation(t *testing.T) {
	j, path := testDecisionJournal(t)
	firstCanFinish := make(chan struct{})
	br := &waitingBookFixture{started: make(chan struct{}, 2), resume: make(chan struct{})}
	close(br.resume)
	br.read = func(ctx context.Context, ticker string) (broker.SandboxBookRead, error) {
		if ticker == "FESH" {
			select {
			case <-firstCanFinish:
			case <-ctx.Done():
				return broker.SandboxBookRead{}, ctx.Err()
			}
		}
		book := rejectedOutcomeFixture(99, 100, 5, 2, time.Now())
		book.Ticker = ticker
		book.Document.ReceivedAt = time.Now()
		return *book, nil
	}
	e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
	dir := filepath.Dir(path)
	if err := e.configureDecisionBookSamples(dir, "FESH,ROSN"); err != nil {
		t.Fatal(err)
	}
	first := e.decisionAudit.books
	t.Cleanup(first.close)
	nextDir := filepath.Join(dir, "next")
	if err := os.Mkdir(nextDir, 0700); err != nil {
		t.Fatal(err)
	}
	next, err := newCandidateBookSampler(nextDir, br, first.allowed, first.candidateBookSampling)
	if err != nil {
		t.Fatal(err)
	}
	awaitRead := func() {
		t.Helper()
		select {
		case <-br.started:
		case <-time.After(time.Second):
			t.Fatal("book read did not start")
		}
	}
	at := time.Now()
	entry, _ := rejectedOutcomeSamples()
	prior := entry.Origin
	prior.BarBegin = at.Truncate(5 * time.Minute).Add(-10 * time.Minute)
	prior.DecisionAt, prior.SampleAt = at, at
	prior.EntryDeadline, prior.PhaseEnd = at.Add(time.Minute), at.Add(time.Hour)
	first.enqueueRejected(prior, nil)
	awaitRead()
	next.enqueueRejected(prior, nil)
	if len(next.rejectedPending) != 1 || next.lastRejectedBar != prior.BarBegin.Unix() {
		t.Fatal("rotation scheduled a duplicate of the pending candle")
	}
	adjacent := prior
	adjacent.Ticker = "ROSN"
	adjacent.CandidateIndex++
	adjacent.BarBegin = prior.BarBegin.Add(5 * time.Minute)
	next.enqueueRejected(adjacent, nil)
	third := adjacent
	third.BarBegin = adjacent.BarBegin.Add(5 * time.Minute)
	third.CandidateIndex++
	next.enqueueRejected(third, nil)
	fourth := third
	fourth.BarBegin = third.BarBegin.Add(5 * time.Minute)
	fourth.CandidateIndex++
	next.enqueueRejected(fourth, nil)
	if next.lastRejectedBar != third.BarBegin.Unix() {
		t.Fatal("expected only three pending candles across rotations")
	}
	d := &dashboard{eng: e, br: br}
	request := httptest.NewRequest(http.MethodGet, "/api/research/rejected-entry-outcomes", nil)
	request.RemoteAddr = "127.0.0.1:34567"
	response := httptest.NewRecorder()
	d.apiRejectedEntryOutcomes(response, request)
	var snapshot struct{ Pending int }
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil || response.Code != http.StatusOK || snapshot.Pending != rejectedBookPendingLimit {
		t.Fatalf("pending observations not visible in the dashboard: %s (%v)", response.Body, err)
	}
	select {
	case <-br.started:
		t.Fatal("overlapping observations used concurrent broker reads")
	default:
	}
	close(firstCanFinish)
	awaitRead()
	for dir, origin := range map[string]rejectedBookOrigin{dir: prior, nextDir: adjacent} {
		file := filepath.Join(dir, "rejected-books", rejectedBookID(origin)+"-0.json")
		deadline := time.Now().Add(time.Second)
		for {
			raw, err := os.ReadFile(file)
			if err == nil {
				var sample rejectedBookSample
				if err := json.Unmarshal(raw, &sample); err != nil || sample.Status != "received" ||
					rejectedBookID(sample.Origin) != rejectedBookID(origin) || sample.Origin.Ticker != origin.Ticker ||
					!sample.Origin.BarBegin.Equal(origin.BarBegin) || !sample.Origin.SampleAt.Equal(origin.SampleAt) {
					t.Fatalf("unexpected receipt: %+v %v", sample, err)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal(err)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	first.close()
	if len(first.rejectedPending) != 0 {
		t.Fatal("shutdown left pending observations")
	}
}
