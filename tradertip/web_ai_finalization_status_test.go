package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

func finalizationHTTPFixture(t *testing.T) (*dashboard, string) {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.Finalization.QuietSeconds = 30
	ai := aistrat.NewAIStrategy(cfg, nil)
	if err := ai.ReopenDay(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ai.FlushRecordingContext(context.Background()) })
	policy, err := cfg.Finalization.Normalized(cfg.AnalysisIntervalMin)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	day, _ := policy.TargetAt(at)
	end := day.Add(12 * time.Hour)
	var bars []aistrat.Bar
	for i := 79; i >= 0; i-- {
		bars = append(bars, aistrat.Bar{Time: end.Add(-time.Duration(i) * time.Minute), Open: 100, High: 100, Low: 100, Close: 100, Volume: 10})
	}
	ai.ProcessCandlesAt("SYNTH", bars, 1, at)
	c := aiFinalizationController{policy: policy}
	status, ready := c.observe(at, ai.ObserveArchivedDay(context.Background(), day))
	if ready || status.State != "waiting_quiet" {
		t.Fatal("fixture did not reach actual quiet-period state", status)
	}
	ai.SetFinalizationStatus(status)
	return &dashboard{ai: ai, ctx: context.Background(), histCache: map[string]histEntry{}}, filepath.Join(cfg.BaseDir(), "raw", end.In(mskZone).Format("2006/01/02"), "SYNTH.txt")
}

func TestAIFinalizationHTTPStatusReadOnlyAndNoCalendarAuthority(t *testing.T) {
	d, path := finalizationHTTPFixture(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(mskZone).AddDate(0, 0, -1)
	fence := d.ai.RawDayObservation(day)
	w := httptest.NewRecorder()
	d.apiAIStrategyHandler(w, httptest.NewRequest(http.MethodGet, "/api/ai-strategy?view=status", nil))
	var body struct {
		Info aistrat.ModelInfo `json:"info"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Info.Finalization.State != "waiting_quiet" || !body.Info.Finalization.ReadOnly || body.Info.Finalization.ExchangeSessionVerified || body.Info.Finalization.ArchiveFiles != 1 || body.Info.Finalization.Policy.QuietSeconds != 30 {
		t.Fatal(w.Body.String())
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) || d.ai.RawDayObservation(day) != fence || d.ai.Trained() {
		t.Fatal("GET modified collection or admitted a model")
	}
}

func TestAIFinalizationDisplaysJournalReasonAndBlockingDay(t *testing.T) {
	info := aistrat.ModelInfo{Finalization: aistrat.FinalizationStatus{
		Policy: aistrat.FinalizationPolicy{Mode: "previous_civil_day"},
		State:  "review_required", Issue: "raw_changed_after_or_during_research", TargetDay: "2026-11-27", ArchiveFiles: 111,
	}}
	job := aistrat.DailyResearchStatus{State: "review_required", Issue: "configuration_or_artifact_changed", BlockedByDay: "2026-11-26"}
	got := aiDashboardModelInfo(info, job).Finalization
	if got.Issue != job.Issue || got.TargetDay != job.BlockedByDay || got.ArchiveFiles != 0 {
		t.Fatalf("misleading finalization details: %+v", got)
	}
}

func TestAIFinalizationStatusBrowser(t *testing.T) {
	node, driver, output := os.Getenv("TRADERTIP_FINALIZATION_NODE"), os.Getenv("TRADERTIP_FINALIZATION_SCRIPT"), os.Getenv("TRADERTIP_FINALIZATION_OUTPUT")
	if node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated finalization browser driver required")
	}
	d, path := finalizationHTTPFixture(t)
	before, _ := os.ReadFile(path)
	h := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read-only fixture", 405)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, driver, server.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	result, err := cmd.CombinedOutput()
	t.Log(string(result))
	if err != nil {
		t.Fatal("finalization browser", err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) || !d.ai.RawRecordingStatus().Running || d.ai.Trained() {
		t.Fatal("browser changed collection or model")
	}
}
