package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"tradertip/internal/aistrat"
)

func TestAIInputCheckpointStatusReadsOnlyMetadataAndHasNoIntegrityAuthority(t *testing.T) {
	d, journal, _ := workerHTTPFixture(t)
	status := d.ai.LatestResearchStatus(context.Background())
	if status.InputCheckpointState != "declared_sealed" || status.InputCheckpointReads < 1 || len(status.InputCheckpointSHA256) != 64 || status.InputCheckpointChainVerified {
		t.Fatal(status)
	}
	cfg := d.ai.Config()
	before, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	// The completed fixture's event/input archives are deliberately made
	// unavailable. GET still exposes only its declared bounded head metadata.
	for _, name := range []string{"research-inputs", filepath.Join("research-jobs", status.Day[:4], status.Day[5:7], status.Day[8:10], "inputs", status.Attempt, "events")} {
		path := filepath.Join(cfg.BaseDir(), name)
		backup := filepath.Join(t.TempDir(), "unavailable")
		if err := os.Rename(path, backup); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	h := d.handler()
	for _, route := range []string{"/api/ai-strategy?view=status", "/api/ai-strategy?view=jobs&day=" + status.Day} {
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
		if got.InputCheckpointState != status.InputCheckpointState || got.InputCheckpointReads != status.InputCheckpointReads || got.InputCheckpointSHA256 != status.InputCheckpointSHA256 || got.InputCheckpointChainVerified || got.ExecutionAuthorized || got.LiveApproved || got.HistoryVerified {
			t.Fatal("metadata inferred integrity or scanned archived bytes", got)
		}
	}
	after, _ := os.ReadFile(journal)
	if string(before) != string(after) {
		t.Fatal("GET rewrote job journal")
	}
	if _, err := os.Stat(filepath.Join(cfg.BaseDir(), "research-inputs")); !os.IsNotExist(err) {
		t.Fatal("GET recreated absent input storage", err)
	}
}
