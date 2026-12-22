package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// Usage: audit-draft-relations CONTRACT POLICY POLICY_SHA ROSTER ROSTER_SHA BLIND BLIND_SHA
func auditDraftRelationsCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(e error) (any, error) { return nil, al.Reject(al.CodeOf(e)) }
	if len(args) != 8 || !queueCLIPath(args[1]) || !queueCLIPath(args[2]) || !queueCLIPath(args[4]) || !queueCLIPath(args[6]) ||
		!formulaPin(args[3]) || !formulaPin(args[5]) || !formulaPin(args[7]) {
		return fail(al.Reject(al.Invalid))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	raw, e := readHubFile(args[1], 64<<10)
	if e != nil {
		return fail(e)
	}
	policy, e := readHubFile(args[2], 16<<10)
	if e != nil {
		return fail(e)
	}
	roster, e := readHubFile(args[4], al.MaxBytes)
	if e != nil {
		return fail(e)
	}
	review, e := lab.OpenDraftRelationReview(ctx, atoms, raw, policy, roster, args[3], args[5])
	if e != nil {
		return fail(e)
	}
	// No candidate path is read from the roster. Crucially, blind bytes
	// are not opened until the entire reviewed roster and policy are ready.
	blind, e := readHubFile(args[6], lab.MaxDraftRelationBytes)
	if e != nil {
		return fail(e)
	}
	return review.Evaluate(ctx, blind, args[7])
}
