package main

import (
	"encoding/hex"
	"fmt"
	"math"
	"time"
)

// Optional observations remain read-only. They cannot grant a strategy release,
// change risk limits or authorize a broker operation.
type researchQualityLearning struct {
	Status             string                      `json:"status"`
	Reason             *string                     `json:"reason,omitempty"`
	ClassifierFitted   bool                        `json:"classifierFitted"`
	TrainingRows       int                         `json:"trainingRows"`
	RequiredRows       int                         `json:"requiredRows"`
	TrainingSessions   int                         `json:"trainingSessions"`
	EligibleBins       int                         `json:"eligibleBins"`
	ControlProbability *float64                    `json:"controlProbability,omitempty"`
	CalibrationReasons []researchCalibrationReason `json:"calibrationReasons"`
	Archived           bool                        `json:"archived,omitempty"`
	Caveat             string                      `json:"caveat,omitempty"`
}

type researchCalibrationReason struct {
	Group      int       `json:"group"`
	Known      int       `json:"known"`
	Unknown    int       `json:"unknown"`
	Reason     string    `json:"reason"`
	MeanNetRub *float64  `json:"meanNetRub"`
	CI95NetRub []float64 `json:"ci95NetRub"`
}

type researchCoverage struct {
	PublishedRows       int  `json:"publishedRows"`
	RawPortfolioRuns    int  `json:"rawPortfolioRuns"`
	SearchUpperBound    int  `json:"searchUpperBound"`
	ArchiveFullyIndexed bool `json:"archiveFullyIndexed"`
}

type researchEvidenceCheck struct {
	ID      string `json:"id"`
	Scope   string `json:"scope"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
	CodeID  string `json:"codeID,omitempty"`
}

func validResearchHash(value string) bool {
	b, err := hex.DecodeString(value)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == value
}

func finiteResearchValue(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func researchPeriodTime(value string) (time.Time, error) {
	if v, err := time.Parse("2006-01-02", value); err == nil {
		return v, nil
	}
	return time.Parse(time.RFC3339Nano, value)
}

func validateResearchDashboardEvidence(r researchDashboardReport) error {
	bad := func() error { return fmt.Errorf("invalid research evidence") }
	selectedKnown := r.Selected == "CASH"
	for _, e := range r.Experiments {
		if r.Selected != "" && (r.Selected == e.Candidate || r.Selected == e.ID) {
			selectedKnown = true
		}
	}
	if !selectedKnown || !validResearchHash(r.ProtocolSHA256) || !finiteResearchValue(r.CapitalRub) {
		return bad()
	}
	for _, e := range r.Experiments {
		from, err1 := researchPeriodTime(e.Period[0])
		until, err2 := researchPeriodTime(e.Period[1])
		if err1 != nil || err2 != nil || until.Before(from) || (e.PeriodEndExclusive && !until.After(from)) {
			return bad()
		}
		for _, v := range []float64{e.NetReturn, e.Drawdown, e.TurnoverRub, e.FeesRub, e.FrictionRub} {
			if !finiteResearchValue(v) {
				return bad()
			}
		}
		if e.ExpectancyRub != nil && !finiteResearchValue(*e.ExpectancyRub) {
			return bad()
		}
		if e.TurnoverRub < 0 || e.FeesRub < 0 || e.FrictionRub < 0 || (e.ProfitFactor != nil && (!finiteResearchValue(*e.ProfitFactor) || *e.ProfitFactor < 0)) {
			return bad()
		}
		if e.NetRub != nil {
			wanted := r.CapitalRub * e.NetReturn
			if !finiteResearchValue(*e.NetRub) || !finiteResearchValue(wanted) || math.Abs(*e.NetRub-wanted) > math.Max(1e-6, math.Abs(wanted)*1e-10) {
				return bad()
			}
		}
		for _, id := range []string{e.CodeID, e.DataID, e.ParametersID} {
			if id != "" && !validResearchHash(id) {
				return bad()
			}
		}
		switch e.EvidenceState {
		case "", "NOT_OOS", "FAILED_SIGNAL_REFERENCE", "INSUFFICIENT_EVIDENCE":
		default:
			return bad()
		}
	}
	if c := r.Coverage; c != nil {
		if c.PublishedRows != len(r.Experiments) || c.RawPortfolioRuns < 0 || c.SearchUpperBound < c.RawPortfolioRuns ||
			(c.ArchiveFullyIndexed && c.PublishedRows != c.RawPortfolioRuns) {
			return bad()
		}
	}
	if len(r.Checks) > 64 {
		return bad()
	}
	seen := map[string]bool{}
	for _, c := range r.Checks {
		if c.ID == "" || len(c.ID) > 128 || seen[c.ID] || c.Summary == "" || len(c.Summary) > 1024 || (c.CodeID != "" && !validResearchHash(c.CodeID)) {
			return bad()
		}
		seen[c.ID] = true
		switch c.Status {
		case "PASS", "FAIL", "NOT_RUN":
		default:
			return bad()
		}
		switch c.Scope {
		case "SOFTWARE", "SIGNALS", "LEDGER", "DATA", "OOS", "SANDBOX", "ECONOMICS":
		default:
			return bad()
		}
	}
	if q := r.QualityLearning; q != nil {
		if q.TrainingRows < 0 || q.RequiredRows <= 0 || q.TrainingSessions < 0 || q.EligibleBins < 0 || len(q.CalibrationReasons) > 64 {
			return bad()
		}
		if q.ControlProbability != nil && (!finiteResearchValue(*q.ControlProbability) || *q.ControlProbability < 0 || *q.ControlProbability > 1) {
			return bad()
		}
		groups := map[int]bool{}
		for _, c := range q.CalibrationReasons {
			if c.Group < 0 || groups[c.Group] || c.Known < 0 || c.Unknown < 0 || c.Reason == "" ||
				(c.MeanNetRub != nil && (!finiteResearchValue(*c.MeanNetRub) || c.Known == 0)) {
				return bad()
			}
			groups[c.Group] = true
			if c.CI95NetRub != nil && (len(c.CI95NetRub) != 2 || !finiteResearchValue(c.CI95NetRub[0]) || !finiteResearchValue(c.CI95NetRub[1]) || c.CI95NetRub[0] > c.CI95NetRub[1]) {
				return bad()
			}
		}
	}
	return nil
}
