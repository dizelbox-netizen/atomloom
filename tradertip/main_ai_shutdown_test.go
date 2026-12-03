package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAIShutdownCanceledPollingDoesNotTrainOrPublish(t *testing.T) {
	ai, cfg, _, _ := enabledModulesAI(t, t.TempDir(), nil)
	if result := ai.LabelAllAndRetrain(); result.Error != "" || !result.ModelUpdated {
		t.Fatal("fixture did not prepare the existing model", result)
	}
	// Enough current-day raw data to reproduce the old shutdown EOD path.
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	enabledModulesRaw(t, raw, time.Now().In(mskZone), "SBER", 100)
	ai.ReopenDay()
	path := filepath.Join(cfg.BaseDir(), "training-store", "current.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info := ai.Info()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// No stocks/source: this exercises only the actual polling-loop shutdown.
	runAI(ctx, nil, nil, ai, 1, time.Second)
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) || ai.EODRuns() != info.EODRuns || ai.DatasetSize() != info.Dataset {
		t.Fatal("shutdown changed the training snapshot or started EOD", err, ai.Info())
	}
}
