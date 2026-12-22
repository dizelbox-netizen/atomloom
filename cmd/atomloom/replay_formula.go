package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func replayFormulaCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	fail := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) != 8 || args[4] != "--expect-plan" || args[6] != "--expect-cases" ||
		!formulaPin(args[5]) || !formulaPin(args[7]) {
		return fail(al.Invalid)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	for _, p := range args[1:4] {
		if !queueCLIPath(p) {
			return fail(al.Invalid)
		}
	}
	contract, err := draftJSON(args[1], 64<<10)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	c, err := lab.DecodeDraftContract(contract)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	source, err := readHubFile(args[2], lab.MaxDraftBytes)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	cases, err := readHubFile(args[3], lab.MaxFormulaReplayCasesBytes)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	return lab.ReplayFormula(ctx, s, c, source, cases, args[5], args[7])
}
