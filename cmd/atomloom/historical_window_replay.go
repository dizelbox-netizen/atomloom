package main

import (
	"context"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func replayFrozenDraftWindowsCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) != 23 || args[0] != "replay-frozen-draft-windows" || args[1] != "--profile" || args[2] != "v1" {
		return fail(al.Invalid)
	}
	local := func(path string) bool { return queueCLIPath(path) && path != "-" && !strings.Contains(path, "://") }
	options := [...]string{"--frozen", "--contract", "--windows", "--cases"}
	for i, name := range options {
		n := 3 + 3*i
		if args[n] != name || !local(args[n+1]) || !formulaPin(args[n+2]) {
			return fail(al.Invalid)
		}
	}
	for i, name := range [...]string{"--incumbent", "--candidate"} {
		n := 15 + 4*i
		if args[n] != name || !local(args[n+1]) || !formulaPin(args[n+2]) || !formulaPin(args[n+3]) {
			return fail(al.Invalid)
		}
	}
	if ctx == nil {
		return fail(al.Invalid)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	// Refuse an identity mismatch before opening the next input.
	read := func(path, pin string, max int64) ([]byte, error) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		raw, err := readHubFile(path, max)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if appShadowSHA(raw) != pin {
			return nil, al.Reject(al.Conflict)
		}
		return raw, nil
	}
	frozen, err := read(args[4], args[5], lab.MaxFrozenShortlistBytes)
	if err != nil {
		return nil, err
	}
	contract, err := read(args[7], args[8], lab.MaxShortlistContractBytes)
	if err != nil {
		return nil, err
	}
	windows, err := read(args[10], args[11], lab.MaxHistoricalWindowsBytes)
	if err != nil {
		return nil, err
	}
	incumbent, err := read(args[16], args[17], lab.MaxDraftBytes)
	if err != nil {
		return nil, err
	}
	candidate, err := read(args[20], args[21], lab.MaxDraftBytes)
	if err != nil {
		return nil, err
	}
	req := lab.FrozenDraftWindowsRequest{
		Frozen: frozen, FrozenSHA256: args[5], Contract: contract, ContractSHA256: args[8],
		Windows: windows, WindowsSHA256: args[11], CasesSHA256: args[14],
		Incumbent: lab.ShortlistDocument{Document: incumbent, SourceSHA256: args[17], PlanSHA256: args[18]},
		Candidate: lab.ShortlistDocument{Document: candidate, SourceSHA256: args[21], PlanSHA256: args[22]},
	}
	return lab.ReplayFrozenDraftWindows(ctx, atoms, req, func(readCtx context.Context) ([]byte, error) {
		if readCtx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		return readHubFile(args[13], lab.MaxFormulaReplayCasesBytes)
	})
}
