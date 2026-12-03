package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
)

func TestFailureSafetyUnknownRequestAndAttemptLimitSurviveRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path, uncertainAfterPost: true}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxEntryAttemptsDay = 1
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
	err := e.placeAutomatic(context.Background(), a)
	var unknown *broker.UncertainExecutionError
	if !errors.As(err, &unknown) || b.effects != 1 || e.entryAttempts != 1 {
		t.Fatal("invalid first unknown effect", err, b.effects, e.entryAttempts)
	}
	pending, readErr := readPendingSubmissions(path + ".submissions.jsonl")
	if readErr != nil || len(pending) != 1 || pending[0].ID != unknown.RequestID {
		t.Fatal("original unknown intent absent", readErr)
	}
	restored := recoveryEngine(t, path, b, nil)
	restored.cfg.MaxEntryAttemptsDay = 1
	restored.RestoreState()
	if !restored.uncertainTickers["A"] || restored.entryAttempts != 1 || restored.FailureDiagnosticsDropped() != 0 {
		t.Fatal("restart changed authority or invented transient diagnostics")
	}
	if err := restored.placeAutomatic(context.Background(), a); err == nil || b.effects != 1 || restored.entryAttempts != 1 {
		t.Fatal("restart retried unknown submission", err, b.effects)
	}
	after, readErr := readPendingSubmissions(path + ".submissions.jsonl")
	if readErr != nil || len(after) != 1 || after[0].ID != unknown.RequestID {
		t.Fatal("retry replaced original unknown request", readErr)
	}
}

func TestFailureSafetyLateRiskVetoRemainsHaltedAfterRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxEntryAttemptsDay = 1
	b.beforePost = func() {
		e.rk.SetState(risk.State{Day: time.Now(), Halted: true, HaltReason: "synthetic late risk halt"})
		e.saveState()
	}
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
	err := e.placeAutomatic(context.Background(), a)
	var unsent *broker.UnsentSubmissionError
	if !errors.As(err, &unsent) || b.effects != 0 || b.entered != 1 || e.entryAttempts != 1 {
		t.Fatal("late guard control failed", err, b.effects, b.entered)
	}
	if rows := e.Rejections(); len(rows) != 1 || rows[0].Code != "adapter_guard_refused" {
		t.Fatal("late local refusal misclassified", rows)
	}
	restored := recoveryEngine(t, path, b, nil)
	restored.cfg.MaxEntryAttemptsDay = 1
	restored.RestoreState()
	if !restored.rk.State().Halted || restored.entryAttempts != 1 {
		t.Fatal("restore cleared halt or attempts", restored.rk.State(), restored.entryAttempts)
	}
	if err := restored.placeAutomatic(context.Background(), a); err == nil || b.effects != 0 || b.entered != 1 {
		t.Fatal("restored risk halt allowed new effect", err, b.effects, b.entered)
	}
}

func TestFailureSafetyBusyDiagnosticsCannotDelayManualRevocation(t *testing.T) {
	e, a := lateFailureFixture(t)
	e.rejMu.Lock()
	returned := make(chan error, 1)
	go func() { returned <- e.placeAutomatic(context.Background(), a) }()
	timely := false
	select {
	case err := <-returned:
		timely = err != nil
	case <-time.After(time.Second):
	}
	// Release for cleanup even on a failing implementation.
	e.rejMu.Unlock()
	if !timely {
		select {
		case <-returned:
		case <-time.After(time.Second):
		}
		t.Fatal("late veto waited for transient diagnostics")
	}
	if e.FailureDiagnosticsDropped() != 1 {
		t.Fatal("dropped late veto not counted")
	}
	if err := e.SetManualContext(context.Background(), true); err != nil || !e.Manual() {
		t.Fatal("observer changed owner revocation", err)
	}
}

func TestFailureSafetyDroppedCounterConcurrentAndSaturating(t *testing.T) {
	e, _ := lateFailureFixture(t)
	e.rejMu.Lock()
	var group sync.WaitGroup
	for i := 0; i < 4; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for n := 0; n < 25; n++ {
				e.observeExecutionFailure(context.Background(), Action{Ticker: "A"}, "placement", context.Canceled)
			}
		}()
	}
	group.Wait()
	e.rejMu.Unlock()
	if e.FailureDiagnosticsDropped() != 100 || len(e.Rejections()) != 0 {
		t.Fatal("concurrent diagnostic loss unaccounted", e.FailureDiagnosticsDropped())
	}
	e.executionFailureDrops.Store(^uint64(0) - 1)
	e.noteExecutionDiagnosticDrop()
	e.noteExecutionDiagnosticDrop()
	if e.FailureDiagnosticsDropped() != ^uint64(0) {
		t.Fatal("counter wrapped and concealed diagnostic loss")
	}
	w := httptest.NewRecorder()
	(&dashboard{eng: e}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	if !strings.Contains(w.Body.String(), `"failureDiagnosticsDropped":18446744073709551615`) {
		t.Fatal("API silently rounded Go counter", w.Body.String())
	}
}

func TestFailureDiagnosticsActualReadOnlyBrowser(t *testing.T) {
	driver, output := os.Getenv("TRADERTIP_FAILURE_BROWSER"), os.Getenv("TRADERTIP_FAILURE_OUTPUT")
	if driver == "" || output == "" {
		t.Skip("explicit isolated read-only browser runner required")
	}
	e, a := lateFailureFixture(t)
	_, _, cancelled, _ := cancelledFailureCommand(t, e, "placement")
	e.rejMu.Lock()
	err := cancelled()
	e.rejMu.Unlock()
	if !errors.Is(err, context.Canceled) || e.FailureDiagnosticsDropped() != 1 {
		t.Fatal("synthetic diagnostic gap absent", err)
	}
	cycle := "11111111-1111-4111-8111-111111111111/1"
	ctx := context.WithValue(context.Background(), decisionCorrelationKey{}, decisionCorrelation{CycleID: cycle, ActionID: cycle + "/execution/0"})
	if err := e.placeAutomatic(ctx, a); err == nil {
		t.Fatal("synthetic veto absent")
	}
	f := newPositionFlowFixture(t)
	f.d.eng = e
	f.d.br = e.br
	f.d.jn = e.jn
	handler := f.d.handler()
	var mutations int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			mutations++
			http.Error(w, "read-only synthetic fixture", 405)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	command := exec.Command("/opt/homebrew/bin/node", driver, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := command.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("read-only browser failed", err)
	}
	if mutations != 0 || len(e.Orders()) != 0 || e.FailureDiagnosticsDropped() != 1 {
		t.Fatal("browser changed execution")
	}
	encoded, _ := json.Marshal(e.Rejections())
	if strings.Contains(string(encoded), "synthetic no-buy interval") {
		t.Fatal("raw source detail leaked")
	}
}
