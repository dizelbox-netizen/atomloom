package lab

import (
	"context"
	"reflect"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// DraftComparison aggregates paired observations; it never includes inputs,
// outputs, fixture names or wall-clock measurements.
type DraftComparison struct {
	Status                 string              `json:"status"`
	Cases                  int                 `json:"cases"`
	Incumbent              DraftComparisonSide `json:"incumbent"`
	Candidate              DraftComparisonSide `json:"candidate"`
	OutputDisagreements    int                 `json:"output_disagreements"`
	ExecutionDisagreements int                 `json:"execution_disagreements"`
	Regressions            int                 `json:"regressions"`
	Improvements           int                 `json:"improvements"`
}

// MeasuredDraftComparison adds resource counters for exactly the same cases
// that completed successfully on both sides. It never returns row data.
type MeasuredDraftComparison struct {
	Comparison      DraftComparison `json:"comparison"`
	PairedSuccesses int             `json:"paired_successes"`
	Incumbent       al.RunStats     `json:"incumbent_counters"`
	Candidate       al.RunStats     `json:"candidate_counters"`
}

func addCounters(total *al.RunStats, next al.RunStats) {
	total.StepBudgetUsed += next.StepBudgetUsed
	total.NativeCalls += next.NativeCalls
	total.CacheHits += next.CacheHits
	total.OutputByteBudgetUsed += next.OutputByteBudgetUsed
}

type DraftComparisonSide struct {
	Status   string `json:"status"`
	PlanHash string `json:"plan_hash"`
	// StaticSteps counts the compiled top-level nodes, not dynamic calls,
	// time, money or other resource consumption.
	StaticSteps int `json:"static_steps"`
	Correct     int `json:"correct"`
	Wrong       int `json:"wrong"`
	Failed      int `json:"failed"`
}

func draftComparisonSide(p *al.Plan) DraftComparisonSide {
	return DraftComparisonSide{Status: "draft", PlanHash: p.Hash(), StaticSteps: len(p.Explain().Nodes)}
}

func evaluateComparedDraft(ctx context.Context, p *al.Plan, ex Scenario) (al.Inputs, al.Code) {
	out, _, code := evaluateDraftWithCounters(ctx, p, ex, false)
	return out, code
}

func evaluateDraftWithCounters(ctx context.Context, p *al.Plan, ex Scenario, measure bool) (al.Inputs, al.RunStats, al.Code) {
	n := ex.MaxSteps
	if n == 0 {
		n = 1024
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	runCtx := draftPlannerContext{ctx: ctx}
	limits := al.Limits{Steps: n, Bytes: 2 << 20, Timeout: time.Second}
	var out al.Inputs
	var stats al.RunStats
	var err error
	if measure {
		out, stats, err = p.ExecuteMeasured(runCtx, ex.Input, limits)
	} else {
		out, err = p.Execute(runCtx, ex.Input, limits)
	}
	if ctx.Err() != nil {
		return nil, al.RunStats{}, al.Canceled
	}
	if err != nil {
		return nil, al.RunStats{}, al.CodeOf(err)
	}
	return out, stats, ""
}

func (s *DraftComparisonSide) add(out, expected al.Inputs, code al.Code) bool {
	switch {
	case code != "":
		s.Failed++
	case reflect.DeepEqual(out, expected):
		s.Correct++
		return true
	default:
		s.Wrong++
	}
	return false
}

// CompareDrafts runs both allowlisted pure plans on exactly the same validated
// oracle cases. Both plans compile before either executes. A disagreement is
// observational only; the report never selects, approves or promotes a plan.
func CompareDrafts(ctx context.Context, s al.Snapshot, contract DraftContract, incumbent, candidate []byte, cases []Scenario) (DraftComparison, error) {
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	g, err := comparisonGate(ctx, s, contract, incumbent, candidate, cases)
	if err != nil {
		return DraftComparison{}, err
	}
	return g.compare(ctx, s, incumbent, candidate)
}

// CompareDraftsMeasured runs each plan once per case and reports paired
// resource counters alongside the same oracle evaluation as CompareDrafts.
func CompareDraftsMeasured(ctx context.Context, s al.Snapshot, contract DraftContract, incumbent, candidate []byte, cases []Scenario) (MeasuredDraftComparison, error) {
	ctx, cancel := context.WithTimeout(ctx, draftTime)
	defer cancel()
	g, err := comparisonGate(ctx, s, contract, incumbent, candidate, cases)
	if err != nil {
		return MeasuredDraftComparison{}, err
	}
	var report MeasuredDraftComparison
	plain, err := g.compareWithCounters(ctx, s, incumbent, candidate, &report, nil)
	if err != nil {
		return MeasuredDraftComparison{}, err
	}
	report.Comparison = plain
	return report, nil
}

func comparisonGate(ctx context.Context, s al.Snapshot, contract DraftContract, incumbent, candidate []byte, cases []Scenario) (draftGate, error) {
	fail := func(code al.Code) (draftGate, error) { return draftGate{}, al.Reject(code) }
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if len(cases) > MaxDraftCases || len(incumbent) > MaxDraftBytes || len(candidate) > MaxDraftBytes {
		return fail(al.Limit)
	}
	for _, ex := range cases {
		if len(ex.Allowed) != 0 || len(ex.Observations) != 0 || ex.State != "" || !ex.AsOf.IsZero() {
			return fail(al.Invalid)
		}
	}
	return newDraftGate(ctx, s, contract, cases)
}

func (g draftGate) compare(ctx context.Context, s al.Snapshot, incumbent, candidate []byte) (DraftComparison, error) {
	return g.compareWithCounters(ctx, s, incumbent, candidate, nil, nil)
}

func (g draftGate) compareWithCounters(ctx context.Context, s al.Snapshot, incumbent, candidate []byte, measured *MeasuredDraftComparison, details *draftDetails) (DraftComparison, error) {
	fail := func(code al.Code) (DraftComparison, error) { return DraftComparison{}, al.Reject(code) }
	left, err := g.compileComparedDocument(ctx, s, incumbent)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	right, err := g.compileComparedDocument(ctx, s, candidate)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	return compareDraftCases(ctx, left, right, g.cases, measured, details)
}

func compareDraftCases(ctx context.Context, left, right *al.Plan, cases []Scenario, measured *MeasuredDraftComparison, details *draftDetails) (DraftComparison, error) {
	return compareDraftCasesWithCrossCounts(ctx, left, right, cases, measured, details, nil)
}

func compareDraftCasesWithCrossCounts(ctx context.Context, left, right *al.Plan, cases []Scenario,
	measured *MeasuredDraftComparison, details *draftDetails, cross *HistoricalCrossCounts) (DraftComparison, error) {
	fail := func(code al.Code) (DraftComparison, error) { return DraftComparison{}, al.Reject(code) }
	report := DraftComparison{Status: "draft_comparison", Cases: len(cases), Incumbent: draftComparisonSide(left), Candidate: draftComparisonSide(right)}
	for index, ex := range cases {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		before, previousCounters, b := evaluateDraftWithCounters(ctx, left, ex, measured != nil)
		if b == al.Canceled || ctx.Err() != nil {
			return fail(al.Canceled)
		}
		after, candidateCounters, a := evaluateDraftWithCounters(ctx, right, ex, measured != nil)
		if a == al.Canceled || ctx.Err() != nil {
			return fail(al.Canceled)
		}
		if a == al.Denied || b == al.Denied {
			return fail(al.Denied)
		}
		if measured != nil && a == "" && b == "" {
			measured.PairedSuccesses++
			addCounters(&measured.Incumbent, previousCounters)
			addCounters(&measured.Candidate, candidateCounters)
		}
		oldOK, newOK := report.Incumbent.add(before, ex.Expected, b), report.Candidate.add(after, ex.Expected, a)
		if cross != nil {
			class := func(correct bool, code al.Code) int {
				if code != "" {
					return 2
				}
				if correct {
					return 0
				}
				return 1
			}
			cross[class(oldOK, b)][class(newOK, a)]++
		}
		if details != nil && (!oldOK || !newOK) {
			if err := details.add(index, ex.Expected, before, after, b, a, oldOK, newOK); err != nil {
				return fail(al.CodeOf(err))
			}
		}
		switch {
		case oldOK && !newOK:
			report.Regressions++
		case !oldOK && newOK:
			report.Improvements++
		}
		if a == "" && b == "" && !reflect.DeepEqual(before, after) {
			report.OutputDisagreements++
		}
		if a != b {
			report.ExecutionDisagreements++
		}
	}
	return report, nil
}
