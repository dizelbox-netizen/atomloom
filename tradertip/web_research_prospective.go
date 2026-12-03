package main

import (
	"encoding/json"
	"path/filepath"
	"time"

	"tradertip/internal/strictjson"
)

type researchProspectiveCatalog struct {
	Schema       string     `json:"schema"`
	Status       string     `json:"status"`
	At           time.Time  `json:"observedAt"`
	PolicySHA    string     `json:"policySHA256"`
	BlueprintSHA string     `json:"blueprintSHA256,omitempty"`
	HypothesisID string     `json:"hypothesisID,omitempty"`
	Days         *int       `json:"plannedDays,omitempty"`
	Through      *time.Time `json:"requiredThrough,omitempty"`
	Budget       *int       `json:"nativeTaskBudget,omitempty"`
	Allow        *bool      `json:"allowNativeWork"`
	Automation   string     `json:"automationPolicySHA256,omitempty"`
	Reason       string     `json:"reason,omitempty"`
	Financial    *int       `json:"newFinancialRuns"`
	Execution    *bool      `json:"executionAuthorized"`
	OOS          *bool      `json:"validatedOOS"`
	Live         *bool      `json:"liveApproved"`
	Stale        bool       `json:"stale"`
}

func validResearchProspective(v *researchProspectiveCatalog, now time.Time) bool {
	if v == nil || v.Schema != "prospective-native-catalog-status-v1" || v.At.IsZero() || v.At.After(now.Add(time.Minute)) ||
		!validResearchHash(v.PolicySHA) || v.Allow == nil || v.Financial == nil || *v.Financial != 0 ||
		!archiveFalse(v.Execution) || !archiveFalse(v.OOS) || !archiveFalse(v.Live) {
		return false
	}
	states := map[string]bool{"WAITING_FOR_PERIOD_COMPLETION": true, "WAITING_FOR_CAPTURE": true, "WAITING_FOR_PARENT_REVIEW": true,
		"WAITING_FOR_NATIVE_BUDGET": true, "INPUT_REVIEW_REQUIRED": true, "COHORT_REVIEW_REQUIRED": true,
		"MATERIALIZATION_REVIEW_REQUIRED": true, "READY_FOR_FINITE_FACTORY": true}
	if !states[v.Status] {
		return false
	}
	halted := v.Status == "COHORT_REVIEW_REQUIRED" || v.Status == "MATERIALIZATION_REVIEW_REQUIRED"
	if *v.Allow == halted {
		return false
	}
	if v.Status == "MATERIALIZATION_REVIEW_REQUIRED" && v.BlueprintSHA == "" {
		return v.Reason != "" && len(v.Reason) <= 80 && v.Automation == "" && v.Days == nil && v.Through == nil && v.Budget == nil
	}
	if !validResearchHash(v.BlueprintSHA) || !researchTaskName.MatchString(v.HypothesisID) || v.Days == nil || *v.Days < 2 || *v.Days > 32 ||
		v.Budget == nil || *v.Budget != 6 || v.Through == nil || v.Through.IsZero() {
		return false
	}
	if v.Status == "WAITING_FOR_PERIOD_COMPLETION" && !v.At.Before(*v.Through) {
		return false
	}
	if v.Status == "READY_FOR_FINITE_FACTORY" {
		return validResearchHash(v.Automation) && !v.At.Before(*v.Through)
	}
	return v.Automation == ""
}

func readResearchProspective(root, digest string, expected *researchProspectiveCatalog) bool {
	if !validResearchHash(digest) || !validResearchProspective(expected, time.Now()) {
		return false
	}
	raw, err := readResearchLocal(filepath.Join(root, "research/lab-experiments/prospective-catalog/status.json"), 64<<10)
	if err != nil || strictjson.Check(raw) != nil || fmtResearchHash(raw) != digest {
		return false
	}
	var stored researchProspectiveCatalog
	if json.Unmarshal(raw, &stored) != nil || !validResearchProspective(&stored, time.Now()) {
		return false
	}
	a, _ := json.Marshal(stored)
	b, _ := json.Marshal(expected)
	if string(a) != string(b) {
		return false
	}
	policy, err := readResearchLocal(filepath.Join(root, "research/prospective-catalog-policy.json"), 1<<20)
	return err == nil && strictjson.Check(policy) == nil && fmtResearchHash(policy) == expected.PolicySHA
}
