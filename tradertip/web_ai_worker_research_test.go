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

func workerHTTPFixture(t *testing.T) (*dashboard, string, time.Time) {
	t.Helper()
	d, _, day := dailyJobHTTPFixture(t)
	if err := d.ai.StartupResearchContext(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	return d, filepath.Join(d.ai.Config().BaseDir(), "research-jobs", time.Now().In(mskZone).Format("2006/01/02"), "current.json"), day
}
func TestAIWorkerResearchLatestStatusAndExplicitDailyHistoryReadOnly(t *testing.T) {
	d, journal, day := workerHTTPFixture(t)
	before, _ := os.ReadFile(journal)
	cfg := d.ai.Config()
	root := filepath.Join(cfg.BaseDir(), "research-inputs")
	backup := filepath.Join(t.TempDir(), "saved-inputs")
	if err := os.Rename(root, backup); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(backup, root); err != nil {
			t.Error(err)
		}
	}()
	h := d.handler()
	for _, route := range []string{"/api/ai-strategy?view=status", "/api/ai-strategy", "/api/ai-strategy?view=jobs&day=" + day.Format("2006-01-02")} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", route, nil))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var st aistrat.DailyResearchStatus
		if route == "/api/ai-strategy?view=jobs&day="+day.Format("2006-01-02") {
			if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
				t.Fatal(err)
			}
			if st.Scope != "DAILY_WORKFLOW_ONLY" || st.Mode != "civil_day" || st.Day != day.Format("2006-01-02") || st.State != "failed" {
				t.Fatal(st)
			}
		} else {
			var body struct {
				Research aistrat.DailyResearchStatus `json:"daily_research"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			st = body.Research
			if st.Scope != "PUBLIC_WORKER_INVOCATION_ONLY" || st.Mode != "startup_profiles" || st.Day != time.Now().In(mskZone).Format("2006-01-02") || st.State != "completed" || len(st.InputsSHA256) != 64 || !st.InputsComplete {
				t.Fatal(st)
			}
		}
		if !st.ReadOnly || st.ExecutionAuthorized || st.LiveApproved || st.HistoryVerified || st.WorkerLivenessAttested || st.RuntimeImageAttested {
			t.Fatal("metadata inferred approval", st)
		}
	}
	after, _ := os.ReadFile(journal)
	if string(before) != string(after) {
		t.Fatal("GET changed journal")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("GET read or recreated input copies", err)
	}
}
func TestAIWorkerResearchStatusBrowser(t *testing.T) {
	node, driver, output := os.Getenv("TRADERTIP_WORKER_NODE"), os.Getenv("TRADERTIP_WORKER_SCRIPT"), os.Getenv("TRADERTIP_WORKER_OUTPUT")
	if node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated worker browser environment required")
	}
	d, journal, _ := workerHTTPFixture(t)
	before, _ := os.ReadFile(journal)
	h := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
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
		t.Fatal("worker browser", err)
	}
	after, _ := os.ReadFile(journal)
	if string(before) != string(after) || d.ai.Trained() {
		t.Fatal("browser mutated worker journal/model")
	}
}
