package main

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"strings"

	"tradertip/internal/strictjson"
)

// Published research facts never grant execution or training authority.
type researchStudyOutcome struct {
	Schema          string                 `json:"schema"`
	ID              string                 `json:"id"`
	Kind            string                 `json:"kind"`
	Disposition     string                 `json:"disposition"`
	EvidenceSHA256  string                 `json:"evidenceSHA256"`
	SourceID        string                 `json:"sourceID"`
	CodeID          string                 `json:"codeID"`
	SourceContextID string                 `json:"sourceContextID"`
	ParentCells     []researchStudyParent  `json:"parentCells"`
	PrimaryAttempts int                    `json:"primaryAttempts"`
	ReplayAttempts  int                    `json:"replayAttempts"`
	HistoricalRuns  int                    `json:"historicalPortfolioRuns"`
	NewRuns         *int                   `json:"newFinancialRuns"`
	Independent     *int                   `json:"independentObservations"`
	TestedRule      string                 `json:"testedRule"`
	Hypothesis      string                 `json:"hypothesis"`
	Scope           string                 `json:"scope"`
	StopRule        string                 `json:"stopRule"`
	NextAction      string                 `json:"nextAction"`
	Findings        []researchStudyFinding `json:"findings"`
	Decision        string                 `json:"decision"`
	OOS             *bool                  `json:"validatedOOS"`
	Live            *bool                  `json:"liveApproved"`
	Execution       *bool                  `json:"executionAuthorized"`
	Training        *bool                  `json:"trainingEligible"`
}

type researchStudyReference struct {
	Cycle    string `json:"cycle"`
	Evidence string `json:"evidence_sha256"`
	Review   string `json:"review_id"`
	Outcome  string `json:"outcome_id"`
	SHA      string `json:"outcome_sha256"`
}

func validResearchStudyReceipt(file string, raw []byte, report researchDashboardReport) bool {
	var receipt struct {
		Context string                   `json:"diagnostic_context_sha256"`
		Studies []researchStudyReference `json:"study_refs"`
		Count   int                      `json:"study_count"`
		NewRuns *int                     `json:"new_experiment_runs"`
	}
	if json.Unmarshal(raw, &receipt) != nil || !validResearchHash(receipt.Context) || receipt.Count < 1 || receipt.Count != len(report.ResearchOutcomes) || receipt.Count != len(receipt.Studies) || receipt.NewRuns == nil || *receipt.NewRuns != 0 {
		return false
	}
	context, err := readResearchLocal(filepath.Join(filepath.Dir(file), "diagnostic-context.json"), 4<<20)
	if err != nil || qualityHash(context) != receipt.Context || strictjson.Check(context) != nil {
		return false
	}
	var saved struct {
		Schema    string                   `json:"schema"`
		Studies   []researchStudyReference `json:"study_references"`
		Outcomes  []researchStudyOutcome   `json:"research_outcomes"`
		Decision  string                   `json:"decision"`
		Execution *bool                    `json:"execution_authorized"`
		OOS       *bool                    `json:"validated_oos"`
		Live      *bool                    `json:"live_approved"`
		Training  *bool                    `json:"training_eligible"`
	}
	if json.Unmarshal(context, &saved) != nil || saved.Schema != "research-evidence-context-v2" || saved.Decision != "NO_TRADE" || !archiveFalse(saved.Execution) || !archiveFalse(saved.OOS) || !archiveFalse(saved.Live) || !archiveFalse(saved.Training) || !reflect.DeepEqual(saved.Studies, receipt.Studies) || !reflect.DeepEqual(saved.Outcomes, report.ResearchOutcomes) {
		return false
	}
	for i, ref := range receipt.Studies {
		if ref.Outcome != saved.Outcomes[i].ID || !validResearchHash(ref.Evidence) || !validResearchHash(ref.SHA) || !strings.HasPrefix(ref.Cycle, "GO-") || len(ref.Cycle) != 27 || !strings.HasPrefix(ref.Review, "R-") || len(ref.Review) != 26 {
			return false
		}
	}
	return true
}

type researchStudyParent struct {
	From             string
	ObservationsHash string
	ParametersHash   string
	ResultHash       string
	Trades           int
	Until            string
	Window           string
}

type researchStudyFinding struct {
	Window   string  `json:"window"`
	NetRub   float64 `json:"netRub"`
	Trades   int     `json:"trades"`
	Drawdown float64 `json:"drawdown"`
}

func validateResearchStudies(r researchDashboardReport) error {
	bad := func() error { return fmt.Errorf("invalid registered study evidence") }
	if len(r.ResearchOutcomes) > 20 {
		return bad()
	}
	seen := map[string]bool{}
	for _, s := range r.ResearchOutcomes {
		relativeStudy := s.Kind == "CROSS_SECTIONAL_RELATIVE_STRENGTH"
		arm, scope, rule, hypothesis := "confirm_next_close", "ONE_FIXED_EXIT_ON_VIEWED_BASELINE_NOT_ALL_EXIT_RULES", "confirm_next_close", "ED-H1-RC1"
		if relativeStudy {
			arm, scope, rule, hypothesis = "relative", "ONE_FIXED_MARKET_SELECTION_ON_VIEWED_DATA_NOT_ALL_MOMENTUM_RULES", "rs1_relative_pool_transition", "RS1"
		}
		if s.Schema != "registered-study-outcome-v1" || s.ID == "" || len(s.ID) > 120 || seen[s.ID] || (s.Kind != "TECHNICAL_REVERSAL_EXIT" && !relativeStudy) || s.Disposition != "REJECTED_FIXED_BRANCH" || s.Decision != "NO_TRADE" || s.Scope != scope || s.TestedRule != rule || s.Hypothesis != hypothesis {
			return bad()
		}
		seen[s.ID] = true
		if s.PrimaryAttempts != 14 || s.ReplayAttempts != 2 || s.HistoricalRuns != 16 || s.NewRuns == nil || *s.NewRuns != 0 || s.Independent == nil || *s.Independent != 0 || !archiveFalse(s.OOS) || !archiveFalse(s.Live) || !archiveFalse(s.Execution) || !archiveFalse(s.Training) {
			return bad()
		}
		for _, hash := range []string{s.EvidenceSHA256, s.SourceID, s.CodeID, s.SourceContextID} {
			if !validResearchHash(hash) {
				return bad()
			}
		}
		if len(s.StopRule) == 0 || len(s.StopRule) > 4000 || len(s.NextAction) == 0 || len(s.NextAction) > 4000 || len(s.ParentCells) != 2 || len(s.Findings) != 2 {
			return bad()
		}
		// The parent object contains only ASCII strings and integers. This is
		// the same sorted-key compact JSON representation as the producer.
		raw, err := json.Marshal(s.ParentCells)
		if err != nil || qualityHash(append(raw, '\n')) != s.SourceContextID {
			return bad()
		}
		rows := 0
		for _, e := range r.Experiments {
			if e.Cycle == s.ID {
				rows++
				if e.CodeID != s.CodeID {
					return bad()
				}
			}
		}
		if rows != 16 {
			return bad()
		}
		for i, p := range s.ParentCells {
			if p.Window != []string{"A", "B"}[i] || !validResearchHash(p.ObservationsHash) || !validResearchHash(p.ParametersHash) || !validResearchHash(p.ResultHash) || p.Trades < 0 {
				return bad()
			}
			start, e1 := researchPeriodTime(p.From)
			end, e2 := researchPeriodTime(p.Until)
			if e1 != nil || e2 != nil || !end.After(start) {
				return bad()
			}
			finding := s.Findings[i]
			if finding.Window != p.Window || finding.Trades < 0 || !finiteResearchValue(finding.NetRub) || !finiteResearchValue(finding.Drawdown) || finding.Drawdown < 0 || finding.Drawdown > 1 {
				return bad()
			}
			matched := 0
			for _, e := range r.Experiments {
				if e.ID == strings.ToLower(s.ID)+"-run1-"+p.Window+"-"+arm && e.Cycle == s.ID {
					if e.NetRub == nil || math.Abs(*e.NetRub-finding.NetRub) > 1e-6 || e.Trades != finding.Trades || e.Drawdown != finding.Drawdown || e.Scenario != "base" || len(e.Period) != 2 || e.Period[0] != p.From || e.Period[1] != p.Until {
						return bad()
					}
					if relativeStudy && (p.Trades != finding.Trades || e.ArtifactSHA256 != p.ResultHash || e.ParametersID != p.ParametersHash) {
						return bad()
					}
					matched++
				}
			}
			if matched != 1 {
				return bad()
			}
		}
	}
	return nil
}
