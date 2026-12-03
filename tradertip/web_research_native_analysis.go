package main

import (
	"encoding/json"
	"math"
	"path/filepath"
	"regexp"
	"time"

	"tradertip/internal/strictjson"
)

type researchNativeCell struct {
	Plan       string   `json:"plan"`
	Task       string   `json:"task"`
	Phase      string   `json:"phase"`
	Candidate  string   `json:"candidate"`
	DataKind   string   `json:"dataKind"`
	ResultSHA  string   `json:"resultSHA256"`
	Period     []string `json:"period"`
	Capital    *float64 `json:"capitalRub"`
	Net        *float64 `json:"netRub"`
	Return     *float64 `json:"netReturn"`
	ClosedNet  *float64 `json:"closedNetRub"`
	Commission *float64 `json:"paidCommissionRub"`
	Reference  *float64 `json:"sameFillClosedReferenceGrossRub"`
	Friction   *float64 `json:"modeledClosedFrictionRub"`
	Turnover   *float64 `json:"turnoverRub"`
	Drawdown   *float64 `json:"drawdown"`
	Trades     *int     `json:"trades"`
	PF         *float64 `json:"profitFactor"`
	PFState    string   `json:"profitFactorState"`
	Diagnosis  string   `json:"diagnosis"`
	Open       *int     `json:"openPositions"`
	Pending    *int     `json:"pendingOrders"`
}

type researchNativeAnalysis struct {
	Schema      string               `json:"schema"`
	ID          string               `json:"id"`
	EvidenceSHA string               `json:"evidenceSHA256"`
	CodeID      string               `json:"codeID"`
	Completed   *int                 `json:"completedCells"`
	Historical  *int                 `json:"historicalCells"`
	Synthetic   *int                 `json:"syntheticCells"`
	Independent *int                 `json:"independentObservations"`
	NewRuns     *int                 `json:"newFinancialRuns"`
	Decision    string               `json:"decision"`
	Training    *bool                `json:"trainingEligible"`
	Execution   *bool                `json:"executionAuthorized"`
	OOS         *bool                `json:"validatedOOS"`
	Live        *bool                `json:"liveApproved"`
	Cells       []researchNativeCell `json:"cells"`
}

var researchNativeAnalysisID = regexp.MustCompile(`^NA-[a-f0-9]{24}$`)

func validResearchNativeAnalysis(a *researchNativeAnalysis, work *researchNativeWork) bool {
	if a == nil || !validResearchNativeWork(work) || a.Schema != "native-performance-summary-v1" || !researchNativeAnalysisID.MatchString(a.ID) ||
		!validResearchHash(a.EvidenceSHA) || !validResearchHash(a.CodeID) || a.Completed == nil || *a.Completed != len(a.Cells) || len(a.Cells) > 64 || *a.Completed > *work.Attempts ||
		a.Historical == nil || *a.Historical < 0 || *a.Historical > *work.Historical || a.Synthetic == nil || *a.Synthetic < 0 || *a.Historical+*a.Synthetic != *a.Completed ||
		a.Independent == nil || *a.Independent != 0 || a.NewRuns == nil || *a.NewRuns != 0 || a.Decision != "NO_TRADE" ||
		!archiveFalse(a.Training) || !archiveFalse(a.Execution) || !archiveFalse(a.OOS) || !archiveFalse(a.Live) {
		return false
	}
	plans := map[string]bool{}
	for _, plan := range work.Plans {
		plans[plan.ID] = true
	}
	seen := map[string]bool{}
	historical := 0
	diagnoses := map[string]bool{"CENSORED_OPEN_EXPOSURE": true, "CASH_CONTROL": true, "NO_CLOSED_TRADES": true,
		"COSTS_EXHAUST_REFERENCE_GAIN": true, "NO_REFERENCE_GAIN_ON_SAME_FILLS": true,
		"POSITIVE_REALIZED_SAMPLE_REQUIRES_INDEPENDENT_EVIDENCE": true, "NONPOSITIVE_AFTER_COSTS": true}
	for _, c := range a.Cells {
		key := c.Plan + "/" + c.Task
		if !plans[c.Plan] || !researchTaskName.MatchString(c.Task) || !researchTaskName.MatchString(c.Candidate) || seen[key] || !validResearchHash(c.ResultSHA) ||
			(c.Phase != "DEVELOPMENT" && c.Phase != "WALK_FORWARD") || (c.DataKind != "SYNTHETIC" && c.DataKind != "PREVIOUSLY_VIEWED_HISTORY") ||
			len(c.Period) != 2 || !diagnoses[c.Diagnosis] || c.Trades == nil || *c.Trades < 0 || *c.Trades > 1000000 || c.Open == nil || *c.Open < 0 || *c.Open > 40 || c.Pending == nil || *c.Pending < 0 || *c.Pending > 80 {
			return false
		}
		from, err := time.Parse(time.RFC3339, c.Period[0])
		if err != nil {
			return false
		}
		until, err := time.Parse(time.RFC3339, c.Period[1])
		if err != nil || !until.After(from) || until.After(time.Now()) {
			return false
		}
		for _, value := range []*float64{c.Capital, c.Net, c.Return, c.ClosedNet, c.Commission, c.Reference, c.Friction, c.Turnover, c.Drawdown} {
			if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
				return false
			}
		}
		if *c.Capital <= 0 || *c.Commission < 0 || *c.Turnover < 0 || *c.Drawdown < 0 || *c.Drawdown > 1 || *c.Return < -1 || math.Abs(*c.Return - *c.Net / *c.Capital) > 1e-9 {
			return false
		}
		tolerance := math.Max(1e-7, *c.Capital*1e-12)
		if *c.Open == 0 && *c.Pending == 0 && (math.Abs(*c.ClosedNet-*c.Net) > tolerance || math.Abs(*c.ClosedNet+*c.Commission+*c.Friction-*c.Reference) > tolerance) {
			return false
		}
		switch c.Diagnosis {
		case "CENSORED_OPEN_EXPOSURE":
			if *c.Open == 0 && *c.Pending == 0 {
				return false
			}
		case "CASH_CONTROL", "NO_CLOSED_TRADES":
			if *c.Trades != 0 || *c.Open != 0 || *c.Pending != 0 {
				return false
			}
		case "COSTS_EXHAUST_REFERENCE_GAIN":
			if *c.Trades == 0 || *c.Reference <= 0 || *c.ClosedNet > 0 {
				return false
			}
		case "NO_REFERENCE_GAIN_ON_SAME_FILLS":
			if *c.Trades == 0 || *c.Reference > 0 {
				return false
			}
		case "POSITIVE_REALIZED_SAMPLE_REQUIRES_INDEPENDENT_EVIDENCE":
			if *c.Trades == 0 || *c.Reference <= 0 || *c.ClosedNet <= 0 {
				return false
			}
		case "NONPOSITIVE_AFTER_COSTS":
			if *c.Trades == 0 || *c.ClosedNet > 0 {
				return false
			}
		}
		switch c.PFState {
		case "finite":
			if c.PF == nil || math.IsNaN(*c.PF) || math.IsInf(*c.PF, 0) || *c.PF < 0 || *c.Trades == 0 {
				return false
			}
		case "no_closed_trades":
			if c.PF != nil || *c.Trades != 0 {
				return false
			}
		case "no_losses", "no_nonzero_outcomes":
			if c.PF != nil || *c.Trades == 0 {
				return false
			}
		default:
			return false
		}
		seen[key] = true
		if c.DataKind == "PREVIOUSLY_VIEWED_HISTORY" {
			historical++
		}
	}
	return historical == *a.Historical
}

func readResearchNativeAnalysis(root, digest string, expected *researchNativeAnalysis, work *researchNativeWork) bool {
	if !validResearchHash(digest) || !validResearchNativeAnalysis(expected, work) {
		return false
	}
	raw, err := readResearchLocal(filepath.Join(root, "research/lab-work/native-analysis/status.json"), 256<<10)
	if err != nil || strictjson.Check(raw) != nil || fmtResearchHash(raw) != digest {
		return false
	}
	var stored researchNativeAnalysis
	if json.Unmarshal(raw, &stored) != nil || !validResearchNativeAnalysis(&stored, work) {
		return false
	}
	a, _ := json.Marshal(stored)
	b, _ := json.Marshal(expected)
	return string(a) == string(b)
}
