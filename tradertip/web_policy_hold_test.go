package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/tune"
)

func policyRollbackDashboard(t *testing.T) (*dashboard, *tune.LiveProvider) {
	t.Helper()
	d, old := tuneTestDashboard(t)
	old.Close()
	tbl := tune.LiveTable{Version: 2, Global: &tune.CellState{MinScoreSteps: 2}, Cells: map[string]*tune.CellState{}, Axes: map[string]*tune.CellState{}, Versions: []tune.ProfileSnapshot{{Version: 1, Cells: map[string]*tune.CellState{}, Axes: map[string]*tune.CellState{}}}}
	b, err := json.Marshal(tbl)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d.tuneDataDir, "tune", "tune-live.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := tune.NewLiveProvider(d.tuneDataDir, tune.ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	d.SetTune(p, d.tuneDataDir, d.tuneBases)
	return d, p
}

func TestPolicyHoldRollbackAPIOnlySavesCandidate(t *testing.T) {
	d, p := policyRollbackDashboard(t)
	r := httptest.NewRecorder()
	d.apiTuneRollbackHandler(r, httptest.NewRequest(http.MethodPost, "/api/tune/rollback", nil))
	if r.Code != http.StatusAccepted {
		t.Fatalf("rollback request: %d %s", r.Code, r.Body.String())
	}
	var result struct {
		Applied        bool
		ReleaseAllowed bool
		Stage          string
	}
	if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Applied || result.ReleaseAllowed || result.Stage != "IMPLEMENTED" {
		t.Fatal("rollback bypassed release gate")
	}
	tbl := p.SnapshotTable()
	if tbl.Version != 2 || tbl.Global == nil || tbl.Global.MinScoreSteps != 2 || len(tbl.Versions) != 1 || tbl.PolicyReview == nil || tbl.PolicyReview.Source != "rollback" {
		t.Fatal("rollback changed or consumed policy state")
	}
}

func TestPolicyHoldStateExposesHoldInOffMode(t *testing.T) {
	d, p := tuneTestDashboard(t)
	p.Report(time.Now(), 1000, 1)
	if err := p.SetMode(tune.ModeOff); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRecorder()
	d.apiTuneStateHandler(r, httptest.NewRequest(http.MethodGet, "/api/tune/state", nil))
	var st tuneStateResp
	if err := json.Unmarshal(r.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Mode != tune.ModeOff || !st.EntryBlocked || st.EntryBlockReason == "" {
		t.Fatal("off mode concealed an entry safety hold")
	}
}

func TestPolicyHoldOfflineStateNeverConcealsCorruption(t *testing.T) {
	for _, kind := range []string{"policy", "marker"} {
		t.Run(kind, func(t *testing.T) {
			d, p := tuneTestDashboard(t)
			p.Close()
			d.tune = nil
			file := "tune-live.json"
			if kind == "marker" {
				file = "entry-hold.json"
			}
			if err := os.WriteFile(filepath.Join(d.tuneDataDir, "tune", file), []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRecorder()
			d.apiTuneStateHandler(r, httptest.NewRequest(http.MethodGet, "/api/tune/state", nil))
			if r.Code != http.StatusServiceUnavailable {
				t.Fatalf("corrupt safety state was presented as empty success: %d %s", r.Code, r.Body.String())
			}
		})
	}
}
