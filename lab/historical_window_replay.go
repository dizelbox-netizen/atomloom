package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxHistoricalWindowsBytes = 32 << 10

// FrozenDraftWindowsRequest uses independent byte pins and the already
// reviewed ordered pair. None of these digests is authorization or proof
// of when a caller first saw the recorded cases.
type FrozenDraftWindowsRequest struct {
	Frozen, Contract, Windows                   []byte
	FrozenSHA256, ContractSHA256, WindowsSHA256 string
	CasesSHA256                                 string
	Incumbent, Candidate                        ShortlistDocument
}

// HistoricalCrossCounts uses incumbent rows and candidate columns, both
// in order correct, wrong, failed. No per-case detail is retained.
type HistoricalCrossCounts [3][3]int

type HistoricalDraftWindow struct {
	Window      int                   `json:"window"`
	Comparison  DraftComparison       `json:"comparison"`
	CrossCounts HistoricalCrossCounts `json:"cross_counts"`
}

type HistoricalWindowsReport struct {
	Schema                int                     `json:"schema"`
	Status                string                  `json:"status"`
	ContractSHA256        string                  `json:"contract_sha256"`
	FrozenSHA256          string                  `json:"frozen_sha256"`
	WindowsSHA256         string                  `json:"windows_sha256"`
	CasesSHA256           string                  `json:"cases_sha256"`
	IncumbentSourceSHA256 string                  `json:"incumbent_source_sha256"`
	IncumbentPlanSHA256   string                  `json:"incumbent_plan_sha256"`
	CandidateSourceSHA256 string                  `json:"candidate_source_sha256"`
	CandidatePlanSHA256   string                  `json:"candidate_plan_sha256"`
	Windows               []HistoricalDraftWindow `json:"windows"`
}

type historicalWindows struct {
	ids  []string
	ends []int
}

func decodeHistoricalWindows(ctx context.Context, raw []byte) (historicalWindows, error) {
	fail := func(code al.Code) (historicalWindows, error) { return historicalWindows{}, al.Reject(code) }
	if !utf8.Valid(raw) {
		return fail(al.Invalid)
	}
	decoded, err := al.Decode(raw)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	doc, ok := decoded.(al.Inputs)
	cutoff, cutOK := doc["evaluation_cutoff"].(int64)
	windows, windowsOK := doc["windows"].([]any)
	if !ok || len(doc) != 4 || doc["schema"] != int64(1) || doc["profile"] != "historical-draft-windows-v1" ||
		!cutOK || !windowsOK || len(windows) < 2 {
		return fail(al.Invalid)
	}
	if len(windows) > 4 {
		return fail(al.Limit)
	}
	var result historicalWindows
	seen, families := map[string]bool{}, map[string]int{}
	var previousEnd int64
	for i, rawWindow := range windows {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		window, ok := rawWindow.(al.Inputs)
		start, startOK := window["start"].(int64)
		end, endOK := window["end"].(int64)
		cases, casesOK := window["cases"].([]any)
		if !ok || len(window) != 3 || !startOK || !endOK || !casesOK ||
			start >= end || end > cutoff || (i > 0 && previousEnd > start) || len(cases) == 0 {
			return fail(al.Invalid)
		}
		if len(cases) > MaxShortlistUnits-len(result.ids) {
			return fail(al.Limit)
		}
		var previousDecision int64
		for j, rawCase := range cases {
			if ctx.Err() != nil {
				return fail(al.Canceled)
			}
			row, ok := rawCase.(al.Inputs)
			id, idOK := row["case_id"].(string)
			family, familyOK := row["family"].(string)
			feature, featureOK := row["feature_available"].(int64)
			decision, decisionOK := row["decision"].(int64)
			label, labelOK := row["label_available"].(int64)
			if !ok || len(row) != 5 || !idOK || !familyOK || !motifLabelOK(id) || !motifLabelOK(family) ||
				!featureOK || !decisionOK || !labelOK || feature > decision || decision < start ||
				decision >= end || label < decision || label > cutoff || (j > 0 && decision < previousDecision) {
				return fail(al.Invalid)
			}
			if w, exists := families[family]; seen[id] || (exists && w != i) {
				return fail(al.Conflict)
			}
			families[family], seen[id], previousDecision = i, true, decision
			result.ids = append(result.ids, id)
		}
		previousEnd = end
		result.ends = append(result.ends, len(result.ids))
	}
	return result, nil
}

// PreflightFrozenDraftWindows validates the same pinned pair and window metadata
// as ReplayFrozenDraftWindows without reading or executing the case suite.
// Counts describe caller-supplied windows, not successful executions.
func PreflightFrozenDraftWindows(ctx context.Context, atoms al.Snapshot, req FrozenDraftWindowsRequest) ([]int, error) {
	if ctx == nil {
		return nil, al.Reject(al.Invalid)
	}
	ctx, stop := context.WithTimeout(ctx, draftTime)
	defer stop()
	windows, _, err := prepareFrozenDraftWindows(ctx, atoms, req)
	if err != nil {
		return nil, err
	}
	counts, previous := make([]int, 0, len(windows.ends)), 0
	for _, end := range windows.ends {
		counts = append(counts, end-previous)
		previous = end
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return counts, nil
}

func validateFrozenDraftWindowsEnvelope(req FrozenDraftWindowsRequest) error {
	if !validDigest(req.FrozenSHA256) || !validDigest(req.ContractSHA256) ||
		!validDigest(req.WindowsSHA256) || !validDigest(req.CasesSHA256) {
		return al.Reject(al.Invalid)
	}
	if len(req.Frozen) > MaxFrozenShortlistBytes || len(req.Windows) > MaxHistoricalWindowsBytes ||
		len(req.Contract) > MaxShortlistContractBytes {
		return al.Reject(al.Limit)
	}
	return nil
}

func prepareFrozenDraftWindows(ctx context.Context, atoms al.Snapshot, req FrozenDraftWindowsRequest) (historicalWindows, frozenShortlistCompiled, error) {
	fail := func(code al.Code) (historicalWindows, frozenShortlistCompiled, error) {
		return historicalWindows{}, frozenShortlistCompiled{}, al.Reject(code)
	}
	if err := validateFrozenDraftWindowsEnvelope(req); err != nil {
		return fail(al.CodeOf(err))
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if chainDigest(req.Frozen) != req.FrozenSHA256 || chainDigest(req.Windows) != req.WindowsSHA256 ||
		chainDigest(req.Contract) != req.ContractSHA256 {
		return fail(al.Conflict)
	}
	windows, err := decodeHistoricalWindows(ctx, req.Windows)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	var prepared frozenShortlistCompiled
	frozen, err := freezeDraftShortlist(ctx, atoms, req.Contract, req.ContractSHA256,
		req.Incumbent, []ShortlistDocument{req.Candidate}, &prepared)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	canonical, err := json.Marshal(frozen)
	if err != nil {
		return fail(al.Failed)
	}
	if !bytes.Equal(append(canonical, '\n'), req.Frozen) {
		return fail(al.Conflict)
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return windows, prepared, nil
}

// ReplayFrozenDraftWindows evaluates two already reviewed pure formulas against
// caller-attested historical windows. It never selects a winner or verifies
// chronology beyond the supplied metadata. The optional I/O belongs to the
// caller's reader, which is invoked once after admitting the frozen pair and
// all window metadata, and must respect cancellation and bounded reads.
func ReplayFrozenDraftWindows(ctx context.Context, atoms al.Snapshot, req FrozenDraftWindowsRequest,
	readCases func(context.Context) ([]byte, error)) (HistoricalWindowsReport, error) {
	fail := func(code al.Code) (HistoricalWindowsReport, error) {
		return HistoricalWindowsReport{}, al.Reject(code)
	}
	if ctx == nil || readCases == nil {
		return fail(al.Invalid)
	}
	ctx, stop := context.WithTimeout(ctx, draftTime)
	defer stop()
	windows, prepared, err := prepareFrozenDraftWindows(ctx, atoms, req)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	raw, err := readCases(ctx)
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if len(raw) > MaxFormulaReplayCasesBytes {
		return fail(al.Limit)
	}
	if chainDigest(raw) != req.CasesSHA256 {
		return fail(al.Conflict)
	}
	if !utf8.Valid(raw) {
		return fail(al.Invalid)
	}
	wire, err := al.Decode(raw)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if r, ok := wire.([]any); ok && len(r) > MaxShortlistUnits {
		return fail(al.Limit)
	}
	cases, err := DecodeDraftCases(wire)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	if len(cases) != len(windows.ids) {
		return fail(al.Conflict)
	}
	for i, example := range cases {
		if example.ID != windows.ids[i] {
			return fail(al.Conflict)
		}
	}
	gate, err := newDraftGate(ctx, atoms, prepared.contract, cases)
	if err != nil {
		return fail(al.CodeOf(err))
	}
	for i, example := range gate.cases {
		if ctx.Err() != nil {
			return fail(al.Canceled)
		}
		for j := 0; j < i; j++ {
			if reflect.DeepEqual(gate.cases[j].Input, example.Input) {
				return fail(al.Conflict)
			}
		}
		for _, p := range prepared.plans {
			if err = p.ValidateInputs(example.Input); err != nil {
				return fail(al.CodeOf(err))
			}
		}
	}
	report := HistoricalWindowsReport{
		Schema: 1, Status: "historical_draft_windows", ContractSHA256: req.ContractSHA256,
		FrozenSHA256: req.FrozenSHA256, WindowsSHA256: req.WindowsSHA256, CasesSHA256: req.CasesSHA256,
		IncumbentSourceSHA256: req.Incumbent.SourceSHA256, IncumbentPlanSHA256: req.Incumbent.PlanSHA256,
		CandidateSourceSHA256: req.Candidate.SourceSHA256, CandidatePlanSHA256: req.Candidate.PlanSHA256,
		Windows: make([]HistoricalDraftWindow, 0, len(windows.ends)),
	}
	start := 0
	for i, end := range windows.ends {
		w := HistoricalDraftWindow{Window: i + 1}
		w.Comparison, err = compareDraftCasesWithCrossCounts(ctx, prepared.plans[0], prepared.plans[1], gate.cases[start:end], nil, nil, &w.CrossCounts)
		if err != nil {
			return fail(al.CodeOf(err))
		}
		report.Windows = append(report.Windows, w)
		start = end
	}
	if ctx.Err() != nil {
		return fail(al.Canceled)
	}
	return report, nil
}
