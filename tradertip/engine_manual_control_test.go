package main

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
)

func TestManualControlExplicitReleaseAndStartupPrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	if err := e.SetManualContext(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyStartupExecutionMode(context.Background(), e, "auto", false); err != nil || !e.Manual() {
		t.Fatal("profile/default erased saved restriction", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("non-owner startup rewrote the checkpoint")
	}
	if err := applyStartupExecutionMode(context.Background(), e, "auto", true); err != nil || e.Manual() {
		t.Fatal("explicit existing --execute=auto could not release restriction", err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if r.Manual() {
		t.Fatal("accepted explicit auto mode was not retained")
	}
	r = recoveryEngine(t, path, &fakeBroker{}, nil)
	r.manual = true
	r.RestoreState()
	if !r.Manual() {
		t.Fatal("saved auto weakened a stricter startup manual mode")
	}
}

func TestManualControlGenericWriterCannotDropRestriction(t *testing.T) {
	for _, drop := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "engine.json")
		e := recoveryEngine(t, path, &fakeBroker{}, nil)
		if err := e.SetManualContext(context.Background(), true); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(path)
		state, err := LoadEngineState(path)
		if err != nil {
			t.Fatal(err)
		}
		if drop {
			state.ExecutionControl = nil
		} else {
			state.ExecutionControl.Manual = false
		}
		if SaveEngineState(path, *state) == nil {
			t.Fatal("generic financial writer erased manual restriction")
		}
		after, _ := os.ReadFile(path)
		if string(before) != string(after) {
			t.Fatal("rejected downgrade changed source bytes")
		}
	}
}

func TestManualControlRejectsUnknownOrIncompleteCheckpointSection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	if err := e.SetManualContext(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	for _, control := range []string{`null`, `{}`, `false`, `{"version":1}`, `{"version":1,"manualConfirmationRequired":null}`, `{"version":1,"manualConfirmationRequired":"false"}`, `{"version":2,"manualConfirmationRequired":false}`, `{"version":1,"manualConfirmationRequired":false,"extra":true}`} {
		var doc map[string]json.RawMessage
		if json.Unmarshal(raw, &doc) != nil {
			t.Fatal("fixture")
		}
		doc["executionControl"] = json.RawMessage(control)
		changed, _ := json.Marshal(doc)
		if _, err := decodeEngineCheckpoint(changed); err == nil {
			t.Fatal("ambiguous mode became automatic permission", control)
		}
	}
	if _, err := decodeEngineCheckpoint(raw); err != nil {
		t.Fatal("valid mode checkpoint rejected", err)
	}
}

func TestManualControlHTTPDoesNotAcknowledgeFailedPersistence(t *testing.T) {
	root := t.TempDir()
	blocker := filepath.Join(root, "not-a-directory")
	if err := os.WriteFile(blocker, []byte("synthetic marker"), 0600); err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, filepath.Join(blocker, "engine.json"), &fakeBroker{}, nil)
	w := httptest.NewRecorder()
	(&dashboard{eng: e}).handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/mode", strings.NewReader(`{"manual":false}`)))
	if w.Code != http.StatusServiceUnavailable || !e.Manual() {
		t.Fatal("failed mode persistence acknowledged or resumed automation", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), blocker) {
		t.Fatal("private filesystem details escaped HTTP")
	}
	if data, _ := os.ReadFile(blocker); string(data) != "synthetic marker" {
		t.Fatal("failed control altered existing marker")
	}
}

func TestManualControlCancellationBeforeAdmissionCannotChangeState(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.SetManualContext(ctx, true); !errors.Is(err, context.Canceled) || e.Manual() {
		t.Fatal("cancelled control changed mode", err)
	}
	if err := e.SetManualContext(nil, true); err == nil || e.Manual() {
		t.Fatal("nil-context control changed mode")
	}
	if _, err := os.Stat(e.statePath); !os.IsNotExist(err) {
		t.Fatal("rejected mode created state", err)
	}
}

func TestManualControlConcurrentCheckpointsRetainLastAcceptedRestriction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%3 == 0 {
				e.saveState()
				return
			}
			if err := e.SetManualContext(context.Background(), i%2 == 0); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if err := e.SetManualContext(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if !r.Manual() || r.requiresReconciliation() {
		t.Fatal("valid concurrent control/checkpoints lost restriction or corrupted accounting")
	}
}

func TestManualControlPreservesBoundedAutomaticReductionsAndExplicitOrders(t *testing.T) {
	for _, kind := range []string{"urgent reduction", "discretionary reduction", "explicit order"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path}
			e := recoveryEngine(t, path, b, nil)
			a := Action{Ticker: "A", Shares: 5, Price: 100, EODExit: kind == "urgent reduction"}
			if kind != "explicit order" {
				b.snapshot.Positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
				b.positions = append([]broker.Position(nil), b.snapshot.Positions...)
				e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
			} else {
				a = freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
			}
			if err := e.SetManualContext(context.Background(), true); err != nil {
				t.Fatal(err)
			}
			var err error
			if kind == "explicit order" {
				err = e.place(context.Background(), a, nil)
			} else {
				err = e.placeAutomatic(context.Background(), a)
			}
			want := 1
			if kind == "discretionary reduction" {
				want = 0
			}
			if b.effects != want || (err != nil) != (want == 0) {
				t.Fatalf("manual gate classification changed %s: effects=%d err=%v", kind, b.effects, err)
			}
		})
	}
}

func TestManualControlBothMainStartupBranchesApplyOnlyOriginalCLI(t *testing.T) {
	raw, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", raw, 0)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		name, ok := call.Fun.(*ast.Ident)
		if !ok || name.Name != "applyStartupExecutionMode" {
			return true
		}
		calls++
		if len(call.Args) != 4 {
			t.Fatal("startup mode binding is incomplete")
		}
		selector, ok := call.Args[3].(*ast.IndexExpr)
		if !ok {
			t.Fatal("startup mode not bound to original CLI")
		}
		owner, ok := selector.X.(*ast.Ident)
		if !ok || owner.Name != "ownerStartupFlags" {
			t.Fatal("profile flags could forge owner execution consent")
		}
		key, ok := selector.Index.(*ast.BasicLit)
		if !ok || key.Value != `"execute"` {
			t.Fatal("wrong owner mode selector")
		}
		return true
	})
	if calls != 2 {
		t.Fatal("both production startup branches must bind manual mode", calls)
	}
}

func TestManualControlExportNativeFixture(t *testing.T) {
	source := t.TempDir()
	path := filepath.Join(source, "engine_state.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	if err := e.SetManualContext(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	state, err := decodeEngineCheckpoint(raw)
	if err != nil || state.ExecutionControl == nil || !state.ExecutionControl.Manual {
		t.Fatal("native fixture is not manual", err)
	}
	if export := os.Getenv("TRADERTIP_MANUAL_CONTROL_EXPORT"); export != "" {
		if err := os.Mkdir(export, 0700); err != nil {
			t.Fatal(err)
		}
		migrationWriteFiles(t, filepath.Join(export, "account"), migrationFiles(t, source))
	}
}

func TestManualControlInvalidStartupModeIsRejected(t *testing.T) {
	for _, mode := range []string{"auto", "manual", "", "AUTO", "future"} {
		want := mode == "auto" || mode == "manual"
		if (validateStartupExecutionMode(mode) == nil) != want {
			t.Fatal("invalid startup execution mode accepted", mode)
		}
	}
}
