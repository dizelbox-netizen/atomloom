package lab

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxFanoutHoldoutBytes = maxDetachedHoldoutBytes
	MaxFanoutReceiptBytes = maxDetachedReceiptBytes
	fanoutReceiptType     = "fanout_receipt"
)

// FanoutReceipt records exact local verification metadata, not authority,
// evaluator identity, or attestation. Hashes of private data may be guessable.
type FanoutReceipt detachedReceiptWire

// FanoutReview is a pinned artifact reconstructed before holdout access.
type FanoutReview struct {
	frozen      *FrozenFanout
	artifactPin string
}

// OpenFanoutReview validates the artifact and catalog without opening or
// scoring independent data. Call it before reading the holdout.
func OpenFanoutReview(snapshot al.Snapshot, artifact []byte, artifactPin string) (*FanoutReview, error) {
	frozen, err := OpenFanout(snapshot, artifact, artifactPin)
	if err != nil {
		return nil, err
	}
	return &FanoutReview{frozen: frozen, artifactPin: artifactPin}, nil
}

// PlanHash returns the identity of the already reconstructed plan.
func (r *FanoutReview) PlanHash() string {
	if r == nil {
		return ""
	}
	return r.frozen.PlanHash()
}

// VerifyReceipt scores the exact supplied holdout bytes once. A well-formed
// nonpassing suite returns metrics but no receipt or pin. A successful receipt
// binds even holdout whitespace, but carries no fixture labels, values,
// identities, paths or timings.
func (r *FanoutReview) VerifyReceipt(ctx context.Context, holdout []byte) ([]byte, string, Metrics, error) {
	if r == nil || r.frozen == nil {
		return nil, "", Metrics{}, al.Reject(al.Invalid)
	}
	return verifyDetachedReceipt(ctx, holdout, r.artifactPin, r.PlanHash(),
		fanoutReceiptType, maxFanoutCases, r.frozen.Verify)
}

// FanoutReceiptView contains detached metadata and the canonical text of the
// reconstructed plan, not a handle to execute it.
type FanoutReceiptView struct {
	Canonical     string        `json:"canonical"`
	Receipt       FanoutReceipt `json:"receipt"`
	ReceiptSHA256 string        `json:"receipt_sha256"`
}

// InspectFanoutReceipt checks two separately supplied pins, reconstructs the
// current pure plan without invoking it, and returns detached display data.
// It does not read the holdout, prove authorship, or grant permission.
func InspectFanoutReceipt(
	snapshot al.Snapshot, artifact []byte, artifactPin string, rawReceipt []byte, receiptPin string,
) (FanoutReceiptView, error) {
	receipt, err := parseDetachedReceipt(rawReceipt, receiptPin, artifactPin, fanoutReceiptType, maxFanoutCases)
	if err != nil {
		return FanoutReceiptView{}, err
	}
	frozen, err := OpenFanout(snapshot, artifact, artifactPin)
	if err != nil {
		return FanoutReceiptView{}, err
	}
	if receipt.PlanSHA256 != frozen.PlanHash() {
		return FanoutReceiptView{}, al.Reject(al.Conflict)
	}
	return FanoutReceiptView{
		Canonical: string(frozen.plan.Canonical()), Receipt: FanoutReceipt(receipt), ReceiptSHA256: receiptPin,
	}, nil
}
