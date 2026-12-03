package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategy"
)

func testDecisionJournal(t *testing.T) (*decisionAuditJournal, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "audit")
	j, err := newDecisionAuditJournal(dir, decisionTestCode, 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	return j, filepath.Join(dir, "events.jsonl")
}
func writeDecisionTestCycle(t *testing.T, j *decisionAuditJournal) *decisionCycleAudit {
	t.Helper()
	e := decisionTestCapture(t, decisionTestArguments(), decisionDependencies{}, nil)
	c := &decisionCycleAudit{journal: j, id: j.cycleID()}
	if err := j.write(decisionAuditRecord{Cycle: c.id, Stage: "decision", ActionIndex: -1, Envelope: e}); err != nil {
		t.Fatal(err)
	}
	c.stage("after_rebalance", e.Output.Actions)
	c.stage("execution_candidates", e.Output.Actions)
	c.action(0, e.Output.Actions[0], "risk_entry_denied")
	c.end()
	return c
}
func TestDecisionAuditSealedRoundtripAndNoOverwrite(t *testing.T) {
	j, path := testDecisionJournal(t)
	writeDecisionTestCycle(t, j)
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := readDecisionAudit(bytes.NewReader(raw), 2<<20)
	if err != nil || len(records) != 7 {
		t.Fatalf("bad sealed stream %d: %v", len(records), err)
	}
	if _, err = newDecisionAuditJournal(filepath.Dir(path), decisionTestCode, 2<<20); err == nil {
		t.Fatal("overwrote prior history")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(raw, after) {
		t.Fatal("failed open changed history")
	}
}
func TestDecisionAuditRejectsTruncationCorruptionAndUnsealedFile(t *testing.T) {
	j, path := testDecisionJournal(t)
	writeDecisionTestCycle(t, j)
	unsealed, _ := os.ReadFile(path)
	if out, err := readDecisionAudit(bytes.NewReader(unsealed), 2<<20); err == nil || out != nil {
		t.Fatal("accepted open session")
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	lines := bytes.SplitAfter(raw, []byte("\n"))
	reordered := append([][]byte(nil), lines...)
	reordered[2], reordered[3] = reordered[3], reordered[2]
	for _, bad := range [][]byte{raw[:len(raw)-1], raw[:len(raw)/2], bytes.Join(reordered, nil), append(append([]byte(nil), raw...), lines[1]...), bytes.Replace(raw, []byte("risk_entry_denied"), []byte("risk_entry_allowed"), 1), append(append([]byte(nil), lines[0]...), lines[0]...)} {
		if out, err := readDecisionAudit(bytes.NewReader(bad), 2<<20); err == nil || out != nil {
			t.Fatal("accepted corrupt prefix")
		}
	}
	if _, err := readDecisionAudit(bytes.NewReader(raw), 100); err == nil {
		t.Fatal("read budget ignored")
	}
}

func TestDecisionAuditClosePreservesPrefixWhenACycleIsStillOpen(t *testing.T) {
	j, path := testDecisionJournal(t)
	writeDecisionTestCycle(t, j)
	first := &decisionCycleAudit{journal: j, id: j.cycleID()}
	second := &decisionCycleAudit{journal: j, id: j.cycleID()}
	for _, cycle := range []*decisionCycleAudit{first, second} {
		if err := j.write(decisionAuditRecord{Cycle: cycle.id, Stage: "capture_error", ActionIndex: -1}); err != nil {
			t.Fatal(err)
		}
	}
	first.end()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err == nil || !strings.Contains(err.Error(), "unfinished cycles") {
		t.Fatalf("closed the journal while a decision was open: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("shutdown changed the hash-checked prefix", err)
	}
	if records, err := readDecisionAudit(bytes.NewReader(after), 2<<20); err == nil || records != nil {
		t.Fatal("interrupted audit was admitted as complete")
	}
}

type decisionFailFile struct {
	bytes.Buffer
	fail bool
}

func (f *decisionFailFile) Write(p []byte) (int, error) {
	if f.fail {
		return 0, errors.New("private disk failure details")
	}
	return f.Buffer.Write(p)
}
func (*decisionFailFile) Close() error { return nil }
func TestDecisionAuditWriteFailureIsStickyAndCannotSeal(t *testing.T) {
	f := &decisionFailFile{}
	j := &decisionAuditJournal{file: f, session: "test", codeID: decisionTestCode, limit: 1 << 20}
	if err := j.write(decisionAuditRecord{Stage: "session_start"}); err != nil {
		t.Fatal(err)
	}
	f.fail = true
	if err := j.write(decisionAuditRecord{Stage: "capture_error"}); err == nil {
		t.Fatal("lost write error")
	}
	f.fail = false
	before := f.Len()
	if j.Close() == nil || f.Len() != before {
		t.Fatal("sealed file after a missing event")
	}
	if strings.Contains(j.Err().Error(), "private") {
		t.Fatal("leaked arbitrary underlying error")
	}
	j = &decisionAuditJournal{file: &decisionFailFile{}, codeID: decisionTestCode, limit: 100}
	if j.write(decisionAuditRecord{Stage: "session_start"}) == nil {
		t.Fatal("disk budget ignored")
	}
}
func TestDecisionAuditConcurrentCycles(t *testing.T) {
	j, path := testDecisionJournal(t)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := &decisionCycleAudit{journal: j, id: j.cycleID()}
			_ = j.write(decisionAuditRecord{Cycle: c.id, Stage: "capture_error", ActionIndex: -1, Outcome: "test"})
			c.end()
		}()
	}
	wg.Wait()
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if r, err := readDecisionAudit(bytes.NewReader(raw), 2<<20); err != nil || len(r) != 26 {
		t.Fatalf("lost concurrent events: %d %v", len(r), err)
	}
}

type decisionSandboxBroker struct {
	fakeBroker
	live          bool
	metadataCalls int
}

func (b *decisionSandboxBroker) Live() bool { return b.live }
func (b *decisionSandboxBroker) CachedInstrumentMetadata(string) (broker.InstrumentMetadata, bool) {
	b.metadataCalls++
	return broker.InstrumentMetadata{Lot: 1, Tick: .01, KnownAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Source: "synthetic"}, true
}

func TestDecisionAuditDefaultOffAndSandboxAdmission(t *testing.T) {
	e := &Engine{}
	if err := configureDecisionAudit(e, "", "", 0); err != nil || e.decisionAudit != nil {
		t.Fatal("not off by default", err)
	}
	if err := validateDecisionAuditOptions("", "", false, true, false, "", 0); err != nil {
		t.Fatal(err)
	}
	for _, b := range []broker.Broker{&fakeBroker{}, &decisionSandboxBroker{live: true}} {
		dir := filepath.Join(t.TempDir(), "audit")
		if err := configureDecisionAudit(&Engine{br: b}, dir, decisionTestCode, 1<<20); err == nil {
			t.Fatal("unknown/LIVE broker admitted")
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("created output for denied broker")
		}
	}
	for _, f := range []struct {
		sandbox, live, trade bool
		code                 string
		mib                  int
	}{{false, false, true, decisionTestCode, 1}, {true, true, true, decisionTestCode, 1}, {true, false, false, decisionTestCode, 1}, {true, false, true, "", 1}, {true, false, true, decisionTestCode, 0}} {
		if validateDecisionAuditOptions("audit", f.code, f.sandbox, f.live, f.trade, "tinkoff", f.mib) == nil {
			t.Fatal("unsafe CLI combination accepted")
		}
	}
}

func TestDecisionAuditFullCycleUsesEffectiveConfiguration(t *testing.T) {
	dir := t.TempDir()
	b := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, filepath.Join(dir, "engine.json"), b, nil)
	e.proactScaled["SBER"] = true // Runtime value absent from e.cfg.
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionTestCode, 2<<20); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), &behFakeSource{}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
	if b.buys+b.sells != 0 {
		t.Fatal("HOLD cycle submitted a mock order")
	}
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "audit/events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	records, err := readDecisionAudit(bytes.NewReader(raw), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	var witness *decisionEnvelope
	for _, r := range records {
		if r.Stage == "decision" {
			witness = r.Envelope
		}
	}
	if witness == nil {
		t.Fatalf("complete cycle not captured: %+v", records)
	}
	if string(witness.Input.Config["ProactiveScaled"]) != `{"SBER":true}` || e.cfg.ProactiveScaled != nil {
		t.Fatal("recorded startup config instead of effCfg")
	}
	if _, err = replayDecisionEnvelope(decisionTestEncode(t, witness, false), decisionTestCode); err != nil {
		t.Fatal(err)
	}
}

type decisionAuditMetadataFunc func(string) (broker.InstrumentMetadata, bool)

func (f decisionAuditMetadataFunc) CachedInstrumentMetadata(ticker string) (broker.InstrumentMetadata, bool) {
	return f(ticker)
}

func TestDecisionAuditPreservesCycleWithUnavailableInstrument(t *testing.T) {
	journal, path := testDecisionJournal(t)
	args := decisionTestArguments()
	args.Quotes = append(args.Quotes, mkQuote("EVRZ", 100, 0, 0, strategy.Buy))
	var rejected []decisionRejection
	args.Config.NoteReject = func(ticker, direction, reason string) {
		rejected = append(rejected, decisionRejection{ticker, direction, reason})
	}
	known := args.Instruments["SBER"]
	audit := &engineDecisionAudit{journal: journal, metadata: decisionAuditMetadataFunc(func(ticker string) (broker.InstrumentMetadata, bool) {
		if ticker == "EVRZ" {
			return broker.InstrumentMetadata{}, false
		}
		return broker.InstrumentMetadata{Lot: known.Lot, Tick: known.Tick, KnownAt: known.KnownAt, Source: known.Source}, true
	})}
	lotCalls := make(map[string]int)
	actions, cycle := audit.decide(args, func(ticker string) int {
		lotCalls[ticker]++
		if ticker == "EVRZ" {
			return 0
		}
		return known.Lot
	}, decisionDependencies{}, nil)
	if len(actions) != 1 || actions[0].Ticker != "SBER" || lotCalls["EVRZ"] != 1 || lotCalls["SBER"] != 1 {
		t.Fatalf("audit changed original decisions or lot reads: %+v %v", actions, lotCalls)
	}
	want := decisionRejection{"EVRZ", "лонг", "Размер биржевого лота не подтверждён"}
	if len(rejected) != 1 || rejected[0] != want {
		t.Fatalf("missing lot did not explain the rejection: %+v", rejected)
	}
	cycle.stage("after_rebalance", actions)
	cycle.stage("execution_candidates", actions)
	cycle.action(0, actions[0], "risk_entry_denied")
	cycle.end()
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := readDecisionAudit(bytes.NewReader(raw), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Stage != "decision" {
			continue
		}
		if metadata, ok := row.Envelope.Input.Instruments["EVRZ"]; !ok || metadata != (decisionInstrument{}) {
			t.Fatal("absence of broker metadata was not recorded")
		}
		replayed, err := replayDecisionEnvelope(decisionTestEncode(t, row.Envelope, false), decisionTestCode)
		if err != nil || len(replayed.Actions) != 1 || replayed.Actions[0].Ticker != "SBER" {
			t.Fatalf("the complete cycle could not be reproduced: %+v %v", replayed, err)
		}
		if len(replayed.Rejections) != 1 || replayed.Rejections[0] != want {
			t.Fatalf("missing lot rejection did not survive replay: %+v", replayed.Rejections)
		}
		return
	}
	t.Fatal("cycle lost its decision evidence when one lot was unavailable")
}

func TestDecisionAuditCorrelatesDurableIntentBeforeMockSubmission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &identityBroker{t: t, path: path}
	e := recoveryEngine(t, path, b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	j, file := testDecisionJournal(t)
	c := &decisionCycleAudit{journal: j, id: j.cycleID()}
	if err := j.write(decisionAuditRecord{Cycle: c.id, Stage: "capture_error", ActionIndex: -1}); err != nil {
		t.Fatal(err)
	}
	a := Action{Ticker: "A", IsBuy: false, Shares: 5, Price: 101}
	c.stage("execution_candidates", []Action{a})
	if err := c.place(context.Background(), e, 0, a); err != nil {
		t.Fatal(err)
	}
	c.end()
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	events := readSubmissionEvents(t, path)
	if len(events) != 2 || events[0].CycleID != c.id || events[0].DecisionActionID != c.id+"/execution/0" || events[1].ID != events[0].ID || events[1].BrokerOrderID != "exchange-"+events[0].ID {
		t.Fatalf("broken join: %+v", events)
	}
	if len(b.requests) != 1 || b.requests[0].RequestID != events[0].ID {
		t.Fatal("not the persisted broker request")
	}
	raw, _ := os.ReadFile(file)
	if _, err := readDecisionAudit(bytes.NewReader(raw), 2<<20); err != nil {
		t.Fatal(err)
	}
}
