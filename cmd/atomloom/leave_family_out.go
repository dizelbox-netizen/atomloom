package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func reviewDraftFamiliesCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(e error) (any, error) { return nil, al.Reject(al.CodeOf(e)) }
	if len(args) < 9 || (len(args)-3)%3 != 0 || !queueCLIPath(args[1]) || !queueCLIPath(args[2]) {
		return fail(al.Reject(al.Invalid))
	}
	if (len(args)-3)/3 > lab.MaxFamilyReviewCandidates {
		return fail(al.Reject(al.Limit))
	}
	for i := 3; i < len(args); i += 3 {
		if args[i] != "--candidate" || !queueCLIPath(args[i+1]) || !formulaPin(args[i+2]) {
			return fail(al.Reject(al.Invalid))
		}
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	raw, e := draftJSON(args[1], 64<<10)
	if e != nil {
		return fail(e)
	}
	contract, e := lab.DecodeDraftContract(raw)
	if e != nil {
		return fail(e)
	}
	cases, e := referenceCasesFile(args[2])
	if e != nil {
		return fail(e)
	}
	candidates := make([]lab.FamilyReviewCandidate, 0, (len(args)-3)/3)
	for i := 3; i < len(args); i += 3 {
		document, e := readHubFile(args[i+1], lab.MaxDraftBytes)
		if e != nil {
			return fail(e)
		}
		candidates = append(candidates, lab.FamilyReviewCandidate{Document: document, ExpectedPlan: args[i+2]})
	}
	report, e := lab.ReviewDraftsLeaveOneFamilyOut(ctx, atoms, contract, candidates, cases)
	if e != nil {
		return fail(e)
	}
	return report, nil
}
