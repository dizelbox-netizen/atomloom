package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func (wb *local) labTuneInt(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	fail := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	rejected := func(e error) {
		status := http.StatusUnprocessableEntity
		if al.Is(e, al.Limit) {
			status = http.StatusRequestEntityTooLarge
		}
		fail(status, al.CodeOf(e))
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		fail(403, al.Denied)
		return
	}
	source, srcOK := m["incumbent"].(string)
	args, argsOK := m["request"].(string)
	filePin, fileOK := m["expected_file"].(string)
	planPin, planOK := m["expected_incumbent_plan"].(string)
	if len(m) != 5 || !srcOK || !argsOK || !fileOK || !planOK || !labSplitPin(filePin) || !labSplitPin(planPin) {
		fail(400, al.Invalid)
		return
	}
	if len(source) > lab.MaxDraftBytes || len(args) > maxInputs {
		fail(413, al.Limit)
		return
	}
	body := []byte(source)
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != filePin {
		fail(422, al.Conflict)
		return
	}
	contract, location, candidates, calibration, e := decodeStudioTuning(args)
	if e != nil {
		rejected(e)
		return
	}
	result, e := lab.TuneIntLiteral(r.Context(), wb.snapshot, contract, body, planPin, location, candidates, calibration)
	if e != nil {
		rejected(e)
		return
	}
	trials := make([]al.Inputs, 0, len(result.Trials))
	for _, t := range result.Trials {
		trials = append(trials, studioTrial(t))
	}
	reply := al.Inputs{"schema": int64(1), "status": result.Status, "incumbent_plan": result.IncumbentPlan,
		"location": result.Location, "cases": result.Cases, "trial_count": result.TrialCount, "trials": trials}
	if result.Selected != nil {
		reply["selected"] = studioTrial(*result.Selected)
		// Keep the canonical candidate opaque text in the browser, including int64.
		reply["document"] = string(result.Document)
	}
	respondJSON(w, reply)
}

func studioTrial(t lab.IntLiteralTrial) al.Inputs {
	return al.Inputs{"value": strconv.FormatInt(t.Value, 10), "plan_hash": t.PlanHash, "correct": t.Correct,
		"failed": t.Failed, "regressions": t.Regressions, "improvements": t.Improvements}
}

func decodeStudioTuning(args string) (lab.DraftContract, lab.IntLiteralLocation, []int64, []lab.Scenario, error) {
	fail := func(e error) (lab.DraftContract, lab.IntLiteralLocation, []int64, []lab.Scenario, error) {
		return lab.DraftContract{}, lab.IntLiteralLocation{}, nil, nil, e
	}
	raw, e := al.Decode([]byte(args))
	if e != nil {
		return fail(e)
	}
	m, ok := raw.(al.Inputs)
	if !ok || len(m) != 4 {
		return fail(al.Reject(al.Invalid))
	}
	contract, e := lab.DecodeDraftContract(m["contract"])
	if e != nil {
		return fail(e)
	}
	loc, ok := m["location"].(al.Inputs)
	step, stepOK := loc["step"].(string)
	port, portOK := loc["port"].(string)
	if !ok || len(loc) != 2 || !stepOK || !portOK || !authorID.MatchString(step) || !authorID.MatchString(port) {
		return fail(al.Reject(al.Invalid))
	}
	items, ok := m["values"].([]any)
	if !ok || len(items) == 0 {
		return fail(al.Reject(al.Invalid))
	}
	if len(items) > lab.MaxIntLiteralTrials {
		return fail(al.Reject(al.Limit))
	}
	values := make([]int64, len(items))
	for i, item := range items {
		n, ok := item.(int64)
		if !ok {
			return fail(al.Reject(al.Invalid))
		}
		values[i] = n
	}
	cases, e := lab.DecodeDraftCases(m["calibration"])
	if e != nil {
		return fail(e)
	}
	return contract, lab.IntLiteralLocation{Step: step, Port: port}, values, cases, nil
}
