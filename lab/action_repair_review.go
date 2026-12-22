package lab

import (
	"bytes"
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

// The only extension to an ActionSuite case is an evaluator-owned family.
// Pass the original request/reply trees to the existing strict trace parser.
func repairActionSuite(atoms al.Snapshot, raw []byte) (*ActionSuite, []splitIdentity, error) {
	v, err := al.Decode(raw)
	if err != nil {
		return nil, nil, al.Reject(al.CodeOf(err))
	}
	m, _ := v.(al.Inputs)
	rows, _ := m["cases"].([]any)
	if len(rows) > MaxDraftCases {
		return nil, nil, al.Reject(al.Limit)
	}
	ids := make([]splitIdentity, 0, len(rows))
	inputs := map[string]bool{}
	groups := map[string]bool{}
	for _, x := range rows {
		item, _ := x.(al.Inputs)
		family, _ := item["family"].(string)
		label, _ := item["case_id"].(string)
		in, _ := item["input"].(al.Inputs)
		if !motifLabelOK(family) || in == nil {
			return nil, nil, al.Reject(al.Invalid)
		}
		fp := identify(Scenario{ID: label, Family: family, Input: in})
		if inputs[fp.Input] {
			return nil, nil, al.Reject(al.Conflict)
		}
		inputs[fp.Input], groups[fp.Family] = true, true
		ids = append(ids, fp)
		delete(item, "family")
	}
	body, err := json.Marshal(m)
	if err != nil {
		return nil, nil, al.Reject(al.Invalid)
	}
	suite, err := ParseActionSuite(atoms, body)
	if err != nil {
		return nil, nil, err
	}
	stops := 0
	for _, row := range suite.cases {
		if row.mustReview {
			stops++
		}
	}
	if len(groups) < 2 || stops == 0 || stops == len(rows) {
		return nil, nil, al.Reject(al.Invalid)
	}
	suite.digest = chainDigest(raw)
	return suite, ids, nil
}

type actionRepairWire struct {
	Schema         int              `json:"schema"`
	Type           string           `json:"type"`
	Spec           ActionRepairSpec `json:"spec"`
	Incumbent      json.RawMessage  `json:"incumbent"`
	Document       json.RawMessage  `json:"document"`
	EvidenceSHA256 string           `json:"evidence_sha256"`
	Excluded       []splitIdentity  `json:"excluded"`
}

// FrozenActionRepair is a pinned pair. It keeps no raw evaluator fixtures.
type FrozenActionRepair struct {
	atoms al.Snapshot
	wire  actionRepairWire
	pin   string
}

// OpenActionRepair reconstructs the entire bounded historical search before
// the host releases the holdout. Replaying also verifies uniqueness, lineage
// and the positions of prior failures, even across process restarts.
func OpenActionRepair(ctx context.Context, atoms al.Snapshot, artifact []byte, pin string, history []byte) (*FrozenActionRepair, error) {
	if len(artifact) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	if chainDigest(artifact) != pin {
		return nil, al.Reject(al.Conflict)
	}
	var w actionRepairWire
	if err := experimentDecode(artifact, &w); err != nil {
		return nil, err
	}
	if w.Schema != 1 || w.Type != "action_repair" {
		return nil, al.Reject(al.Invalid)
	}
	_, expected, err := SearchActionRepair(ctx, atoms, w.Spec, w.Incumbent, history)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(artifact, expected) {
		return nil, al.Reject(al.Conflict)
	}
	return &FrozenActionRepair{atoms, w, pin}, nil
}

type ActionRepairVerification struct {
	Status          string          `json:"status"`
	ArtifactSHA256  string          `json:"artifact_sha256"`
	Incumbent       ActionReport    `json:"incumbent"`
	Candidate       ActionReport    `json:"candidate"`
	Counterexamples []int           `json:"counterexamples"`
	Receipt         json.RawMessage `json:"receipt,omitempty"`
	ReceiptSHA256   string          `json:"receipt_sha256,omitempty"`
}

// Verify scores exactly the frozen pair. A counterexample produces a
// not_passed report and no receipt. It can never trigger a second search.
func (r *FrozenActionRepair) Verify(ctx context.Context, holdout []byte) (ActionRepairVerification, error) {
	var empty ActionRepairVerification
	if r == nil || r.pin == "" {
		return empty, al.Reject(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	if len(holdout) > MaxDraftBytes {
		return empty, al.Reject(al.Limit)
	}
	if chainDigest(holdout) != r.wire.Spec.HoldoutSHA256 {
		return empty, al.Reject(al.Conflict)
	}
	suite, ids, err := repairActionSuite(r.atoms, holdout)
	if err != nil {
		return empty, err
	}
	for _, a := range r.wire.Excluded {
		for _, b := range ids {
			if a.ID == b.ID || a.Input == b.Input || a.Family == b.Family {
				return empty, al.Reject(al.Conflict)
			}
		}
	}
	before, err := suite.Evaluate(ctx, r.wire.Incumbent)
	if err != nil {
		return empty, err
	}
	after, err := suite.Evaluate(ctx, r.wire.Document)
	if err != nil {
		return empty, err
	}
	result := ActionRepairVerification{Status: "not_passed", ArtifactSHA256: r.pin, Incumbent: before, Candidate: after, Counterexamples: actionCounterexamples(after)}
	if len(result.Counterexamples) == 0 {
		receipt := detachedReceiptWire{
			Schema: 1, Type: "action_repair_verification", ArtifactSHA256: r.pin, PlanSHA256: after.PlanHash,
			HoldoutSHA256: suite.digest, Cases: after.Metrics.Cases, Correct: after.Metrics.Correct + after.Metrics.ProperReview,
		}
		encoded, err := json.Marshal(receipt)
		if err != nil {
			return empty, al.Reject(al.Invalid)
		}
		result.Status = "passed"
		result.Receipt = encoded
		result.ReceiptSHA256 = chainDigest(encoded)
	}
	return result, nil
}
