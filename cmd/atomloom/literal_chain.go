package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func literalChainCandidatesCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) != 4 || args[0] != "literal-chain-candidates" || !packWrapPath(args[1]) || args[2] != "--expect-goal" || !formulaPin(args[3]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, e := pinnedRepairFile(args[1], lab.MaxLiteralChainGoalBytes, args[3])
	if e != nil {
		return nil, e
	}
	g, e := lab.ParseLiteralChainGoal(raw)
	if e != nil {
		return nil, e
	}
	report, e := lab.GenerateLiteralChainCandidates(ctx, s, g)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"schema": 1, "goal_sha256": args[3], "report": report}, nil
}
