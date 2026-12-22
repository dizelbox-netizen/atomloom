package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

// draftWorkspaceCommand packages a reviewed standalone canonical JSON document
// and one explicitly pinned sample into the existing Studio v1 format.
func draftWorkspaceCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 9 || args[0] != "draft-workspace" ||
		!queueCLIPath(args[1]) || args[1] == "-" || !queueCLIPath(args[2]) || args[2] == "-" ||
		args[3] != "--expect-file" || args[5] != "--expect-plan" || args[7] != "--expect-inputs" ||
		!formulaPin(args[4]) || !formulaPin(args[6]) || !formulaPin(args[8]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, err := readHubFile(args[1], hubWorkspaceFormulaBytes)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != args[4] {
		return nil, al.Reject(al.Conflict)
	}
	plan, err := (al.Compiler{Atoms: atoms}).CompileJSON(raw)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if err := plan.RequirePure(); err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	canonical := plan.Canonical()
	if !bytes.Equal(raw, canonical) &&
		!(len(raw) == len(canonical)+1 && raw[len(raw)-1] == '\n' && bytes.Equal(raw[:len(raw)-1], canonical)) {
		return nil, al.Reject(al.Invalid)
	}
	if plan.Hash() != args[6] {
		return nil, al.Reject(al.Conflict)
	}
	if len(plan.Explain().Nodes) > hubWorkspaceSteps {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	// Only open the sample after the reviewed source and plan are admitted.
	input, err := readHubFile(args[2], hubWorkspaceInputsBytes)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	sum = sha256.Sum256(input)
	if hex.EncodeToString(sum[:]) != args[8] {
		return nil, al.Reject(al.Conflict)
	}
	decoded, err := al.Decode(input)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	sample, ok := decoded.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	result, err := (&routeWorkspacePlan{source: string(raw), plan: plan}).workspace(ctx, sample, input)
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
