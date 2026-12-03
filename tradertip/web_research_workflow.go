package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

type researchWorkTask struct {
	ID        string  `json:"id"`
	Role      string  `json:"role"`
	State     string  `json:"state"`
	Attempts  int     `json:"attempts"`
	ReportSHA *string `json:"report_sha256"`
}
type researchWorkView struct {
	Diagnostics     *researchWorkDiagnostics    `json:"diagnostics,omitempty"`
	Available       bool                        `json:"available"`
	Status          string                      `json:"status"`
	ObservedAt      *time.Time                  `json:"observedAt"`
	Stale           bool                        `json:"stale"`
	Tasks           []researchWorkTask          `json:"tasks"`
	Hypotheses      *int                        `json:"hypothesisCount"`
	ReadOnlyTrading bool                        `json:"readOnlyTrading"`
	Execution       bool                        `json:"executionAuthorized"`
	OOS             bool                        `json:"validatedOOS"`
	Live            bool                        `json:"liveApproved"`
	Native          *researchNativeWork         `json:"nativeResearch,omitempty"`
	Analysis        *researchNativeAnalysis     `json:"nativeAnalysis,omitempty"`
	Automation      *researchNativeAutomation   `json:"nativeAutomation,omitempty"`
	Prospective     *researchProspectiveCatalog `json:"prospectiveCatalog,omitempty"`
}

type researchNativePlan struct {
	ID    string `json:"id"`
	State string `json:"state"`
}
type researchNativeWork struct {
	Schema     string                 `json:"schema"`
	Status     string                 `json:"status"`
	Plans      []researchNativePlan   `json:"plans"`
	Processed  *int                   `json:"processedThisTick"`
	Attempts   *int                   `json:"nativeTaskAttempts"`
	Budget     *int                   `json:"nativeTaskBudget"`
	Historical *int                   `json:"historicalFinancialRunsTotal"`
	NewRuns    *int                   `json:"newFinancialRuns"`
	Execution  *bool                  `json:"executionAuthorized"`
	OOS        *bool                  `json:"validatedOOS"`
	Live       *bool                  `json:"liveApproved"`
	Cohorts    *researchCohortBudgets `json:"cohortBudgets,omitempty"`
}

type researchCohort struct {
	ID       string `json:"id"`
	Identity string `json:"identity"`
	Budget   *int   `json:"budget"`
	Attempts *int   `json:"attempts"`
}

type researchCohortBudgets struct {
	Cohorts      []researchCohort `json:"cohorts"`
	Active       string           `json:"activeCohortSHA256"`
	ActiveBudget *int             `json:"activeNativeTaskBudget"`
	ActiveUsed   *int             `json:"activeNativeTaskAttempts"`
	Remaining    *int             `json:"activeRemainingNativeSlots"`
	TotalBudget  *int             `json:"cumulativeNativeTaskBudget"`
	TotalUsed    *int             `json:"cumulativeNativeTaskAttempts"`
	ClosedUnused *int             `json:"closedUnusedNativeSlots"`
}

func validResearchCohortBudgets(c *researchCohortBudgets, work *researchNativeWork) bool {
	if c == nil || len(c.Cohorts) < 2 || len(c.Cohorts) > 64 ||
		c.ActiveBudget == nil || c.ActiveUsed == nil || c.Remaining == nil ||
		c.TotalBudget == nil || c.TotalUsed == nil || c.ClosedUnused == nil {
		return false
	}
	budget, used, closed := 0, 0, 0
	seen := map[string]bool{}
	for i, group := range c.Cohorts {
		if !researchTaskName.MatchString(group.ID) || !validResearchHash(group.Identity) || seen[group.Identity] ||
			group.Budget == nil || *group.Budget < 1 || *group.Budget > 64 || group.Attempts == nil || *group.Attempts < 0 || *group.Attempts > *group.Budget {
			return false
		}
		seen[group.Identity] = true
		budget += *group.Budget
		used += *group.Attempts
		if i < len(c.Cohorts)-1 {
			closed += *group.Budget - *group.Attempts
		}
	}
	active := c.Cohorts[len(c.Cohorts)-1]
	return budget == *work.Budget && used == *work.Attempts && *c.TotalBudget == budget && *c.TotalUsed == used &&
		c.Active == active.Identity && *c.ActiveBudget == *active.Budget && *c.ActiveUsed == *active.Attempts &&
		*c.Remaining == *active.Budget-*active.Attempts && *c.ClosedUnused == closed
}

func validResearchNativeWork(v *researchNativeWork) bool {
	if v == nil || v.Schema != "finite-native-research-plan-v1" || (v.Status != "BOUNDED_RESEARCH" && v.Status != "COHORT_BUDGET_EXHAUSTED") ||
		v.Processed == nil || *v.Processed < 0 || *v.Processed > 8 || v.Attempts == nil || *v.Attempts < 0 || v.Budget == nil || *v.Budget < 1 || *v.Budget > 64 || *v.Attempts > *v.Budget ||
		v.Historical == nil || *v.Historical < 0 || *v.Historical > *v.Attempts || v.NewRuns == nil || *v.NewRuns < 0 || *v.NewRuns > *v.Historical ||
		!archiveFalse(v.Execution) || !archiveFalse(v.OOS) || !archiveFalse(v.Live) || len(v.Plans) > 20 {
		return false
	}
	seen := map[string]bool{}
	for _, p := range v.Plans {
		if !researchTaskName.MatchString(p.ID) || seen[p.ID] || !map[string]bool{"REGISTERED": true, "COMPLETE": true, "REVIEW_REQUIRED": true}[p.State] {
			return false
		}
		seen[p.ID] = true
	}
	return v.Cohorts == nil || validResearchCohortBudgets(v.Cohorts, v)
}

func (d *dashboard) researchWorkView(report researchDashboardReport) researchWorkView {
	unknown := researchWorkView{Status: "UNKNOWN", ReadOnlyTrading: true, Tasks: []researchWorkTask{}}
	root := d.researchRoot
	if root == "" {
		root = "."
	}
	raw, err := readResearchLocal(filepath.Join(root, "research/lab-work/status.json"), 256<<10)
	if err != nil || strictjson.Check(raw) != nil {
		return unknown
	}
	var value struct {
		Schema         string                      `json:"schema"`
		Status         string                      `json:"status"`
		At             time.Time                   `json:"observed_at"`
		Snapshot       string                      `json:"input_snapshot_sha256"`
		Tasks          []researchWorkTask          `json:"tasks"`
		Hypotheses     *int                        `json:"hypothesis_count"`
		ReadOnly       *bool                       `json:"read_only_trading"`
		Financial      *int                        `json:"new_financial_runs"`
		Execution      *bool                       `json:"execution_authorized"`
		OOS            *bool                       `json:"validated_oos"`
		Live           *bool                       `json:"live_approved"`
		Native         *researchNativeWork         `json:"native_research"`
		NativeSHA      string                      `json:"native_status_sha256"`
		Analysis       *researchNativeAnalysis     `json:"native_analysis"`
		AnalysisSHA    string                      `json:"native_analysis_sha256"`
		Automation     *researchNativeAutomation   `json:"native_automation"`
		AutomationSHA  string                      `json:"native_automation_sha256"`
		Prospective    *researchProspectiveCatalog `json:"prospective_catalog"`
		ProspectiveSHA string                      `json:"prospective_catalog_sha256"`
	}
	if json.Unmarshal(raw, &value) != nil || (value.Schema != "bounded-research-workflow-v1" && value.Schema != "bounded-native-research-workflow-v2" && value.Schema != "bounded-native-analysis-workflow-v3") || value.At.IsZero() || value.At.After(time.Now().Add(time.Minute)) || value.ReadOnly == nil || !*value.ReadOnly || value.Financial == nil || *value.Financial < 0 || !archiveFalse(value.Execution) || !archiveFalse(value.OOS) || !archiveFalse(value.Live) || len(value.Tasks) > 100 {
		return unknown
	}
	if value.Schema == "bounded-native-research-workflow-v2" || value.Schema == "bounded-native-analysis-workflow-v3" {
		if !validResearchNativeWork(value.Native) || *value.Native.NewRuns != *value.Financial || !validResearchHash(value.NativeSHA) {
			return unknown
		}
		native, err := readResearchLocal(filepath.Join(root, "research/lab-experiments/status.json"), 256<<10)
		if err != nil || strictjson.Check(native) != nil || fmtResearchHash(native) != value.NativeSHA {
			return unknown
		}
		var stored researchNativeWork
		if json.Unmarshal(native, &stored) != nil || !validResearchNativeWork(&stored) {
			return unknown
		}
		a, _ := json.Marshal(stored)
		b, _ := json.Marshal(value.Native)
		if string(a) != string(b) {
			return unknown
		}
	} else if *value.Financial != 0 || value.Native != nil || value.NativeSHA != "" {
		return unknown
	}
	if value.Schema == "bounded-native-analysis-workflow-v3" {
		if !readResearchNativeAnalysis(root, value.AnalysisSHA, value.Analysis, value.Native) {
			return unknown
		}
	} else if value.Analysis != nil || value.AnalysisSHA != "" {
		return unknown
	}
	if value.Automation != nil {
		if value.Schema == "bounded-research-workflow-v1" || !readResearchNativeAutomation(root, value.AutomationSHA, value.Automation) ||
			!*value.Automation.Allow && value.Status != "FAILED" {
			return unknown
		}
	} else if value.AutomationSHA != "" {
		return unknown
	}
	if value.Prospective != nil {
		if value.Schema != "bounded-native-analysis-workflow-v3" || !readResearchProspective(root, value.ProspectiveSHA, value.Prospective) ||
			!*value.Prospective.Allow && value.Status != "FAILED" {
			return unknown
		}
		value.Prospective.Stale = time.Since(value.Prospective.At) > 30*time.Minute
	} else if value.ProspectiveSHA != "" {
		return unknown
	}
	if !map[string]bool{"OBSERVING": true, "WAITING_FOR_INPUTS": true, "FAILED": true}[value.Status] {
		return unknown
	}
	if value.Status == "OBSERVING" && value.Snapshot != report.snapshotSHA256 {
		return unknown
	}
	if value.Hypotheses != nil && (*value.Hypotheses < 0 || *value.Hypotheses > 100000) {
		return unknown
	}
	if value.Status == "OBSERVING" && (value.Hypotheses == nil || len(value.Tasks) == 0) {
		return unknown
	}
	roles := map[string]bool{"Market Researcher": true, "Performance Analyst": true, "Strategy Developer": true, "Time & Frequency Researcher": true, "Strategy Critic": true, "Experiment Evaluator": true}
	seen := make(map[string]bool)
	for _, task := range value.Tasks {
		if len(task.ID) != 28 || !strings.HasPrefix(task.ID, "JOB-") || !roles[task.Role] || seen[task.ID] || task.Attempts < 0 || task.Attempts > 1 || !map[string]bool{"QUEUED": true, "RUNNING": true, "COMPLETE": true, "FAILED": true, "WAITING_FOR_INPUTS": true}[task.State] || (task.ReportSHA != nil && !validResearchHash(*task.ReportSHA)) {
			return unknown
		}
		if _, err := hex.DecodeString(task.ID[4:]); err != nil || strings.ToLower(task.ID[4:]) != task.ID[4:] {
			return unknown
		}
		seen[task.ID] = true
		if (task.State == "COMPLETE" || task.State == "WAITING_FOR_INPUTS") && (task.ReportSHA == nil || task.Attempts != 1) {
			return unknown
		}
		if task.ReportSHA != nil {
			result, err := readResearchLocal(filepath.Join(root, "research/lab-work/results", task.ID, "report.json"), 256<<10)
			if err != nil || strictjson.Check(result) != nil || fmtResearchHash(result) != *task.ReportSHA {
				return unknown
			}
			var evidence struct {
				ID        string `json:"job_id"`
				Role      string `json:"role"`
				State     string `json:"status"`
				Financial *int   `json:"new_financial_runs"`
				Execution *bool  `json:"execution_authorized"`
				OOS       *bool  `json:"validated_oos"`
				Live      *bool  `json:"live_approved"`
			}
			if json.Unmarshal(result, &evidence) != nil || evidence.ID != task.ID || evidence.Role != task.Role || evidence.State != task.State || evidence.Financial == nil || *evidence.Financial != 0 || !archiveFalse(evidence.Execution) || !archiveFalse(evidence.OOS) || !archiveFalse(evidence.Live) {
				return unknown
			}
		}
	}
	return researchWorkView{Diagnostics: readResearchWorkDiagnostics(root, report, value.Tasks), Available: true, Status: value.Status, ObservedAt: &value.At, Stale: time.Since(value.At) > 30*time.Minute, Tasks: value.Tasks, Hypotheses: value.Hypotheses, ReadOnlyTrading: true, Native: value.Native, Analysis: value.Analysis, Automation: value.Automation, Prospective: value.Prospective}
}

func fmtResearchHash(raw []byte) string {
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}
