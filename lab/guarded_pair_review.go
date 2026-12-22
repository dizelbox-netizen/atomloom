package lab

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxGuardedPairHoldoutBytes = maxDetachedHoldoutBytes
	MaxGuardedPairReceiptBytes = maxDetachedReceiptBytes
	guardedPairReceiptType     = "guarded_pair_receipt"
)

// GuardedPairReceipt records exact local verification metadata, not authority,
// evaluator identity, or attestation. Hashes of private data may be guessable.
type GuardedPairReceipt detachedReceiptWire

// GuardedPairReview is a pinned artifact reconstructed before holdout access.
type GuardedPairReview struct {
	frozen      *FrozenGuardedPair
	artifactPin string
}

// OpenGuardedPairReview validates the artifact and catalog without opening or
// scoring independent data. Call it before reading the holdout.
func OpenGuardedPairReview(snapshot al.Snapshot, artifact []byte, artifactPin string) (*GuardedPairReview, error) {
	frozen, err := OpenGuardedPair(snapshot, artifact, artifactPin)
	if err != nil {
		return nil, err
	}
	return &GuardedPairReview{frozen: frozen, artifactPin: artifactPin}, nil
}

// VerifyReceipt scores the exact supplied holdout bytes once. A well-formed
// nonpassing suite returns metrics but no receipt or pin. A successful receipt
// binds to the exact byte representation, including whitespace; it does not
// include any fixture labels, values, identities, paths or timing measures.
func (r *GuardedPairReview) VerifyReceipt(ctx context.Context, holdout []byte) ([]byte, string, Metrics, error) {
	if r == nil || r.frozen == nil {
		return nil, "", Metrics{}, al.Reject(al.Invalid)
	}
	return verifyDetachedReceipt(ctx, holdout, r.artifactPin, r.frozen.plan.Hash(),
		guardedPairReceiptType, maxGuardedPairCases, r.frozen.Verify)
}

// GuardedPairReceiptView contains only detached reviewed metadata and the
// canonical text of the reconstructed plan, not a handle to execute it.
type GuardedPairReceiptView struct {
	Canonical     string             `json:"canonical"`
	Receipt       GuardedPairReceipt `json:"receipt"`
	ReceiptSHA256 string             `json:"receipt_sha256"`
}

// InspectGuardedPairReceipt checks both independently supplied digest pins and
// reconstructs the current plan from the approved local catalog without
// invoking it or retriggering the holdout. Digest matching is not a signature.
// Studio can display the pinned receipt without claiming it reran evaluation.
func InspectGuardedPairReceipt(
	snapshot al.Snapshot, artifact []byte, artifactPin string, rawReceipt []byte, receiptPin string,
) (GuardedPairReceiptView, error) {
	receipt, err := parseDetachedReceipt(rawReceipt, receiptPin, artifactPin, guardedPairReceiptType, maxGuardedPairCases)
	if err != nil {
		return GuardedPairReceiptView{}, err
	}
	frozen, err := OpenGuardedPair(snapshot, artifact, artifactPin)
	if err != nil {
		return GuardedPairReceiptView{}, err
	}
	if receipt.PlanSHA256 != frozen.plan.Hash() {
		return GuardedPairReceiptView{}, al.Reject(al.Conflict)
	}
	return GuardedPairReceiptView{
		Canonical: string(frozen.plan.Canonical()), Receipt: GuardedPairReceipt(receipt), ReceiptSHA256: receiptPin,
	}, nil
}
