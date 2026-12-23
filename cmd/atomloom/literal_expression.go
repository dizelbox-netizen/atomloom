package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func literalExpressionCandidatesCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) != 4 || args[0] != "literal-expression-candidates" || !packWrapPath(args[1]) || args[2] != "--expect-goal" || !formulaPin(args[3]) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, e := pinnedRepairFile(args[1], lab.MaxLiteralExpressionGoalBytes, args[3])
	if e != nil {
		return nil, e
	}
	goal, e := lab.ParseLiteralExpressionGoal(raw)
	if e != nil {
		return nil, e
	}
	report, e := lab.GenerateLiteralExpressionCandidates(ctx, s, goal)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"schema": 1, "goal_sha256": args[3], "report": report}, nil
}
