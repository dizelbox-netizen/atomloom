package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func prospectiveViewFixture() researchProspectiveCatalog {
	zero, no, yes, days, budget := 0, false, true, 30, 6
	now := time.Now().UTC()
	through := now.Add(24 * time.Hour)
	return researchProspectiveCatalog{Schema: "prospective-native-catalog-status-v1", Status: "WAITING_FOR_PERIOD_COMPLETION",
		At: now, PolicySHA: strings.Repeat("a", 64), BlueprintSHA: strings.Repeat("b", 64), HypothesisID: "ORB-CF1-2026-11-11",
		Days: &days, Through: &through, Budget: &budget, Allow: &yes, Financial: &zero, Execution: &no, OOS: &no, Live: &no}
}

func TestProspectiveCatalogRejectsUnverifiedAuthorityScopeAndClock(t *testing.T) {
	for _, change := range []string{"valid", "authority", "missing_boolean", "budget", "days", "future", "late_wait", "ready_without_policy", "unknown", "review_allowed"} {
		t.Run(change, func(t *testing.T) {
			value := prospectiveViewFixture()
			switch change {
			case "authority":
				yes := true
				value.Execution = &yes
			case "missing_boolean":
				value.Allow = nil
			case "budget":
				n := 7
				value.Budget = &n
			case "days":
				n := 33
				value.Days = &n
			case "future":
				value.At = value.At.Add(time.Hour)
			case "late_wait":
				at := value.At.Add(-time.Hour)
				value.Through = &at
			case "ready_without_policy":
				value.Status = "READY_FOR_FINITE_FACTORY"
			case "unknown":
				value.Status = "LIVE_APPROVED"
			case "review_allowed":
				value.Status = "MATERIALIZATION_REVIEW_REQUIRED"
			}
			if validResearchProspective(&value, time.Now()) != (change == "valid") {
				t.Fatalf("%s: %+v", change, value)
			}
		})
	}
}

func TestProspectiveCatalogBindsStoredStatusAndPolicyBytes(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "research/lab-experiments/prospective-catalog/status.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	policy := []byte(`{"scope":"unit source"}`)
	policyPath := filepath.Join(root, "research/prospective-catalog-policy.json")
	if err := os.WriteFile(policyPath, policy, 0600); err != nil {
		t.Fatal(err)
	}
	value := prospectiveViewFixture()
	value.PolicySHA = fmtResearchHash(policy)
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	digest := fmtResearchHash(raw)
	if !readResearchProspective(root, digest, &value) {
		t.Fatal("verified status rejected")
	}
	if err := os.WriteFile(path, append(raw, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if readResearchProspective(root, digest, &value) {
		t.Fatal("changed status accepted")
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(policyPath, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if readResearchProspective(root, digest, &value) {
		t.Fatal("changed policy accepted")
	}
}

func TestProspectiveCatalogAcceptsConservativeInterruptedAndReadyStates(t *testing.T) {
	value := prospectiveViewFixture()
	no := false
	value.Status = "MATERIALIZATION_REVIEW_REQUIRED"
	value.Allow = &no
	value.Reason = "ValueError"
	value.BlueprintSHA = ""
	value.HypothesisID = ""
	value.Days = nil
	value.Through = nil
	value.Budget = nil
	if !validResearchProspective(&value, time.Now()) {
		t.Fatal("interrupted preparation cannot be represented")
	}
	value = prospectiveViewFixture()
	value.Status = "READY_FOR_FINITE_FACTORY"
	value.Automation = strings.Repeat("c", 64)
	through := value.At.Add(-time.Hour)
	value.Through = &through
	if !validResearchProspective(&value, time.Now()) {
		t.Fatal("verified ready state rejected")
	}
}
