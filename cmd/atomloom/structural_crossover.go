package main

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// Explicit compile-only proposal publication; no validation or held-out inputs.
func structuralCrossoverCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) != 14 || args[0] != "structural-crossover" || !packWrapPath(args[1]) || args[2] != "--expect-receiver" || !formulaPin(args[3]) || args[4] != "--donor" || !packWrapPath(args[5]) || args[6] != "--expect-donor" || !formulaPin(args[7]) || args[8] != "--request" || !packWrapPath(args[9]) || args[10] != "--expect-request" || !formulaPin(args[11]) || args[12] != "--out" || !packWrapPath(args[13]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	r, e := pinnedRepairFile(args[1], lab.MaxDraftBytes, args[3])
	if e != nil {
		return nil, e
	}
	d, e := pinnedRepairFile(args[5], lab.MaxDraftBytes, args[7])
	if e != nil {
		return nil, e
	}
	q, e := pinnedRepairFile(args[9], lab.MaxCrossoverRequestBytes, args[11])
	if e != nil {
		return nil, e
	}
	report, e := lab.PrepareStructuralCrossover(ctx, s, r, args[3], d, args[7], q, args[11])
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if e = publishChain(args[13], []byte(report.FormulaJSON)); e != nil {
		return nil, e
	}
	return report, nil
}
