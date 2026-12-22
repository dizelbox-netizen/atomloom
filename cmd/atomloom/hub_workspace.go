package main

import (
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// These limits mirror the local Studio editor and ordinary Preview admission.
// Workspace export only checks a typed sample; it does not run the formula.
const (
	hubWorkspaceFormulaBytes = 256 << 10
	hubWorkspaceInputsBytes  = 512 << 10
	hubWorkspacePreviewBytes = 1 << 20
	hubWorkspaceSteps        = 128
)

func exportHubStudioWorkspace(ctx context.Context, formula []byte, plan *al.Plan, expected, samplePath string) (any, error) {
	fail := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	// Compare the reviewed identity before opening the sample file.
	if plan.Hash() != expected {
		return fail(al.Conflict)
	}
	if err := plan.RequirePure(); err != nil {
		return fail(al.CodeOf(err))
	}
	if len(plan.Capabilities()) != 0 {
		return fail(al.Denied)
	}
	if len(formula) > hubWorkspaceFormulaBytes {
		return fail(al.Limit)
	}
	bundle, bundled, err := textdsl.ParseBundleDocumentJSON(formula)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if bundled {
		if len(bundle.Entry.Steps) > hubWorkspaceSteps {
			return fail(al.Limit)
		}
		for _, definition := range bundle.Definitions {
			if len(definition.Steps) > hubWorkspaceSteps {
				return fail(al.Limit)
			}
		}
	} else if len(plan.Explain().Nodes) > hubWorkspaceSteps {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	raw, err := readHubFile(samplePath, hubWorkspaceInputsBytes)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	decoded, err := al.Decode(raw)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	inputs, ok := decoded.(al.Inputs)
	if !ok {
		return fail(al.Invalid)
	}
	if err := plan.ValidateInputs(inputs); err != nil {
		return fail(al.CodeOf(err))
	}
	source, sample := string(formula), string(raw)
	// Go's conservative JSON escaping can be longer than browser JSON.stringify,
	// so the ordinary preview envelope remains admissible after transfer.
	request, err := json.Marshal(al.Inputs{"formula": source, "inputs": sample, "execute": true})
	if err != nil || len(request) > hubWorkspacePreviewBytes {
		return fail(al.Limit)
	}
	result := al.Inputs{"format": "atomloom.studio.workspace", "version": int64(1), "formula": source, "inputs": sample}
	wire, err := json.Marshal(result)
	if err != nil || len(wire)+1 > al.MaxBytes {
		return fail(al.Limit)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return result, nil
}
