package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestOptimizerStorageStrictPatchRetainsConfig(t *testing.T) {
	for _, body := range []string{`{"max_total_runs":"1"}`, `{"max_total_runs":0}`, `{"max_total_runs":-1}`, `{"max_total_runs":2147483648}`, `{"folds":0}`, `{"chunk_size":9}`, `{"engine":"other"}`, `{"search_objective":"other"}`, `{"max_total_runs":1,"MAX_TOTAL_RUNS":2}`, `{"fit":null}`, `{"MaxRuns":1}`, `{} {}`, `null`, `{"min_test_frac":2}`} {
		t.Run(body, func(t *testing.T) {
			root := t.TempDir()
			path := optimizerStorageFile(t, root, "optimizer.json", `{"max_total_runs":17}`)
			before, _ := os.ReadFile(path)
			w := optimizerConfigRequest(t, &dashboard{tuneDataDir: root}, http.MethodPost, body)
			after, _ := os.ReadFile(path)
			if w.Code != 400 || !bytes.Equal(before, after) {
				t.Fatalf("invalid partial write: %d %s", w.Code, after)
			}
		})
	}
}

func TestOptimizerSearchObjectiveKeepsOlderRunConfiguration(t *testing.T) {
	root := t.TempDir()
	optimizerStorageFile(t, root, "optimizer.json", `{"max_total_runs":17}`)
	newRun, err := readOptCfg(root)
	if err != nil || newRun.SearchObjective != optSearchNetCapital || newRun.TPESampler != optBudgetedTPE || newRun.ValidationShortlist != optDistinctTradePaths {
		t.Fatal("new optimizer run did not default to budgeted net capital search", newRun.SearchObjective, newRun.TPESampler, err)
	}
	var stored optimizerRunStart
	if err := json.Unmarshal([]byte(`{"configuration":{"max_total_runs":17}}`), &stored); err != nil ||
		stored.Configuration.SearchObjective != "" || stored.Configuration.TPESampler != "" || stored.Configuration.ValidationShortlist != "" {
		t.Fatal("stored older run would change its search on retry", err)
	}
}

func TestOptimizerStorageInvalidReportShapeAndWindowOverflow(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `{"running":"true"}`, `{"running":false,"Running":true}`} {
		root := t.TempDir()
		optimizerStorageFile(t, root, "opt-live-report.json", raw)
		if _, err := readOptReport(root); err == nil {
			t.Fatal("invalid report accepted", raw)
		}
	}
	cfg := defaultOptCfg()
	cfg.OptDays = int(^uint(0) >> 1)
	if validateOptCfg(cfg) == nil {
		t.Fatal("window overflow accepted")
	}
}
func TestOptimizerStorageConcurrentPartialUpdates(t *testing.T) {
	root := t.TempDir()
	optimizerStorageFile(t, root, "optimizer.json", `{"max_total_runs":17}`)
	d := &dashboard{tuneDataDir: root}
	var wg sync.WaitGroup
	for _, body := range []string{`{"engine":"ga"}`, `{"max_total_runs":23}`} {
		wg.Add(1)
		go func(body string) {
			defer wg.Done()
			w := optimizerConfigRequest(t, d, http.MethodPost, body)
			if w.Code != 200 {
				t.Errorf("partial update: %d %s", w.Code, w.Body.String())
			}
		}(body)
	}
	wg.Wait()
	cfg, err := readOptCfg(root)
	if err != nil || cfg.Engine != "ga" || cfg.MaxRuns != 23 {
		t.Fatal("concurrent update lost", cfg, err)
	}
}
func TestOptimizerStorageAtomicFilesAndErrors(t *testing.T) {
	root := t.TempDir()
	cfg := defaultOptCfg()
	cfg.MaxRuns = 17
	if err := saveOptCfg(cfg, root); err != nil {
		t.Fatal(err)
	}
	got, err := readOptCfg(root)
	if err != nil || got.MaxRuns != 17 || got.Fit.NMin != cfg.Fit.NMin {
		t.Fatal("existing values changed", got, err)
	}
	if err := optSaveReport(optState{Phase: "готово", Best: &optRes{Valid: false, Reason: "no edge", PF: math.Inf(1)}}, root); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(optReportPath(root))
	err = optSaveReport(optState{Best: &optRes{Fitness: math.NaN()}}, root)
	after, _ := os.ReadFile(optReportPath(root))
	if err == nil || !bytes.Equal(before, after) {
		t.Fatal("failed serialization destroyed report", err)
	}
	badRoot := filepath.Join(root, "blocked")
	if err := os.WriteFile(badRoot, []byte("obstruction"), 0600); err != nil {
		t.Fatal(err)
	}
	if saveOptCfg(cfg, badRoot) == nil || optSaveReport(optState{}, badRoot) == nil || optRegistryAppend(map[string]any{"key": "not_written"}, badRoot) == nil {
		t.Fatal("persistence error swallowed")
	}
	for _, path := range []string{optCfgPath(root), optReportPath(root)} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("artifact not private", path, err)
		}
	}
}
func TestOptimizerStorageRegistryScopedDurableConcurrent(t *testing.T) {
	root := optimizerStorageCWD(t)
	selected := filepath.Join(root, "research-store")
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := optRegistryAppend(map[string]any{"key": fmt.Sprint(i), "valid": i%2 == 0}, selected); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	seen := optRegistrySeen(selected)
	if len(seen) != 40 {
		t.Fatal("diagnostic records lost", len(seen))
	}
	if _, err := os.Stat(filepath.Join(root, "data")); !os.IsNotExist(err) {
		t.Fatal("registry escaped selected directory", err)
	}
	raw, err := os.ReadFile(optRegistryPath(selected))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		if !json.Valid(line) {
			t.Fatal("partial registry record")
		}
	}
}
func TestOptimizerStorageCompleteLargeReportNotTruncated(t *testing.T) {
	root := t.TempDir()
	text := strings.Repeat("diagnostic ", 110000)
	if err := optSaveReport(optState{Phase: "готово", MiningText: text}, root); err != nil {
		t.Fatal(err)
	}
	state, err := readOptReport(root)
	if err != nil || state.MiningText != text {
		t.Fatal("valid report truncated", err)
	}
}
func TestOptimizerStorageUnavailableDirectoryAndMethods(t *testing.T) {
	d := &dashboard{}
	w := optimizerConfigRequest(t, d, http.MethodGet, "")
	if w.Code != 503 {
		t.Fatal("empty --data fell back to CWD", w.Code)
	}
	w = optimizerConfigRequest(t, d, http.MethodDelete, "")
	if w.Code != 405 {
		t.Fatal("unsupported method acknowledged", w.Code)
	}
	w = httptest.NewRecorder()
	d.apiTuneOptStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/tune/opt/state", nil))
	if w.Code != 503 {
		t.Fatal("missing report directory hidden", w.Code)
	}
}
func TestOptimizerStoragePersistedRunningRequiresReview(t *testing.T) {
	root := t.TempDir()
	optimizerStorageFile(t, root, "opt-live-report.json", `{"running":true,"phase":"loading","best":{"valid":true}}`)
	if _, err := readOptReport(root); err == nil {
		t.Fatal("file was interpreted as attached running job")
	}
	d := &dashboard{tuneDataDir: root}
	w := httptest.NewRecorder()
	d.apiTuneOptStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/tune/opt/state", nil))
	if w.Code != 503 {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestOptimizerStorageActiveOrFailedJobCannotImportOldCandidate(t *testing.T) {
	for _, state := range []optState{{Running: true, Phase: "загрузка данных"}, {Phase: "ошибка", Error: "new experiment failed"}, {Cancelled: true}, {}} {
		t.Run(fmt.Sprintf("%v%v%v", state.Running, state.Error, state.Cancelled), func(t *testing.T) {
			root := optimizerStorageCWD(t)
			optimizerStorageFile(t, filepath.Join(root, "data"), "opt-live-report.json", `{"best":{"valid":true,"desc":"FOREIGN"}}`)
			d, tp := tuneTestDashboard(t)
			d.optJob = &optJob{st: state}
			optimizerStorageFile(t, d.tuneDataDir, "opt-live-report.json", `{"best":{"valid":true,"desc":"SELECTED"}}`)
			before := tp.SnapshotTable()
			_, err := d.applyOpt("")
			files, _ := filepath.Glob(filepath.Join(d.tuneDataDir, "tune", "policy-proposals", "*.json"))
			if state.Running || state.Error != "" || state.Cancelled {
				if err == nil || len(files) > 0 {
					t.Fatal("old candidate masked an active/failed experiment", err, files)
				}
				return
			}
			if err != nil || len(files) != 1 {
				t.Fatal("scoped proposal not saved", err, files)
			}
			raw, _ := os.ReadFile(files[0])
			var proposal struct {
				ReleaseAllowed bool
				Payload        optState
			}
			if json.Unmarshal(raw, &proposal) != nil || proposal.ReleaseAllowed || proposal.Payload.Best == nil || proposal.Payload.Best.Desc != "SELECTED" || tp.SnapshotTable().Version != before.Version {
				t.Fatal("proposal crossed scopes or applied", string(raw))
			}
		})
	}
}
func TestOptimizerStorageCLIUsesSelectedLegacyConfig(t *testing.T) {
	root := optimizerStorageCWD(t)
	optimizerStorageFile(t, filepath.Join(root, "data"), "optimizer.json", `{`)
	selected := filepath.Join(root, "selected")
	optimizerStorageFile(t, selected, "optimizer.json", `{"mode":"legacy","max_total_runs":17}`)
	if err := runTuneOptCLI(1, 1, nil, selected, "", optimizerMarketInputs{}); err != nil {
		t.Fatal("CLI read unrelated CWD config", err)
	}
	optimizerStorageFile(t, selected, "optimizer.json", `{`)
	if err := runTuneOptCLI(1, 1, nil, selected, "", optimizerMarketInputs{}); err == nil {
		t.Fatal("CLI hid invalid selected config")
	}
}
