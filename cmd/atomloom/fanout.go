package main

import (
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func fanoutGoal(path string) (lab.FanoutGoal, error) {
	var goal lab.FanoutGoal
	raw, err := readHubFile(path, lab.MaxFanoutArtifactBytes)
	if err != nil {
		return goal, err
	}
	v, err := al.Decode(raw)
	if err != nil {
		return goal, err
	}
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 5 || m["left"] == nil || m["right"] == nil || m["outputs"] == nil ||
		m["allow"] == nil || m["max_candidates"] == nil || json.Unmarshal(raw, &goal) != nil {
		return goal, al.Reject(al.Invalid)
	}
	return goal, nil
}

func fanoutCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	switch args[0] {
	case "synthesize-fanout":
		if len(args) != 6 || args[4] != "--out" || !formulaOptionPath(args[5]) {
			return nil, al.Reject(al.Invalid)
		}
		goal, err := fanoutGoal(args[1])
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
		draft, err := lab.SynthesizeFanout(ctx, s, goal, train, validation)
		if err != nil {
			return nil, err
		}
		raw, pin, err := lab.FreezeFanout(s, goal, draft)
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
	case "verify-fanout-receipt":
		if len(args) != 5 || !formulaOptionPath(args[1]) || !formulaOptionPath(args[3]) {
			return nil, al.Reject(al.Invalid)
		}
		artifact, err := readHubFile(args[1], lab.MaxFanoutArtifactBytes)
		if err != nil {
			return nil, err
		}
		receipt, err := readHubFile(args[3], lab.MaxFanoutReceiptBytes)
		if err != nil {
			return nil, err
		}
		view, err := lab.InspectFanoutReceipt(s, artifact, args[2], receipt, args[4])
		if err != nil {
			return nil, err
		}
		r := view.Receipt
		return al.Inputs{"schema": r.Schema, "artifact_sha256": r.ArtifactSHA256,
			"receipt_sha256": view.ReceiptSHA256, "plan_sha256": r.PlanSHA256,
			"holdout_sha256": r.HoldoutSHA256, "cases": r.Cases, "correct": r.Correct}, nil
	case "verify-fanout":
		summary := len(args) == 5 && args[4] == "--summary"
		withReceipt := len(args) == 6 && args[4] == "--receipt-out" && formulaOptionPath(args[5])
		if len(args) != 4 && !summary && !withReceipt {
			return nil, al.Reject(al.Invalid)
		}
		raw, err := readHubFile(args[1], lab.MaxFanoutArtifactBytes)
		if err != nil {
			return nil, err
		}
		if withReceipt {
			review, err := lab.OpenFanoutReview(s, raw, args[2])
			if err != nil {
				return nil, err
			}
			return publishLabReceipt(ctx, review.VerifyReceipt, args[2], review.PlanHash(), args[3], args[5], lab.MaxFanoutHoldoutBytes)
		}
		frozen, err := lab.OpenFanout(s, raw, args[2])
		if err != nil {
			return nil, err
		}
		holdout, err := guardedPairExamples(args[3])
		if err != nil {
			return nil, err
		}
		m, err := frozen.Verify(ctx, holdout)
		if err != nil {
			return nil, err
		}
		if summary {
			return al.Inputs{"schema": 1, "sha256": args[2], "plan_sha256": frozen.PlanHash(),
				"passed": m.Correct == m.Cases, "cases": m.Cases, "correct": m.Correct,
				"wrong": m.Wrong, "missing": m.Missing, "violations": m.Violations}, nil
		}
		return al.Inputs{"sha256": args[2], "plan_sha256": frozen.PlanHash(), "metrics": m, "passed": m.Correct == m.Cases}, nil
	}
	return nil, al.Reject(al.Invalid)
}
