package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func experimentCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	fail := func(err error) (any, error) { return nil, al.Reject(al.CodeOf(err)) }
	switch args[0] {
	case "experiment-select":
		if len(args) < 13 || (len(args)-5)%4 != 0 ||
			!packWrapPath(args[1]) || !packWrapPath(args[2]) ||
			args[len(args)-2] != "--out" || !packWrapPath(args[len(args)-1]) {
			return fail(al.Reject(al.Invalid))
		}
		flags := args[3 : len(args)-2]
		if len(flags)/4 > lab.MaxExperimentCandidates {
			return fail(al.Reject(al.Limit))
		}
		for i := 0; i < len(flags); i += 4 {
			if flags[i] != "--candidate" || !packWrapPath(flags[i+1]) ||
				!packWrapPath(flags[i+2]) || !formulaPin(flags[i+3]) {
				return fail(al.Reject(al.Invalid))
			}
		}
		specRaw, err := readHubFile(args[1], 32<<10)
		if err != nil {
			return fail(err)
		}
		spec, err := lab.ParseExperimentSpec(specRaw)
		if err != nil {
			return fail(err)
		}
		validation, err := readHubFile(args[2], lab.MaxExperimentSplitBytes)
		if err != nil {
			return fail(err)
		}
		hypotheses := make([]lab.ExperimentCandidate, 0, len(flags)/4)
		remaining := int64(1 << 20)
		for i := 0; i < len(flags); i += 4 {
			if ctx.Err() != nil {
				return fail(al.Reject(al.Canceled))
			}
			formula, err := readHubFile(flags[i+2], min(remaining, int64(lab.MaxDraftBytes)))
			if err != nil {
				return fail(err)
			}
			remaining -= int64(len(formula))
			hypotheses = append(hypotheses, lab.ExperimentCandidate{ID: flags[i+1], Formula: formula, SHA256: flags[i+3]})
		}
		selection, artifact, err := lab.SelectExperiment(ctx, s, spec, hypotheses, validation)
		if err != nil {
			return fail(err)
		}
		out := al.Inputs{"schema": 1, "selection": selection}
		if len(artifact) == 0 {
			return out, nil
		}
		if ctx.Err() != nil {
			return fail(al.Reject(al.Canceled))
		}
		if err := publishChain(args[len(args)-1], artifact); err != nil {
			return fail(err)
		}
		sum := sha256.Sum256(artifact)
		out["artifact_sha256"] = hex.EncodeToString(sum[:])
		return out, nil
	case "experiment-verify":
		if len(args) != 4 || !packWrapPath(args[1]) || !formulaPin(args[2]) || !packWrapPath(args[3]) {
			return fail(al.Reject(al.Invalid))
		}
		artifact, err := readHubFile(args[1], lab.MaxExperimentArtifactBytes)
		if err != nil {
			return fail(err)
		}
		frozen, err := lab.OpenExperiment(s, artifact, args[2])
		if err != nil {
			return fail(err)
		}
		holdout, err := readHubFile(args[3], lab.MaxExperimentSplitBytes)
		if err != nil {
			return fail(err)
		}
		report, err := frozen.Verify(ctx, holdout)
		if err != nil {
			return fail(err)
		}
		return report, nil
	}
	return fail(al.Reject(al.Invalid))
}
