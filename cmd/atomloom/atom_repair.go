package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func pinnedRepairFile(path string, max int64, pin string) ([]byte, error) {
	raw, err := readHubFile(path, max)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != pin {
		return nil, al.Reject(al.Conflict)
	}
	return raw, nil
}

// repair-atom emits an editable proposal on stdout and writes only the
// frozen experiment artifact. Holdout input belongs to experiment-verify.
func repairAtomCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	fail := func(code al.Code) (any, error) { return nil, al.Reject(code) }
	if len(args) != 12 || args[0] != "repair-atom" ||
		!packWrapPath(args[1]) || !packWrapPath(args[2]) || !packWrapPath(args[3]) ||
		args[4] != "--expect-spec" || !formulaPin(args[5]) ||
		args[6] != "--expect-file" || !formulaPin(args[7]) ||
		args[8] != "--expect-incumbent" || !formulaPin(args[9]) ||
		args[10] != "--out" || !packWrapPath(args[11]) {
		return fail(al.Invalid)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	raw, err := pinnedRepairFile(args[1], 32<<10, args[5])
	if err != nil {
		return fail(al.CodeOf(err))
	}
	spec, err := lab.ParseExperimentSpec(raw)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	incumbent, err := pinnedRepairFile(args[3], lab.MaxDraftBytes, args[7])
	if err != nil {
		return fail(al.CodeOf(err))
	}
	history, err := readHubFile(args[2], lab.MaxExperimentSplitBytes)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	report, artifact, err := lab.SearchAtomRepair(ctx, s, spec, incumbent, args[9], history)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(artifact) > 0 {
		if err = publishChain(args[11], artifact); err != nil {
			return fail(al.CodeOf(err))
		}
	}
	return al.Inputs{"schema": 1, "report": report}, nil
}
