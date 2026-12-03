package main

import (
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"tradertip/internal/strictjson"
)

//go:embed webui/research.html
var researchHTML string

type researchExperiment struct {
	EventDrawdown      json.RawMessage `json:"eventDrawdown,omitempty"`
	Cycle              string          `json:"cycle,omitempty"`
	ID                 string          `json:"id"`
	Candidate          string          `json:"candidate"`
	Phase              string          `json:"phase"`
	Scenario           string          `json:"scenario"`
	Period             []string        `json:"period"`
	Status             string          `json:"status"`
	NetReturn          float64         `json:"netReturn"`
	Drawdown           float64         `json:"drawdown"`
	Trades             int             `json:"trades"`
	TurnoverRub        float64         `json:"turnoverRub"`
	FeesRub            float64         `json:"feesRub"`
	FrictionRub        float64         `json:"frictionRub"`
	ProfitFactor       *float64        `json:"profitFactor"`
	ExpectancyRub      *float64        `json:"expectancyRub"`
	RiskHalted         bool            `json:"riskHalted"`
	Reasons            []string        `json:"reasons"`
	ArtifactSHA256     string          `json:"artifactSHA256"`
	NetRub             *float64        `json:"netRub,omitempty"`
	PeriodEndExclusive bool            `json:"periodEndExclusive,omitempty"`
	EvidenceState      string          `json:"evidenceState,omitempty"`
	CodeID             string          `json:"codeID,omitempty"`
	DataID             string          `json:"dataID,omitempty"`
	ParametersID       string          `json:"parametersID,omitempty"`
}

type researchCapture struct {
	SnapshotGeneratedAt *time.Time     `json:"snapshotGeneratedAt,omitempty"`
	PlanID              string         `json:"plan_id"`
	Jobs                int            `json:"jobs"`
	Statuses            map[string]int `json:"statuses"`
	Attempts            int            `json:"attempts"`
	Rows                int            `json:"rows"`
	Years               map[string]int `json:"observed_rows_by_year"`
	Agents              []struct {
		Role   string `json:"role"`
		Status string `json:"status"`
	} `json:"agents"`
}

type researchDashboardReport struct {
	snapshotSHA256     string                      // binds sidecar evidence to the exact bytes loaded
	Version            string                      `json:"version"`
	GeneratedAt        time.Time                   `json:"generatedAt"`
	Decision           string                      `json:"decision"`
	Selected           string                      `json:"selected"`
	ValidatedOOS       bool                        `json:"validatedOOS"`
	LiveApproved       bool                        `json:"liveApproved"`
	CapitalRub         float64                     `json:"capitalRub"`
	ExperimentCount    int                         `json:"experimentCount"`
	Experiments        []researchExperiment        `json:"experiments"`
	ProtocolSHA256     string                      `json:"protocolSHA256"`
	DataCapture        researchCapture             `json:"dataCapture"`
	Limitations        []string                    `json:"limitations"`
	Target             string                      `json:"target"`
	Validation         string                      `json:"validation"`
	QualityLearning    *researchQualityLearning    `json:"qualityLearning,omitempty"`
	Coverage           *researchCoverage           `json:"coverage,omitempty"`
	Checks             []researchEvidenceCheck     `json:"checks,omitempty"`
	DailyObservation   *researchDailyObservation   `json:"dailyObservation,omitempty"`
	ResearchOutcomes   []researchStudyOutcome      `json:"researchOutcomes,omitempty"`
	ContinuousResearch *researchContinuousEvidence `json:"continuousResearch,omitempty"`
}

func loadResearchDashboard(path string) (researchDashboardReport, error) {
	var r researchDashboardReport
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return r, fmt.Errorf("research snapshot unavailable")
	}
	f, err := os.Open(path)
	if err != nil {
		return r, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if err != nil || len(b) > 2<<20 || strictjson.Check(b) != nil || json.Unmarshal(b, &r) != nil {
		return r, fmt.Errorf("invalid research snapshot")
	}
	if r.Version != "research-dashboard-v1" || r.Decision != "NO_TRADE" || r.ValidatedOOS || r.LiveApproved || r.GeneratedAt.IsZero() || r.GeneratedAt.After(time.Now().Add(time.Minute)) || r.CapitalRub <= 0 || r.ExperimentCount != len(r.Experiments) || len(r.Experiments) > 2000 {
		return r, fmt.Errorf("unsupported research evidence")
	}
	seen := map[string]bool{}
	for _, e := range r.Experiments {
		hash, err := hex.DecodeString(e.ArtifactSHA256)
		if err != nil || len(hash) != 32 || e.ID == "" || seen[e.ID] || e.Status != "TESTED" || len(e.Period) != 2 || e.Trades < 0 || e.Drawdown < 0 || e.Drawdown > 1 || e.NetReturn < -1 {
			return r, fmt.Errorf("invalid experiment evidence")
		}
		seen[e.ID] = true
		if err := validateResearchEventDrawdown(e); err != nil {
			return r, err
		}
	}
	if err := validateResearchDashboardEvidence(r); err != nil {
		return r, err
	}
	if err := validateResearchContinuous(r); err != nil {
		return r, err
	}
	if err := validateResearchStudies(r); err != nil {
		return r, err
	}
	if err := validateResearchDailyObservation(r.DailyObservation, time.Now()); err != nil {
		return r, err
	}
	r.snapshotSHA256 = qualityHash(b)
	return r, nil
}

func (d *dashboard) researchPageHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, d.renderPage(researchHTML))
}

// This endpoint reads a sanitized export and local flags only. Loading the
// page cannot start an experiment, query the broker or change trading controls.
func (d *dashboard) apiResearchHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	path := d.researchReportPath
	if path == "" {
		path = "research/platform-status.json"
	}
	report, err := loadResearchDashboard(path)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"readOnly": true, "available": false, "error": "research snapshot unavailable"})
		return
	}
	issues, uncertain, blocked := 0, 0, false
	if d.eng != nil {
		d.eng.mu.Lock()
		issues = len(d.eng.accountingIssues)
		uncertain = len(d.eng.uncertainTickers)
		blocked = d.eng.fillCheckpoint.blocked
		d.eng.mu.Unlock()
	}
	dailyStale, expectedDay := researchDailyFreshness(report.DailyObservation, time.Now())
	_ = json.NewEncoder(w).Encode(struct {
		ReadOnly                     bool                    `json:"readOnly"`
		Stale                        bool                    `json:"stale"`
		Report                       researchDashboardReport `json:"report"`
		AccountingIssues             int                     `json:"accountingIssues"`
		UncertainOrders              int                     `json:"uncertainOrders"`
		CheckpointBlocked            bool                    `json:"checkpointBlocked"`
		AccountingAvailable          bool                    `json:"accountingAvailable"`
		DailyObservationStale        *bool                   `json:"dailyObservationStale"`
		DailyObservationExpectedAsOf string                  `json:"dailyObservationExpectedAsOf"`
		DailyQuality                 researchQualityView     `json:"dailyQuality"`
		ResearchWorkflow             researchWorkView        `json:"researchWorkflow"`
	}{true, time.Since(report.GeneratedAt) > 24*time.Hour, report, issues, uncertain, blocked, d.eng != nil, dailyStale, expectedDay, d.researchQualityView(report), d.researchWorkView(report)})
}
