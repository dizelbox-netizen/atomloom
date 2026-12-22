package studio

import (
	"net/http"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const checkpointPreflightInputBytes = 256 << 10

// checkpointPreflight exercises the same in-memory admission as the CLI
// before it opens the user's store. The state and its ID never escape.
func (wb *local) checkpointPreflight(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.Method != http.MethodPost || r.URL.Path != "/api/authoring" ||
		r.URL.EscapedPath() != "/api/authoring" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != "http://"+r.Host {
		deny(http.StatusForbidden, al.Denied)
		return
	}
	source, a := m["formula"].(string)
	sample, b := m["inputs"].(string)
	pin, c := m["expected_plan"].(string)
	options, d := m["limits"].(al.Inputs)
	if len(m) != 5 || m["action"] != "check_pure_checkpoint_start" || !a || !b || !c || !d ||
		len(options) != 5 || source == "" || sample == "" || !labSplitPin(pin) {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	if len(source) > maxFormula || len(sample) > checkpointPreflightInputBytes {
		deny(http.StatusRequestEntityTooLarge, al.Limit)
		return
	}
	var limits process.PrefixLimits
	var workers int
	for _, f := range []struct {
		key string
		cap int64
		dst *int
	}{
		{"steps", 100000, &limits.Steps}, {"bytes", 1 << 20, &limits.Bytes}, {"retries", 32, &limits.Retries},
		{"timeout_ms", 30000, &limits.TimeoutMS}, {"workers", 128, &workers},
	} {
		n, ok := options[f.key].(int64)
		if !ok || n <= 0 {
			deny(http.StatusBadRequest, al.Invalid)
			return
		}
		if n > f.cap {
			deny(http.StatusRequestEntityTooLarge, al.Limit)
			return
		}
		*f.dst = int(n)
	}
	ctx := r.Context()
	if ctx.Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	plan, err := textdsl.CompileWorkflowDocument([]byte(source), al.Compiler{Atoms: wb.snapshot})
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	if pin != plan.Hash() {
		deny(http.StatusConflict, al.Conflict)
		return
	}
	if err = plan.RequirePure(); err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	raw, err := al.Decode([]byte(sample))
	typed, ok := raw.(al.Inputs)
	if err != nil || !ok || typed == nil {
		deny(http.StatusBadRequest, al.Invalid)
		return
	}
	status, err := (process.PrefixHost{DB: &al.Memory{}}).StartWithWorkers(ctx, "preview", plan, typed, limits, workers)
	if ctx.Err() != nil {
		deny(http.StatusUnprocessableEntity, al.Canceled)
		return
	}
	if err != nil {
		deny(http.StatusUnprocessableEntity, al.CodeOf(err))
		return
	}
	respondJSON(w, al.Inputs{"plan_sha256": status.PlanSHA256, "total_steps": status.Total, "limits": options})
}
