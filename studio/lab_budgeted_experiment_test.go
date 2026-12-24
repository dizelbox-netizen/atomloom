package studio

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioBudgetedExperiment(t *testing.T) {
	read := func(dir, name string) []byte {
		t.Helper()
		b, e := os.ReadFile("../examples/" + dir + "/" + name)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	const base = "scored-maintenance-lab"
	const budget = "budgeted-maintenance-lab"
	spec := read(budget, "spec.json")
	validation := read(base, "validation.json")
	scorer := read(base, "scorer.loom.json")
	holdout := read(budget, "holdout.json")
	a := read(base, "conservative.loom.json")
	b := read(base, "restrictive.loom.json")
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	candidate := func(id string, raw []byte) al.Inputs {
		return al.Inputs{"id": id, "formula_base64": b64(raw), "formula_sha256": studioExperimentDigest(raw)}
	}
	candidates := []any{candidate("conservative", a), candidate("restrictive", b)}
	body := al.Inputs{
		"action": "lab_budgeted_experiment_select", "expected_spec": studioExperimentDigest(spec),
		"spec_base64": b64(spec), "scorer_base64": b64(scorer), "validation_base64": b64(validation),
		"candidates": candidates,
	}
	s := std.Registry().Snapshot()
	wb := &local{snapshot: s, slots: make(chan struct{}, 1)}
	origin := []string{"http://127.0.0.1:7071"}
	post := func(ctx context.Context, m al.Inputs) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, wb, ctx, http.MethodPost, "/api/authoring", "same-origin", origin, studioMaterializationJSON(t, m))
	}
	parse := func(w *httptest.ResponseRecorder) al.Inputs {
		t.Helper()
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		value, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return value.(al.Inputs)
	}
	expect := func(m al.Inputs, status int, code al.Code) {
		t.Helper()
		studioMaterializationDenied(t, post(t.Context(), m), status, code)
	}
	counters := func(row al.Inputs, want int64) {
		t.Helper()
		c := row["counters"].(al.Inputs)
		if len(c) != 3 || c["native_calls"] != int64(4) || c["step_budget_used"] != int64(4) || c["output_byte_budget_used"] != want {
			t.Fatal("unexpected counters", c)
		}
	}

	// Independent oracle on the public synthetic input bytes. The four rows
	// are deliberately chosen to exercise asymmetric error costs. Each
	// candidate executes one comparison node; bytes charge the boolean
	// value and canonical final {alert: value}, not scorer output.
	oracle := func(raw []byte, useHeat bool) (int64, int64) {
		var suite struct {
			Cases []struct {
				Input struct {
					Heat, Gradient int64
				}
				Expected struct{ Alert bool }
			}
		}
		if e := json.Unmarshal(raw, &suite); e != nil {
			t.Fatal(e)
		}
		if len(suite.Cases) != 4 {
			t.Fatal(len(suite.Cases))
		}
		var score, charge int64
		for _, row := range suite.Cases {
			alert := row.Input.Gradient > 8
			if useHeat {
				alert = row.Input.Heat > 6
			}
			switch {
			case alert == row.Expected.Alert:
				score += 10
			case alert:
				score += 8
			default:
				score++
			}
			value, _ := json.Marshal(alert)
			record, _ := json.Marshal(map[string]bool{"alert": alert})
			charge += int64(len(value) + len(record))
		}
		return score, charge
	}
	if score, charge := oracle(validation, true); score != 38 || charge != 74 {
		t.Fatal(score, charge)
	}
	if score, charge := oracle(validation, false); score != 31 || charge != 78 {
		t.Fatal(score, charge)
	}
	if score, charge := oracle(holdout, true); score != 29 || charge != 76 {
		t.Fatal(score, charge)
	}
	v := parse(post(t.Context(), body))
	sel := v["selection"].(al.Inputs)
	if len(v) != 5 || v["schema"] != int64(1) || v["spec_sha256"] != studioExperimentDigest(spec) || sel["status"] != "selected" || sel["winner"] != "conservative" || sel["cases"] != int64(4) {
		t.Fatal(v)
	}
	if front := sel["frontier"].([]any); len(front) != 1 || front[0] != "conservative" {
		t.Fatal(front)
	}
	scores := sel["scores"].([]any)
	for i, want := range []struct {
		name   string
		score  int64
		charge int64
		raw    []byte
	}{{"conservative", 38, 74, a}, {"restrictive", 31, 78, b}} {
		row := scores[i].(al.Inputs)
		if row["id"] != want.name || row["sha256"] != studioExperimentDigest(want.raw) || row["total_score"] != want.score || row["scored"] != int64(4) || row["failed"] != int64(0) {
			t.Fatal(row)
		}
		counters(row, want.charge)
	}
	pin := v["artifact_sha256"].(string)
	rawArtifact, e := base64.StdEncoding.DecodeString(v["artifact_base64"].(string))
	if e != nil || studioExperimentDigest(rawArtifact) != pin {
		t.Fatal("artifact mismatch", e)
	}
	// Order invariance: same bytes and same selection.
	reverse := mapsClone(body)
	reverse["candidates"] = []any{candidates[1], candidates[0]}
	if q := parse(post(t.Context(), reverse)); q["artifact_base64"] != v["artifact_base64"] || q["artifact_sha256"] != pin {
		t.Fatal("candidate order changed artifact")
	}
	freeze := al.Inputs{"action": "lab_budgeted_experiment_freeze", "artifact_base64": v["artifact_base64"], "expected_artifact": pin}
	id := parse(post(t.Context(), freeze))
	if len(id) != 7 || id["status"] != "frozen_budgeted_experiment" || id["winner"] != "conservative" ||
		id["artifact_sha256"] != pin || id["holdout_sha256"] != studioExperimentDigest(holdout) ||
		id["plan_sha256"] != scores[0].(al.Inputs)["plan_sha256"] {
		t.Fatal(id)
	}
	// A new local handler has no selected session. Open must only inspect
	// the artifact; holdout is not accepted in this three-field action.
	reopen := mapsClone(freeze)
	reopen["action"] = "lab_budgeted_experiment_reopen"
	fresh := &local{snapshot: s, slots: make(chan struct{}, 1)}
	reopened := parse(studioMaterializationPost(t, fresh, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, studioMaterializationJSON(t, reopen)))
	if len(reopened) != 3 || reopened["schema"] != int64(1) {
		t.Fatal(reopened)
	}
	actualID, _ := json.Marshal(reopened["identity"])
	expectedID, _ := json.Marshal(id)
	if string(actualID) != string(expectedID) {
		t.Fatal(reopened)
	}
	policy := reopened["holdout_policy"].(al.Inputs)
	specValue, _ := al.Decode(spec)
	specObj := specValue.(al.Inputs)
	actualBudget, _ := json.Marshal(policy["budget"])
	expectedBudget, _ := json.Marshal(specObj["holdout_budget"])
	if len(policy) != 2 || policy["minimum_mean"] != specObj["experiment"].(al.Inputs)["holdout_min_mean"] || string(actualBudget) != string(expectedBudget) {
		t.Fatal(policy)
	}
	invalidReopen := mapsClone(reopen)
	invalidReopen["expected_artifact"] = strings.Repeat("0", 64)
	expect(invalidReopen, 409, al.Conflict)
	invalidReopen = mapsClone(reopen)
	invalidReopen["holdout_base64"] = b64(holdout)
	expect(invalidReopen, 400, al.Invalid)
	frozen, e := lab.OpenBudgetedScoredExperiment(s, rawArtifact, pin)
	if e != nil {
		t.Fatal(e)
	}
	identity, e := frozen.Identity()
	if e != nil || identity.ScorerPlanSHA256 != id["scorer_plan_sha256"] || identity.PlanSHA256 != id["plan_sha256"] {
		t.Fatal(identity, e)
	}
	verify := al.Inputs{"action": "lab_budgeted_experiment_verify", "artifact_base64": v["artifact_base64"], "expected_artifact": pin,
		"expected_plan": id["plan_sha256"], "expected_scorer": id["scorer_plan_sha256"], "expected_holdout": id["holdout_sha256"], "holdout_base64": b64(holdout)}
	ev := parse(post(t.Context(), verify))["evaluation"].(al.Inputs)
	if ev["status"] != "not_passed" || ev["winner"] != "conservative" || ev["total_score"] != int64(29) || ev["cases"] != int64(4) ||
		ev["scored"] != int64(4) || ev["failed"] != int64(0) || ev["plan_sha256"] != id["plan_sha256"] || ev["scorer_plan_sha256"] != id["scorer_plan_sha256"] {
		t.Fatal(ev)
	}
	counters(ev, 76)
	// Fresh handler verification must reproduce the original exact receipt.
	freshVerify := parse(studioMaterializationPost(t, fresh, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, studioMaterializationJSON(t, verify)))
	freshRaw, _ := json.Marshal(freshVerify["evaluation"])
	originalRaw, _ := json.Marshal(ev)
	if string(freshRaw) != string(originalRaw) {
		t.Fatal(freshVerify)
	}

	// A genuinely executable pure custom candidate records dispatches.
	// Opening its selected artifact must never call it before holdout.
	spyReg := std.Registry()
	spyCalls := 0
	if err := spyReg.Register(al.Func{Descriptor: al.Spec{Name: "fixture.budget_spy", Version: "1.0.0", Inputs: al.Ports{"a": al.Int, "b": al.Int}, Output: al.Bool, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
		spyCalls++
		return in["a"].(int64) > in["b"].(int64), nil
	}}); err != nil {
		t.Fatal(err)
	}
	spySpec := []byte(strings.Replace(string(spec), `"logic.greater@1.0.0"`, `"logic.greater@1.0.0","fixture.budget_spy@1.0.0"`, 1))
	spyFormula := []byte(strings.Replace(string(a), "logic.greater@1.0.0", "fixture.budget_spy@1.0.0", 1))
	spyBody := mapsClone(body)
	spyBody["spec_base64"], spyBody["expected_spec"] = b64(spySpec), studioExperimentDigest(spySpec)
	spyBody["candidates"] = []any{candidate("conservative", spyFormula), candidates[1]}
	spyWB := &local{snapshot: spyReg.Snapshot(), slots: make(chan struct{}, 1)}
	spyPost := func(m al.Inputs) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, spyWB, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, studioMaterializationJSON(t, m))
	}
	spySelection := parse(spyPost(spyBody))
	if spyCalls != 4 || spySelection["artifact_base64"] == nil {
		t.Fatal(spyCalls, spySelection)
	}
	spyOpen := al.Inputs{"action": "lab_budgeted_experiment_reopen", "artifact_base64": spySelection["artifact_base64"], "expected_artifact": spySelection["artifact_sha256"]}
	spyID := parse(spyPost(spyOpen))["identity"].(al.Inputs)
	if spyCalls != 4 {
		t.Fatal("reopen dispatched", spyCalls)
	}
	spyVerify := al.Inputs{"action": "lab_budgeted_experiment_verify", "artifact_base64": spyOpen["artifact_base64"], "expected_artifact": spyOpen["expected_artifact"], "expected_plan": spyID["plan_sha256"], "expected_scorer": spyID["scorer_plan_sha256"], "expected_holdout": spyID["holdout_sha256"], "holdout_base64": b64(holdout)}
	staleSpy := mapsClone(spyVerify)
	staleSpy["expected_holdout"] = strings.Repeat("0", 64)
	staleSpy["holdout_base64"] = "bad"
	studioMaterializationDenied(t, spyPost(staleSpy), 409, al.Conflict)
	if spyCalls != 4 {
		t.Fatal("stale verification dispatched", spyCalls)
	}
	spyResult := parse(spyPost(spyVerify))["evaluation"].(al.Inputs)
	if spyCalls != 8 || spyResult["status"] != "not_passed" || spyResult["total_score"] != int64(29) {
		t.Fatal(spyCalls, spyResult)
	}

	// Stale external identities must fail before even invalid Base64 holdout
	// is decoded. Extra holdout content at selection/freeze is forbidden.
	for _, key := range []string{"expected_artifact", "expected_plan", "expected_scorer", "expected_holdout"} {
		m := mapsClone(verify)
		m[key] = strings.Repeat("0", 64)
		m["holdout_base64"] = "not base64"
		expect(m, 409, al.Conflict)
	}
	m := mapsClone(body)
	m["holdout_base64"] = b64(holdout)
	expect(m, 422, al.Invalid)
	m = mapsClone(freeze)
	m["holdout_base64"] = b64(holdout)
	expect(m, 400, al.Invalid)
	m = mapsClone(body)
	m["expected_spec"] = strings.Repeat("0", 64)
	expect(m, 409, al.Conflict)
	m = mapsClone(body)
	m["scorer_base64"] = b64(a)
	expect(m, 409, al.Conflict)
	m = mapsClone(body)
	m["candidates"] = []any{candidates[0], candidates[0]}
	expect(m, 422, al.Invalid)
	m = mapsClone(body)
	m["candidates"] = []any{candidates[0], candidate("other", a)}
	expect(m, 409, al.Conflict)
	m = mapsClone(body)
	m["candidates"] = []any{candidates[0], candidate("bad", []byte("not-json"))}
	expect(m, 422, al.Invalid)
	// A genuinely dispatched candidate refusal must not disclose its error,
	// stage or authored node; a synthetic pure test atom records one call.
	reg := std.Registry()
	calls := 0
	if e := reg.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.budget_denied", Version: "1.0.0", Inputs: al.Ports{"a": al.Int, "b": al.Int}, Output: al.Bool, Effect: al.Pure},
		Apply: func(_ context.Context, _ al.Inputs) (any, error) {
			calls++
			return nil, al.Reject(al.Denied)
		},
	}); e != nil {
		t.Fatal(e)
	}
	deniedSpec := []byte(strings.Replace(string(spec), `"logic.greater@1.0.0"`, `"logic.greater@1.0.0","fixture.budget_denied@1.0.0"`, 1))
	deniedFormula := []byte(strings.Replace(string(a), "logic.greater@1.0.0", "fixture.budget_denied@1.0.0", 1))
	m = mapsClone(body)
	m["spec_base64"], m["expected_spec"] = b64(deniedSpec), studioExperimentDigest(deniedSpec)
	m["candidates"] = []any{candidate("aa_denied", deniedFormula), candidates[1]}
	deniedWB := &local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	studioMaterializationDenied(t, studioMaterializationPost(t, deniedWB, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, studioMaterializationJSON(t, m)), 422, al.Denied)
	if calls != 1 {
		t.Fatalf("expected one refused candidate dispatch, got %d", calls)
	}
	// A valid portable envelope is not a flat formula. Do not strip the
	// nested definitions or publish a partial candidate selection.
	bundle, e := json.Marshal(map[string]any{"schema": 1, "entry": json.RawMessage(a), "definitions": map[string]json.RawMessage{"local.helper@1.0.0": b}})
	if e != nil {
		t.Fatal(e)
	}
	m = mapsClone(body)
	m["candidates"] = []any{candidates[0], candidate("bundle", bundle)}
	expect(m, 422, al.Invalid)
	m = mapsClone(freeze)
	m["artifact_base64"] = b64([]byte(strings.Repeat("x", maxStudioBudgetedArtifact+1)))
	m["expected_artifact"] = studioExperimentDigest([]byte(strings.Repeat("x", maxStudioBudgetedArtifact+1)))
	expect(m, 413, al.Limit)

	// Same behavior under a different canonical name is a tie, not a
	// unique winner. Resource ceilings filter completed work, not quotas.
	tie := []byte(strings.Replace(string(a), `"name": "conservative"`, `"name": "another"`, 1))
	m = mapsClone(body)
	m["candidates"] = []any{candidate("conservative", a), candidate("another", tie)}
	q := parse(post(t.Context(), m))
	if len(q) != 3 || q["artifact_base64"] != nil || q["selection"].(al.Inputs)["status"] != "ambiguous" {
		t.Fatal(q)
	}
	decoded, _ := al.Decode(spec)
	n := decoded.(al.Inputs)
	n["validation_budget"].(al.Inputs)["native_calls"] = int64(3)
	lo, _ := json.Marshal(n)
	m = mapsClone(body)
	m["spec_base64"], m["expected_spec"] = b64(lo), studioExperimentDigest(lo)
	q = parse(post(t.Context(), m))
	if len(q) != 3 || q["artifact_base64"] != nil || q["selection"].(al.Inputs)["status"] != "no_selection" {
		t.Fatal(q)
	}
	for _, row := range q["selection"].(al.Inputs)["scores"].([]any) {
		if row.(al.Inputs)["counters"].(al.Inputs)["native_calls"] != int64(4) {
			t.Fatal("work must still be charged", row)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	studioMaterializationDenied(t, post(ctx, body), 422, al.Canceled)
	requestRaw := studioMaterializationJSON(t, body)
	for _, tc := range []struct {
		method, path, site string
		origins            []string
		status             int
	}{
		{http.MethodGet, "/api/authoring", "same-origin", origin, 405},
		{http.MethodPost, "/api/authoring?", "same-origin", origin, 400},
		{http.MethodPost, "/api/authoring", "cross-site", origin, 403},
		{http.MethodPost, "/api/authoring", "same-origin", nil, 403},
		{http.MethodPost, "/api/authoring", "same-origin", []string{"http://example.invalid"}, 403},
	} {
		w := studioMaterializationPost(t, wb, t.Context(), tc.method, tc.path, tc.site, tc.origins, requestRaw)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "selection") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
