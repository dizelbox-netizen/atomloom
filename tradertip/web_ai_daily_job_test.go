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

func dailyJobHTTPFixture(t *testing.T) (*dashboard, string, time.Time) {
	t.Helper()
	d, _ := finalizationHTTPFixture(t)
	day := time.Now().In(mskZone).AddDate(0, 0, -1)
	if err := d.ai.ResearchDayContext(context.Background(), day); err == nil {
		t.Fatal("synthetic empty historical day unexpectedly trained")
	}
	status := d.ai.DailyResearchStatus(context.Background(), day)
	if status.State != "failed" || status.Events != 2 {
		t.Fatal("actual failed job fixture", status)
	}
	path := filepath.Join(d.ai.Config().BaseDir(), "research-jobs", day.Format("2006/01/02"), "current.json")
	return d, path, day
}

func TestAIDailyJobHTTPReadOnlyMetadata(t *testing.T) {
	d, path, day := dailyJobHTTPFixture(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h := d.handler()
	for _, route := range []string{"/api/ai-strategy?view=jobs&day=" + day.Format("2006-01-02"), "/api/ai-strategy?view=status"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, route, nil))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var status aistrat.DailyResearchStatus
		if route == "/api/ai-strategy?view=status" {
			var body struct {
				Daily aistrat.DailyResearchStatus `json:"daily_research"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			status = body.Daily
		} else if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		if status.State != "failed" || status.Events != 2 || !status.ReadOnly || status.ExecutionAuthorized || status.LiveApproved || status.HistoryVerified || status.WorkerLivenessAttested || status.RuntimeImageAttested {
			t.Fatal("journal metadata inferred authority", status)
		}
	}
	for _, fixture := range []struct {
		method, path string
		code         int
	}{{"GET", "/api/ai-strategy?view=jobs&day=bad", 400}, {"POST", "/api/ai-strategy?view=jobs&day=" + day.Format("2006-01-02"), 405}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(fixture.method, fixture.path, nil))
		if w.Code != fixture.code {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("read-only API rewrote journal")
	}
}

func TestAIDailyJobStatusBrowser(t *testing.T) {
	node, driver, output := os.Getenv("TRADERTIP_DAILY_JOB_NODE"), os.Getenv("TRADERTIP_DAILY_JOB_SCRIPT"), os.Getenv("TRADERTIP_DAILY_JOB_OUTPUT")
	if node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated daily-job browser environment required")
	}
	d, path, _ := dailyJobHTTPFixture(t)
	before, _ := os.ReadFile(path)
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
		t.Fatal("daily-job browser", err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) || d.ai.Trained() {
		t.Fatal("browser mutated research history/models")
	}
}
