package lab

import (
	"context"
	"encoding/json"
	"regexp"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxDraftRelationBytes = 256 << 10
const MaxDraftRelationPairs = 12
const relationSteps = 128

var relationLabel = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

type DraftRelationRow struct {
	Pair   int    `json:"pair"`
	Status string `json:"status"`
}
type DraftRelationCandidate struct {
	Candidate   int                `json:"candidate"`
	Passed      int                `json:"passed"`
	Mismatch    int                `json:"mismatch"`
	Incomplete  int                `json:"incomplete"`
	Results     []DraftRelationRow `json:"results"`
	NativeCalls *int64             `json:"native_calls,omitempty"`
}
type DraftRelationReport struct {
	Schema     int                      `json:"schema"`
	Status     string                   `json:"status"`
	Pairs      int                      `json:"pairs"`
	Comparable bool                     `json:"comparable"`
	Candidates []DraftRelationCandidate `json:"candidates"`
}
type DraftRelationReview struct {
	gate   draftGate
	output string
	deltas map[string]int64
	plans  []*al.Plan
}

func relationPin(raw []byte, pin string, limit int) error {
	if len(raw) > limit {
		return al.Reject(al.Limit)
	}
	if !validDigest(pin) || len(raw) == 0 {
		return al.Reject(al.Invalid)
	}
	if chainDigest(raw) != pin {
		return al.Reject(al.Conflict)
	}
	return nil
}

// OpenDraftRelationReview validates the exact reviewed roster, policy and
// contract, then compiles all pinned pure plans without reading any blind data.
func OpenDraftRelationReview(ctx context.Context, atoms al.Snapshot, contractRaw, policyRaw, rosterRaw []byte, policyPin, rosterPin string) (*DraftRelationReview, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if e := relationPin(policyRaw, policyPin, 16<<10); e != nil {
		return nil, e
	}
	if e := relationPin(rosterRaw, rosterPin, al.MaxBytes); e != nil {
		return nil, e
	}
	v, e := al.Decode(rosterRaw)
	if e != nil {
		return nil, e
	}
	roster, ok := v.(al.Inputs)
	contractPin, cOK := roster["contract_sha256"].(string)
	candidates, lOK := roster["candidates"].([]any)
	if !ok || len(roster) != 3 || roster["schema"] != int64(1) || !cOK || !lOK || len(candidates) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	if len(candidates) > 4 {
		return nil, al.Reject(al.Limit)
	}
	if e = relationPin(contractRaw, contractPin, 64<<10); e != nil {
		return nil, e
	}
	v, e = al.Decode(contractRaw)
	if e != nil {
		return nil, e
	}
	contract, e := DecodeDraftContract(v)
	if e != nil {
		return nil, e
	}
	gate, e := newDraftContractGate(ctx, atoms, contract)
	if e != nil {
		return nil, e
	}
	v, e = al.Decode(policyRaw)
	if e != nil {
		return nil, e
	}
	policy, ok := v.(al.Inputs)
	output, oOK := policy["output"].(string)
	list, lOK := policy["relations"].([]any)
	if !ok || len(policy) != 2 || !oOK || !lOK || gate.out[output] != al.Int || len(list) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(list) > MaxDraftRelationPairs {
		return nil, al.Reject(al.Limit)
	}
	review := &DraftRelationReview{gate: gate, output: output, deltas: map[string]int64{}}
	for _, row := range list {
		item, ok := row.(al.Inputs)
		id, idOK := item["id"].(string)
		kind, kOK := item["kind"].(string)
		_, used := review.deltas[id]
		if !ok || !idOK || !relationLabel.MatchString(id) || !kOK || used {
			return nil, al.Reject(al.Invalid)
		}
		switch kind {
		case "unchanged":
			if len(item) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			review.deltas[id] = 0
		case "delta_int64":
			d, ok := item["delta"].(int64)
			if len(item) != 3 || !ok || d == 0 {
				return nil, al.Reject(al.Invalid)
			}
			review.deltas[id] = d
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	planIDs := map[string]bool{}
	for _, row := range candidates {
		c, ok := row.(al.Inputs)
		doc, dOK := c["document"].(string)
		expected, eOK := c["expected_plan"].(string)
		if !ok || len(c) != 2 || !dOK || !eOK || len(doc) == 0 || !validDigest(expected) {
			return nil, al.Reject(al.Invalid)
		}
		p, e := gate.compileComparedDocument(ctx, atoms, []byte(doc))
		if e != nil {
			return nil, e
		}
		if e = p.RequirePure(); e != nil {
			return nil, e
		}
		if p.Hash() != expected || planIDs[expected] {
			return nil, al.Reject(al.Conflict)
		}
		planIDs[expected] = true
		review.plans = append(review.plans, p)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return review, nil
}

type pairedRelation struct {
	base, variant al.Inputs
	delta         int64
}

func (r *DraftRelationReview) validatePairs(ctx context.Context, raw []byte, pin string) ([]pairedRelation, error) {
	if e := relationPin(raw, pin, MaxDraftRelationBytes); e != nil {
		return nil, e
	}
	value, e := al.Decode(raw)
	if e != nil {
		return nil, e
	}
	cases, ok := value.([]any)
	if !ok || len(cases) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(cases) > MaxDraftRelationPairs {
		return nil, al.Reject(al.Limit)
	}
	seenID, seenInput, covered := map[string]bool{}, map[string]bool{}, map[string]bool{}
	pairs := make([]pairedRelation, 0, len(cases))
	for _, row := range cases {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		item, ok := row.(al.Inputs)
		id, iOK := item["case_id"].(string)
		family, fOK := item["family"].(string)
		relation, rOK := item["relation_id"].(string)
		delta, exists := r.deltas[relation]
		if !ok || len(item) != 5 || !iOK || !fOK || !rOK || !exists || !relationLabel.MatchString(id) || !relationLabel.MatchString(family) {
			return nil, al.Reject(al.Invalid)
		}
		if seenID[id] {
			return nil, al.Reject(al.Conflict)
		}
		seenID[id], covered[relation] = true, true
		var sides [2]al.Inputs
		for i, name := range []string{"base", "variant"} {
			input, ok := item[name].(al.Inputs)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			normalized, _, e := draftData(input, r.gate.in)
			if e != nil {
				return nil, e
			}
			// JSON marshaling of normalized typed maps fixes member order; preserves
			// array order and exact string content without fuzzy aliasing.
			canon, e := json.Marshal(normalized)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			key := string(canon)
			if seenInput[key] {
				return nil, al.Reject(al.Conflict)
			}
			seenInput[key] = true
			if e = r.plans[0].ValidateInputs(normalized); e != nil {
				return nil, al.Reject(al.CodeOf(e))
			}
			sides[i] = normalized
		}
		pairs = append(pairs, pairedRelation{sides[0], sides[1], delta})
	}
	if len(covered) != len(r.deltas) {
		return nil, al.Reject(al.Invalid)
	}
	return pairs, nil
}

func exactRelationDelta(base, variant, delta int64) bool {
	if delta >= 0 {
		return variant >= base && uint64(variant)-uint64(base) == uint64(delta)
	}
	return base >= variant && uint64(base)-uint64(variant) == uint64(-(delta+1))+1
}

// Evaluate checks all blind inputs before dispatch. Only a complete common
// workload exposes native counters; counters are not timings or rankings.
func (r *DraftRelationReview) Evaluate(ctx context.Context, raw []byte, pin string) (DraftRelationReport, error) {
	fail := func(code al.Code) (DraftRelationReport, error) { return DraftRelationReport{}, al.Reject(code) }
	if r == nil || len(r.plans) < 2 {
		return fail(al.Invalid)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	pairs, e := r.validatePairs(ctx, raw, pin)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	report := DraftRelationReport{Schema: 1, Status: "blind_relations", Pairs: len(pairs), Comparable: true, Candidates: make([]DraftRelationCandidate, len(r.plans))}
	totals := make([]int64, len(r.plans))
	for i, p := range r.plans {
		row := &report.Candidates[i]
		row.Candidate = i + 1
		row.Results = make([]DraftRelationRow, 0, len(pairs))
		for j, pair := range pairs {
			b, sb, eb := evaluateDraftWithCounters(ctx, p, Scenario{Input: pair.base, MaxSteps: relationSteps}, true)
			if ctx.Err() != nil || eb == al.Canceled {
				return fail(al.Canceled)
			}
			if eb == al.Denied {
				return fail(al.Denied)
			}
			v, sv, ev := evaluateDraftWithCounters(ctx, p, Scenario{Input: pair.variant, MaxSteps: relationSteps}, true)
			if ctx.Err() != nil || ev == al.Canceled {
				return fail(al.Canceled)
			}
			if ev == al.Denied {
				return fail(al.Denied)
			}
			if eb == "" {
				totals[i] += sb.NativeCalls
			}
			if ev == "" {
				totals[i] += sv.NativeCalls
			}
			status := "incomplete"
			before, bOK := b[r.output].(int64)
			after, vOK := v[r.output].(int64)
			switch {
			case eb != "" || ev != "" || !bOK || !vOK:
				row.Incomplete++
				report.Comparable = false
			case exactRelationDelta(before, after, pair.delta):
				row.Passed++
				status = "pass"
			default:
				row.Mismatch++
				status = "mismatch"
			}
			row.Results = append(row.Results, DraftRelationRow{Pair: j + 1, Status: status})
		}
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if report.Comparable {
		for i := range report.Candidates {
			report.Candidates[i].NativeCalls = &totals[i]
		}
	}
	return report, nil
}
