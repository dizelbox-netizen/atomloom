package studio

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"net/http"
	"strconv"
)

func readStudioGrid(ctx context.Context, s al.Snapshot, m al.Inputs) (lab.IntGridCandidateReport, lab.IntGridCandidateRequest, error) {
	bp, bok := m["expected_base"].(string)
	rp, rok := m["expected_request"].(string)
	if !bok || !rok {
		return lab.IntGridCandidateReport{}, lab.IntGridCandidateRequest{}, al.Reject(al.Invalid)
	}
	base, e := studioExperimentBytes(m, "base_base64", lab.MaxDraftBytes, bp)
	if e != nil {
		return lab.IntGridCandidateReport{}, lab.IntGridCandidateRequest{}, e
	}
	req, e := studioExperimentBytes(m, "request_base64", lab.MaxIntGridCandidateRequestBytes, rp)
	if e != nil {
		return lab.IntGridCandidateReport{}, lab.IntGridCandidateRequest{}, e
	}
	r, e := lab.GenerateIntGridCandidates(ctx, s, base, bp, req, rp)
	if e != nil {
		return r, lab.IntGridCandidateRequest{}, e
	}
	decoded, e := lab.ParseIntGridCandidateRequest(req)
	return r, decoded, e
}
func (wb *local) labGridCandidates(w http.ResponseWriter, r *http.Request, m al.Inputs, action string) {
	deny := func(status int, c al.Code) { respondError(w, status, al.Reject(c)) }
	if r.Method != http.MethodPost || r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	var reply any
	var e error
	switch action {
	case "lab_int_grid_slots":
		if len(m) != 6 {
			deny(400, al.Invalid)
			return
		}
		bp, a := m["expected_base"].(string)
		cp, b := m["expected_contract"].(string)
		plan, c := m["expected_plan"].(string)
		if !a || !b || !c {
			deny(400, al.Invalid)
			return
		}
		var base, contract []byte
		base, e = studioExperimentBytes(m, "base_base64", lab.MaxDraftBytes, bp)
		if e == nil {
			contract, e = studioExperimentBytes(m, "contract_base64", lab.MaxIntGridCandidateRequestBytes, cp)
		}
		if e == nil {
			reply, e = lab.InspectIntGridSlots(r.Context(), wb.snapshot, base, bp, plan, contract, cp)
		}
	case "lab_int_grid_candidates":
		if len(m) != 5 {
			deny(400, al.Invalid)
			return
		}
		var result lab.IntGridCandidateReport
		result, _, e = readStudioGrid(r.Context(), wb.snapshot, m)
		if e == nil {
			axes := []any{}
			for _, a := range result.Axes {
				values := []string{}
				for _, v := range a.Values {
					values = append(values, strconv.FormatInt(v, 10))
				}
				axes = append(axes, al.Inputs{"step": a.Step, "port": a.Port, "values": values})
			}
			candidates := []any{}
			for _, c := range result.Candidates {
				candidates = append(candidates, al.Inputs{"id": c.ID, "formula_sha256": c.FormulaSHA256, "plan_sha256": c.PlanSHA256, "formula_json": c.FormulaJSON, "values": []string{strconv.FormatInt(c.Values[0], 10), strconv.FormatInt(c.Values[1], 10)}})
			}
			reply = al.Inputs{"schema": 1, "status": result.Status, "base_sha256": result.BaseSHA256, "request_sha256": result.RequestSHA256, "incumbent_plan": result.IncumbentPlan, "axes": axes, "candidates": candidates}
		}
	default:
		deny(400, al.Invalid)
		return
	}
	if e != nil {
		status := 422
		switch al.CodeOf(e) {
		case al.Conflict:
			status = 409
		case al.Limit:
			status = 413
		}
		deny(status, al.CodeOf(e))
		return
	}
	if r.Context().Err() != nil {
		deny(422, al.Canceled)
		return
	}
	raw, e := json.Marshal(reply)
	if e != nil {
		deny(500, al.Failed)
		return
	}
	if len(raw) > 64<<10 {
		deny(413, al.Limit)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}
