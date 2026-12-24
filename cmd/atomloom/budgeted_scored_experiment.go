package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// Separate CLI profile: validation never reads holdout; verification first
// opens the explicitly pinned artifact, then reads only the declared holdout.
func budgetedScoredExperimentCommand(ctx context.Context, atoms al.Snapshot, args []string) (any, error) {
	fail := func(err error) (any, error) { return nil, al.Reject(al.CodeOf(err)) }
	if ctx == nil || len(args) == 0 {
		return fail(al.Reject(al.Invalid))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	switch args[0] {
	case "budgeted-scored-experiment-select":
		if len(args) < 15 || (len(args)-7)%4 != 0 || args[3] != "--scorer" ||
			!packWrapPath(args[1]) || !packWrapPath(args[2]) || !packWrapPath(args[4]) ||
			args[len(args)-2] != "--out" || !packWrapPath(args[len(args)-1]) {
			return fail(al.Reject(al.Invalid))
		}
		flags := args[5 : len(args)-2]
		if len(flags)/4 > lab.MaxExperimentCandidates {
			return fail(al.Reject(al.Limit))
		}
		for i := 0; i < len(flags); i += 4 {
			if flags[i] != "--candidate" || !packWrapPath(flags[i+1]) ||
				!packWrapPath(flags[i+2]) || !formulaPin(flags[i+3]) {
				return fail(al.Reject(al.Invalid))
			}
		}
		raw, err := readHubFile(args[1], 32<<10)
		if err != nil {
			return fail(err)
		}
		spec, err := lab.ParseBudgetedScoredExperimentSpec(raw)
		if err != nil {
			return fail(err)
		}
		validation, err := readHubFile(args[2], lab.MaxExperimentSplitBytes)
		if err != nil {
			return fail(err)
		}
		scorer, err := readHubFile(args[4], lab.MaxDraftBytes)
		if err != nil {
			return fail(err)
		}
		proposals := make([]lab.ExperimentCandidate, 0, len(flags)/4)
		left := int64(1<<20) - int64(len(scorer))
		for i := 0; i < len(flags); i += 4 {
			if ctx.Err() != nil {
				return fail(al.Reject(al.Canceled))
			}
			candidate, err := readHubFile(flags[i+2], min(left, int64(lab.MaxDraftBytes)))
			if err != nil {
				return fail(err)
			}
			left -= int64(len(candidate))
			proposals = append(proposals, lab.ExperimentCandidate{ID: flags[i+1], Formula: candidate, SHA256: flags[i+3]})
		}
		report, frozen, err := lab.SelectBudgetedScoredExperiment(ctx, atoms, spec, proposals, scorer, validation)
		if err != nil {
			return fail(err)
		}
		if ctx.Err() != nil {
			return fail(al.Reject(al.Canceled))
		}
		out := al.Inputs{"schema": 1, "selection": report}
		if len(frozen) == 0 {
			return out, nil
		}
		if err := publishChain(args[len(args)-1], frozen); err != nil {
			return fail(err)
		}
		digest := sha256.Sum256(frozen)
		out["artifact_sha256"] = hex.EncodeToString(digest[:])
		return out, nil
	case "budgeted-scored-experiment-verify":
		if len(args) != 4 || !packWrapPath(args[1]) || !formulaPin(args[2]) || !packWrapPath(args[3]) {
			return fail(al.Reject(al.Invalid))
		}
		frozenRaw, err := readHubFile(args[1], lab.MaxScoredExperimentArtifactBytes)
		if err != nil {
			return fail(err)
		}
		frozen, err := lab.OpenBudgetedScoredExperiment(atoms, frozenRaw, args[2])
		if err != nil {
			return fail(err)
		}
		if ctx.Err() != nil {
			return fail(al.Reject(al.Canceled))
		}
		holdout, err := readHubFile(args[3], lab.MaxExperimentSplitBytes)
		if err != nil {
			return fail(err)
		}
		result, err := frozen.Verify(ctx, holdout)
		if err != nil {
			return fail(err)
		}
		return result, nil
	default:
		return fail(al.Reject(al.Invalid))
	}
}
