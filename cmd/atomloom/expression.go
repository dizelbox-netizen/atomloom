package main

import (
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func readExpressionGoal(path string) (lab.ExpressionGoal, error) {
	var goal lab.ExpressionGoal
	b, err := readHubFile(path, lab.MaxExpressionArtifactBytes)
	if err != nil {
		return goal, err
	}
	data, err := al.Decode(b)
	if err != nil {
		return goal, err
	}
	m, ok := data.(al.Inputs)
	if !ok || len(m) != 6 || m["inputs"] == nil || m["output"] == nil || m["allow"] == nil ||
		m["max_calls"] == nil || m["max_states"] == nil || m["max_candidates"] == nil ||
		json.Unmarshal(b, &goal) != nil {
		return goal, al.Reject(al.Invalid)
	}
	return goal, nil
}

func expressionCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	switch args[0] {
	case "synthesize-expression":
		if len(args) != 6 || args[4] != "--out" || !formulaOptionPath(args[1]) ||
			!formulaOptionPath(args[2]) || !formulaOptionPath(args[3]) || !formulaOptionPath(args[5]) {
			return nil, al.Reject(al.Invalid)
		}
		goal, err := readExpressionGoal(args[1])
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
		draft, err := lab.SynthesizeExpression(ctx, s, goal, train, validation)
		if err != nil {
			return nil, err
		}
		raw, pin, err := lab.FreezeExpression(s, goal, draft)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if err := publishChain(args[5], raw); err != nil {
			return nil, err
		}
		return al.Inputs{"schema": 1, "sha256": pin, "plan_sha256": draft.PlanHash,
			"calls": draft.Calls, "candidates": draft.Candidates, "search_states": draft.SearchStates}, nil
	case "verify-expression-receipt":
		if len(args) != 5 || !formulaOptionPath(args[1]) || !formulaOptionPath(args[3]) {
			return nil, al.Reject(al.Invalid)
		}
		artifact, err := readHubFile(args[1], lab.MaxExpressionArtifactBytes)
		if err != nil {
			return nil, err
		}
		receipt, err := readHubFile(args[3], lab.MaxExpressionReceiptBytes)
		if err != nil {
			return nil, err
		}
		view, err := lab.InspectExpressionReceipt(s, artifact, args[2], receipt, args[4])
		if err != nil {
			return nil, err
		}
		r := view.Receipt
		return al.Inputs{"schema": r.Schema, "artifact_sha256": r.ArtifactSHA256,
			"receipt_sha256": view.ReceiptSHA256, "plan_sha256": r.PlanSHA256,
			"holdout_sha256": r.HoldoutSHA256, "cases": r.Cases, "correct": r.Correct}, nil
	case "verify-expression":
		withReceipt := len(args) == 6 && args[4] == "--receipt-out" && formulaOptionPath(args[5])
		if (len(args) != 4 && !withReceipt) || !formulaOptionPath(args[1]) || !formulaOptionPath(args[3]) {
			return nil, al.Reject(al.Invalid)
		}
		artifact, err := readHubFile(args[1], lab.MaxExpressionArtifactBytes)
		if err != nil {
			return nil, err
		}
		if withReceipt {
			return expressionReceiptCommand(ctx, s, artifact, args[2], args[3], args[5])
		}
		frozen, err := lab.OpenExpression(s, artifact, args[2])
		if err != nil {
			return nil, err
		}
		holdout, err := guardedPairExamples(args[3])
		if err != nil {
			return nil, err
		}
		scores, err := frozen.Verify(ctx, holdout)
		if err != nil {
			return nil, err
		}
		return expressionSummary(args[2], frozen.PlanHash(), scores), nil
	}
	return nil, al.Reject(al.Invalid)
}

func expressionSummary(pin, plan string, s lab.ExpressionScore) al.Inputs {
	return al.Inputs{"schema": 1, "sha256": pin, "plan_sha256": plan,
		"passed": s.Cases > 0 && s.Correct == s.Cases, "cases": s.Cases, "correct": s.Correct,
		"wrong": s.Wrong, "missing": s.Missing, "violations": s.Violations}
}

func expressionReceiptCommand(ctx context.Context, s al.Snapshot, artifact []byte, pin, holdoutPath, outputPath string) (any, error) {
	review, err := lab.OpenExpressionReview(s, artifact, pin)
	if err != nil {
		return nil, err
	}
	holdout, err := readHubFile(holdoutPath, lab.MaxExpressionHoldoutBytes)
	if err != nil {
		return nil, err
	}
	receipt, receiptPin, scores, err := review.VerifyReceipt(ctx, holdout)
	if err != nil {
		return nil, err
	}
	out := expressionSummary(pin, review.PlanHash(), scores)
	if out["passed"] != true {
		return out, nil
	}
	if len(receipt) == 0 || receiptPin == "" {
		return nil, al.Reject(al.Failed)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if err := publishChain(outputPath, receipt); err != nil {
		return nil, err
	}
	out["receipt_sha256"] = receiptPin
	return out, nil
}
