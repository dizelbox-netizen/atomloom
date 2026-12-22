package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/workspacecarry"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// workspaceNextCommand prepares a new sample for review without executing a
// plan. The result pin binds supplied bytes, not their provenance.
func workspaceNextCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) != 14 || (!queueCLIPath(args[1]) || args[1] == "-") || args[2] != "--expect-workspace" ||
		!formulaPin(args[3]) || args[4] != "--expect-plan" || !formulaPin(args[5]) ||
		args[6] != "--result" || (!queueCLIPath(args[7]) || args[7] == "-") ||
		args[8] != "--expect-result" || !formulaPin(args[9]) ||
		args[10] != "--output" || !formulaOptionPath(args[11]) ||
		args[12] != "--input" || !formulaOptionPath(args[13]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	formula, rawInputs, err := loadStudioWorkspace(args[1], args[3])
	if err != nil {
		return nil, err
	}
	p, err := textdsl.CompileWorkflowDocument([]byte(formula), al.Compiler{Atoms: atoms})
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if p.Hash() != args[5] {
		return nil, al.Reject(al.Conflict)
	}
	prepared, err := workspacecarry.Prepare(p, rawInputs, args[11], args[13])
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rawResult, err := readHubFile(args[7], al.MaxBytes)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	sum := sha256.Sum256(rawResult)
	if hex.EncodeToString(sum[:]) != args[9] {
		return nil, al.Reject(al.Conflict)
	}
	encoded, err := prepared.Carry(rawResult)
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(al.Inputs{
		"format": "atomloom.studio.workspace", "version": 1,
		"formula": formula, "inputs": encoded,
	})
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(out)+1 > al.MaxBytes {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return json.RawMessage(out), nil
}
