package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"tradertip/internal/researchactivity"
)

func TestResearchActivityMissingStoreIsExplicit(t *testing.T) {
	d := researchConsoleDashboard(t.TempDir())
	w := httptest.NewRecorder()
	researchConsoleHandler(d).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/research/activity", nil))
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"state":"NOT_INITIALIZED"`) || !strings.Contains(w.Body.String(), `"executionAuthorized":false`) {
		t.Fatal("latest research activity has no explicit read-only missing-state contract", w.Code, w.Body.String())
	}
}

func TestResearchActivityPageExistsOutsideLegacySnapshot(t *testing.T) {
	d := researchConsoleDashboard(t.TempDir())
	w := httptest.NewRecorder()
	researchConsoleHandler(d).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/research", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `id="activityHeading"`) || !strings.Contains(w.Body.String(), `/assets/research_activity.js`) {
		t.Fatal("current results have no dedicated visible activity surface")
	}
}

func TestResearchActivityReadOnlyAndQueries(t *testing.T) {
	d := researchConsoleDashboard(t.TempDir())
	h := researchConsoleHandler(d)
	for _, query := range []string{"?limit=%zz", "?limit=0", "?limit=51", "?offset=-1", "?offset=no", "?kind=LIVE", "?limit=2&limit=3", "?unknown=x"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/research/activity"+query, nil))
		if w.Code != 400 {
			t.Fatal(query, w.Code)
		}
	}
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/research/activity", nil))
		if w.Code != 405 {
			t.Fatal(method, w.Code)
		}
	}
}

func activityRealRoot(t *testing.T) string {
	t.Helper()
	root := os.Getenv("RA1_ACTIVITY_ROOT")
	if root == "" {
		t.Skip("real pinned activity fixtures require isolated runner")
	}
	for _, key := range []string{"nc1", "ed1", "vw4"} {
		raw, e := os.ReadFile(filepath.Join(root, "research/imports", key+".json"))
		if e != nil {
			t.Fatal(e)
		}
		in, e := researchactivity.ParseInput(raw)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = researchactivity.Publish(root, in, time.Now().UTC()); e != nil {
			t.Fatal(key, e)
		}
	}
	return root
}
func TestResearchActivityRealSavedArtifacts(t *testing.T) {
	root := activityRealRoot(t)
	d := researchConsoleDashboard(root)
	w := httptest.NewRecorder()
	researchConsoleHandler(d).ServeHTTP(w, httptest.NewRequest("GET", "/api/research/activity", nil))
	var data struct {
		researchactivity.View
		Archive activityArchiveJoin `json:"archive"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if data.Records != 3 || len(data.Items) != 3 || !data.CompletePageCoverage || data.State != "RECORDED" {
		t.Fatal(data)
	}
	if out := os.Getenv("RA1_VIEW_EXPORT"); out != "" {
		if e := os.WriteFile(out, w.Body.Bytes(), 0600); e != nil {
			t.Fatal(e)
		}
	}
	counts := map[string]bool{}
	for _, e := range data.Items {
		counts[e.Kind] = true
		switch e.Kind {
		case "ENGINEERING":
			x := e.Facts.Engineering
			if e.State != "RECORDED_PASS" || x.Packages != 46 || x.SelectedTests == nil || *x.SelectedTests != 96 || x.BrowserChecks == nil || *x.BrowserChecks != 50 || x.FailedCommands != 0 {
				t.Fatal(e)
			}
		case "DIAGNOSTIC":
			if e.Facts.Diagnosis.ClosedCycles != 4351 || e.Facts.Diagnosis.SourceCells != 16 {
				t.Fatal(e)
			}
		case "BACKTEST":
			if len(e.Facts.Runs) != 18 || e.Facts.Outcome != "REJECTED_DIAGNOSTIC" {
				t.Fatal(e)
			}
		}
	}
	a := data.Archive
	if len(counts) != 3 || !a.Available || a.CanonicalRuns != 600 || a.Added != 18 || a.KnownUniqueRuns != 618 || a.Overlap != 0 || a.Primary != 16 || a.Replays != 2 || a.EntireArchiveComplete {
		t.Fatal("join", a)
	}
	// Repeat identical attempt IDs in another activity view: never add them twice.
	duplicated := data.View
	duplicated.Items = append(duplicated.Items, data.Items...)
	join := joinActivityArchive(duplicated, d.researchArchiveSource)
	if join.KnownUniqueRuns != 618 || join.ObservedActivityRuns != 18 || join.Conflicts != 0 {
		t.Fatal("attempt dedup", join)
	}
	_, archiveRows, err := loadResearchArchive(d.researchArchiveSource)
	if err != nil {
		t.Fatal(err)
	}
	native := ""
	for _, r := range archiveRows {
		if r.Canonical {
			native = r.NativeID
			break
		}
	}
	clone := data.View
	raw, _ := json.Marshal(data.View)
	if json.Unmarshal(raw, &clone) != nil {
		t.Fatal("clone")
	}
	for i := range clone.Items {
		if clone.Items[i].Kind == "BACKTEST" {
			clone.Items[i].Facts.Runs[0].ID = native
		}
	}
	joined := joinActivityArchive(clone, d.researchArchiveSource)
	if joined.Overlap != 1 || joined.Added != 17 || joined.KnownUniqueRuns != 617 {
		t.Fatal("native overlap", joined)
	}
	raw, _ = json.Marshal(data.View)
	if json.Unmarshal(raw, &clone) != nil {
		t.Fatal("clone")
	}
	for _, row := range data.Items {
		if row.Kind == "BACKTEST" {
			copyRow := row
			copyFacts := *row.Facts
			copyFacts.Runs = append([]researchactivity.Run{}, row.Facts.Runs...)
			copyFacts.Runs[0].NetRub = "-1"
			copyRow.Facts = &copyFacts
			clone.Items = append(clone.Items, copyRow)
		}
	}
	joined = joinActivityArchive(clone, d.researchArchiveSource)
	if joined.Conflicts != 1 {
		t.Fatal("conflict hidden", joined)
	}

}
func TestResearchActivityBrowser(t *testing.T) {
	script := os.Getenv("RA1_BROWSER_SCRIPT")
	if script == "" {
		t.Skip("actual Chromium runner not configured")
	}
	root := activityRealRoot(t)
	server := httptest.NewServer(researchConsoleHandler(researchConsoleDashboard(root)))
	defer server.Close()
	command := exec.Command(os.Getenv("RA1_BROWSER_NODE"), script, server.URL, os.Getenv("RA1_BROWSER_OUTPUT"))
	output, e := command.CombinedOutput()
	t.Log(string(output))
	if e != nil {
		t.Fatal("Chromium activity checks", e)
	}
}
