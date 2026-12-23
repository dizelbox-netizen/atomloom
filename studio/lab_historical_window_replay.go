package studio

import (
	"context"
	"encoding/json"
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

const studioHistoricalCasesBytes = 256 << 10

func (wb *local) labHistoricalWindows(w http.ResponseWriter, r *http.Request, m al.Inputs, execute bool) {
	deny := func(status int, code al.Code) { definitionImportError(w, status, code) }
	if !definitionImportOrigin(r, deny) {
		return
	}
	invalid := func() { deny(400, al.Invalid) }
	frozen, f := m["frozen"].(string)
	contract, c := m["contract"].(string)
	windows, u := m["windows"].(string)
	fi, a := m["frozen_sha256"].(string)
	ci, b := m["contract_sha256"].(string)
	wi, d := m["windows_sha256"].(string)
	ki, e := m["cases_sha256"].(string)
	cases, k := m["cases"].(string)
	document := func(v any) (lab.ShortlistDocument, bool) {
		obj, ok := v.(al.Inputs)
		text, t := obj["source"].(string)
		raw, h := obj["source_sha256"].(string)
		plan, p := obj["plan_sha256"].(string)
		if !ok || len(obj) != 3 || !t || !h || !p || !labSplitPin(raw) || !labSplitPin(plan) {
			return lab.ShortlistDocument{}, false
		}
		return lab.ShortlistDocument{Document: []byte(text), SourceSHA256: raw, PlanSHA256: plan}, true
	}
	left, l := document(m["incumbent"])
	right, n := document(m["candidate"])
	fields := 10
	if execute {
		fields++
	}
	if len(m) != fields || !f || !c || !u || !a || !b || !d || !e || !l || !n ||
		!labSplitPin(fi) || !labSplitPin(ci) || !labSplitPin(wi) || !labSplitPin(ki) {
		invalid()
		return
	}
	_, present := m["cases"]
	if execute != present || execute && !k {
		invalid()
		return
	}
	if len(frozen) > lab.MaxFrozenShortlistBytes || len(contract) > lab.MaxShortlistContractBytes ||
		len(windows) > lab.MaxHistoricalWindowsBytes || len(left.Document) > lab.MaxDraftBytes ||
		len(right.Document) > lab.MaxDraftBytes || len(cases) > studioHistoricalCasesBytes {
		deny(413, al.Limit)
		return
	}
	ctx := r.Context()
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	req := lab.FrozenDraftWindowsRequest{
		Frozen: []byte(frozen), Contract: []byte(contract), Windows: []byte(windows),
		FrozenSHA256: fi, ContractSHA256: ci, WindowsSHA256: wi, CasesSHA256: ki,
		Incumbent: left, Candidate: right,
	}
	if !execute {
		counts, err := lab.PreflightFrozenDraftWindows(ctx, wb.snapshot, req)
		if err != nil {
			deny(422, al.CodeOf(err))
			return
		}
		respondJSON(w, al.Inputs{"schema": int64(1), "status": "historical_draft_windows_preflight",
			"frozen_sha256": fi, "contract_sha256": ci, "windows_sha256": wi, "cases_sha256": ki,
			"incumbent_source_sha256": left.SourceSHA256, "incumbent_plan_sha256": left.PlanSHA256,
			"candidate_source_sha256": right.SourceSHA256, "candidate_plan_sha256": right.PlanSHA256,
			"window_cases": counts})
		return
	}
	report, err := lab.ReplayFrozenDraftWindows(ctx, wb.snapshot, req, func(readCtx context.Context) ([]byte, error) {
		if readCtx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		return []byte(cases), nil
	})
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	data, err := marshalHistoricalStudioReport(report)
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func marshalHistoricalStudioReport(report lab.HistoricalWindowsReport) ([]byte, error) {
	data, err := json.Marshal(report)
	if err != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(data) > maxResponse {
		return nil, al.Reject(al.Limit)
	}
	return data, nil
}
