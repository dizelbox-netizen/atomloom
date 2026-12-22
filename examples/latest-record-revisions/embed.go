// Package latestrecordrevisions contains the public synthetic Lab fixtures.
package latestrecordrevisions

import (
	"context"
	_ "embed"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

//go:embed lab/contract.json
var contract []byte

//go:embed lab/arrival-order.json
var baseline []byte

//go:embed flow.loom.json
var candidate []byte

//go:embed lab/holdout.json
var holdout []byte

// EditorFixture returns the exact editable byte strings used by the demo.
func EditorFixture() map[string]string {
	return map[string]string{"contract": string(contract), "incumbent": string(baseline),
		"candidate": string(candidate), "cases": string(holdout)}
}

// Compare runs the two fixed pure plans on the embedded holdout only.
func Compare(ctx context.Context, atoms al.Snapshot) (lab.MeasuredDraftComparison, error) {
	contractValue, e := al.Decode(contract)
	if e != nil {
		return lab.MeasuredDraftComparison{}, e
	}
	c, e := lab.DecodeDraftContract(contractValue)
	if e != nil {
		return lab.MeasuredDraftComparison{}, e
	}
	raw, e := al.Decode(holdout)
	if e != nil {
		return lab.MeasuredDraftComparison{}, e
	}
	cases, e := lab.DecodeDraftCases(raw)
	if e != nil {
		return lab.MeasuredDraftComparison{}, e
	}
	return lab.CompareDraftsMeasured(ctx, atoms, c, baseline, candidate, cases)
}
