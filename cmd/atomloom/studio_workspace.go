package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/workspacejob"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// studioWorkspaceCommand consumes a local transport file, never authority,
// installed packs, connectors, credentials, or a live Studio profile.
func studioWorkspaceCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	if len(args) < 2 || !formulaOptionPath(args[1]) {
		return nil, al.Reject(al.Invalid)
	}
	run := args[0] == "run-workspace"
	used := 2
	if run {
		if len(args) < 4 || args[2] != "--expect-plan" || !formulaPin(args[3]) {
			return nil, al.Reject(al.Invalid)
		}
		used = 4
	}
	var expectedWorkspace string
	if len(args) != used {
		if len(args) != used+2 || args[used] != "--expect-workspace" || !formulaPin(args[used+1]) {
			return nil, al.Reject(al.Invalid)
		}
		expectedWorkspace = args[used+1]
	}
	formula, inputs, err := loadStudioWorkspace(args[1], expectedWorkspace)
	if err != nil {
		return nil, err
	}
	plan, err := textdsl.CompileWorkflowDocument([]byte(formula), al.Compiler{Atoms: atoms})
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if err := plan.RequirePure(); err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	if run && plan.Hash() != args[3] {
		return nil, al.Reject(al.Version)
	}
	bindings, err := decodeStudioWorkspaceInputs(inputs)
	if err != nil {
		return nil, err
	}
	if !run {
		if err := plan.ValidateInputs(bindings); err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		return plan.Contract(), nil
	}
	out, err := plan.Execute(ctx, bindings, al.Limits{})
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	return out, nil
}

func loadStudioWorkspace(path, expectedWorkspace string) (string, string, error) {
	raw, err := readHubFile(path, al.MaxBytes)
	if err != nil {
		return "", "", al.Reject(al.CodeOf(err))
	}
	return workspacejob.DecodeWorkspace(raw, expectedWorkspace)
}

func decodeStudioWorkspaceInputs(inputs string) (al.Inputs, error) {
	return workspacejob.DecodeInputs(inputs)
}
