package main

import (
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func pairGoal(path string) (lab.PairGoal, error) {
	var goal lab.PairGoal
	b, err := readHubFile(path, lab.MaxPairArtifactBytes)
	if err != nil {
		return goal, err
	}
	raw, err := al.Decode(b)
	if err != nil {
		return goal, err
	}
	m, ok := raw.(al.Inputs)
	if !ok || len(m) != 6 || m["left"] == nil || m["right"] == nil || m["output"] == nil || m["allow"] == nil ||
		m["max_depth"] == nil || m["max_candidates"] == nil || json.Unmarshal(b, &goal) != nil {
		return goal, al.Reject(al.Invalid)
	}
	return goal, nil
}

func pairCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	switch args[0] {
	case "synthesize-pair":
		if len(args) != 6 || args[4] != "--out" || args[5] == "" {
			return nil, al.Reject(al.Invalid)
		}
		goal, err := pairGoal(args[1])
		if err != nil {
			return nil, err
		}
		train, err := chainExamples(args[2])
		if err != nil {
			return nil, err
		}
		validation, err := chainExamples(args[3])
		if err != nil {
			return nil, err
		}
		draft, err := lab.SynthesizePair(ctx, s, goal, train, validation)
		if err != nil {
			return nil, err
		}
		raw, pin, err := lab.FreezePair(s, goal, draft)
		if err != nil {
			return nil, err
		}
		if err = publishChain(args[5], raw); err != nil {
			return nil, err
		}
		return al.Inputs{"sha256": pin, "plan_sha256": draft.PlanHash, "candidates": draft.Candidates}, nil
	case "verify-pair":
		if len(args) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		raw, err := readHubFile(args[1], lab.MaxPairArtifactBytes)
		if err != nil {
			return nil, err
		}
		frozen, err := lab.OpenPair(s, raw, args[2])
		if err != nil {
			return nil, err
		}
		holdout, err := chainExamples(args[3])
		if err != nil {
			return nil, err
		}
		metrics, err := frozen.Verify(ctx, holdout)
		if err != nil {
			return nil, err
		}
		return al.Inputs{"sha256": args[2], "metrics": metrics, "passed": metrics.Correct == metrics.Cases}, nil
	default:
		return nil, al.Reject(al.Invalid)
	}
}
