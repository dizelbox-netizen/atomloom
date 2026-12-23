package main

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func intGridCandidatesCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) != 8 || args[0] != "int-literal-grid-candidates" || !packWrapPath(args[1]) || args[2] != "--expect-base" ||
		!formulaPin(args[3]) || args[4] != "--request" || !packWrapPath(args[5]) || args[6] != "--expect-request" || !formulaPin(args[7]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	request, e := pinnedRepairFile(args[5], lab.MaxIntGridCandidateRequestBytes, args[7])
	if e != nil {
		return nil, e
	}
	base, e := pinnedRepairFile(args[1], lab.MaxDraftBytes, args[3])
	if e != nil {
		return nil, e
	}
	return lab.GenerateIntGridCandidates(ctx, s, base, args[3], request, args[7])
}
