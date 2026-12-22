package lab

import (
	"context"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func referenceSourceInputs(ctx context.Context, s al.Snapshot, c DraftContract, traces []ReferenceTrace, sources, checks []Scenario) ([]string, error) {
	if len(sources) > referenceMaxTraces {
		return nil, al.Reject(al.Limit)
	}
	if len(sources) != len(traces) {
		return nil, al.Reject(al.Invalid)
	}
	g, err := newDraftGate(ctx, s, c, sources)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]string, len(traces))
	for _, trace := range traces {
		if !motifLabelOK(trace.ID) || !motifLabelOK(trace.Family) || byID[trace.ID] != "" {
			return nil, al.Reject(al.Invalid)
		}
		byID[trace.ID] = trace.Family
	}
	inputs := make(map[string]bool, len(sources))
	out := make([]string, 0, len(sources))
	for i, ex := range sources {
		if byID[ex.ID] == "" || byID[ex.ID] != ex.Family || len(ex.Allowed) != 0 || len(ex.Observations) != 0 || ex.State != "" || !ex.AsOf.IsZero() {
			return nil, al.Reject(al.Invalid)
		}
		delete(byID, ex.ID)
		ex.Input = g.cases[i].Input
		digest := identify(ex).Input
		if !validDigest(digest) {
			return nil, al.Reject(al.Invalid)
		}
		if inputs[digest] {
			return nil, al.Reject(al.Conflict)
		}
		inputs[digest] = true
		out = append(out, digest)
	}
	for _, check := range checks {
		if inputs[identify(check).Input] {
			return nil, al.Reject(al.Conflict)
		}
	}
	slices.Sort(out)
	return out, nil
}
