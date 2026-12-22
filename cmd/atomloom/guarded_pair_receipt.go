package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func guardedPairReceiptCommand(ctx context.Context, s al.Snapshot, raw []byte, pin, holdoutPath, outputPath string) (any, error) {
	// Bind and reconstruct the independently pinned freeze before reading
	// any holdout bytes, exactly as in the original verification mode.
	review, err := lab.OpenGuardedPairReview(s, raw, pin)
	if err != nil {
		return nil, err
	}
	return publishLabReceipt(ctx, review.VerifyReceipt, pin, "", holdoutPath, outputPath, lab.MaxGuardedPairHoldoutBytes)
}

func publishLabReceipt(
	ctx context.Context,
	verify func(context.Context, []byte) ([]byte, string, lab.Metrics, error),
	pin, planPin, holdoutPath, outputPath string,
	maxHoldout int64,
) (any, error) {
	holdout, err := readHubFile(holdoutPath, maxHoldout)
	if err != nil {
		return nil, err
	}
	receipt, receiptPin, metrics, err := verify(ctx, holdout)
	if err != nil {
		return nil, err
	}
	passed := metrics.Correct == metrics.Cases && metrics.Cases > 0
	out := al.Inputs{"sha256": pin, "metrics": metrics, "passed": passed}
	if planPin != "" {
		out["plan_sha256"] = planPin
	}
	if !passed {
		return out, nil
	}
	if len(receipt) == 0 || receiptPin == "" {
		return nil, al.Reject(al.Failed)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if err = publishChain(outputPath, receipt); err != nil {
		return nil, err
	}
	out["receipt_sha256"] = receiptPin
	return out, nil
}
