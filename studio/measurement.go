package studio

import (
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func (wb *local) measure(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	formula, formulaOK := m["formula"].(string)
	inputs, inputsOK := m["inputs"].(string)
	if len(m) != 2 || !formulaOK || !inputsOK {
		respondError(w, http.StatusBadRequest, al.Reject(al.Invalid))
		return
	}
	if len(formula) > maxFormula || len(inputs) > maxInputs {
		respondError(w, http.StatusRequestEntityTooLarge, al.Reject(al.Limit))
		return
	}
	// Redact compiler/runtime locations and messages. Measurement exposes no
	// source labels, samples or partial counters, even on failure.
	fail := func(e error) { respondError(w, http.StatusUnprocessableEntity, al.Reject(al.CodeOf(e))) }
	p, _, e := wb.compilePreviewDocument(formula)
	if al.Is(e, al.Limit) {
		respondError(w, http.StatusRequestEntityTooLarge, al.Reject(al.Limit))
		return
	}
	if e != nil {
		fail(e)
		return
	}
	v, e := al.Decode([]byte(inputs))
	if e != nil {
		fail(e)
		return
	}
	in, ok := v.(al.Inputs)
	if !ok {
		fail(al.Reject(al.Invalid))
		return
	}
	stats, e := p.Measure(r.Context(), in, al.Limits{Timeout: 2 * time.Second, Steps: 2048, Bytes: maxInputs, Workers: 2})
	if e != nil {
		fail(e)
		return
	}
	respondJSON(w, al.Inputs{
		"schema":                  1,
		"step_budget_used":        stats.StepBudgetUsed,
		"native_calls":            stats.NativeCalls,
		"cache_hits":              stats.CacheHits,
		"output_byte_budget_used": stats.OutputByteBudgetUsed,
	})
}
