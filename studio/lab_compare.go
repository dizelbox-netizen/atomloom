package studio

import (
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func (wb *local) labCompare(w http.ResponseWriter, r *http.Request, request al.Inputs) {
	contract, contractOK := request["contract"].(string)
	incumbent, incumbentOK := request["incumbent"].(string)
	candidate, candidateOK := request["candidate"].(string)
	suite, suiteOK := request["cases"].(string)
	details, hasDetails := request["details"]
	fresh, freshOK := request["fresh"].(string)
	pin, pinOK := request["expected_incumbent_plan"].(string)
	_, hasFresh := request["fresh"]
	_, hasPin := request["expected_incumbent_plan"]
	split := hasFresh || hasPin
	shapeOK := !split && ((!hasDetails && len(request) == 4) || (hasDetails && len(request) == 5 && details == true))
	if split {
		shapeOK = !hasDetails && len(request) == 6 && freshOK && pinOK && labSplitPin(pin)
	}
	if !shapeOK || !contractOK || !incumbentOK || !candidateOK || !suiteOK {
		respondError(w, http.StatusBadRequest, al.Reject(al.Invalid))
		return
	}
	if len(contract) > 64<<10 || len(suite) > maxInputs || len(fresh) > maxInputs || len(incumbent) > lab.MaxDraftBytes || len(candidate) > lab.MaxDraftBytes {
		respondError(w, http.StatusRequestEntityTooLarge, al.Reject(al.Limit))
		return
	}
	// Never return source details or case data: callers get codes and aggregate
	// evidence, not outputs or compiler locations with user-supplied labels.
	fail := func(e error) {
		status := http.StatusUnprocessableEntity
		if al.Is(e, al.Limit) {
			status = http.StatusRequestEntityTooLarge
		}
		respondError(w, status, al.Reject(al.CodeOf(e)))
	}
	v, e := al.Decode([]byte(contract))
	if e != nil {
		fail(e)
		return
	}
	c, e := lab.DecodeDraftContract(v)
	if e != nil {
		fail(e)
		return
	}
	v, e = al.Decode([]byte(suite))
	if e != nil {
		fail(e)
		return
	}
	if split {
		regression, err := decodeStudioSplitCases(v)
		if err != nil {
			fail(err)
			return
		}
		raw, err := al.Decode([]byte(fresh))
		if err != nil {
			fail(err)
			return
		}
		next, err := decodeStudioSplitCases(raw)
		if err != nil {
			fail(err)
			return
		}
		got, err := lab.CompareDraftsSplit(r.Context(), wb.snapshot, c, []byte(incumbent), []byte(candidate), pin, regression, next)
		if err != nil {
			fail(err)
			return
		}
		respondJSON(w, al.Inputs{"schema": int64(1), "report": got})
		return
	}
	cases, e := lab.DecodeDraftCases(v)
	if e != nil {
		fail(e)
		return
	}
	if hasDetails {
		got, err := lab.CompareDraftsDetailed(r.Context(), wb.snapshot, c, []byte(incumbent), []byte(candidate), cases)
		if err != nil {
			fail(err)
			return
		}
		respondJSON(w, al.Inputs{"schema": int64(1), "report": got})
		return
	}
	got, e := lab.CompareDraftsMeasured(r.Context(), wb.snapshot, c, []byte(incumbent), []byte(candidate), cases)
	if e != nil {
		fail(e)
		return
	}
	respondJSON(w, al.Inputs{"schema": int64(1), "report": got})
}

func labSplitPin(pin string) bool {
	if len(pin) != 64 {
		return false
	}
	for _, ch := range pin {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

// Split comparison uses the CLI's four-field oracle shape, without changing
// the legacy three-field Studio comparison.
func decodeStudioSplitCases(v any) ([]lab.Scenario, error) {
	rows, ok := v.([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > lab.MaxDraftCases {
		return nil, al.Reject(al.Limit)
	}
	out := make([]lab.Scenario, 0, len(rows))
	for _, row := range rows {
		m, ok := row.(al.Inputs)
		if !ok || len(m) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		id, idOK := m["case_id"].(string)
		family, familyOK := m["family"].(string)
		in, inOK := m["input"].(al.Inputs)
		expected, expectedOK := m["expected"].(al.Inputs)
		if !idOK || !familyOK || !inOK || !expectedOK {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, lab.Scenario{Schema: 1, ID: id, Family: family, Input: in, Expected: expected})
	}
	return out, nil
}
