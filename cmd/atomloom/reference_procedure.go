package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func referenceProcedureRead(path, pin string, cap int64) ([]byte, error) {
	if !queueCLIPath(path) || path == "-" || !formulaPin(pin) {
		return nil, al.Reject(al.Invalid)
	}
	b, e := readHubFile(path, cap)
	if e != nil {
		return nil, e
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != pin {
		return nil, al.Reject(al.Conflict)
	}
	return b, nil
}
func referenceProcedureCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	v, e := referenceProcedure(ctx, s, args)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	return v, nil
}
func referenceProcedure(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(args) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	cmd := args[0]
	if cmd == "reference-procedure-prepare" {
		if len(args) != 11 || args[5] != "--expect-plan" || args[7] != "--id" || args[9] != "--version" || !formulaPin(args[6]) || !lab.ValidReferenceProcedureIdentity(args[8], args[10]) || !queueCLIPath(args[3]) || args[3] == "-" || !formulaPin(args[4]) {
			return nil, al.Reject(al.Invalid)
		}
		raw, e := referenceProcedureRead(args[1], args[2], lab.MaxReferenceArtifactBytes)
		if e != nil {
			return nil, e
		}
		frozen, e := lab.OpenReferenceDraft(s, raw, args[2])
		if e != nil {
			return nil, e
		}
		if e = frozen.RequireSourceBoundPlan(args[6]); e != nil {
			return nil, e
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		fresh, e := referenceProcedureRead(args[3], args[4], lab.MaxReferenceProcedureFreshBytes)
		if e != nil {
			return nil, e
		}
		capsule, _, e := frozen.PrepareProcedure(ctx, args[2], args[6], args[8], args[10], fresh, args[4])
		if e != nil {
			return nil, e
		}
		// Exact canonical bytes, no stdout newline or encoder re-encoding.
		return renderedText(capsule), nil
	}
	if len(args) < 6 || args[2] != "--sha256" || args[4] != "--expect-plan" || !formulaPin(args[5]) {
		return nil, al.Reject(al.Invalid)
	}
	switch cmd {
	case "reference-procedure-inspect":
		if len(args) != 6 {
			return nil, al.Reject(al.Invalid)
		}
	case "reference-procedure-workspace", "reference-procedure-run":
		expected := "--sample"
		pin := "--expect-sample"
		if cmd == "reference-procedure-run" {
			expected, pin = "--input", "--expect-input"
		}
		if len(args) != 10 || args[6] != expected || args[8] != pin || !queueCLIPath(args[7]) || args[7] == "-" || !formulaPin(args[9]) {
			return nil, al.Reject(al.Invalid)
		}
	default:
		return nil, al.Reject(al.Invalid)
	}
	raw, e := referenceProcedureRead(args[1], args[3], lab.MaxReferenceProcedureBytes)
	if e != nil {
		return nil, e
	}
	procedure, e := lab.OpenReferenceProcedure(ctx, s, raw, args[3], args[5])
	if e != nil {
		return nil, e
	}
	id, e := procedure.Identity()
	if e != nil {
		return nil, e
	}
	if cmd == "reference-procedure-inspect" {
		return id, nil
	}
	// Before sample/input I/O, recompile the exact admitted canonical document
	// against the trusted live snapshot, enforce aggregate purity and bounds.
	if len(id.Document) > hubWorkspaceFormulaBytes {
		return nil, al.Reject(al.Limit)
	}
	plan, e := (al.Compiler{Atoms: s}).CompileJSON(id.Document)
	if e != nil {
		return nil, e
	}
	if e = plan.RequirePure(); e != nil {
		return nil, e
	}
	if plan.Hash() != args[5] {
		return nil, al.Reject(al.Conflict)
	}
	if len(plan.Explain().Nodes) > hubWorkspaceSteps {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	cap := int64(hubWorkspaceInputsBytes)
	if cmd == "reference-procedure-run" {
		cap = 256 << 10
	}
	input, e := referenceProcedureRead(args[7], args[9], cap)
	if e != nil {
		return nil, e
	}
	v, e := al.Decode(input)
	if e != nil {
		return nil, e
	}
	in, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if cmd == "reference-procedure-workspace" {
		result, e := (&routeWorkspacePlan{source: string(id.Document), plan: plan}).workspace(ctx, in, input)
		if e != nil {
			return nil, e
		}
		b, e := json.Marshal(result)
		if e != nil || len(b)+1 > al.MaxBytes {
			return nil, al.Reject(al.Limit)
		}
		return result, nil
	}
	if e = plan.ValidateInputs(in); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	outputs, e := plan.Execute(ctx, in, al.Limits{Steps: 1024, Bytes: 1 << 20, Timeout: 2 * time.Second, Workers: 1})
	if e != nil {
		return nil, e
	}
	out := al.Inputs{"schema": 1, "status": "executed_reference_procedure", "id": id.ID, "version": id.Version, "procedure_sha256": id.ProcedureSHA256, "plan_sha256": id.PlanSHA256, "input_sha256": args[9], "outputs": outputs}
	b, e := json.Marshal(out)
	if e != nil || len(b)+1 > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
