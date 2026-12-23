package studio

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/serviceartifact"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func studioExperimentDigest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func studioExperimentBytes(m al.Inputs, key string, limit int, pin string) ([]byte, error) {
	v, ok := m[key].(string)
	if !ok || v == "" || !labSplitPin(pin) {
		return nil, al.Reject(al.Invalid)
	}
	s, e := serviceartifact.DecodeTransport(v, limit)
	if e != nil {
		return nil, e
	}
	b := []byte(s)
	if studioExperimentDigest(b) != pin {
		return nil, al.Reject(al.Conflict)
	}
	if e = lab.CheckExperimentScalarJSON(b); e != nil {
		return nil, e
	}
	return b, nil
}

func studioLiteralExperimentSelection(ctx context.Context, s al.Snapshot, m al.Inputs) (al.Inputs, error) {
	fail := func(c al.Code) (al.Inputs, error) { return nil, al.Reject(c) }
	pin, pok := m["expected_goal"].(string)
	specPin, sok := m["expected_spec"].(string)
	ids, iok := m["candidates"].([]any)
	action, aok := m["action"].(string)
	grid := action == "lab_int_grid_experiment_select"
	if !aok || (!grid && action != "lab_literal_experiment_select" && action != "lab_literal_expression_experiment_select") || !sok || !iok || len(ids) < 2 || (!grid && len(m) != 7) || (grid && len(m) != 9) {
		return fail(al.Invalid)
	}
	if len(ids) > lab.MaxExperimentCandidates {
		return fail(al.Limit)
	}
	var compiled studioLiteralCompilation
	var gridContract *lab.DraftContract
	var basePin string
	var e error
	if grid {
		r, req, err := readStudioGrid(ctx, s, m)
		if err != nil {
			return nil, err
		}
		pin = r.RequestSHA256
		basePin = r.BaseSHA256
		compiled = studioLiteralCompilation{inputs: req.Contract.Inputs, allow: req.Contract.Allow}
		for _, c := range r.Candidates {
			compiled.candidates = append(compiled.candidates, lab.LiteralChainCandidate{ID: c.ID, FormulaSHA256: c.FormulaSHA256, PlanSHA256: c.PlanSHA256, FormulaJSON: c.FormulaJSON})
		}
		gridContract = &req.Contract
	} else {
		if !pok {
			return fail(al.Invalid)
		}
		expression := action == "lab_literal_expression_experiment_select"
		limit := lab.MaxLiteralChainGoalBytes
		if expression {
			limit = lab.MaxLiteralExpressionGoalBytes
		}
		raw, err := studioExperimentBytes(m, "goal_base64", limit, pin)
		if err != nil {
			return nil, err
		}
		compiled, e = compileStudioLiteralGoal(ctx, s, raw, expression)
		if e != nil {
			return nil, e
		}
	}
	byID := map[string]lab.LiteralChainCandidate{}
	for _, c := range compiled.candidates {
		byID[c.ID] = c
	}
	candidates := make([]lab.ExperimentCandidate, 0, len(ids))
	for _, v := range ids {
		x, ok := v.(al.Inputs)
		if !ok || len(x) != 3 {
			return fail(al.Invalid)
		}
		id, a := x["id"].(string)
		formula, b := x["formula_sha256"].(string)
		plan, c := x["plan_sha256"].(string)
		if !a || !b || !c || !labSplitPin(formula) || !labSplitPin(plan) {
			return fail(al.Invalid)
		}
		got, ok := byID[id]
		if !ok || got.FormulaSHA256 != formula || got.PlanSHA256 != plan {
			return fail(al.Conflict)
		}
		delete(byID, id)
		candidates = append(candidates, lab.ExperimentCandidate{ID: id, SHA256: formula, Formula: json.RawMessage(got.FormulaJSON)})
	}
	specRaw, e := studioExperimentBytes(m, "spec_base64", 32<<10, specPin)
	if e != nil {
		return nil, e
	}
	spec, e := lab.ParseExperimentSpec(specRaw)
	if e != nil {
		return nil, e
	}
	allowed := slices.Clone(compiled.allow)
	slices.Sort(allowed)
	declared := slices.Clone(spec.Contract.Allow)
	slices.Sort(declared)
	out := al.Ports{"result": compiled.output}
	if gridContract != nil {
		if spec.Contract.Description != gridContract.Description {
			return fail(al.Conflict)
		}
		out = gridContract.Outputs
	}
	if !maps.Equal(spec.Contract.Inputs, compiled.inputs) ||
		!maps.Equal(spec.Contract.Outputs, out) ||
		!slices.Equal(allowed, declared) {
		return fail(al.Conflict)
	}
	validation, e := studioExperimentBytes(m, "validation_base64", lab.MaxExperimentSplitBytes, spec.ValidationSHA256)
	if e != nil {
		return nil, e
	}
	selection, artifact, e := lab.SelectExperiment(ctx, s, spec, candidates, validation)
	if e != nil {
		return nil, e
	}
	reply := al.Inputs{"schema": 1, "goal_sha256": pin, "spec_sha256": specPin, "selection": selection}
	if grid {
		reply["base_sha256"] = basePin
	}
	if len(artifact) > 0 {
		reply["artifact_sha256"] = studioExperimentDigest(artifact)
		reply["artifact_base64"] = base64.StdEncoding.EncodeToString(artifact)
	}
	return reply, nil
}

func studioOpenLiteralExperiment(s al.Snapshot, m al.Inputs) (*lab.FrozenExperiment, lab.FrozenExperimentIdentity, error) {
	pin, ok := m["expected_artifact"].(string)
	if !ok {
		return nil, lab.FrozenExperimentIdentity{}, al.Reject(al.Invalid)
	}
	raw, e := studioExperimentBytes(m, "artifact_base64", lab.MaxExperimentArtifactBytes, pin)
	if e != nil {
		return nil, lab.FrozenExperimentIdentity{}, e
	}
	f, e := lab.OpenExperiment(s, raw, pin)
	if e != nil {
		return nil, lab.FrozenExperimentIdentity{}, e
	}
	id, e := f.Identity()
	return f, id, e
}

func (wb *local) labLiteralExperiment(w http.ResponseWriter, r *http.Request, m al.Inputs, action string) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.Method != http.MethodPost || r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != "http://"+r.Host {
		deny(403, al.Denied)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var reply any
	var err error
	switch action {
	case "lab_int_grid_experiment_select", "lab_literal_experiment_select", "lab_literal_expression_experiment_select":
		reply, err = studioLiteralExperimentSelection(ctx, wb.snapshot, m)
	case "lab_literal_experiment_freeze":
		if len(m) != 3 {
			deny(400, al.Invalid)
			return
		}
		_, reply, err = studioOpenLiteralExperiment(wb.snapshot, m)
	case "lab_literal_experiment_verify":
		if len(m) != 6 {
			deny(400, al.Invalid)
			return
		}
		var frozen *lab.FrozenExperiment
		var id lab.FrozenExperimentIdentity
		frozen, id, err = studioOpenLiteralExperiment(wb.snapshot, m)
		if err == nil {
			// Re-open pinned artifact/plan before decoding any holdout bytes.
			if m["expected_plan"] != id.PlanSHA256 || m["expected_holdout"] != id.HoldoutSHA256 {
				err = al.Reject(al.Conflict)
			} else if ctx.Err() != nil {
				err = al.Reject(al.Canceled)
			} else {
				var data []byte
				data, err = studioExperimentBytes(m, "holdout_base64", lab.MaxExperimentSplitBytes, id.HoldoutSHA256)
				if err == nil {
					var evaluation lab.ExperimentEvaluation
					evaluation, err = frozen.Verify(ctx, data)
					reply = al.Inputs{"schema": 1, "evaluation": evaluation}
				}
			}
		}
	default:
		deny(400, al.Invalid)
		return
	}
	if err != nil {
		status := 422
		switch al.CodeOf(err) {
		case al.Conflict:
			status = 409
		case al.Limit:
			status = 413
		}
		deny(status, al.CodeOf(err))
		return
	}
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	raw, e := json.Marshal(reply)
	if e != nil {
		deny(500, al.Failed)
		return
	}
	if len(raw) > maxResponse {
		deny(413, al.Limit)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}
