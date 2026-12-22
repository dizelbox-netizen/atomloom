package main

import (
	"context"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/arazzo"
)

func importArazzoCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	fail := func(e error) (any, error) { return nil, al.Reject(al.CodeOf(e)) }
	workspace := len(args) == 12 && args[8] == "--expect-plan" && formulaPin(args[9]) &&
		args[10] == "--workspace-inputs" && queueCLIPath(args[11])
	if (len(args) != 8 && !workspace) || args[4] != "--source-alias" || args[6] != "--workflow" {
		return fail(al.Reject(al.Invalid))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	input := make([][]byte, 3)
	for i, path := range args[1:4] {
		if !queueCLIPath(path) {
			return fail(al.Reject(al.Invalid))
		}
		raw, err := readHubFile(path, arazzo.MaxDocumentBytes)
		if err != nil {
			return fail(err)
		}
		input[i] = raw
	}
	result, err := arazzo.Import(ctx, s, input[0], input[1], input[2], args[5], args[7])
	if err != nil {
		return fail(err)
	}
	if !workspace {
		return result, nil
	}
	if result.PlanHash != args[9] {
		return fail(al.Reject(al.Conflict))
	}
	formula, err := al.Parse(result.Document)
	if err != nil {
		return fail(err)
	}
	plan, err := al.Compile(s, formula)
	if err != nil {
		return fail(err)
	}
	if err = plan.RequirePure(); err != nil {
		return fail(err)
	}
	if plan.Hash() != args[9] {
		return fail(al.Reject(al.Conflict))
	}
	sample, err := readHubFile(args[11], 256<<10)
	if err != nil {
		return fail(err)
	}
	if !utf8.Valid(sample) {
		return fail(al.Reject(al.Invalid))
	}
	value, err := al.Decode(sample)
	if err != nil {
		return fail(err)
	}
	bindings, ok := value.(al.Inputs)
	if !ok {
		return fail(al.Reject(al.Invalid))
	}
	if err = plan.ValidateInputs(bindings); err != nil {
		return fail(err)
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	return al.Inputs{"format": "atomloom.studio.workspace", "version": int64(1), "formula": string(result.Document), "inputs": string(sample)}, nil
}
