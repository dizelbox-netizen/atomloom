package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type controlAuditBlockedWriter struct {
	bytes.Buffer
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (f *controlAuditBlockedWriter) Write(p []byte) (int, error) {
	f.once.Do(func() { close(f.started); <-f.release })
	return f.Buffer.Write(p)
}
func (*controlAuditBlockedWriter) Close() error { return nil }

func TestControlAuditBlockedWriterCannotDelayManualRevocation(t *testing.T) {
	f := &controlAuditBlockedWriter{started: make(chan struct{}), release: make(chan struct{})}
	j := &decisionAuditJournal{file: f, session: uuid.NewString(), codeID: decisionTestCode, limit: 1 << 20}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	if err := e.SetManualContext(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	e.decisionAudit = &engineDecisionAudit{journal: j}
	autoDone, manualDone := make(chan error, 1), make(chan error, 1)
	go func() { autoDone <- e.SetManualContext(context.Background(), false) }()
	select {
	case <-f.started:
	case <-time.After(2 * time.Second):
		close(f.release)
		t.Fatal("automatic control did not reach audit writer")
	}
	go func() { manualDone <- e.SetManualContext(context.Background(), true) }()
	deadline := time.Now().Add(time.Second)
	durableManual := false
	for time.Now().Before(deadline) {
		if e.Manual() {
			raw, err := os.ReadFile(path)
			if err == nil {
				state, err := decodeEngineCheckpoint(raw)
				durableManual = err == nil && state.ExecutionControl != nil && state.ExecutionControl.Manual
			}
		}
		if durableManual {
			break
		}
		time.Sleep(time.Millisecond)
	}
	close(f.release)
	for _, done := range []chan error{autoDone, manualDone} {
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("control did not finish after own writer resumed")
		}
	}
	if !durableManual {
		t.Fatal("a blocked optional audit writer delayed manual revocation and its checkpoint")
	}
}

func TestControlAuditCancelledAttemptDoesNotWaitForEngineStateLock(t *testing.T) {
	j, path := testDecisionJournal(t)
	e := &Engine{decisionAudit: &engineDecisionAudit{journal: j}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan error, 1)
	e.mu.Lock()
	go func() { done <- e.SetManualContext(ctx, true) }()
	completed := false
	select {
	case err := <-done:
		completed = err != nil
	case <-time.After(time.Second):
	}
	e.mu.Unlock()
	if !completed {
		<-done
		t.Fatal("a cancelled observer waited for engine state ownership")
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	records, err := readDecisionAudit(bytes.NewReader(raw), 2<<20)
	if err != nil || len(records) != 3 || records[1].ExecutionControl.Observed != "unavailable" || records[1].ExecutionControl.Outcome != "cancelled" {
		t.Fatal("unavailable state was invented for a cancelled control", err)
	}
}
