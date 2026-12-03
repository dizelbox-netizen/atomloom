package main

import (
	"encoding/json"
	"path/filepath"

	"tradertip/internal/strictjson"
)

type researchNativeAutomation struct {
	Schema    string `json:"schema"`
	Status    string `json:"status"`
	New       *int   `json:"registeredThisTick"`
	Total     *int   `json:"registrations"`
	Limit     *int   `json:"maxRegistrations"`
	Allow     *bool  `json:"allowNativeWork"`
	PolicySHA string `json:"policySHA256"`
	SourceSHA string `json:"factorySourceSHA256"`
	Financial *int   `json:"newFinancialRuns"`
	Execution *bool  `json:"executionAuthorized"`
	OOS       *bool  `json:"validatedOOS"`
	Live      *bool  `json:"liveApproved"`
}

func validResearchNativeAutomation(v *researchNativeAutomation) bool {
	if v == nil || v.Schema != "native-plan-automation-v1" || !validResearchHash(v.PolicySHA) || !validResearchHash(v.SourceSHA) ||
		v.New == nil || *v.New < 0 || *v.New > 1 || v.Allow == nil || v.Financial == nil || *v.Financial != 0 ||
		!archiveFalse(v.Execution) || !archiveFalse(v.OOS) || !archiveFalse(v.Live) {
		return false
	}
	states := map[string]bool{"WAITING_FOR_CURRENT_REVIEW": true, "BLOCKED_BY_ENGINEERING_REVIEW": true, "NO_ELIGIBLE_NEW_STUDY": true,
		"AUTOMATION_BUDGET_EXHAUSTED": true, "NATIVE_COHORT_BUDGET_EXHAUSTED": true, "REGISTERED_ONE_BOUNDED_STUDY": true,
		"STUDY_ALREADY_REGISTERED": true, "REGISTRATION_REVIEW_REQUIRED": true, "POLICY_REVIEW_REQUIRED": true}
	if !states[v.Status] {
		return false
	}
	halted := v.Status == "REGISTRATION_REVIEW_REQUIRED" || v.Status == "POLICY_REVIEW_REQUIRED"
	if *v.Allow == halted {
		return false
	}
	if v.Status == "POLICY_REVIEW_REQUIRED" {
		return *v.New == 0 && v.Total == nil && v.Limit == nil
	}
	if v.Total == nil || v.Limit == nil || *v.Total < 0 || *v.Limit < 1 || *v.Limit > 8 || *v.Total > *v.Limit {
		return false
	}
	if v.Status == "REGISTERED_ONE_BOUNDED_STUDY" {
		return *v.New == 1 && *v.Total >= 1
	}
	if *v.New != 0 {
		return false
	}
	if v.Status == "AUTOMATION_BUDGET_EXHAUSTED" && *v.Total != *v.Limit {
		return false
	}
	if (v.Status == "STUDY_ALREADY_REGISTERED" || v.Status == "REGISTRATION_REVIEW_REQUIRED") && *v.Total == 0 {
		return false
	}
	return true
}

func readResearchNativeAutomation(root, digest string, expected *researchNativeAutomation) bool {
	if !validResearchHash(digest) || !validResearchNativeAutomation(expected) {
		return false
	}
	raw, err := readResearchLocal(filepath.Join(root, "research/lab-experiments/automation/status.json"), 256<<10)
	if err != nil || strictjson.Check(raw) != nil || fmtResearchHash(raw) != digest {
		return false
	}
	var stored researchNativeAutomation
	if json.Unmarshal(raw, &stored) != nil || !validResearchNativeAutomation(&stored) {
		return false
	}
	a, _ := json.Marshal(stored)
	b, _ := json.Marshal(expected)
	return string(a) == string(b)
}
