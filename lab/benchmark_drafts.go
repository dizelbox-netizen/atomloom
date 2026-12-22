package lab

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxBenchmarkDrafts = 8

type DraftBenchmarkCandidate struct {
	DraftComparisonSide
	Comparable bool `json:"comparable"`
	*al.RunStats
}

type DraftBenchmark struct {
	Status     string                    `json:"status"`
	Cases      int                       `json:"cases"`
	Candidates []DraftBenchmarkCandidate `json:"candidates"`
}

// BenchmarkDrafts measures several immutable pure plans on the same cases.
// It compiles all plans before executing any, and reports counter totals only
// for candidates that completed the entire common workload.
func BenchmarkDrafts(ctx context.Context, atoms al.Snapshot, contract DraftContract, documents [][]byte, cases []Scenario) (DraftBenchmark, error) {
	fail := func(code al.Code) (DraftBenchmark, error) { return DraftBenchmark{}, al.Reject(code) }
	if len(documents) < 2 {
		return fail(al.Invalid)
	}
	if len(documents) > MaxBenchmarkDrafts {
		return fail(al.Limit)
	}
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	g, e := comparisonGate(ctx, atoms, contract, documents[0], documents[1], cases)
	if e != nil {
		return fail(al.CodeOf(e))
	}
	plans := make([]*al.Plan, 0, len(documents))
	hashes := make(map[string]bool, len(documents))
	for _, doc := range documents {
		p, e := g.compileComparedDocument(ctx, atoms, doc)
		if e != nil {
			return fail(al.CodeOf(e))
		}
		if hashes[p.Hash()] {
			return fail(al.Conflict)
		}
		if e = p.RequirePure(); e != nil {
			return fail(al.CodeOf(e))
		}
		hashes[p.Hash()] = true
		plans = append(plans, p)
	}
	report := DraftBenchmark{Status: "draft_benchmark", Cases: len(g.cases), Candidates: make([]DraftBenchmarkCandidate, 0, len(plans))}
	for _, p := range plans {
		side := draftComparisonSide(p)
		var counters al.RunStats
		for _, ex := range g.cases {
			out, stats, code := evaluateDraftWithCounters(ctx, p, ex, true)
			if code == al.Canceled || ctx.Err() != nil {
				return fail(al.Canceled)
			}
			if code == al.Denied {
				return fail(al.Denied)
			}
			side.add(out, ex.Expected, code)
			if code == "" {
				addCounters(&counters, stats)
			}
		}
		result := DraftBenchmarkCandidate{DraftComparisonSide: side, Comparable: side.Failed == 0}
		if result.Comparable {
			result.RunStats = &counters
		}
		report.Candidates = append(report.Candidates, result)
	}
	return report, nil
}
