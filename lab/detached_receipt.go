package lab

import (
	"bytes"
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	maxDetachedHoldoutBytes = 1 << 20
	maxDetachedReceiptBytes = 4 << 10
)

// Field order is part of the canonical v1 encoding shared by both profiles.
type detachedReceiptWire struct {
	Schema         int    `json:"schema"`
	Type           string `json:"type"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	PlanSHA256     string `json:"plan_sha256"`
	HoldoutSHA256  string `json:"holdout_sha256"`
	Cases          int    `json:"cases"`
	Correct        int    `json:"correct"`
}

func decodeReceiptHoldout(raw []byte, maxCases int) ([]Scenario, error) {
	value, err := al.Decode(raw)
	if err != nil {
		return nil, err
	}
	rows, ok := value.([]any)
	if !ok || len(rows) < 2 || len(rows) > maxCases {
		return nil, al.Reject(al.Invalid)
	}
	examples := make([]Scenario, 0, len(rows))
	for _, row := range rows {
		fields, ok := row.(al.Inputs)
		if !ok || len(fields) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		id, idOK := fields["case_id"].(string)
		family, familyOK := fields["family"].(string)
		input, inputOK := fields["input"].(al.Inputs)
		expected, expectedOK := fields["expected"].(al.Inputs)
		if !idOK || !familyOK || !inputOK || !expectedOK {
			return nil, al.Reject(al.Invalid)
		}
		examples = append(examples, Scenario{Schema: 1, ID: id, Family: family, Input: input, Expected: expected})
	}
	return examples, nil
}

// The typed review wrappers supply a verifier obtained by opening their
// respective artifact first. This helper is not exposed as an evaluator API.
func verifyDetachedReceipt(ctx context.Context, holdout []byte, artifactPin, planPin, kind string, maxCases int,
	verify func(context.Context, []Scenario) (Metrics, error),
) ([]byte, string, Metrics, error) {
	if ctx.Err() != nil {
		return nil, "", Metrics{}, al.Reject(al.Canceled)
	}
	if len(holdout) > maxDetachedHoldoutBytes {
		return nil, "", Metrics{}, al.Reject(al.Limit)
	}
	raw := bytes.Clone(holdout)
	examples, err := decodeReceiptHoldout(raw, maxCases)
	if err != nil {
		return nil, "", Metrics{}, err
	}
	metrics, err := verify(ctx, examples)
	if err != nil {
		return nil, "", Metrics{}, err
	}
	if ctx.Err() != nil {
		return nil, "", Metrics{}, al.Reject(al.Canceled)
	}
	if metrics.Cases != len(examples) || metrics.Correct != metrics.Cases ||
		metrics.Wrong != 0 || metrics.Missing != 0 || metrics.Violations != 0 {
		return nil, "", metrics, nil
	}
	receipt := detachedReceiptWire{
		Schema: 1, Type: kind, ArtifactSHA256: artifactPin, PlanSHA256: planPin,
		HoldoutSHA256: chainDigest(raw), Cases: metrics.Cases, Correct: metrics.Correct,
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		return nil, "", Metrics{}, al.Reject(al.Invalid)
	}
	return encoded, chainDigest(encoded), metrics, nil
}

// parseDetachedReceipt verifies metadata and its pin only. It accepts neither
// a plan handle nor a verifier, and cannot read or rerun a holdout.
func parseDetachedReceipt(raw []byte, receiptPin, artifactPin, kind string, maxCases int) (detachedReceiptWire, error) {
	var receipt, empty detachedReceiptWire
	if len(raw) > maxDetachedReceiptBytes {
		return empty, al.Reject(al.Limit)
	}
	if !validDigest(receiptPin) || chainDigest(raw) != receiptPin {
		return empty, al.Reject(al.Conflict)
	}
	if _, err := al.Decode(raw); err != nil {
		return empty, err
	}
	if err := json.Unmarshal(raw, &receipt); err != nil || receipt.Schema != 1 ||
		receipt.Type != kind || !validDigest(receipt.ArtifactSHA256) ||
		!validDigest(receipt.PlanSHA256) || !validDigest(receipt.HoldoutSHA256) ||
		receipt.Cases < 2 || receipt.Cases > maxCases || receipt.Correct != receipt.Cases {
		return empty, al.Reject(al.Invalid)
	}
	canonical, err := json.Marshal(receipt)
	if err != nil || !bytes.Equal(canonical, raw) {
		return empty, al.Reject(al.Invalid)
	}
	if receipt.ArtifactSHA256 != artifactPin {
		return empty, al.Reject(al.Conflict)
	}
	return receipt, nil
}
