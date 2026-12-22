package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func compareDraftsSplitCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	fail := func(e error) (any, error) { return nil, al.Reject(al.CodeOf(e)) }
	if (len(args) != 8 && len(args) != 10 && len(args) != 16) || args[6] != "--expect-incumbent" || !formulaPin(args[7]) {
		return fail(al.Reject(al.Invalid))
	}
	candidatePinned, filesPinned := len(args) >= 10, len(args) == 16
	if candidatePinned && (args[8] != "--expect-candidate" || !formulaPin(args[9])) {
		return fail(al.Reject(al.Invalid))
	}
	if filesPinned && (args[10] != "--expect-contract" || !formulaPin(args[11]) ||
		args[12] != "--expect-regression" || !formulaPin(args[13]) ||
		args[14] != "--expect-fresh" || !formulaPin(args[15])) {
		return fail(al.Reject(al.Invalid))
	}
	for _, path := range args[1:6] {
		if !queueCLIPath(path) || (candidatePinned && path == "-") {
			return fail(al.Reject(al.Invalid))
		}
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	if !filesPinned {
		in, e := readDraftComparisonWithCases(args[1:5], referenceHoldout)
		if e != nil {
			return fail(e)
		}
		fresh, e := referenceCasesFile(args[5])
		if e != nil {
			return fail(e)
		}
		if !candidatePinned {
			out, e := lab.CompareDraftsSplit(ctx, s, in.contract, in.incumbent, in.candidate, args[7], in.cases, fresh)
			if e != nil {
				return fail(e)
			}
			return out, nil
		}
		out, e := lab.CompareDraftsSplitPinned(ctx, s, in.contract, in.incumbent, in.candidate, args[7], args[9], in.cases, fresh)
		if e != nil {
			return fail(e)
		}
		return out, nil
	}
	contract, e := readPinnedSplitJSON(args[1], 64<<10, args[11])
	if e != nil {
		return fail(e)
	}
	c, e := lab.DecodeDraftContract(contract)
	if e != nil {
		return fail(e)
	}
	incumbent, e := readHubFile(args[2], lab.MaxDraftBytes)
	if e != nil {
		return fail(e)
	}
	candidate, e := readHubFile(args[3], lab.MaxDraftBytes)
	if e != nil {
		return fail(e)
	}
	regression, e := readPinnedSplitCases(args[4], args[13])
	if e != nil {
		return fail(e)
	}
	fresh, e := readPinnedSplitCases(args[5], args[15])
	if e != nil {
		return fail(e)
	}
	out, e := lab.CompareDraftsSplitPinned(ctx, s, c, incumbent, candidate, args[7], args[9], regression, fresh)
	if e != nil {
		return fail(e)
	}
	return out, nil
}

func readPinnedSplitCases(path, pin string) ([]lab.Scenario, error) {
	raw, err := readPinnedSplitJSON(path, 1<<20, pin)
	if err != nil {
		return nil, err
	}
	return referenceHoldout(raw)
}

// Match the pin and parse the same bounded owned bytes, never a reopened file.
func readPinnedSplitJSON(path string, limit int64, pin string) (any, error) {
	raw, err := readHubFile(path, limit)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != pin {
		return nil, al.Reject(al.Conflict)
	}
	return al.Decode(raw)
}
