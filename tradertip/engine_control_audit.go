package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/researchstore"
)

// An observation of a completed setter attempt, never an authorization or a
// record that the HTTP response reached its caller. Existing optional Sandbox
// recording supplies the session identity, hash chain, fsync and disk budget.
// No recorder means no historical claim; prior unrecorded changes stay unknown.
type executionControlObservation struct {
	Version                      int
	ID                           string
	Requested, Observed, Outcome string
	Checkpoint                   string
}

func executionControlMode(manual bool) string {
	if manual {
		return "manual"
	}
	return "auto"
}

type completedExecutionControlObservation struct {
	at    time.Time
	value *executionControlObservation
}

// Capture under control ownership, but never wait for a state lock on a
// cancelled command. A successful setter knows its own committed result.
func (e *Engine) captureExecutionControl(requested bool, result error) *completedExecutionControlObservation {
	if e.decisionAudit == nil {
		return nil
	}
	observation := &executionControlObservation{
		Version: 1, ID: uuid.NewString(), Requested: executionControlMode(requested),
		Observed: "unavailable", Outcome: "rejected", Checkpoint: "not_confirmed",
	}
	if result == nil {
		observation.Observed = observation.Requested
		observation.Outcome = "applied"
		observation.Checkpoint = "committed"
		if e.statePath == "" {
			observation.Checkpoint = "ephemeral"
		}
	} else if errors.Is(result, context.Canceled) || errors.Is(result, context.DeadlineExceeded) {
		observation.Outcome = "cancelled"
	}
	if result != nil && e.mu.TryLock() {
		observation.Observed = executionControlMode(e.manual)
		e.mu.Unlock()
	}
	return &completedExecutionControlObservation{at: time.Now().UTC(), value: observation}
}

// IO is deliberately outside manualControlMu and fillMu. A stalled optional
// recorder must not keep an earlier auto command from being revoked.
func (e *Engine) observeExecutionControl(captured *completedExecutionControlObservation) {
	if captured == nil {
		return
	}
	observation := captured.value
	if err := e.decisionAudit.writeControl(decisionAuditRecord{
		At: captured.at, Stage: "execution_control", ActionIndex: -1,
		Outcome: observation.Outcome, ExecutionControl: observation,
	}); err != nil {
		// The optional observer must not change the controller, checkpoint or
		// protection behavior. A failed journal cannot seal as complete evidence.
		log.Printf("[decision-audit] execution control observation unavailable; session is incomplete")
	}
}

func validateExecutionControlObservation(r decisionAuditRecord) error {
	o := r.ExecutionControl
	if o == nil || o.Version != 1 || r.Cycle != "" || r.ActionIndex != -1 || len(r.Actions) != 0 || r.Envelope != nil || r.Outcome != o.Outcome {
		return fmt.Errorf("invalid execution control observation scope")
	}
	id, err := uuid.Parse(o.ID)
	if err != nil || id == uuid.Nil || id.String() != o.ID {
		return fmt.Errorf("invalid execution control observation identity")
	}
	validMode := func(mode string) bool { return mode == "manual" || mode == "auto" }
	if !validMode(o.Requested) || !validMode(o.Observed) && !(o.Observed == "unavailable" && o.Outcome != "applied") {
		return fmt.Errorf("invalid execution control observation mode")
	}
	switch o.Outcome {
	case "applied":
		if o.Requested != o.Observed || o.Checkpoint != "committed" && o.Checkpoint != "ephemeral" {
			return fmt.Errorf("invalid applied execution control observation")
		}
	case "cancelled", "rejected":
		if o.Checkpoint != "not_confirmed" {
			return fmt.Errorf("rejected execution control cannot confirm checkpoint")
		}
	default:
		return fmt.Errorf("invalid execution control observation outcome")
	}
	return nil
}

// The existing offline reader validates the whole sealed session, including
// its decision cycles. This view grants no trading or checkpoint authority.
func runExecutionControlAuditCheck(args []string, out, _ io.Writer) error {
	f := flag.NewFlagSet("execution-control-audit-check", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	audit := f.String("audit", "", "sealed decision audit")
	expected := f.String("expected-audit-sha256", "", "independently expected audit identity")
	code := f.String("code-sha256", "", "independently expected code identity")
	mib := f.Int("max-mib", 256, "input budget, MiB, 1–1024")
	if f.Parse(args) != nil || f.NArg() != 0 || *audit == "" || !decisionValidHash(*expected) || !decisionValidHash(*code) || *mib < 1 || *mib > 1024 {
		return fmt.Errorf("pinned control audit, code and valid read budget required")
	}
	raw, err := researchstore.ReadFile(*audit, *mib<<20)
	if err != nil || researchstore.Hash(raw) != *expected {
		return fmt.Errorf("control audit unavailable or identity differs")
	}
	records, err := readDecisionAudit(bytes.NewReader(raw), int64(*mib)<<20)
	if err != nil {
		return fmt.Errorf("control audit is incomplete or invalid")
	}
	type observed struct {
		Sequence uint64
		At       time.Time
		Control  executionControlObservation
	}
	controls := []observed{}
	for _, record := range records {
		if record.CodeID != *code {
			return fmt.Errorf("control audit code differs")
		}
		if record.ExecutionControl != nil {
			controls = append(controls, observed{record.Sequence, record.At, *record.ExecutionControl})
		}
	}
	return json.NewEncoder(out).Encode(struct {
		Status, Scope, AuditSHA256, CodeSHA256                                      string
		ReadOnly                                                                    bool
		Controls                                                                    []observed
		FullModeHistory, CheckpointStateVerified, ExecutionAuthorized, LiveApproved bool
	}{
		Status: "VERIFIED_CONTROL_OBSERVATIONS", Scope: "recorded_setter_results_only",
		AuditSHA256: *expected, CodeSHA256: *code, ReadOnly: true, Controls: controls,
	})
}
