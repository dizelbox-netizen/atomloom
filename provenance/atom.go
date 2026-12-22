// Package provenance checks declared source eligibility against exact local
// evidence bytes. It grants no authority and performs no I/O.
package provenance

import (
	"context"
	"encoding/json"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

// Register installs the pure textual source inventory atom.
func Register(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "source.inventory", Version: "1.0.0", Effect: al.Pure,
			Inputs: al.Ports{"policy": al.String, "manifest": al.String, "manifest_sha256": al.String, "evidence": al.Records},
			Output: al.Object},
		Apply: sourceInventoryAtom,
	})
}

func sourceInventoryAtom(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	policy, pok := in["policy"].(string)
	manifest, mok := in["manifest"].(string)
	pin, hok := in["manifest_sha256"].(string)
	rows, rok := in["evidence"].([]any)
	if !pok || !mok || !hok || !rok {
		return nil, al.Reject(al.Invalid)
	}
	if len(policy) > MaxSourcePolicyBytes || len(manifest) > MaxSourceManifestBytes || len(rows) > MaxSourceCount {
		return nil, al.Reject(al.Limit)
	}
	evidence := make([]SourceEvidence, 0, len(rows))
	total := 0
	for _, row := range rows {
		if !sourceKeys(row, "id", "text") {
			return nil, al.Reject(al.Invalid)
		}
		row := row.(al.Inputs)
		id, iok := row["id"].(string)
		body, bok := row["text"].(string)
		if !iok || !bok {
			return nil, al.Reject(al.Invalid)
		}
		if len(body) > MaxSourceEvidenceBytes || len(body) > MaxSourceEvidenceTotal-total {
			return nil, al.Reject(al.Limit)
		}
		if !utf8.ValidString(body) {
			return nil, al.Reject(al.Invalid)
		}
		total += len(body)
		evidence = append(evidence, SourceEvidence{ID: id, Bytes: []byte(body)})
	}
	report, err := InspectSourceInventory([]byte(policy), []byte(manifest), pin, evidence)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(report)
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Decode(body)
}
