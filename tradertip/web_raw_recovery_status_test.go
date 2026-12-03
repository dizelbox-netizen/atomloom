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

func rawRecoveryHTTPFixture(t *testing.T) (*dashboard, string) {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	ai.ReopenDay()
	now := time.Now().In(mskZone)
	start := time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, mskZone)
	path := filepath.Join(cfg.BaseDir(), "raw", start.Format("2006/01/02"), "SBER.txt")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	var bars []aistrat.Bar
	for i := 0; i < 80; i++ {
		price := 100 + float64(i)*.01
		bars = append(bars, aistrat.Bar{Time: start.Add(time.Duration(i) * time.Minute), Open: price, High: price + .1, Low: price - .1, Close: price, Volume: 1000, DurationMinutes: 1})
	}
	ai.ProcessCandlesAt("SBER", bars, 1, start.Add(90*time.Minute))
	if err := ai.FlushRecordingContext(context.Background()); err == nil {
		t.Fatal("fixture did not retain its obstructed raw writes")
	}
	status := ai.Info().RawRecording
	if !status.Available || !status.Persisted || status.PendingRows == 0 || status.Running {
		t.Fatal("fixture has no durable pending status", status)
	}
	return &dashboard{ai: ai, ctx: context.Background(), histCache: map[string]histEntry{}}, filepath.Join(cfg.BaseDir(), "raw-recovery", "pending.json")
}

func TestAIRawRecoveryHTTPStatusIsReadOnly(t *testing.T) {
	d, path := rawRecoveryHTTPFixture(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	d.apiAIStrategyHandler(w, httptest.NewRequest(http.MethodGet, "/api/ai-strategy?view=status", nil))
	var out struct {
		Info aistrat.ModelInfo `json:"info"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || !out.Info.RawRecording.ReadOnly || !out.Info.RawRecording.Persisted || out.Info.RawRecording.PendingRows == 0 {
		t.Fatal(w.Body.String())
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("GET modified the pending queue")
	}
}

func TestAIRawRecoveryFailedReopenKeepsPollingRetry(t *testing.T) {
	d, path := rawRecoveryHTTPFixture(t)
	day := time.Now().In(mskZone).Format("2006-01-02")
	before, _ := os.ReadFile(path)
	if result := reopenAIRecordingDay(d.ai, day, ""); result != "" {
		t.Fatal("failed recovery consumed the day's retry", result)
	}
	if result := reopenAIRecordingDay(d.ai, day, ""); result != "" {
		t.Fatal("same-day retry incorrectly claimed recording", result)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("failed polling retries lost the durable pending queue")
	}
}

func TestAIRawRecoveryStatusBrowser(t *testing.T) {
	node, driver, output := os.Getenv("TRADERTIP_RAW_RECOVERY_NODE"), os.Getenv("TRADERTIP_RAW_RECOVERY_SCRIPT"), os.Getenv("TRADERTIP_RAW_RECOVERY_OUTPUT")
	if node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated raw-recovery browser driver required")
	}
	d, path := rawRecoveryHTTPFixture(t)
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
		t.Fatal("raw recovery browser", err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("browser modified pending recording state")
	}
}
