package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

type hubOperationRevision struct {
	args []string
	plan string
}

func parseHubOperationRevision(args []string, label string) (hubOperationRevision, []string, error) {
	if len(args) < 4 || args[0] != "--"+label || !packWrapPath(args[1]) ||
		!formulaPin(args[2]) || !formulaPin(args[3]) {
		return hubOperationRevision{}, nil, al.Reject(al.Invalid)
	}
	rev := hubOperationRevision{
		args: []string{"hub-pack-review", "--profile", "v1", "--target", args[1], args[2]},
		plan: args[3],
	}
	args = args[4:]
	for len(args) > 0 && args[0] == "--"+label+"-pack" {
		if len(args) < 3 || !packWrapPath(args[1]) || !formulaPin(args[2]) {
			return hubOperationRevision{}, nil, al.Reject(al.Invalid)
		}
		if len(rev.args)/3-1 >= maxHubPacks {
			return hubOperationRevision{}, nil, al.Reject(al.Limit)
		}
		rev.args = append(rev.args, "--pack", args[1], args[2])
		args = args[3:]
	}
	return rev, args, nil
}

func compareHubPackOperationCommand(ctx context.Context, stock al.Snapshot, args []string) (any, error) {
	refuse := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) < 16 || args[0] != "compare-hub-pack-operation" || args[1] != "--profile" ||
		args[2] != "v1" || args[3] != "--operation" || !al.ValidOperationKey(args[4]) ||
		args[5] != "--cases" || !packWrapPath(args[6]) || !formulaPin(args[7]) {
		return refuse(al.Invalid)
	}
	key := args[4]
	before, remaining, err := parseHubOperationRevision(args[8:], "baseline")
	if err != nil {
		return refuse(al.CodeOf(err))
	}
	after, tail, err := parseHubOperationRevision(remaining, "candidate")
	if err != nil {
		return refuse(al.CodeOf(err))
	}
	if len(tail) != 0 {
		return refuse(al.Invalid)
	}
	var plans [2]*al.Plan
	for i, rev := range []hubOperationRevision{before, after} {
		view, err := prepareHubPackReview(ctx, stock, rev.args)
		if err != nil {
			return refuse(al.CodeOf(err))
		}
		found := false
		for _, item := range view.receipt.Operations {
			if item.Key == key && item.PlanSHA256 == rev.plan {
				found = true
				break
			}
		}
		if !found {
			return refuse(al.Conflict)
		}
		var ok bool
		plans[i], ok = view.prepared.Lookup(key)
		if !ok {
			return refuse(al.Conflict)
		}
	}
	if ctx.Err() != nil {
		return refuse(al.Canceled)
	}
	raw, err := readHubFile(args[6], lab.MaxFormulaReplayCasesBytes)
	if err != nil {
		return refuse(al.CodeOf(err))
	}
	report, err := lab.ComparePinnedOperationCases(ctx, stock, key, plans[0], before.plan, plans[1], after.plan, raw, args[7])
	if err != nil {
		return refuse(al.CodeOf(err))
	}
	return report, nil
}
