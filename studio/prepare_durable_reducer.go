package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/internal/serviceartifact"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// Prepare only a reviewed native CLI reducer contract. The editor may have
// other operations registered, but the eventual CLI uses the stock registry.
// The empty in-memory admission check neither executes nor persists a plan.
func (wb *local) prepareDurableReducer(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	deny := func(status int, code al.Code) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(al.Inputs{"error": al.Inputs{"code": code}})
	}
	if r.Method != http.MethodPost || r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	formula, a := m["formula_base64"].(string)
	initial, b := m["initial_base64"].(string)
	formulaPin, c := m["expected_formula"].(string)
	initialPin, d := m["expected_initial"].(string)
	planPin, e := m["expected_plan"].(string)
	cap, f := m["max_receipts"].(int64)
	if len(m) != 7 || m["action"] != "prepare_durable_reducer" || !a || !b || !c || !d || !e || !f ||
		!labSplitPin(formulaPin) || !labSplitPin(initialPin) || !labSplitPin(planPin) || cap < 1 || cap > apphost.MaxDurableReducerReceipts {
		deny(400, al.Invalid)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	decode := func(raw string, limit int) (string, bool) {
		v, err := serviceartifact.DecodeTransport(raw, limit)
		if err != nil {
			status := 422
			if al.Is(err, al.Limit) {
				status = 413
			}
			deny(status, al.CodeOf(err))
			return "", false
		}
		return v, true
	}
	formula, a = decode(formula, maxFormula)
	if !a {
		return
	}
	initial, b = decode(initial, apphost.MaxDurableReducerStateBytes)
	if !b {
		return
	}
	if serviceartifact.Digest([]byte(formula)) != formulaPin || serviceartifact.Digest([]byte(initial)) != initialPin {
		deny(409, al.Conflict)
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	p, err := textdsl.CompileWorkflowDocument([]byte(formula), al.Compiler{Atoms: std.Registry().Snapshot()})
	if err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	if p.Hash() != planPin {
		deny(409, al.Conflict)
		return
	}
	spec := apphost.DurableReducerSpec{PlanSHA256: planPin, InitialSHA256: initialPin, MaxReceipts: int(cap)}
	if _, err = apphost.OpenDurableReducer(ctx, &al.Memory{}, p, spec, []byte(initial)); err != nil {
		deny(422, al.CodeOf(err))
		return
	}
	// Only contract metadata and pins. No source/initial body, path, token,
	// command argument fragments or hidden run/Store state in this receipt.
	result := al.Inputs{"schema": int64(1), "profile": "durable-reducer-local-v1", "status": "prepared",
		"formula_sha256": formulaPin, "initial_sha256": initialPin, "plan_sha256": planPin, "max_receipts": cap,
		"inputs": p.Inputs(), "outputs": p.Explain().Outputs, "method": "POST", "route": "/api/apply",
		"bind": "127.0.0.1:0", "auth": "bearer-native-client-only"}
	raw, err := json.Marshal(result)
	if err != nil || len(raw) > maxResponse {
		deny(500, al.Failed)
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}
