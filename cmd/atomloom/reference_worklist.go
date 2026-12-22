package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func referenceWorklistCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	if len(args) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	cv, e := draftJSON(args[1], 64<<10)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	contract, e := lab.DecodeDraftContract(cv)
	if e != nil {
		return nil, e
	}
	ov, e := draftJSON(args[3], 4096)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	m, ok := ov.(al.Inputs)
	if !ok || len(m) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	minCases, ac := m["min_cases"].(int64)
	minFamilies, af := m["min_families"].(int64)
	maxResults, ar := m["max_results"].(int64)
	if !ac || !af || !ar || minCases < 3 || minFamilies < 3 || maxResults < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if minCases > lab.MaxReferenceWorklistObservations || minFamilies > lab.MaxReferenceWorklistObservations || maxResults > lab.MaxReferenceWorklistResults {
		return nil, al.Reject(al.Limit)
	}
	tv, e := draftJSON(args[2], 1<<20)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	rows, ok := tv.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > lab.MaxReferenceWorklistObservations {
		return nil, al.Reject(al.Limit)
	}
	tracesRaw := make([]any, 0, len(rows))
	outcomes := make([]string, 0, len(rows))
	for _, raw := range rows {
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		outcome, ok := row["outcome"].(string)
		if !ok || (outcome != "succeeded" && outcome != "failed") {
			return nil, al.Reject(al.Invalid)
		}
		tracesRaw = append(tracesRaw, row["trace"])
		outcomes = append(outcomes, outcome)
	}
	traces, e := referenceTraces(tracesRaw)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	obs := make([]lab.ReferenceObservation, len(traces))
	for i, trace := range traces {
		obs[i] = lab.ReferenceObservation{Outcome: outcomes[i], Trace: trace}
	}
	return lab.BuildReferenceWorklist(ctx, s, contract, obs, lab.ReferenceWorklistOptions{
		MinCases: int(minCases), MinFamilies: int(minFamilies), MaxResults: int(maxResults),
	})
}
