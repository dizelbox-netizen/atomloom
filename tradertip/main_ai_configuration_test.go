package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestAIConfigurationStartupIsOwnedAndReadOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"model":{"decision_threshold":0.72}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s := newStartupAIConfiguration(p)
	if err := s.Preflight(true); err != nil {
		t.Fatal(err)
	}
	before := s.Evidence()
	if err := os.WriteFile(p, []byte(`{"model":{"decision_threshold":0.99}}`), 0600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cfg, err := s.Load()
			if err != nil || cfg.Model.DecisionThreshold != .72 {
				t.Error("startup snapshot changed", err)
			}
			cfg.StrategyNames[0] = "changed"
			cfg.Shape.AmpByH[0] = 99
			_ = s.Evidence()
		}()
	}
	wg.Wait()
	after := s.Evidence()
	if before.SourceSHA256 == nil || after.SourceSHA256 == nil || *before.SourceSHA256 != *after.SourceSHA256 {
		t.Fatal("file change rewrote consumed provenance")
	}
	*after.SourceSHA256 = "caller changed"
	if *s.Evidence().SourceSHA256 == "caller changed" {
		t.Fatal("evidence aliases cached source")
	}
	cfg, err := s.Load()
	if err != nil || cfg.StrategyNames[0] == "changed" || cfg.Shape.AmpByH[0] == 99 {
		t.Fatal("caller mutated startup configuration")
	}
}
func TestAIConfigurationInvalidAndDisabledPathsNeverOpenModels(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "not-created", "config.json")
	s := newStartupAIConfiguration(p)
	if err := s.Preflight(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(p)); !os.IsNotExist(err) {
		t.Fatal("disabled AI touched filesystem")
	}
	p = filepath.Join(root, "invalid.json")
	if err := os.WriteFile(p, []byte(`{"model":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	s = newStartupAIConfiguration(p)
	if err := s.Preflight(true); err == nil {
		t.Fatal("invalid config passed startup")
	}
	if err := os.WriteFile(p, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err == nil {
		t.Fatal("failed startup source was silently retried")
	}
	// The nightly researcher must not silently turn this into a no-AI variant.
	if err := os.WriteFile(p, []byte(`{"model":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	if ai, err := loadStockTuneAI(p); err == nil || ai != nil {
		t.Fatal("nightly invalid config became a technical-only run", err)
	}
	dir := filepath.Join(root, "no-research-output")
	stockTuneDailyOnce(dir, p, 30, 5, 60, nil)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("invalid nightly config created an experiment")
	}
}
