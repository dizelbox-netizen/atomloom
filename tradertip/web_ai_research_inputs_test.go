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

func TestAIResearchInputsHTTPReadsOnlyDeclaredMetadata(t *testing.T) {
	d, journal, day := dailyJobHTTPFixture(t)
	status := d.ai.DailyResearchStatus(context.Background(), day)
	if len(status.InputsSHA256) != 64 || !status.InputsComplete {
		t.Fatal("actual failed attempt lacks capture metadata", status)
	}
	cfg := d.ai.Config()
	root := filepath.Join(cfg.BaseDir(), "research-inputs")
	backup := filepath.Join(t.TempDir(), "synthetic-input-copy")
	if err := os.Rename(root, backup); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(backup, root); err != nil {
			t.Error(err)
		}
	}()
	before, _ := os.ReadFile(journal)
	h := d.handler()
	for _, route := range []string{"/api/ai-strategy?view=jobs&day=" + day.Format("2006-01-02"), "/api/ai-strategy?view=status"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", route, nil))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var got aistrat.DailyResearchStatus
		if route == "/api/ai-strategy?view=status" {
			var body struct {
				Daily aistrat.DailyResearchStatus `json:"daily_research"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			got = body.Daily
		} else if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.InputsSHA256 != status.InputsSHA256 || !got.InputsComplete || got.HistoryVerified || got.ExecutionAuthorized || got.LiveApproved {
			t.Fatal("status scanned input copies or inferred integrity/authority", got)
		}
	}
	after, _ := os.ReadFile(journal)
	if string(before) != string(after) {
		t.Fatal("status mutated evidence")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("status recreated input storage", err)
	}
}

func TestAIResearchInputsStatusBrowser(t *testing.T) {
	node, driver, output := os.Getenv("TRADERTIP_INPUTS_NODE"), os.Getenv("TRADERTIP_INPUTS_SCRIPT"), os.Getenv("TRADERTIP_INPUTS_OUTPUT")
	if node == "" || driver == "" || output == "" {
		t.Skip("explicit isolated input metadata browser environment required")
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
		t.Fatal("input metadata browser", err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) || d.ai.Trained() {
		t.Fatal("browser mutated research evidence/model")
	}
}
