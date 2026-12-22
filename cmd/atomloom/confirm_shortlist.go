package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func confirmDraftShortlistCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(c al.Code) (any, error) { return nil, al.Reject(c) }
	if len(args) < 17 || (len(args)-13)%4 != 0 || args[1] != "--profile" || args[2] != "v1" ||
		args[3] != "--contract" || args[6] != "--cases" || args[9] != "--incumbent" {
		return fail(al.Invalid)
	}
	if (len(args)-13)/4 > lab.MaxShortlistCandidates {
		return fail(al.Limit)
	}
	for _, i := range []int{4, 7} {
		if !queueCLIPath(args[i]) || !formulaPin(args[i+1]) {
			return fail(al.Invalid)
		}
	}
	for i := 9; i < len(args); i += 4 {
		if i != 9 && args[i] != "--candidate" || !queueCLIPath(args[i+1]) || !formulaPin(args[i+2]) || !formulaPin(args[i+3]) {
			return fail(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	contract, e := readHubFile(args[4], lab.MaxShortlistContractBytes)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	cases, e := readHubFile(args[7], lab.MaxFormulaReplayCasesBytes)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if appShadowSHA(contract) != args[5] || appShadowSHA(cases) != args[8] {
		return fail(al.Conflict)
	}
	docs := make([]lab.ShortlistDocument, 0, (len(args)-9)/4)
	remaining := int64(lab.MaxShortlistDocuments)
	for i := 9; i < len(args); i += 4 {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		if remaining <= 0 {
			return fail(al.Limit)
		}
		raw, e := readHubFile(args[i+1], min(int64(lab.MaxDraftBytes), remaining))
		if e != nil {
			return fail(al.CodeOf(e))
		}
		if appShadowSHA(raw) != args[i+2] {
			return fail(al.Conflict)
		}
		remaining -= int64(len(raw))
		docs = append(docs, lab.ShortlistDocument{Document: raw, SourceSHA256: args[i+2], PlanSHA256: args[i+3]})
	}
	return lab.ConfirmDraftShortlist(ctx, atoms, contract, args[5], cases, args[8], docs[0], docs[1:])
}
