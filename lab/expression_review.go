package lab

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxExpressionHoldoutBytes = maxDetachedHoldoutBytes
	MaxExpressionReceiptBytes = maxDetachedReceiptBytes
	expressionReceiptType     = "expression_receipt"
)

// ExpressionReceipt records local verification metadata, not authority,
// evaluator identity, or attestation. Hashes of private data may be guessable.
type ExpressionReceipt detachedReceiptWire

// ExpressionReview holds a pinned expression reconstructed before the holdout
// is accessed or evaluated.
type ExpressionReview struct {
	frozen      *FrozenExpression
	artifactPin string
}

// OpenExpressionReview validates and reconstructs the artifact without opening
// or scoring independent data. Call it before reading the holdout.
func OpenExpressionReview(snapshot al.Snapshot, artifact []byte, artifactPin string) (*ExpressionReview, error) {
	frozen, err := OpenExpression(snapshot, artifact, artifactPin)
	if err != nil {
		return nil, err
	}
	return &ExpressionReview{frozen: frozen, artifactPin: artifactPin}, nil
}

// PlanHash returns the identity of the already reconstructed plan.
func (r *ExpressionReview) PlanHash() string {
	if r == nil {
		return ""
	}
	return r.frozen.PlanHash()
}

// VerifyReceipt scores only the frozen expression against the exact supplied
// holdout bytes. A well-formed nonpassing suite returns count-only scores but
// no receipt or pin. Successful receipts bind the byte stream including
// whitespace; they contain no labels, values, identities, paths or timings.
func (r *ExpressionReview) VerifyReceipt(ctx context.Context, holdout []byte) ([]byte, string, ExpressionScore, error) {
	if r == nil || r.frozen == nil {
		return nil, "", ExpressionScore{}, al.Reject(al.Invalid)
	}
	raw, pin, counts, err := verifyDetachedReceipt(ctx, holdout, r.artifactPin, r.PlanHash(),
		expressionReceiptType, maxExpressionCases, func(ctx context.Context, cases []Scenario) (Metrics, error) {
			s, err := r.frozen.Verify(ctx, cases)
			return Metrics{Cases: s.Cases, Correct: s.Correct, Wrong: s.Wrong, Missing: s.Missing, Violations: s.Violations}, err
		})
	if err != nil {
		return nil, "", ExpressionScore{}, err
	}
	return raw, pin, ExpressionScore{
		Cases: counts.Cases, Correct: counts.Correct, Wrong: counts.Wrong,
		Missing: counts.Missing, Violations: counts.Violations,
	}, nil
}

// ExpressionReceiptView contains detached metadata and canonical plan text,
// not a plan handle, an admission decision or authority to apply the plan.
type ExpressionReceiptView struct {
	Canonical     string            `json:"canonical"`
	Receipt       ExpressionReceipt `json:"receipt"`
	ReceiptSHA256 string            `json:"receipt_sha256"`
}

// InspectExpressionReceipt checks two independently supplied pins and
// reconstructs the pinned plan without invoking it. The holdout is not
// accepted or rerun here. Matching checksums are not signatures.
func InspectExpressionReceipt(
	snapshot al.Snapshot, artifact []byte, artifactPin string, rawReceipt []byte, receiptPin string,
) (ExpressionReceiptView, error) {
	receipt, err := parseDetachedReceipt(rawReceipt, receiptPin, artifactPin, expressionReceiptType, maxExpressionCases)
	if err != nil {
		return ExpressionReceiptView{}, err
	}
	frozen, err := OpenExpression(snapshot, artifact, artifactPin)
	if err != nil {
		return ExpressionReceiptView{}, err
	}
	if receipt.PlanSHA256 != frozen.PlanHash() {
		return ExpressionReceiptView{}, al.Reject(al.Conflict)
	}
	return ExpressionReceiptView{
		Canonical: string(frozen.plan.Canonical()), Receipt: ExpressionReceipt(receipt), ReceiptSHA256: receiptPin,
	}, nil
}
