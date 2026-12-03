package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/portfoliorelease"
)

func TestOptimizerLossReportStaysInArchiveAndCannotBecomeCandidate(t *testing.T) {
	d, provider := tuneTestDashboard(t)
	job, ctx, err := d.claimOptimizerJob(20, 2, defaultOptCfg())
	if err != nil {
		t.Fatal(err)
	}
	fold := wfFold{OptStart: "2025-04-02", OptEnd: "2025-05-29", ValStart: "2025-05-30", ValEnd: "2025-06-09"}
	job.st.Folds = []wfFold{fold}
	job.st.Best = &optRes{Valid: true, CapitalPnL: -1332, TestPnL: -930, ValidationScope: "independent_flat_fold_sum_not_portfolio_return",
		Validation: []optFoldResult{{Window: fold, Status: "TESTED", Metrics: &optFoldMetrics{Initial: 1e6, Capital: 999070, EquityPnL: -930, Trades: 24}}}}
	if err := job.publishTerminal(ctx, d.tuneDataDir); err != nil {
		t.Fatal(err)
	}
	id := job.snapshot().RunID
	before := provider.SnapshotTable().Version
	refused := httptest.NewRecorder()
	d.apiTuneOptApplyHandler(refused, httptest.NewRequest(http.MethodPost, "/api/tune/opt/apply", strings.NewReader(`{"runId":"`+id+`"}`)))
	if refused.Code != http.StatusConflict || !strings.Contains(refused.Body.String(), "деньги без сделок") {
		t.Errorf("a losing result could become a candidate: %d %s", refused.Code, refused.Body.String())
	}
	paths, err := filepath.Glob(filepath.Join(d.tuneDataDir, "tune", "policy-proposals", "*.json"))
	if err != nil || len(paths) != 0 || provider.SnapshotTable().Version != before {
		t.Errorf("rejecting a candidate changed the stored policy or created a proposal: %v %v", paths, err)
	}
	for _, suffix := range []string{"", "?runId=" + id} {
		report := httptest.NewRecorder()
		d.apiTuneOptStateHandler(report, httptest.NewRequest(http.MethodGet, "/api/tune/opt/state"+suffix, nil))
		var view struct {
			Best            *optRes `json:"best"`
			ReportSHA256    string  `json:"reportSha256"`
			CandidateReview struct {
				Status string `json:"status"`
				Reason string `json:"reason"`
			} `json:"candidateReview"`
		}
		if err := json.Unmarshal(report.Body.Bytes(), &view); err != nil || report.Code != http.StatusOK ||
			view.ReportSHA256 == "" || view.Best == nil || view.Best.TestPnL != -930 ||
			view.CandidateReview.Status != "declined" || !strings.Contains(view.CandidateReview.Reason, "деньги без сделок") {
			t.Errorf("the rejected report lost its financial result or the reason for refusal: %d %s", report.Code, report.Body.String())
		}
	}
	stored, err := readStoredOptimizerRun(d.tuneDataDir, id)
	if err != nil || stored == nil {
		t.Fatal("archived result lost", err)
	}
	// Some installations can already have a proposal saved by a prior build.
	proposal, err := provider.ProposePolicyChange("optimizer-report", *stored, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := describePortfolioCandidate(d.tuneDataDir, proposal.ID, &strings.Builder{}); err == nil {
		t.Error("export accepted a previously saved losing proposal")
	}
	store := portfolioReleaseStore{root: d.tuneDataDir}
	if _, err := store.verifyProposal(portfoliorelease.PortfolioReview{ProposalID: proposal.ID, DevelopmentEnd: time.Now()}, nil); err == nil {
		t.Error("new profile release accepted a previously saved losing proposal")
	}
}

func TestPolicyProposalAPIsCannotReleaseFromValidityFlag(t *testing.T) {
	for _, kind := range []string{"grid", "optimizer"} {
		t.Run(kind, func(t *testing.T) {
			d, p := tuneTestDashboard(t)
			cfg := gridCombo{MinScore: .95, RVOLMin: 1.5}
			d.gridJobP().st = gridState{Best: &gridComboRes{Cfg: cfg}, BuiltAt: "test-report"}
			var runID string
			if kind == "optimizer" {
				runID = completeOptimizerRun(t, d, "valid optimizer report")
			}
			before := p.SnapshotTable()
			bases := p.Bases()
			dashboardBases := d.tuneBases
			for attempt := 0; attempt < 2; attempt++ {
				r := httptest.NewRecorder()
				if kind == "grid" {
					d.apiTuneGridApplyHandler(r, httptest.NewRequest(http.MethodPost, "/api/tune/grid/apply", nil))
				} else {
					body := strings.NewReader(`{"runId":"` + runID + `"}`)
					d.apiTuneOptApplyHandler(r, httptest.NewRequest(http.MethodPost, "/api/tune/opt/apply", body))
				}
				if r.Code != http.StatusAccepted {
					t.Fatalf("proposal API: %d %s", r.Code, r.Body.String())
				}
				var reply struct {
					Applied        bool
					ReleaseAllowed bool
					Stage          string
				}
				if err := json.Unmarshal(r.Body.Bytes(), &reply); err != nil {
					t.Fatal(err)
				}
				if reply.Applied || reply.ReleaseAllowed || reply.Stage != "IMPLEMENTED" {
					t.Fatalf("research result became release: %+v", reply)
				}
			}
			after := p.SnapshotTable()
			if bases != p.Bases() || dashboardBases != d.tuneBases || before.Version != after.Version || !reflect.DeepEqual(before.Axes, after.Axes) || !reflect.DeepEqual(before.Cells, after.Cells) {
				t.Fatal("saving a proposal changed the execution policy")
			}
			files, err := filepath.Glob(filepath.Join(d.tuneDataDir, "tune", "policy-proposals", "*.json"))
			if err != nil || len(files) != 1 {
				t.Fatalf("proposal not idempotent: %v %v", files, err)
			}
		})
	}
}

func TestPolicyProposalAPIExposesPersistenceFailure(t *testing.T) {
	d, p := tuneTestDashboard(t)
	d.gridJobP().st = gridState{Best: &gridComboRes{Cfg: gridCombo{MinScore: .95}}}
	if err := os.WriteFile(filepath.Join(d.tuneDataDir, "tune", "policy-proposals"), []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	before := p.Bases()
	r := httptest.NewRecorder()
	d.apiTuneGridApplyHandler(r, httptest.NewRequest(http.MethodPost, "/proposal", nil))
	if r.Code != http.StatusConflict || p.Bases() != before || p.SnapshotTable().PolicyReview == nil || p.SnapshotTable().PolicyReview.Error == "" {
		t.Fatalf("failed proposal was silently accepted: %d %s", r.Code, r.Body.String())
	}
}

func TestPolicyProposalStateShowsMalformedStockResearch(t *testing.T) {
	d, _ := tuneTestDashboard(t)
	if err := os.WriteFile(filepath.Join(d.tuneDataDir, "tune", "stock-tune.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRecorder()
	d.apiTuneStateHandler(r, httptest.NewRequest(http.MethodGet, "/api/tune/state", nil))
	var st tuneStateResp
	if err := json.Unmarshal(r.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.StockTuneError == "" || len(st.StockTune) != 0 {
		t.Fatal("malformed stock research was presented as an ordinary empty result")
	}
}
