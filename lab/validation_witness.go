package lab

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"reflect"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	MaxValidationWitnessRows  = 64
	MaxValidationWitnessPairs = 128
	MaxValidationWitnessBytes = 256 << 10
)

type ValidationWitnessReview struct {
	plans       [2]*al.Plan
	contractPin string
	inputs      al.Ports
	port        string
}

type ValidationWitnessReceipt struct {
	Schema           int       `json:"schema"`
	Status           string    `json:"status"`
	ContractSHA256   string    `json:"contract_sha256"`
	CaseSHA256       string    `json:"case_sha256"`
	PlanSHA256       [2]string `json:"plan_sha256"`
	InputRows        int       `json:"input_rows"`
	Pairs            int       `json:"pairs"`
	RetainedOrdinals []int     `json:"retained_ordinals"`
}

func witnessPin(raw []byte, expected string) bool {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]) == expected
}

// OpenValidationWitnessReview pins and compiles both pure plans before the
// caller reads any validation input. It never runs either plan.
func OpenValidationWitnessReview(ctx context.Context, atoms al.Snapshot, raw []byte, contractPin string,
	candidates [2]ValidationBehaviorCandidate, port string) (*ValidationWitnessReview, error) {
	fail := func(code al.Code) (*ValidationWitnessReview, error) { return nil, al.Reject(code) }
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(raw) > 64<<10 {
		return fail(al.Limit)
	}
	if !validDigest(contractPin) {
		return fail(al.Invalid)
	}
	if !witnessPin(raw, contractPin) {
		return fail(al.Conflict)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	contract, e := DecodeDraftContract(v)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	g, e := newDraftContractGate(ctx, atoms, contract)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	if g.in[port] != al.Records {
		return fail(al.Invalid)
	}
	r := &ValidationWitnessReview{contractPin: contractPin, inputs: g.in, port: port}
	for i, item := range candidates {
		if !validDigest(item.ExpectedPlan) {
			return fail(al.Invalid)
		}
		p, e := g.compileComparedDocument(ctx, atoms, item.Document)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		if p.Hash() != item.ExpectedPlan {
			return fail(al.Conflict)
		}
		if e = p.RequirePure(); e != nil {
			return fail(al.CodeOf(e))
		}
		r.plans[i] = p
	}
	if r.plans[0].Hash() == r.plans[1].Hash() {
		return fail(al.Conflict)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return r, nil
}

// Reduce proves a single-row deletion fixed point on this exact validation
// input. Failed or incomplete trial series return no result; nothing is
// certified about global minimum cardinality or other inputs.
func (r *ValidationWitnessReview) Reduce(ctx context.Context, raw []byte, casePin string) (ValidationWitnessReceipt, error) {
	fail := func(code al.Code) (ValidationWitnessReceipt, error) {
		return ValidationWitnessReceipt{}, al.Reject(code)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if r == nil || r.plans[0] == nil || r.plans[1] == nil || !validDigest(casePin) {
		return fail(al.Invalid)
	}
	if len(raw) > MaxValidationWitnessBytes {
		return fail(al.Limit)
	}
	if !witnessPin(raw, casePin) {
		return fail(al.Conflict)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	original, ok := v.(al.Inputs)
	if !ok {
		return fail(al.Invalid)
	}
	original, _, e = draftData(original, r.inputs)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	rows, ok := original[r.port].([]any)
	if !ok {
		return fail(al.Invalid)
	}
	if len(rows) > MaxValidationWitnessRows {
		return fail(al.Limit)
	}
	pairs := 0
	differs := func(keep []int) (bool, al.Code) {
		if ctx.Err() != nil {
			return false, al.Canceled
		}
		if pairs == MaxValidationWitnessPairs {
			return false, al.Limit
		}
		selected := make([]any, 0, len(keep))
		for _, i := range keep {
			selected = append(selected, rows[i])
		}
		in := maps.Clone(original)
		in[r.port] = selected
		ex := Scenario{Input: in, MaxSteps: validationBehaviorSteps}
		pairs++
		left, code := evaluateComparedDraft(ctx, r.plans[0], ex)
		if code != "" {
			return false, code
		}
		right, code := evaluateComparedDraft(ctx, r.plans[1], ex)
		if ctx.Err() != nil {
			return false, al.Canceled
		}
		if code != "" {
			return false, code
		}
		return !reflect.DeepEqual(left, right), ""
	}
	keep := make([]int, len(rows))
	for i := range keep {
		keep[i] = i
	}
	diff, code := differs(keep)
	if code != "" {
		return fail(code)
	}
	if !diff {
		return fail(al.Conflict)
	}
	for {
		removed := false
		for i := range keep {
			try := slices.Delete(slices.Clone(keep), i, i+1)
			diff, code := differs(try)
			if code != "" {
				return fail(code)
			}
			if diff {
				keep = try
				removed = true
				break
			}
		}
		if !removed {
			break
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return ValidationWitnessReceipt{Schema: 1, Status: "one_row_minimal", ContractSHA256: r.contractPin,
		CaseSHA256: casePin, PlanSHA256: [2]string{r.plans[0].Hash(), r.plans[1].Hash()},
		InputRows: len(rows), Pairs: pairs, RetainedOrdinals: keep}, nil
}
