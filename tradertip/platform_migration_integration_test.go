package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/behavior"
	"tradertip/internal/model"
	"tradertip/internal/tune"
)

func exportPlatformFixture(t *testing.T, where string) string {
	t.Helper()
	root := filepath.Join(where, "source")
	data := filepath.Join(root, "data")
	account := filepath.Join(data, "selected-account")
	ai := filepath.Join(root, "ai")
	ai2 := filepath.Join(root, "ai2")
	research := filepath.Join(root, "research")
	for _, dir := range []string{account, ai, ai2, research} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name string, value any) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	e := recoveryEngine(t, filepath.Join(account, "engine_state.json"), &fakeBroker{}, nil)
	e.saveState()
	a, err := model.NewAnalyzer(filepath.Join(account, "model.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.Rebuild(nil)
	p, err := tune.NewLiveProvider(data, tune.ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	p.Report(time.Now(), 0, 0)
	p.Close()
	write("data/selected-account/aibuf.json", forecastBufferJSON{SavedAt: time.Now(), Tasks: map[string]aiBufTaskP{}, LastFeed: map[string]time.Time{}})
	write("data/selected-account/signals.json", map[string]any{"syntheticFixture": true})
	write("ai2/predictions.json", ai2File{GeneratedAt: time.Now().UTC().Format(time.RFC3339Nano), Tickers: map[string]AI2Rec{}})
	write("ai/models/ticker_accuracy.json", map[string]aistrat.TickerAccStat{"FIXTURE": {Hits: 1, Total: 2}})
	write("research/hypotheses/HYP-001.json", map[string]any{"id": "HYP-001", "status": "REJECTED", "syntheticFixture": true})
	write("profile.json", profileSpec{Name: "synthetic", Flags: map[string]string{"behavior": "true"}})
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = ai
	write("ai-config.json", cfg)
	bars := behaviorResearchFixture(t, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	sb := behavior.Study("FIXTURE", bars)
	if err := behavior.Save(filepath.Join(data, "behavior"), &behavior.File{Schema: behavior.Schema, Built: time.Now(), Days: sb.Days, Tickers: map[string]*behavior.StockBehavior{"FIXTURE": sb}}); err != nil {
		t.Fatal(err)
	}
	paths := behaviorPaths{Data: data}
	if err := saveBehaviorCacheAt(paths, "FIXTURE", bars); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(ai, "raw/2020/01/01/FIXTURE.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("2020-01-01T10:00:00+03:00\t100\t102\t99\t101\t1000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	plan := map[string]any{"schema": "offline-platform-transfer-plan-v1", "roots": map[string]any{"working": root, "data": data, "account": account, "aiConfig": filepath.Join(root, "ai-config.json"), "ai2": ai2, "research": research}, "custom": map[string]any{"profile": filepath.Join(root, "profile.json"), "portfolio": nil, "journal": nil}}
	write("plan.json", plan)
	return filepath.Join(root, "plan.json")
}

func TestPlatformTransferFixtureExport(t *testing.T) {
	out := os.Getenv("TRADERTIP_PLATFORM_EXPORT")
	if out == "" {
		t.Skip("explicit synthetic fixture output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	plan := exportPlatformFixture(t, out)
	metadata, _ := json.Marshal(map[string]any{"syntheticFixture": true, "plan": plan})
	if err := os.WriteFile(filepath.Join(out, "fixture.json"), metadata, 0600); err != nil {
		t.Fatal(err)
	}
}
