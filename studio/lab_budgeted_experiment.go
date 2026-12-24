package studio

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

// The existing one-MiB HTTP envelope is unchanged. This smaller artifact
// limit, shared with the scalar JSON guard, leaves space for the held-out
// file in a single verification envelope. CLI/SDK retain their native cap.
const maxStudioBudgetedArtifact = 384 << 10

func studioBudgetedObject(m al.Inputs, key string, limit int, pin string) ([]byte, error) {
	b, e := studioExperimentBytes(m, key, limit, pin)
	if e != nil {
		return nil, e
	}
	// The budgeted profile uses flat JSON formulas. Reject portable bundle
	// envelopes and textual DSL rather than silently discarding definitions.
	// Parse checks syntax only; the native selection compiles pure plans.
	if _, e := al.Parse(b); e != nil {
		return nil, e
	}
	return b, nil
}

func studioBudgetedSelect(ctx context.Context, s al.Snapshot, m al.Inputs) (al.Inputs, error) {
	fail := func(c al.Code) (al.Inputs, error) { return nil, al.Reject(c) }
	specPin, ok := m["expected_spec"].(string)
	rows, rowsOK := m["candidates"].([]any)
	// This exact six-field envelope cannot carry any holdout bytes.
	if len(m) != 6 || !ok || !rowsOK || len(rows) < 2 {
		return fail(al.Invalid)
	}
	if len(rows) > lab.MaxExperimentCandidates {
		return fail(al.Limit)
	}
	specRaw, e := studioExperimentBytes(m, "spec_base64", 32<<10, specPin)
	if e != nil {
		return nil, e
	}
	spec, e := lab.ParseBudgetedScoredExperimentSpec(specRaw)
	if e != nil {
		return nil, e
	}
	scorer, e := studioBudgetedObject(m, "scorer_base64", lab.MaxDraftBytes, spec.Experiment.Scorer.SHA256)
	if e != nil {
		return nil, e
	}
	valid, e := studioExperimentBytes(m, "validation_base64", lab.MaxExperimentSplitBytes, spec.Experiment.ValidationSHA256)
	if e != nil {
		return nil, e
	}
	total := len(scorer)
	seen := map[string]bool{}
	candidates := make([]lab.ExperimentCandidate, 0, len(rows))
	for _, row := range rows {
		r, isObject := row.(al.Inputs)
		if !isObject || len(r) != 3 {
			return fail(al.Invalid)
		}
		id, idOK := r["id"].(string)
		pin, pinOK := r["formula_sha256"].(string)
		if !idOK || !pinOK || !authorID.MatchString(id) || seen[id] {
			return fail(al.Invalid)
		}
		seen[id] = true
		raw, e := studioBudgetedObject(r, "formula_base64", lab.MaxDraftBytes, pin)
		if e != nil {
			return nil, e
		}
		if len(raw) > 1<<20-total {
			return fail(al.Limit)
		}
		total += len(raw)
		candidates = append(candidates, lab.ExperimentCandidate{ID: id, SHA256: pin, Formula: raw})
	}
	report, artifact, e := lab.SelectBudgetedScoredExperiment(ctx, s, spec, candidates, scorer, valid)
	if e != nil {
		return nil, e
	}
	reply := al.Inputs{"schema": 1, "spec_sha256": specPin, "selection": report}
	if len(artifact) > maxStudioBudgetedArtifact {
		return fail(al.Limit)
	}
	if len(artifact) > 0 {
		reply["artifact_sha256"] = studioExperimentDigest(artifact)
		reply["artifact_base64"] = base64.StdEncoding.EncodeToString(artifact)
	}
	return reply, nil
}

func studioOpenBudgeted(s al.Snapshot, m al.Inputs) (*lab.FrozenBudgetedExperiment, lab.FrozenBudgetedExperimentIdentity, error) {
	pin, ok := m["expected_artifact"].(string)
	if !ok {
		return nil, lab.FrozenBudgetedExperimentIdentity{}, al.Reject(al.Invalid)
	}
	raw, e := studioExperimentBytes(m, "artifact_base64", maxStudioBudgetedArtifact, pin)
	if e != nil {
		return nil, lab.FrozenBudgetedExperimentIdentity{}, e
	}
	// Native Open uses its own bounded five-second compile-only context.
	// The HTTP handler checks cancellation before holdout decode/run and
	// before returning a reply, not immediate interruption inside Open.
	f, e := lab.OpenBudgetedScoredExperiment(s, raw, pin)
	if e != nil {
		return nil, lab.FrozenBudgetedExperimentIdentity{}, e
	}
	id, e := f.Identity()
	return f, id, e
}

func (wb *local) labBudgetedExperiment(w http.ResponseWriter, r *http.Request, m al.Inputs, action string) {
	// Budgeted Lab failures disclose only a stable code, not stage or node.
	deny := func(status int, code al.Code) { definitionImportError(w, status, code) }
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
	if ctx.Err() != nil {
		deny(422, al.Canceled)
		return
	}
	var reply any
	var err error
	switch action {
	case "lab_budgeted_experiment_select":
		reply, err = studioBudgetedSelect(ctx, wb.snapshot, m)
	case "lab_budgeted_experiment_freeze":
		if len(m) != 3 {
			deny(400, al.Invalid)
			return
		}
		_, reply, err = studioOpenBudgeted(wb.snapshot, m)
	case "lab_budgeted_experiment_reopen":
		if len(m) != 3 {
			deny(400, al.Invalid)
			return
		}
		var frozen *lab.FrozenBudgetedExperiment
		var id lab.FrozenBudgetedExperimentIdentity
		frozen, id, err = studioOpenBudgeted(wb.snapshot, m)
		if err == nil {
			var policy lab.BudgetedExperimentHoldoutPolicy
			policy, err = frozen.HoldoutPolicy()
			reply = al.Inputs{"schema": 1, "identity": id, "holdout_policy": policy}
		}
	case "lab_budgeted_experiment_verify":
		if len(m) != 7 {
			deny(400, al.Invalid)
			return
		}
		var frozen *lab.FrozenBudgetedExperiment
		var id lab.FrozenBudgetedExperimentIdentity
		frozen, id, err = studioOpenBudgeted(wb.snapshot, m)
		if err == nil {
			// Reopen the exact pinned native artifact before decoding any
			// holdout content. All external pins are independently matched.
			if m["expected_plan"] != id.PlanSHA256 || m["expected_scorer"] != id.ScorerPlanSHA256 || m["expected_holdout"] != id.HoldoutSHA256 {
				err = al.Reject(al.Conflict)
			} else if ctx.Err() != nil {
				err = al.Reject(al.Canceled)
			} else {
				var data []byte
				data, err = studioExperimentBytes(m, "holdout_base64", lab.MaxExperimentSplitBytes, id.HoldoutSHA256)
				if err == nil {
					var evaluation lab.BudgetedExperimentEvaluation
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
	if len(raw) > maxResponse || (action == "lab_budgeted_experiment_reopen" && len(raw) > 16<<10) {
		deny(413, al.Limit)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}
