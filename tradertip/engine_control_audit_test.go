package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

func TestControlAuditCheckpointFailureAndEphemeralModesAreDistinguished(t *testing.T) {
	j, path := testDecisionJournal(t)
	blocker := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocker, []byte("synthetic marker"), 0600); err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, filepath.Join(blocker, "engine.json"), &fakeBroker{}, nil)
	e.decisionAudit = &engineDecisionAudit{journal: j}
	if err := e.SetManualContext(context.Background(), false); err == nil || !e.Manual() {
		t.Fatal("failed storage resumed automatic mode", err)
	}
	e = &Engine{decisionAudit: &engineDecisionAudit{journal: j}}
	if err := e.SetManualContext(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if err := e.SetManualContext(nil, false); err == nil {
		t.Fatal("nil context accepted")
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if bytes.Contains(raw, []byte(blocker)) || bytes.Contains(raw, []byte("synthetic marker")) {
		t.Fatal("private storage details escaped into control evidence")
	}
	records, err := readDecisionAudit(bytes.NewReader(raw), 2<<20)
	if err != nil || len(records) != 5 {
		t.Fatal("control results not readable", len(records), err)
	}
	first, second, third := records[1].ExecutionControl, records[2].ExecutionControl, records[3].ExecutionControl
	if first.Outcome != "rejected" || first.Checkpoint != "not_confirmed" || first.Observed != "manual" || second.Checkpoint != "ephemeral" || second.Outcome != "applied" || third.Outcome != "rejected" {
		t.Fatal("control evidence fabricated a durable commit", first, second, third)
	}
}

func TestControlAuditFailureDoesNotChangeOwnerControlOrSealEvidence(t *testing.T) {
	f := &decisionFailFile{fail: true}
	j := &decisionAuditJournal{file: f, session: uuid.NewString(), codeID: decisionTestCode, limit: 1 << 20}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.decisionAudit = &engineDecisionAudit{journal: j}
	for _, manual := range []bool{true, false} {
		if err := e.SetManualContext(context.Background(), manual); err != nil || e.Manual() != manual {
			t.Fatal("optional recording changed owner control behavior", err)
		}
		r := recoveryEngine(t, path, &fakeBroker{}, nil)
		r.RestoreState()
		if r.Manual() != manual || r.requiresReconciliation() {
			t.Fatal("observer changed committed checkpoint or risk state")
		}
	}
	f.fail = false
	if j.Err() == nil || j.Close() == nil || f.Len() != 0 {
		t.Fatal("failed observer sealed missing events as complete")
	}
}

func TestControlAuditConcurrentModeChangesAndDecisionCycles(t *testing.T) {
	j, path := testDecisionJournal(t)
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
	e.decisionAudit = &engineDecisionAudit{journal: j}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, manual := range []bool{true, false} {
				if err := e.SetManualContext(context.Background(), manual); err != nil {
					t.Error(err)
				}
			}
			writeDecisionTestCycle(t, j)
		}()
	}
	wg.Wait()
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	records, err := readDecisionAudit(bytes.NewReader(raw), 2<<20)
	if err != nil {
		t.Fatal("concurrent observations broke the session", err)
	}
	controls := 0
	for _, record := range records {
		if record.ExecutionControl != nil {
			controls++
		}
	}
	if controls != 16 {
		t.Fatal("lost a control observation", controls)
	}
}

func TestControlAuditRejectsRehashedInvalidObservations(t *testing.T) {
	mutations := map[string]func(*decisionAuditRecord){
		"missing payload":        func(r *decisionAuditRecord) { r.ExecutionControl = nil },
		"future version":         func(r *decisionAuditRecord) { r.ExecutionControl.Version++ },
		"bad identity":           func(r *decisionAuditRecord) { r.ExecutionControl.ID = "not-a-uuid" },
		"missing requested mode": func(r *decisionAuditRecord) { r.ExecutionControl.Requested = "" },
		"missing observed mode":  func(r *decisionAuditRecord) { r.ExecutionControl.Observed = "" },
		"unknown outcome":        func(r *decisionAuditRecord) { r.ExecutionControl.Outcome = "allowed"; r.Outcome = "allowed" },
		"missing checkpoint":     func(r *decisionAuditRecord) { r.ExecutionControl.Checkpoint = "" },
		"rejected commit":        func(r *decisionAuditRecord) { r.ExecutionControl.Outcome = "rejected"; r.Outcome = "rejected" },
		"wrong applied mode":     func(r *decisionAuditRecord) { r.ExecutionControl.Observed = "auto" },
		"top level outcome":      func(r *decisionAuditRecord) { r.Outcome = "cancelled" },
		"cycle scope":            func(r *decisionAuditRecord) { r.Cycle = "unowned-cycle" },
		"action scope":           func(r *decisionAuditRecord) { r.ActionIndex = 0 },
		"actions":                func(r *decisionAuditRecord) { r.Actions = []Action{{Ticker: "SBER"}} },
		"other stage":            func(r *decisionAuditRecord) { r.Stage = "session_end" },
		"adaptive scope":         func(r *decisionAuditRecord) { r.AdaptiveSizingVersion = 1 },
		"duplicate identity":     func(*decisionAuditRecord) {},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			j, path := testDecisionJournal(t)
			r := decisionAuditRecord{Stage: "execution_control", ActionIndex: -1, Outcome: "applied", ExecutionControl: &executionControlObservation{
				Version: 1, ID: uuid.NewString(), Requested: "manual", Observed: "manual", Outcome: "applied", Checkpoint: "committed",
			}}
			mutate(&r)
			if err := j.write(r); err != nil {
				t.Fatal(err)
			}
			if name == "duplicate identity" {
				if err := j.write(r); err != nil {
					t.Fatal(err)
				}
			}
			if err := j.Close(); err != nil {
				t.Fatal(err)
			}
			raw, _ := os.ReadFile(path)
			if records, err := readDecisionAudit(bytes.NewReader(raw), 2<<20); err == nil || records != nil {
				t.Fatal("invalid observation accepted despite a freshly valid hash chain")
			}
		})
	}
}

func TestControlAuditActualCycleRetainsParameterEvidence(t *testing.T) {
	dir := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, filepath.Join(dir, "engine.json"), br, nil)
	audit := filepath.Join(dir, "audit")
	if err := configureDecisionAudit(e, audit, decisionParametersCode(), 2<<20); err != nil {
		t.Fatal(err)
	}
	if err := e.SetManualContext(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if err := e.SetManualContext(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	events, err := os.ReadFile(filepath.Join(audit, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := os.ReadFile(filepath.Join(audit, "parameter-profiles.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 2<<20); err != nil || len(result.Bindings) != 1 {
		t.Fatal("control observations damaged original cycle/parameter evidence", err)
	}
	if br.buys != 0 || br.sells != 0 {
		t.Fatal("HOLD fixture changed exposure")
	}
	args := []string{"--audit", filepath.Join(audit, "events.jsonl"), "--expected-audit-sha256", researchstore.Hash(events), "--code-sha256", decisionParametersCode()}
	var out, stderr bytes.Buffer
	if err := runExecutionControlAuditCheck(args, &out, &stderr); err != nil {
		t.Fatal(err)
	}
	var shown struct {
		Status                                                                                string
		ReadOnly, FullModeHistory, CheckpointStateVerified, ExecutionAuthorized, LiveApproved bool
		Controls                                                                              []json.RawMessage
	}
	if json.Unmarshal(out.Bytes(), &shown) != nil || shown.Status != "VERIFIED_CONTROL_OBSERVATIONS" || !shown.ReadOnly || len(shown.Controls) != 2 || shown.FullModeHistory || shown.CheckpointStateVerified || shown.ExecutionAuthorized || shown.LiveApproved || stderr.Len() != 0 {
		t.Fatal("control view fabricated complete history or authority", out.String())
	}
	if export := os.Getenv("TRADERTIP_CONTROL_AUDIT_EXPORT"); export != "" {
		if err := os.Mkdir(export, 0700); err != nil {
			t.Fatal(err)
		}
		marker, _ := json.Marshal(map[string]any{"syntheticFixture": true, "codeID": decisionParametersCode(), "auditSHA256": researchstore.Hash(events), "profilesSHA256": researchstore.Hash(profiles)})
		for name, raw := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles, "control-result.json": out.Bytes(), "fixture.json": marker} {
			if err := os.WriteFile(filepath.Join(export, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestControlAuditCLIRejectsUnpinnedAndInvalidInputsWithoutEcho(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"--token=PRIVATE_SYNTHETIC_DO_NOT_ECHO"},
		{"--max-mib=PRIVATE_SYNTHETIC_DO_NOT_ECHO"},
		{"--audit=PRIVATE_SYNTHETIC_DO_NOT_ECHO"},
		{"--audit=PRIVATE_SYNTHETIC_DO_NOT_ECHO", "--expected-audit-sha256", decisionTestCode, "--code-sha256", decisionTestCode},
	} {
		var out, stderr bytes.Buffer
		err := runExecutionControlAuditCheck(args, &out, &stderr)
		if err == nil || out.Len() != 0 || stderr.Len() != 0 || strings.Contains(err.Error(), "PRIVATE_SYNTHETIC_DO_NOT_ECHO") {
			t.Fatal("bad diagnostic input accepted or echoed", err, out.String(), stderr.String())
		}
	}
}

func TestControlAuditCLIPinsAndIncompleteSessions(t *testing.T) {
	j, path := testDecisionJournal(t)
	e := &Engine{decisionAudit: &engineDecisionAudit{journal: j}}
	if err := e.SetManualContext(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	unsealed, _ := os.ReadFile(path)
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	sealed, _ := os.ReadFile(path)
	for _, kind := range []string{"valid", "wrong pin", "wrong code", "unsealed", "changed", "symlink", "bad budget"} {
		t.Run(kind, func(t *testing.T) {
			input := filepath.Join(t.TempDir(), "audit.jsonl")
			raw := sealed
			if kind == "unsealed" {
				raw = unsealed
			}
			if kind == "changed" {
				raw = bytes.Replace(sealed, []byte(`"Requested":"manual"`), []byte(`"Requested":"auto"`), 1)
			}
			if err := os.WriteFile(input, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if kind == "symlink" {
				link := input + "-link"
				if err := os.Symlink(input, link); err != nil {
					t.Fatal(err)
				}
				input = link
			}
			pin, code := researchstore.Hash(raw), decisionTestCode
			if kind == "wrong pin" {
				pin = strings.Repeat("0", 64)
			}
			if kind == "wrong code" {
				code = strings.Repeat("0", 64)
			}
			args := []string{"--audit", input, "--expected-audit-sha256", pin, "--code-sha256", code}
			if kind == "bad budget" {
				args = append(args, "--max-mib=0")
			}
			var out, stderr bytes.Buffer
			err := runExecutionControlAuditCheck(args, &out, &stderr)
			if (err == nil) != (kind == "valid") || stderr.Len() != 0 || err != nil && out.Len() != 0 {
				t.Fatal("offline read boundary misclassified audit", kind, err, out.String())
			}
			after, _ := os.ReadFile(input)
			if !bytes.Equal(raw, after) {
				t.Fatal("read-only check changed input")
			}
		})
	}
}
