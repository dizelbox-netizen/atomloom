package proactive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const draftMaxBytes = 16 << 20

type DraftReceipt struct {
	ID                  string `json:"id"`
	Status              string `json:"status"`
	Rules               int    `json:"rules"`
	ExecutionAuthorized bool   `json:"executionAuthorized"`
	ValidatedOOS        bool   `json:"validatedOOS"`
	LiveApproved        bool   `json:"liveApproved"`
}

// SaveRulesDraft retains rejected and accepted research reports alike. Drafts
// never share the startup settings path; a statistical label is not a release.
func SaveRulesDraft(dataDir string, rep *BranchMinReport) error {
	_, err := SaveRulesDraftArtifact(dataDir, rep)
	return err
}
func SaveRulesDraftArtifact(dataDir string, rep *BranchMinReport) (*DraftReceipt, error) {
	fail := func(reason string) (*DraftReceipt, error) { return nil, fmt.Errorf("proactive draft: %s", reason) }
	if rep == nil {
		return fail("REPORT_MISSING")
	}
	report, err := json.Marshal(rep)
	if err != nil || len(report) > draftMaxBytes {
		return fail("REPORT_ENCODING_OR_BUDGET")
	}
	var owned BranchMinReport
	if json.Unmarshal(report, &owned) != nil {
		return fail("REPORT_DECODING")
	}
	confirmed := []Rule{}
	for _, r := range owned.Rules {
		if !strings.HasPrefix(r.Verdict, "ПРОШЕЛ ГЕЙТ") {
			continue
		}
		rule := Rule{Name: r.Name, State: r.State, Action: r.Action, Horizon: r.Horizon}
		if r.Param != "" {
			k, v, e := parseParam(r.Param)
			if e != nil || k != "scale_pct" {
				return fail("UNSUPPORTED_RULE_PARAMETER")
			}
			rule.ScalePct = v
		}
		confirmed = append(confirmed, rule)
	}
	// Reuse the strict executable shape validator without granting activation.
	check, _ := json.Marshal(map[string]any{"schema": RulesSchema, "rules": confirmed})
	if _, err = DecodeSettings(check, false); err != nil {
		return fail("INVALID_CANDIDATE_RULE")
	}
	reportSum := sha256.Sum256(report)
	doc := struct {
		Schema              string          `json:"schema"`
		Scope               string          `json:"scope"`
		ReportSHA256        string          `json:"reportSHA256"`
		Report              json.RawMessage `json:"report"`
		Candidates          []Rule          `json:"candidates"`
		TrainingEligible    bool            `json:"trainingEligible"`
		ExecutionAuthorized bool            `json:"executionAuthorized"`
		ValidatedOOS        bool            `json:"validatedOOS"`
		LiveApproved        bool            `json:"liveApproved"`
	}{Schema: "proactive-rule-draft-v1", Scope: "research_only", ReportSHA256: hex.EncodeToString(reportSum[:]), Report: report, Candidates: confirmed}
	raw, err := json.Marshal(doc)
	raw = append(raw, '\n')
	if err != nil || len(raw) > draftMaxBytes {
		return fail("DOCUMENT_ENCODING_OR_BUDGET")
	}
	sum := sha256.Sum256(raw)
	id := hex.EncodeToString(sum[:])
	parent := filepath.Join(dataDir, "tune", "proactive-drafts")
	if _, _, err = inspectRegistryPath(parent, true); err != nil || !prepareRegistryDirectory(parent, defaultRegistryIO()) {
		return fail("DIRECTORY_UNAVAILABLE_OR_UNSAFE")
	}
	path := filepath.Join(parent, id+".json")
	if _, _, err = inspectRegistryPath(path, true); err != nil {
		return fail("UNSAFE_DESTINATION")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		existing, _, e := readSettingsSourceLimit(path, draftMaxBytes)
		if e != nil || !bytes.Equal(raw, existing) {
			return fail("EXISTING_ARTIFACT_DIFFERS")
		}
	} else {
		if err != nil {
			return fail("CREATE_FAILED")
		}
		n, writeErr := f.Write(raw)
		var syncErr error
		if writeErr == nil && n == len(raw) {
			syncErr = f.Sync()
		}
		closeErr := f.Close()
		if writeErr != nil || n != len(raw) || syncErr != nil || closeErr != nil {
			return fail("WRITE_SYNC_OR_CLOSE_FAILED")
		}
	}
	if syncRegistryDir(parent) != nil {
		return fail("DIRECTORY_SYNC_FAILED")
	}
	return &DraftReceipt{ID: id, Status: "RESEARCH_ONLY", Rules: len(confirmed)}, nil
}
