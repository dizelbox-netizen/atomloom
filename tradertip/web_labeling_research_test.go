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
	"sync"
	"testing"
	"time"
	"tradertip/internal/aistrat"
)

func TestLabelingWorkerAcceptedHTTPContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	canceled := false
	ai, _, dayA, dayB := enabledModulesAI(t, t.TempDir(), func(line string) {
		if !canceled && strings.Contains(line, "начата переразметка") {
			canceled = true
			cancel()
		}
	})
	before, err := ai.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/ai-strategy/retrain", nil).WithContext(ctx)
	(&dashboard{ai: ai}).handler().ServeHTTP(w, r)
	var result aistrat.LabelAllAndRetrainResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err, w.Body.String())
	}
	after, err := ai.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("http fixture dates: %s %s canceled=%v HTTP=%d", dayA.Format("2006-01-02"), dayB.Format("2006-01-02"), canceled, w.Code)
	if !canceled {
		t.Fatal("did not reach accepted synchronous workflow")
	}
	if result.ModelUpdated || len(after) != len(before) || result.Error == "" {
		t.Fatalf("full relabel ignored accepted HTTP cancellation: modelUpdated=%v before=%d after=%d error=%q", result.ModelUpdated, len(before), len(after), result.Error)
	}
}

func TestLabelingWorkerActualButtonBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_LABELING_NODE"), os.Getenv("TRADERTIP_LABELING_SCRIPT"), os.Getenv("TRADERTIP_LABELING_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated labeling browser environment required")
	}
	var fixtures []map[string]string
	type outcome struct {
		mu       sync.Mutex
		value    aistrat.LabelAllAndRetrainResult
		requests int
	}
	var outcomes []*outcome
	for _, kind := range []string{"complete", "committed", "deferred"} {
		kind := kind // The module intentionally retains Go 1.21 loop semantics.
		root := t.TempDir()
		var cancelMu sync.Mutex
		var currentCancel context.CancelFunc
		log := func(line string) {
			if kind == "committed" && strings.Contains(line, "full relabel publication committed") {
				cancelMu.Lock()
				cancel := currentCancel
				cancelMu.Unlock()
				if cancel != nil {
					cancel()
				}
			}
		}
		ai, cfg, _, _ := enabledModulesAI(t, root, log)
		if kind == "deferred" {
			cfg.CatchUpWork.MaxDays = 1
			ai = aistrat.NewAIStrategy(cfg, log)
		}
		d := &dashboard{ai: ai, ctx: context.Background(), stocks: []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}}
		handler := d.handler()
		item := &outcome{}
		outcomes = append(outcomes, item)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && r.URL.Path == "/api/ai-strategy/retrain" {
				ctx, cancel := context.WithCancel(r.Context())
				defer cancel()
				cancelMu.Lock()
				currentCancel = cancel
				cancelMu.Unlock()
				recorder := httptest.NewRecorder()
				handler.ServeHTTP(recorder, r.WithContext(ctx))
				var actual aistrat.LabelAllAndRetrainResult
				if err := json.Unmarshal(recorder.Body.Bytes(), &actual); err != nil {
					http.Error(w, "invalid isolated result", 500)
					return
				}
				item.mu.Lock()
				item.value = actual
				item.requests++
				item.mu.Unlock()
				for key, values := range recorder.Header() {
					w.Header()[key] = values
				}
				w.WriteHeader(recorder.Code)
				_, _ = w.Write(recorder.Body.Bytes())
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "isolated endpoint only", 405)
				return
			}
			handler.ServeHTTP(w, r)
		}))
		t.Cleanup(server.Close)
		fixtures = append(fixtures, map[string]string{"origin": server.URL, "outcome": kind})
	}
	input := filepath.Join(t.TempDir(), "origins.json")
	raw, err := json.Marshal(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(node, script, input, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	result, err := command.CombinedOutput()
	t.Log(string(result))
	var observed []map[string]interface{}
	for i, item := range outcomes {
		item.mu.Lock()
		observed = append(observed, map[string]interface{}{"fixture": fixtures[i]["outcome"], "requests": item.requests, "result": item.value})
		item.mu.Unlock()
	}
	if raw, writeErr := json.MarshalIndent(observed, "", "  "); writeErr != nil {
		t.Fatal(writeErr)
	} else if writeErr := os.WriteFile(filepath.Join(output, "handler-outcomes.json"), raw, 0600); writeErr != nil {
		t.Fatal(writeErr)
	}
	if err != nil {
		t.Fatal("labeling browser", err)
	}
	for i, item := range outcomes {
		item.mu.Lock()
		actual, count := item.value, item.requests
		item.mu.Unlock()
		if count != 1 {
			t.Fatal("button did not call actual handler exactly once", i, count)
		}
		switch fixtures[i]["outcome"] {
		case "complete":
			if !actual.DatasetUpdated || !actual.ModelUpdated || !actual.WorkflowComplete || actual.Error != "" {
				t.Fatal(actual)
			}
		case "committed":
			if !actual.DatasetUpdated || !actual.ModelUpdated || actual.WorkflowComplete || actual.Error == "" {
				t.Fatal(actual)
			}
		case "deferred":
			if actual.DatasetUpdated || actual.ModelUpdated || !actual.ResourceDeferred || actual.RemainingDays != 3 || !actual.StagingSaved {
				t.Fatal(actual)
			}
		}
	}
}
