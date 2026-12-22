package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func freezeConfirmShortlistCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) < 3 || args[1] != "--profile" || args[2] != "v1" {
		return fail(al.Invalid)
	}
	verify := args[0] == "confirm-frozen-draft-shortlist"
	args = args[3:]
	option := func(name string) (path, pin string, ok bool) {
		if len(args) < 3 || args[0] != name || !queueCLIPath(args[1]) || !formulaPin(args[2]) {
			return "", "", false
		}
		path, pin = args[1], args[2]
		args = args[3:]
		return path, pin, true
	}
	var artifact, artifactPin, caseFile, casePin string
	var ok bool
	if verify {
		if artifact, artifactPin, ok = option("--frozen"); !ok {
			return fail(al.Invalid)
		}
	}
	contract, contractPin, ok := option("--contract")
	if !ok {
		return fail(al.Invalid)
	}
	if verify {
		if caseFile, casePin, ok = option("--cases"); !ok {
			return fail(al.Invalid)
		}
	}
	if len(args) < 8 || len(args)%4 != 0 || args[0] != "--incumbent" {
		return fail(al.Invalid)
	}
	if len(args)/4-1 > lab.MaxShortlistCandidates {
		return fail(al.Limit)
	}
	for i := 0; i < len(args); i += 4 {
		if (i != 0 && args[i] != "--candidate") || !queueCLIPath(args[i+1]) || !formulaPin(args[i+2]) || !formulaPin(args[i+3]) {
			return fail(al.Invalid)
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	var frozen []byte
	var e error
	if verify {
		frozen, e = readHubFile(artifact, lab.MaxFrozenShortlistBytes)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		if appShadowSHA(frozen) != artifactPin {
			return fail(al.Conflict)
		}
	}
	body, e := readHubFile(contract, lab.MaxShortlistContractBytes)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if appShadowSHA(body) != contractPin {
		return fail(al.Conflict)
	}
	roster := make([]lab.ShortlistDocument, 0, len(args)/4)
	remaining := int64(lab.MaxShortlistDocuments)
	for i := 0; i < len(args); i += 4 {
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
		roster = append(roster, lab.ShortlistDocument{Document: raw, SourceSHA256: args[i+2], PlanSHA256: args[i+3]})
	}
	if !verify {
		return lab.FreezeDraftShortlist(ctx, atoms, body, contractPin, roster[0], roster[1:])
	}
	return lab.ConfirmFrozenDraftShortlist(ctx, atoms, frozen, artifactPin, body, contractPin, roster[0], roster[1:], casePin,
		func() ([]byte, error) { return readHubFile(caseFile, lab.MaxFormulaReplayCasesBytes) })
}
