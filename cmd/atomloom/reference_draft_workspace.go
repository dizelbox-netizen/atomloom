package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// referenceDraftWorkspaceCommand turns a source-bound, separately pinned
// reference draft into an ordinary editable Studio Workspace only after
// successful fresh verification. The independently pinned editor sample
// is type-checked, not executed. Nothing is installed or dispatched.
func referenceDraftWorkspaceCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 9 || args[0] != "reference-draft-workspace" || args[7] != "--expect-plan" {
		return nil, al.Reject(al.Invalid)
	}
	for _, i := range []int{1, 3, 5} {
		if !queueCLIPath(args[i]) || args[i] == "-" {
			return nil, al.Reject(al.Invalid)
		}
	}
	for _, i := range []int{2, 4, 6, 8} {
		if !formulaPin(args[i]) {
			return nil, al.Reject(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, err := readHubFile(args[1], lab.MaxReferenceArtifactBytes)
	if err != nil {
		return nil, err
	}
	frozen, err := lab.OpenReferenceDraft(atoms, raw, args[2])
	if err != nil {
		return nil, err
	}
	// Refuse stale plan or insufficient source provenance before fresh I/O.
	if err = frozen.RequireSourceBoundPlan(args[8]); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	readPinned := func(path, pin string, limit int64) ([]byte, error) {
		b, err := readHubFile(path, limit)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:]) != pin {
			return nil, al.Reject(al.Conflict)
		}
		return b, nil
	}
	freshRaw, err := readPinned(args[3], args[4], 1<<20)
	if err != nil {
		return nil, err
	}
	freshValue, err := al.Decode(freshRaw)
	if err != nil {
		return nil, err
	}
	fresh, err := referenceHoldout(freshValue)
	if err != nil {
		return nil, err
	}
	_, document, err := frozen.VerifySourceBoundDocument(ctx, args[8], fresh)
	if err != nil {
		return nil, err
	}
	// Reuse normal Studio closure admission. No additional Apply calls.
	if len(document) > hubWorkspaceFormulaBytes {
		return nil, al.Reject(al.Limit)
	}
	plan, err := (al.Compiler{Atoms: atoms}).CompileJSON(document)
	if err != nil {
		return nil, err
	}
	if err = plan.RequirePure(); err != nil {
		return nil, err
	}
	if plan.Hash() != args[8] {
		return nil, al.Reject(al.Conflict)
	}
	if len(plan.Explain().Nodes) > hubWorkspaceSteps {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	// Only now read the caller's explicitly selected editor sample.
	input, err := readPinned(args[5], args[6], hubWorkspaceInputsBytes)
	if err != nil {
		return nil, err
	}
	decoded, err := al.Decode(input)
	if err != nil {
		return nil, err
	}
	sample, ok := decoded.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	result, err := (&routeWorkspacePlan{source: string(document), plan: plan}).workspace(ctx, sample, input)
	if err != nil {
		return nil, err
	}
	wire, err := json.Marshal(result)
	if err != nil || len(wire)+1 > al.MaxBytes {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return result, nil
}
