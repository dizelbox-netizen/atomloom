package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

func TestDecisionAuditRotationSealsIndependentCyclesAndOpening(t *testing.T) {
	root := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, filepath.Join(root, "state.json"), br, nil)
	e.cfg.MaxShare, e.cfg.MinEntryScore = .2, .6
	e.saveState()
	dir := filepath.Join(root, "audit")
	const limit = 8 << 20
	if err := configureDecisionAudit(e, dir, decisionParametersCode(), limit); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.closeDecisionAudit() })
	d := e.decisionAudit
	d.enableRotation(dir, time.Now())
	runCycle := func() {
		e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "FESH"}}, 1, 2, 0, 0)
	}
	runCycle()
	first := d.recordingStatus()
	if first.Segment != "." || first.Session != d.journal.session {
		t.Fatal(first)
	}
	// Cross Moscow midnight before the second cycle without relying on the
	// trading clock, which may be virtual for replays.
	d.rotation.date = decisionAuditDate(time.Now().AddDate(0, 0, -1))
	runCycle()
	second := d.recordingStatus()
	if second.Segment != "segments/"+decisionAuditDate(time.Now())+"/000002" || second.Session == first.Session {
		t.Fatal(second)
	}
	journal := d.activeSegment().journal
	journal.mu.Lock()
	journal.used = limit - limit/4
	journal.mu.Unlock()
	runCycle()
	third := d.recordingStatus()
	if filepath.Base(third.Segment) != "000003" || third.Session == second.Session || third.IncompleteSegments != 0 {
		t.Fatal(third)
	}
	if err := e.closeDecisionAudit(); err != nil || br.buys+br.sells != 0 {
		t.Fatalf("close error %v, buy/sell count %d/%d", err, br.buys, br.sells)
	}

	var previous *decisionAuditParent
	for _, status := range []decisionAuditStatus{first, second, third} {
		read := func(name string) []byte {
			raw, err := os.ReadFile(filepath.Join(dir, status.Segment, name))
			if err != nil {
				t.Fatal(err)
			}
			return raw
		}
		events, profiles, opening := read("events.jsonl"), read("parameter-profiles.jsonl"), read("opening.json")
		rows, err := readDecisionAudit(bytes.NewReader(events), limit)
		if err != nil || (previous == nil) != (rows[0].SegmentParent == nil) || previous != nil && *rows[0].SegmentParent != *previous {
			t.Fatalf("segment %s: previous segment is missing or different, %v", status.Segment, err)
		}
		previous = &decisionAuditParent{Segment: status.Segment, Session: status.Session}
		if len(events)+len(profiles)+len(opening) > limit {
			t.Fatalf("oversized segment %s", status.Segment)
		}
		result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), limit)
		if err != nil || len(result.Bindings) != 1 || result.Bindings[0].Cycle != status.Session+"/1" {
			t.Fatalf("segment %s: sidecar check %v, bindings %+v", status.Segment, err, result.Bindings)
		}
		var document runtimeOpeningEvidence
		if err := json.Unmarshal(opening, &document); err != nil || document.Session != status.Session || document.AccountObservationID == "" || document.Checkpoint == "" || document.Issue != "" {
			t.Fatalf("segment %s: invalid opening snapshot, issue %q, error %v", status.Segment, document.Issue, err)
		}
		var profile decisionParameterAuditRecord
		if err := json.Unmarshal(profiles, &profile); err != nil {
			t.Fatal(err)
		}
		var observation cycleInputsObservation
		if err := json.Unmarshal([]byte(profile.CycleObservation), &observation); err != nil || observation.Account == nil ||
			observation.Account.OpeningID != researchstore.Hash(opening) || openingAccountID(*observation.Account) != document.AccountObservationID {
			t.Fatalf("segment %s: opening checkpoint does not match the first account observation, error %v", status.Segment, err)
		}
	}
}

type rotationFailWriter struct{ io.WriteCloser }

func (rotationFailWriter) Write([]byte) (int, error) { return 0, io.ErrShortWrite }

func TestDecisionAuditRotationRetriesAndPreservesIncompleteJournal(t *testing.T) {
	j, path := testDecisionJournal(t)
	dir := filepath.Dir(path)
	e := &Engine{decisionAudit: &engineDecisionAudit{journal: j}}
	d := e.decisionAudit
	at := time.Now()
	d.enableRotation(dir, at)
	blocker := filepath.Join(dir, "segments")
	if err := os.WriteFile(blocker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	writeDecisionTestCycle(t, j)
	j.file = rotationFailWriter{j.file}
	if err := j.write(decisionAuditRecord{Stage: "capture_error", Cycle: j.cycleID(), ActionIndex: -1}); err == nil {
		t.Fatal("expected a write failure")
	}
	prefix, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if d.beginCycle(at) != d || !d.recordingStatus().RotationPending {
		t.Fatal("blocked rotation lost the old segment")
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	next := d.beginCycle(at)
	status := d.recordingStatus()
	if next == d || status.RotationPending || status.State != "recording" || status.IncompleteSegments != 1 {
		t.Fatal(status)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, prefix) {
		t.Fatal("rotation changed the failed journal", err)
	}
	if _, err := readDecisionAudit(bytes.NewReader(after), j.limit); err == nil {
		t.Fatal("failed journal was sealed")
	}
	writeDecisionTestCycle(t, next.journal)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
}

func TestDecisionAuditRotationKeepsBookReadsAndConcurrentControls(t *testing.T) {
	j, path := testDecisionJournal(t)
	br := &waitingBookFixture{started: make(chan struct{}, 1), resume: make(chan struct{})}
	e := &Engine{br: br, decisionAudit: &engineDecisionAudit{journal: j}}
	d := e.decisionAudit
	dir := filepath.Dir(path)
	if err := e.configureDecisionBookSamples(dir, "FESH"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.closeDecisionAudit() })
	at := time.Now()
	d.enableRotation(dir, at)
	decision := writeDecisionTestCycle(t, j)
	origin := candidateBookOrigin{Cycle: decision.id, CodeID: j.codeID, DecisionID: decisionTestCode, Ticker: "FESH",
		CandidateAt: at, BarBegin: at.Add(-5 * time.Minute), EntryDeadline: at.Add(time.Minute), PhaseEnd: at.Add(time.Minute)}
	first := d.books
	first.horizons = nil
	first.enqueue(origin)
	select {
	case <-br.started:
	case <-time.After(time.Second):
		t.Fatal("book read did not start")
	}

	var control sync.WaitGroup
	control.Add(1)
	go func() {
		defer control.Done()
		for i := 0; i < 12; i++ {
			e.observeExecutionControl(e.captureExecutionControl(true, nil))
			_ = d.recordingStatus()
		}
	}()
	next := d.beginCycle(at.AddDate(0, 0, 1))
	if next == d || next.books == first || first.ctx.Err() != nil || next.books.readSlot != first.readSlot || len(next.books.seen) != 0 {
		t.Fatal("rotation cancelled, shared quotas or bypassed the broker read slot")
	}
	next.books.horizons = nil
	decision = writeDecisionTestCycle(t, next.journal)
	origin.Cycle = decision.id
	next.books.enqueue(origin)
	close(br.resume)
	first.jobs.Wait()
	control.Wait()
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	controls := 0
	for _, segment := range []*engineDecisionAudit{d, next} {
		raw, err := os.ReadFile(filepath.Join(segment.books.dir, origin.DecisionID+"-0.json"))
		var sample candidateBookSample
		if err != nil || json.Unmarshal(raw, &sample) != nil || sample.Status != "received" || sample.Origin.Cycle != segment.journal.session+"/1" {
			t.Fatalf("book read lost or misbound: %+v %v", sample, err)
		}
		raw, err = os.ReadFile(filepath.Join(filepath.Dir(segment.books.dir), "events.jsonl"))
		rows, readErr := readDecisionAudit(bytes.NewReader(raw), j.limit)
		if err != nil || readErr != nil {
			t.Fatal(err, readErr)
		}
		for _, row := range rows {
			if row.Stage == "execution_control" {
				controls++
			}
		}
	}
	if controls != 12 {
		t.Fatalf("recorded %d of 12 controls during rotation", controls)
	}
}
