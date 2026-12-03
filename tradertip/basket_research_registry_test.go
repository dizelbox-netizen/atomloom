package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

func basketRegistrySource(t *testing.T) ([]byte, []byte, string) {
	t.Helper()
	files := map[string][]byte{"main.go": []byte("package main\nfunc main(){}\n"), "go.mod": []byte("module engineering\ngo 1.21\n"), "go.sum": nil}
	hashes := map[string]string{}
	var names []string
	for n, raw := range files {
		names = append(names, n)
		hashes[n] = researchstore.Hash(raw)
	}
	sort.Strings(names)
	manifest, e := json.Marshal(hashes)
	if e != nil {
		t.Fatal(e)
	}
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, n := range names {
		if e = tw.WriteHeader(&tar.Header{Name: n, Mode: 0600, Size: int64(len(files[n]))}); e != nil {
			t.Fatal(e)
		}
		if _, e = tw.Write(files[n]); e != nil {
			t.Fatal(e)
		}
	}
	if e = tw.Close(); e != nil {
		t.Fatal(e)
	}
	if e = gz.Close(); e != nil {
		t.Fatal(e)
	}
	return manifest, b.Bytes(), researchstore.Hash(manifest)
}
func basketRegistryStore(t *testing.T) (*researchstore.Store, string) {
	t.Helper()
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	m, a, id := basketRegistrySource(t)
	store, e := researchstore.Open(root, m, a, id)
	if e != nil {
		t.Fatal(e)
	}
	return store, root
}

type basketRegistryControl struct {
	basketRequestControl
	before func()
}

func (c basketRegistryControl) Signal(p []float64) (strategy.Signal, string) {
	if c.before != nil {
		c.before()
	}
	return c.basketRequestControl.Signal(p)
}

func TestBasketRegistryStartedAndCapturedBeforeStrategy(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	store, _ := basketRegistryStore(t)
	calls := 0
	before := func() {
		ids, e := store.List(10)
		if e != nil || len(ids) != 1 {
			t.Fatal("strategy ran without STARTED")
		}
		state, e := store.Inspect(ids[0])
		if e != nil || state.State != "INTERRUPTED_OR_RUNNING" || state.Inputs == nil || state.Terminal != nil {
			t.Fatalf("strategy before capture: %+v %v", state, e)
		}
	}
	r := runBasketRecordedExperiment(store, raw, basketRegistryControl{basketRequestControl{&calls}, before}, stocks, p)
	if calls == 0 || r.Full.InputError != "" || r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State != "TESTED" || r.Full.Research.AttemptID != r.Attempt.ID {
		t.Fatalf("recorded run failed: %+v", r.Attempt)
	}
	state, e := store.Inspect(r.Attempt.ID)
	if e != nil || state.State != "TESTED" || state.Start.CodeID != r.Attempt.CodeID {
		t.Fatal(state, e)
	}
	observed, e := store.Object(state.Inputs.Objects["observations"])
	if e != nil || !bytes.Contains(observed, []byte(`"Ticker":"A"`)) {
		t.Fatal("input snapshot missing")
	}
	output, e := store.Object(state.Terminal.ResultHash)
	if e != nil {
		t.Fatal(e)
	}
	var saved backtest.BasketResult
	if e = json.Unmarshal(output, &saved); e != nil || saved.Full.Capital != r.Full.Capital || saved.Cash != r.Cash {
		t.Fatal("result differs from saved simulation", e)
	}
}
func TestBasketRegistryRejectsWithoutStoreBeforeStrategy(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	calls := 0
	r := runBasketRecordedExperiment(nil, raw, basketRequestControl{&calls}, stocks, p)
	if calls != 0 || r.Full.InputError == "" || r.Attempt == nil || r.Attempt.Recorded || r.Dates != 0 {
		t.Fatal("unrecorded research ran")
	}
}
func TestBasketRegistryRejectedAndNonfiniteInputsRemainRecorded(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	store, _ := basketRegistryStore(t)
	calls := 0
	rejected := runBasketRecordedExperiment(store, []byte(`{}`), basketRequestControl{&calls}, stocks, p)
	if rejected.Attempt == nil || !rejected.Attempt.Recorded || rejected.Attempt.State != "REJECTED" || calls != 0 {
		t.Fatal("rejected hypothesis disappeared")
	}
	p.Initial = math.NaN()
	invalid := runBasketRecordedExperiment(store, raw, basketRequestControl{&calls}, stocks, p)
	if invalid.Attempt == nil || !invalid.Attempt.Recorded || invalid.Attempt.State != "FAILED" || calls != 0 {
		t.Fatal("capture failure disappeared")
	}
	for _, r := range []*backtest.BasketResult{rejected, invalid} {
		state, e := store.Inspect(r.Attempt.ID)
		if e != nil || state.Terminal == nil {
			t.Fatal("failure lacks durable terminal", e)
		}
	}
}
func TestBasketRegistryStrategyExceptionBecomesFailure(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	store, _ := basketRegistryStore(t)
	r := runBasketRecordedExperiment(store, raw, basketRegistryControl{before: func() { panic("engineering only") }}, stocks, p)
	if r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State != "FAILED" || r.Full.InputError == "" {
		t.Fatal("strategy exception admitted")
	}
	state, e := store.Inspect(r.Attempt.ID)
	if e != nil || state.State != "FAILED" {
		t.Fatal(state, e)
	}
}
func TestBasketRegistryTerminalFailureCannotWinSelection(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	store, root := basketRegistryStore(t)
	changed := false
	before := func() {
		if changed {
			return
		}
		changed = true
		ids, e := store.List(10)
		if e != nil || len(ids) != 1 {
			t.Fatal(e)
		}
		if e = os.Mkdir(filepath.Join(root, "attempts", ids[0], "finished.json"), 0700); e != nil {
			t.Fatal(e)
		}
	}
	r := runBasketRecordedExperiment(store, raw, basketRegistryControl{before: before}, stocks, p)
	if r.Full.InputError == "" || r.Attempt == nil || r.Attempt.Recorded || basketResearchReportUsable(r.Full) {
		t.Fatal("unpersisted result became eligible")
	}
}
func TestBasketRegistrySessionFreezesSourceAndForbidsReload(t *testing.T) {
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	m, a, id := basketRegistrySource(t)
	for name, raw := range map[string][]byte{"source.json": m, "source.tar.gz": a} {
		if e = os.WriteFile(filepath.Join(root, name), raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	req := basketSessionRequest{Schema: "basket-research-session-v1", Mode: "BACKTEST", Store: "registry", SourceManifest: "source.json", SourceArchive: "source.tar.gz", CodeID: id}
	raw, _ := json.Marshal(req)
	name := filepath.Join(root, "session.json")
	if e = os.WriteFile(name, raw, 0600); e != nil {
		t.Fatal(e)
	}
	var settings basketSessionSettings
	if e = settings.Set(name); e != nil || settings.Snapshot() == nil {
		t.Fatal(e)
	}
	captured := settings.Snapshot()
	if e = os.WriteFile(filepath.Join(root, "source.tar.gz"), []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = settings.Set(name); e != nil || settings.Snapshot() != captured {
		t.Fatal("captured source reloaded")
	}
	req.Mode = "LIVE"
	raw, _ = json.Marshal(req)
	if e = os.WriteFile(name, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if e = settings.Set(name); e == nil {
		t.Fatal("LIVE session accepted")
	}
}
func TestBasketRegistrySoleApplicationBoundary(t *testing.T) {
	files, e := filepath.Glob("*.go")
	if e != nil {
		t.Fatal(e)
	}
	recorded, declared := 0, 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, ".") {
			continue
		}
		file, e := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if e != nil {
			t.Fatal(e)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			id, ok := call.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			if id.Name == "runBasketDeclaredExperiment" {
				declared++
				if name != "basket_research_registry.go" {
					t.Errorf("unrecorded application path: %s", name)
				}
			}
			if id.Name == "runBasketRecordedExperiment" {
				recorded++
				if name != "basket_research.go" {
					t.Errorf("registry bypass: %s", name)
				}
			}
			return true
		})
	}
	if recorded != 1 || declared != 1 {
		t.Fatalf("checked boundary calls: recorded=%d declared=%d", recorded, declared)
	}
}

func TestBasketRegistryExecutesCapturedInputsWithoutCallerAliasing(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	store, _ := basketRegistryStore(t)
	expected := runBasketDeclaredExperiment(raw, basketRequestControl{}, stocks, p)
	changed := false
	callback := func() {
		if !changed {
			changed = true
			stocks[0].Candles[2].Open = 50
			stocks[0].Candles[2].High = 50
			stocks[0].Candles[2].Low = 50
			stocks[0].Candles[2].Close = 50
		}
	}
	r := runBasketRecordedExperiment(store, raw, basketRegistryControl{before: callback}, stocks, p)
	if !changed || r.Full.InputError != "" || r.Attempt == nil || !r.Attempt.Recorded || r.Full.Capital != expected.Full.Capital || r.Cash != expected.Cash {
		t.Fatalf("caller changed the captured experiment: %+v", r.Attempt)
	}
}

func TestBasketRegistryCacheSnapshotRequiresMatchingDeclaredMetadata(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	store, _ := basketRegistryStore(t)
	ind := strategy.NewSet(strategy.SetConfig{})
	p.Signals = backtest.PrecomputeSignals(ind, stocks, p)
	rejected := runBasketRecordedExperiment(store, raw, ind, stocks, p)
	if rejected.Full.InputError == "" || rejected.Attempt == nil || rejected.Attempt.State != "REJECTED" {
		t.Fatal("unprepared cache was silently rebound")
	}
	p.Signals = nil
	prepared, _, e := prepareBasketExperiment(raw, ind, stocks, p)
	if e != nil {
		t.Fatal(e)
	}
	p.Signals = precomputeDeclaredBasketSignals(store, raw, ind, prepared, p)
	r := runBasketRecordedExperiment(store, raw, ind, prepared, p)
	if r.Full.InputError != "" || r.Attempt == nil || r.Attempt.State != "TESTED" || r.Full.Research.SignalID == "" {
		t.Fatalf("matching cached lineage not recorded: %s", r.Full.InputError)
	}
}

func TestBasketRegistryEngineeringEvidence(t *testing.T) {
	root := os.Getenv("GR1_EVIDENCE_ROOT")
	if root == "" {
		t.Skip("explicit isolated engineering artifact only")
	}
	manifest, e := researchstore.ReadFile(filepath.Join(root, "go-source.json"), 4<<20)
	if e != nil {
		t.Fatal(e)
	}
	archive, e := researchstore.ReadFile(filepath.Join(root, "go-source.tar.gz"), 32<<20)
	if e != nil {
		t.Fatal(e)
	}
	store, e := researchstore.Open(filepath.Join(root, "registry"), manifest, archive, researchstore.Hash(manifest))
	if e != nil {
		t.Fatal(e)
	}
	raw, stocks, p := basketRequestFixture(t)
	calls := 0
	var results []*backtest.BasketResult
	for i := 0; i < 2; i++ {
		results = append(results, runBasketRecordedExperiment(store, raw, basketRequestControl{&calls}, stocks, p))
	}
	rejectedCalls := 0
	results = append(results, runBasketRecordedExperiment(store, []byte(`{}`), basketRequestControl{&rejectedCalls}, stocks, p))
	results = append(results, runBasketRecordedExperiment(store, raw, basketRegistryControl{before: func() { panic("engineering") }}, stocks, p))
	pending, e := store.Begin("BASKET")
	if e != nil {
		t.Fatal(e)
	}
	parts, e := basketAttemptParts(raw, basketRequestControl{}, stocks, p)
	if e != nil {
		t.Fatal(e)
	}
	if e = pending.Capture(parts); e != nil {
		t.Fatal(e)
	}
	inspections := map[string]researchstore.Inspection{}
	ids, e := store.List(10)
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range ids {
		inspection, e := store.Inspect(id)
		if e != nil {
			t.Fatal(e)
		}
		inspections[id] = inspection
	}
	if len(ids) != 5 || rejectedCalls != 0 {
		t.Fatal("unexpected engineering history")
	}
	encoded, e := json.Marshal(map[string]interface{}{"schema": "gr1-engineering-controls-v1", "synthetic": true, "financial_results": nil, "declared_go_code_id": store.CodeID(), "completed_results": results, "inspections": inspections, "pending_id": pending.ID(), "strategy_calls": calls, "rejected_strategy_calls": rejectedCalls, "live_authorized": false})
	if e != nil {
		t.Fatal(e)
	}
	t.Log("GR1_EVIDENCE=" + string(encoded))
}
