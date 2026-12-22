package main

import (
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func guardedPairGoal(path string) (lab.GuardedPairGoal, error) {
	var goal lab.GuardedPairGoal
	b, err := readHubFile(path, lab.MaxGuardedPairArtifactBytes)
	if err != nil {
		return goal, err
	}
	raw, err := al.Decode(b)
	if err != nil {
		return goal, err
	}
	m, ok := raw.(al.Inputs)
	if !ok || len(m) != 5 || m["left"] == nil || m["right"] == nil || m["output"] == nil ||
		m["allow"] == nil || m["max_candidates"] == nil || json.Unmarshal(b, &goal) != nil {
		return goal, al.Reject(al.Invalid)
	}
	return goal, nil
}

func guardedPairExamples(path string) ([]lab.Scenario, error) {
	b, err := readHubFile(path, 1<<20)
	if err != nil {
		return nil, err
	}
	return decodeChainExamples(b)
}

func guardedPairCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	switch args[0] {
	case "synthesize-guarded-pair":
		if len(args) != 6 || args[4] != "--out" || !formulaOptionPath(args[5]) {
			return nil, al.Reject(al.Invalid)
		}
		g, err := guardedPairGoal(args[1])
		if err != nil {
			return nil, err
		}
		train, err := guardedPairExamples(args[2])
		if err != nil {
			return nil, err
		}
		validation, err := guardedPairExamples(args[3])
		if err != nil {
			return nil, err
		}
		draft, err := lab.SynthesizeGuardedPair(ctx, s, g, train, validation)
		if err != nil {
			return nil, err
		}
		raw, pin, err := lab.FreezeGuardedPair(s, g, draft)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if err = publishChain(args[5], raw); err != nil {
			return nil, err
		}
		return al.Inputs{"sha256": pin, "plan_sha256": draft.PlanHash, "candidates": draft.Candidates}, nil
	case "verify-guarded-pair":
		withReceipt := len(args) == 6 && args[4] == "--receipt-out" && formulaOptionPath(args[5])
		if len(args) != 4 && !withReceipt {
			return nil, al.Reject(al.Invalid)
		}
		raw, err := readHubFile(args[1], lab.MaxGuardedPairArtifactBytes)
		if err != nil {
			return nil, err
		}
		if withReceipt {
			return guardedPairReceiptCommand(ctx, s, raw, args[2], args[3], args[5])
		}
		frozen, err := lab.OpenGuardedPair(s, raw, args[2])
		if err != nil {
			return nil, err
		}
		// A bad pin or plan is rejected before the holdout file is read.
		holdout, err := guardedPairExamples(args[3])
		if err != nil {
			return nil, err
		}
		metrics, err := frozen.Verify(ctx, holdout)
		if err != nil {
			return nil, err
		}
		return al.Inputs{"sha256": args[2], "metrics": metrics, "passed": metrics.Correct == metrics.Cases}, nil
	}
	return nil, al.Reject(al.Invalid)
}
