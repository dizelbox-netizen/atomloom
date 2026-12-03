package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestOptimizerBudgetBrowser(t *testing.T) {
	node, driver, output := os.Getenv("TRADERTIP_BUDGET_NODE"), os.Getenv("TRADERTIP_BUDGET_DRIVER"), os.Getenv("TRADERTIP_BUDGET_OUTPUT")
	if node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated budget browser driver required")
	}
	absolute, err := filepath.Abs(driver)
	if err != nil {
		t.Fatal(err)
	}
	driver = absolute
	d, _ := tuneTestDashboard(t)
	cfg := defaultOptCfg()
	cfg.Folds = 1
	cfg.TopK = 1
	cfg.MaxRuns = 6
	cfg.Stratify = false
	cfg.RandomSeed = "9223372036854775807"
	job, parent, err := d.claimOptimizerJob(1, 1, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, b, err := newOptimizerResearchContext(parent, cfg, 1, optimizerBudgetScope{root: d.tuneDataDir, runID: job.snapshot().RunID})
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	var calls atomic.Int64
	run := optimizerCountingRunner(&calls)
	for _, stage := range []string{"base", "search", "validation"} {
		optimizerBudgetRunner(ctx, stage, run)(nil, nil, gridParamsOf(gridCombo{}))
	}
	job.mu.Lock()
	job.control = b
	job.mu.Unlock()
	if err := job.publishTerminal(ctx, d.tuneDataDir); err != nil {
		t.Fatal(err)
	}
	handler := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "read only", 405)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	commandCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(commandCtx, node, driver, server.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	raw, err := cmd.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatal("read-only browser triggered an evaluation")
	}
}
