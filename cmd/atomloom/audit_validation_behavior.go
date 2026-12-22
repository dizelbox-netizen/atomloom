package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func auditValidationBehaviorCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) < 11 || (len(args)-5)%3 != 0 || !queueCLIPath(args[1]) || !queueCLIPath(args[2]) ||
		args[3] != "--expect-cases" || !formulaPin(args[4]) {
		return fail(al.Invalid)
	}
	n := (len(args) - 5) / 3
	if n > lab.MaxValidationBehaviorCandidates {
		return fail(al.Limit)
	}
	for i := 5; i < len(args); i += 3 {
		if args[i] != "--candidate" || !queueCLIPath(args[i+1]) || !formulaPin(args[i+2]) {
			return fail(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	raw, e := draftJSON(args[1], 64<<10)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	c, e := lab.DecodeDraftContract(raw)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	cases, e := readHubFile(args[2], lab.MaxValidationBehaviorCaseBytes)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	roster := make([]lab.ValidationBehaviorCandidate, 0, n)
	for i := 5; i < len(args); i += 3 {
		doc, e := readHubFile(args[i+1], lab.MaxDraftBytes)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		roster = append(roster, lab.ValidationBehaviorCandidate{Document: doc, ExpectedPlan: args[i+2]})
	}
	return lab.AuditValidationBehavior(ctx, atoms, c, roster, cases, args[4])
}
