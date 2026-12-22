package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// reduce-validation-witness CONTRACT SHA LEFT PLAN RIGHT PLAN PORT CASE SHA
func reduceValidationWitnessCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) != 10 {
		return fail(al.Invalid)
	}
	for _, i := range []int{1, 3, 5, 8} {
		if !queueCLIPath(args[i]) || args[i] == "-" {
			return fail(al.Invalid)
		}
	}
	for _, i := range []int{2, 4, 6, 9} {
		if !formulaPin(args[i]) {
			return fail(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	contract, e := readHubFile(args[1], 64<<10)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	var candidates [2]lab.ValidationBehaviorCandidate
	for i, j := range []int{3, 5} {
		raw, e := readHubFile(args[j], lab.MaxDraftBytes)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		candidates[i] = lab.ValidationBehaviorCandidate{Document: raw, ExpectedPlan: args[j+1]}
	}
	r, e := lab.OpenValidationWitnessReview(ctx, atoms, contract, args[2], candidates, args[7])
	if e != nil {
		return fail(al.CodeOf(e))
	}
	raw, e := readHubFile(args[8], lab.MaxValidationWitnessBytes)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	return r.Reduce(ctx, raw, args[9])
}
