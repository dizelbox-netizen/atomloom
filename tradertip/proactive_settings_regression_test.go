package main

import (
	"os"
	"path/filepath"
	"testing"

	"tradertip/internal/proactive"
)

func TestProactiveConfigRegressionABUsesSamePartialOverlay(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Error(err)
		}
	})
	if err := os.Mkdir("data", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("data/tune", 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "data/tune/proactive.json")
	if err := os.WriteFile(path, []byte(`{"soft_size_mul":0.25}`), 0600); err != nil {
		t.Fatal(err)
	}
	live, ok := proactive.LoadCfgOverlay(path)
	ab, err := proactiveCfgForAB()
	if err != nil {
		t.Fatal(err)
	}
	if !ok || ab.SoftSizeMul != live.SoftSizeMul || ab.StopATR != live.StopATR || ab.MaxTradesPerDay != live.MaxTradesPerDay || len(ab.Forbidden) != len(live.Forbidden) {
		t.Fatal("AB/live test different configurations", ab, live)
	}
}
