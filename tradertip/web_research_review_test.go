package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

func researchReviewDashboardFixture(t *testing.T) (*dashboard, string) {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	interrupted := true
	ai := aistrat.NewAIStrategy(cfg, func(line string) {
		if interrupted && strings.Contains(line, "worker research start evidence committed") {
			panic("synthetic UI fixture interrupts worker before terminal")
		}
	})
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("synthetic worker interruption not reached")
			}
		}()
		_ = ai.StartupResearchContext(context.Background(), false)
	}()
	interrupted = false
	report, err := ai.InspectResearchReviewContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ai.AbandonResearchReviewContext(context.Background(), report.ID, "explicit read-only dashboard fixture"); err != nil {
		t.Fatal(err)
	}
	return &dashboard{ai: ai, ctx: context.Background(), stocks: []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}}, cfg.Storage.Path
}

func TestResearchReviewHTTPBoundedMetadataDoesNotClaimSuccess(t *testing.T) {
	d, root := researchReviewDashboardFixture(t)
	barrier := filepath.Join(root, "research-jobs", "current.json")
	before, _ := os.ReadFile(barrier)
	inputs := filepath.Join(root, "research-inputs")
	backup := filepath.Join(t.TempDir(), "saved-inputs")
	if err := os.Rename(inputs, backup); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Rename(backup, inputs) }()
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/ai-strategy?view=status", nil))
	var response struct {
		Research aistrat.DailyResearchStatus `json:"daily_research"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	s := response.Research
	if s.State != "abandoned" || len(s.ReviewDecisionID) != 64 || !s.ReadOnly || s.ReviewHistoryVerified || s.ReviewOriginalSuccessInferred || s.ExecutionAuthorized || s.LiveApproved || s.WorkerLivenessAttested {
		t.Fatal("bounded metadata inferred success or authority", s)
	}
	after, _ := os.ReadFile(barrier)
	if string(before) != string(after) || d.ai.Trained() || d.ai.EODRuns() != 0 {
		t.Fatal("HTTP read changed research")
	}
	if _, err := os.Stat(inputs); !os.IsNotExist(err) {
		t.Fatal("HTTP read copied or recreated absent input archive", err)
	}
}

func TestResearchReviewActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_REVIEW_NODE"), os.Getenv("TRADERTIP_REVIEW_SCRIPT"), os.Getenv("TRADERTIP_REVIEW_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated review browser environment required")
	}
	d, root := researchReviewDashboardFixture(t)
	before, _ := os.ReadFile(filepath.Join(root, "research-jobs", "current.json"))
	h := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, server.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("review browser: %v\n%s", err, raw)
	}
	t.Log(string(raw))
	after, _ := os.ReadFile(filepath.Join(root, "research-jobs", "current.json"))
	if string(before) != string(after) || d.ai.Trained() || d.ai.SandboxAdmissionStatus().ExecutionAuthorized {
		t.Fatal("browser changed review/model/authority")
	}
}
