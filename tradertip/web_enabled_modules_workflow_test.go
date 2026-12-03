package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/model"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// Explicit synthetic source files, never market evidence or training for a
// real account. Different price scales reveal accidental cross-series reuse.
func enabledModulesRaw(t *testing.T, root string, day time.Time, ticker string, base float64) {
	t.Helper()
	folder := filepath.Join(root, day.Format("2006/01/02"))
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(folder, ticker+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	start := time.Date(day.Year(), day.Month(), day.Day(), 10, 0, 0, 0, mskZone)
	for i := 0; i <= 530; i++ {
		price := base * (1 + .02*math.Sin(float64(i)*math.Pi/60))
		if _, err := fmt.Fprintf(file, "%s\t%.6f\t%.6f\t%.6f\t%.6f\t100\t@raw:{\"schema\":\"raw_ohlcv_shares_v2\",\"intervalMinutes\":1}\n", start.Add(time.Duration(i)*time.Minute).Format(time.RFC3339), price, price*1.0001, price*.9999, price); err != nil {
			t.Fatal(err)
		}
	}
}

func enabledModulesAI(t *testing.T, root string, log func(string)) (*aistrat.AIStrategy, aistrat.Config, time.Time, time.Time) {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = root
	cfg.Model.Trees, cfg.Model.Depth = 4, 2
	ai := aistrat.NewAIStrategy(cfg, log)
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(mskZone)
	dayA, dayB := now.AddDate(0, 0, -2), now.AddDate(0, 0, -16)
	for _, entry := range []struct {
		day    time.Time
		ticker string
		price  float64
	}{
		{now.AddDate(0, 0, -17), "SBER", 200}, {dayB, "SBER", 200}, {now.AddDate(0, 0, -3), "SBER", 100},
		{now.AddDate(0, 0, -3), "GAZP", 400}, {dayA, "SBER", 100}, {dayA, "GAZP", 400},
	} {
		enabledModulesRaw(t, raw, entry.day, entry.ticker, entry.price)
	}
	return ai, cfg, dayA, dayB
}

func TestEnabledModulesActualHandlersAndBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_ENABLED_BROWSER_NODE"), os.Getenv("TRADERTIP_ENABLED_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_ENABLED_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser driver required")
	}
	root := t.TempDir()
	br := &workflowTestBroker{cash: 10000}
	cfg := proactive.DefaultCfg()
	cfg.Enabled = true
	controller := proactive.NewIsolated(cfg)
	now := time.Now().In(mskZone)
	controller.BeginDay(now.Format("2006-01-02"))
	controller.Filter("SBER", now.Format("2006-01-02"), now, 100, 1, 0)
	eng := newExecutionTestEngine(EngineConfig{Manual: true, MaxShare: .1, Proactive: controller, ProactiveCfg: &cfg}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetStatePath(filepath.Join(root, "engine.json"))
	store, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	list := experienceIsolationTrades(t, false)
	for _, record := range list {
		if err := store.Add(record); err != nil {
			t.Fatal(err)
		}
	}
	bad := list[0]
	bad.ID = "synthetic-unconfirmed"
	bad = syntheticOutcomeCash(bad) // Distinct execution; the following fault is fee provenance.
	bad.CommissionSource = "estimate"
	if err := store.Add(bad); err != nil {
		t.Fatal(err)
	}
	eng.SetTrades(store)
	an, err := model.NewAnalyzer(filepath.Join(root, "model.json"))
	if err != nil {
		t.Fatal(err)
	}
	an.Rebuild(experienceIsolationTrades(t, true))
	eng.SetModel(an)
	original := eng.modelState().Snapshot.ID
	ai, aiCfg, dayA, dayB := enabledModulesAI(t, filepath.Join(root, "ai"), func(string) {})
	eng.SetAI(ai)
	policyDashboard, provider := policyRollbackDashboard(t)
	eng.SetParamProvider(provider)
	stocks := []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}, {Ticker: "GAZP", Name: "Synthetic GAZP"}}
	source := workflowTestSource{}
	indicator := mandatoryChoiceIndicator{strategy.Buy}
	quotes, _ := fetchAllQuotes(context.Background(), source, indicator, stocks, 1, 2, 0, 0, 0, 0, 0, 0, false, 0, false)
	d := &dashboard{eng: eng, br: br, jn: eng.jn, pf: &Portfolio{Deposit: 10000, path: filepath.Join(root, "portfolio.json")},
		tr: store, allTr: store, modelAn: an, ai: ai, account: "synthetic-enabled", ctx: context.Background(), stocks: stocks, quotes: quotes,
		client: source, histClient: source, ind: indicator, interval: 1, history: 2, histCache: map[string]histEntry{}}
	d.SetTune(provider, policyDashboard.tuneDataDir, policyDashboard.tuneBases)
	if err := os.WriteFile(filepath.Join(d.tuneDataDir, "tune/proactive.json"), []byte(`{"soft_size_mul":0.125}`), 0600); err != nil {
		t.Fatal(err)
	}
	h := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			switch r.URL.Path {
			case "/api/model/learn", "/api/ai-strategy/retrain", "/api/tune/mode", "/api/tune/rollback":
				if r.Method != http.MethodPost {
					http.Error(w, "fixture POST only", 405)
					return
				}
			default:
				http.Error(w, "fixture mutation forbidden", 405)
				return
			}
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output, dayA.Format("2006-01-02"), dayB.Format("2006-01-02"))
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	result, err := command.CombinedOutput()
	t.Log(string(result))
	if err != nil {
		t.Fatal("enabled modules browser", err)
	}
	if eng.modelState().Snapshot.ID != original || !eng.modelState().EntriesBlocked || eng.modelState().ExecutionEligible {
		t.Fatal("UI training changed the execution version or its admission")
	}
	if an.Info(nil).Global.EV >= 0 {
		t.Fatal("actual account research model was not rebuilt from negative fixtures")
	}
	modelPath, err := ai.ModelArtifactPath()
	if err != nil {
		t.Fatal(err)
	}
	restored := aistrat.NewTradingModel(aiCfg.Model, aistrat.FeatureDim(aiCfg))
	if err := restored.LoadModel(modelPath); err != nil || !restored.Trained() {
		t.Fatal("UI-trained AI model was not durably saved", err)
	}
	table := provider.SnapshotTable()
	if table.Version != 2 || table.Global == nil || table.Global.MinScoreSteps != 2 || table.PolicyReview == nil {
		t.Fatal("candidate controls changed active policy")
	}
	eng.Cycle(context.Background(), source, indicator, stocks, 1, 2, 0, 0)
	br.mu.Lock()
	requests := br.requests
	br.mu.Unlock()
	if requests != 0 {
		t.Fatal("enabled unreleased research profile sent a fixture order")
	}
}

func TestEnabledModulesMissingRawPreservesPreviousDataset(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	folder, err := cfg.Dir("labeled")
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(folder, "retained.txt")
	if err := os.WriteFile(marker, []byte("retained"), 0600); err != nil {
		t.Fatal(err)
	}
	result := ai.LabelAllAndRetrain()
	if result.Error == "" || result.ModelUpdated {
		t.Fatal("missing raw data presented as training", result)
	}
	if raw, err := os.ReadFile(marker); err != nil || string(raw) != "retained" {
		t.Fatal("empty raw input destroyed the previous dataset", err)
	}
}

func TestEnabledModulesAITrainingCreatesReloadableArtifact(t *testing.T) {
	ai, cfg, _, _ := enabledModulesAI(t, t.TempDir(), func(string) {})
	result := ai.LabelAllAndRetrain()
	if result.Error != "" || result.Train <= 0 || result.Val <= 0 || !ai.Trained() {
		t.Fatal("invalid dense training fixture", result)
	}
	modelPath, err := ai.ModelArtifactPath()
	if err != nil {
		t.Fatal(err)
	}
	loaded := aistrat.NewTradingModel(cfg.Model, aistrat.FeatureDim(cfg))
	if err := loaded.LoadModel(modelPath); err != nil || !loaded.Trained() {
		t.Fatal("successful API training is lost after restart", err)
	}
}

func TestTrainingStoreMalformedRawRetainsPreviousVersion(t *testing.T) {
	ai, cfg, _, day := enabledModulesAI(t, t.TempDir(), nil)
	if r := ai.LabelAllAndRetrain(); r.Error != "" || !r.ModelUpdated {
		t.Fatal(r)
	}
	before, err := ai.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(raw, day.Format("2006/01/02"), "SBER.txt"), []byte("corrupt raw record\n"), 0600); err != nil {
		t.Fatal(err)
	}
	result := ai.LabelAllAndRetrain()
	if result.Error == "" || result.ModelUpdated {
		t.Fatal("corrupt source silently accepted", result)
	}
	after, err := ai.LoadDatasetFromDisk(time.Time{})
	x, _ := json.Marshal(before)
	y, _ := json.Marshal(after)
	if err != nil || string(x) != string(y) {
		t.Fatal("failed raw rebuild changed the active dataset", err)
	}
}

func TestEnabledModulesAIWriteFailureDoesNotPublish(t *testing.T) {
	ai, cfg, _, _ := enabledModulesAI(t, t.TempDir(), func(string) {})
	folder, err := cfg.Dir("models")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(folder, "model.json"), 0700); err != nil {
		t.Fatal(err)
	}
	result := ai.LabelAllAndRetrain()
	if result.Error == "" || ai.Trained() {
		t.Fatal("unsaved candidate became active or success was reported", result)
	}
}

func TestEnabledModulesAIRetrainRejectsConcurrentRequestBeforeDeletingData(t *testing.T) {
	root := t.TempDir()
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan aistrat.LabelAllAndRetrainResult, 1)
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = root
	ai := aistrat.NewAIStrategy(cfg, func(line string) {
		if strings.Contains(line, "начата переразметка") {
			close(started)
			<-release
		}
	})
	folder, err := cfg.Dir("labeled")
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(folder, "retained.txt")
	if err := os.WriteFile(marker, []byte("retained"), 0600); err != nil {
		t.Fatal(err)
	}
	go func() { done <- ai.LabelAllAndRetrain() }()
	finished := false
	defer func() {
		close(release)
		if !finished {
			<-done
		}
	}()
	select {
	case <-started:
	case result := <-done:
		finished = true
		t.Fatal("retrain completed without its exclusive-start boundary", result)
	case <-time.After(3 * time.Second):
		t.Fatal("retrain start timeout")
	}
	second := ai.LabelAllAndRetrain()
	if second.Error == "" {
		t.Fatal("concurrent destructive relabel was accepted")
	}
	if raw, err := os.ReadFile(marker); err != nil || string(raw) != "retained" {
		t.Fatal("rejected second request deleted labelled inputs", err)
	}
}

func TestEnabledModulesProactiveShowsControllerConfiguration(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tune"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tune/proactive.json"), []byte(`{"soft_size_mul":0.9}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := proactive.DefaultCfg()
	cfg.SoftSizeMul = .6
	controller := proactive.NewIsolated(cfg)
	eng := newExecutionTestEngine(EngineConfig{Proactive: controller, ProactiveCfg: &cfg}, &workflowTestBroker{cash: 10000}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	d := &dashboard{eng: eng, tuneDataDir: root}
	w := httptest.NewRecorder()
	d.apiProactiveStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/proactive/state", nil))
	var response struct {
		Cfg    proactive.Cfg `json:"cfg"`
		Source string        `json:"cfgSource"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Cfg.SoftSizeMul != .6 || response.Source != "runtime_controller" {
		t.Fatal("page reported unapplied file settings as current runtime", w.Body.String())
	}
	if controller.Config().SoftSizeMul != .6 {
		t.Fatal("dashboard changed the controller")
	}
}
