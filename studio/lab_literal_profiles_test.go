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

func TestStudioLiteralExpressionProfile(t *testing.T) {
	const dir = "../examples/literal-expression-lab/"
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	read := func(name string) []byte {
		b, e := os.ReadFile(dir + name)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	raw := read("goal.json")
	s := std.Registry().Snapshot()
	wb := &local{snapshot: s, slots: make(chan struct{}, 1)}
	post := func(body al.Inputs) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", []string{"http://127.0.0.1:7071"}, studioMaterializationJSON(t, body))
	}
	parse := func(w *httptest.ResponseRecorder) al.Inputs {
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		x, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return x.(al.Inputs)
	}
	gen := al.Inputs{"action": "lab_literal_expression_candidates", "goal_base64": b64(raw), "expected_goal": studioExperimentDigest(raw)}
	goal, e := lab.ParseLiteralExpressionGoal(raw)
	if e != nil {
		t.Fatal(e)
	}
	rep, e := lab.GenerateLiteralExpressionCandidates(t.Context(), s, goal)
	if e != nil || len(rep.Candidates) != 8 {
		t.Fatal(rep, e)
	}
	w := post(gen)
	want := studioMaterializationJSON(t, al.Inputs{"schema": 1, "goal_sha256": studioExperimentDigest(raw), "report": rep})
	if w.Code != 200 || w.Body.String() != string(want) {
		t.Fatal(w.Code, w.Body.String())
	}
	cs := []any{}
	byID := map[string]lab.LiteralChainCandidate{}
	for _, c := range rep.Candidates {
		cs = append(cs, al.Inputs{"id": c.ID, "formula_sha256": c.FormulaSHA256, "plan_sha256": c.PlanSHA256})
		byID[c.ID] = c
		p, _, e := wb.compilePreviewDocument(c.FormulaJSON)
		if e != nil || p.Hash() != c.PlanSHA256 || len(p.Inputs()) != 2 || p.Inputs()["record"] != al.Object || p.Inputs()["baseline"] != al.String {
			t.Fatal(c, e)
		}
		inspect := studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/preview", "same-origin", []string{"http://127.0.0.1:7071"},
			studioMaterializationJSON(t, al.Inputs{"formula": c.FormulaJSON, "inputs": "", "execute": false}))
		if inspect.Code != 200 || strings.Contains(inspect.Body.String(), `"outputs":"`) {
			t.Fatal(inspect.Code, inspect.Body.String())
		}
	}
	makeBody := func(name string) al.Inputs {
		sr, vr := read(name+"-spec.json"), read(name+"-validation.json")
		return al.Inputs{"action": "lab_literal_expression_experiment_select", "goal_base64": b64(raw), "expected_goal": studioExperimentDigest(raw), "spec_base64": b64(sr), "expected_spec": studioExperimentDigest(sr), "validation_base64": b64(vr), "candidates": cs}
	}
	for i := 0; i < 2; i++ {
		body := makeBody("tie")
		if i == 1 {
			reversed := append([]any(nil), cs...)
			for a, b := 0, len(cs)-1; a < b; a, b = a+1, b-1 {
				reversed[a], reversed[b] = reversed[b], reversed[a]
			}
			body["candidates"] = reversed
		}
		v := parse(post(body))
		sel := v["selection"].(al.Inputs)
		if len(v) != 4 || sel["status"] != "ambiguous" || sel["winner"] != nil {
			t.Fatal(v)
		}
		tied, failed := 0, 0
		for _, row := range sel["scores"].([]any) {
			x := row.(al.Inputs)
			if x["correct"] == int64(2) && x["failed"] == int64(0) {
				tied++
			} else if x["failed"] == int64(2) {
				failed++
			}
		}
		if tied != 4 || failed != 4 {
			t.Fatal(tied, failed)
		}
	}
	body := makeBody("contrast")
	v := parse(post(body))
	sel := v["selection"].(al.Inputs)
	if sel["status"] != "selected" {
		t.Fatal(v)
	}
	winner := sel["winner"].(string)
	candidate := byID[winner]
	if !strings.Contains(candidate.FormulaJSON, `"observed_at"`) {
		t.Fatal(candidate)
	}
	freeze := al.Inputs{"action": "lab_literal_experiment_freeze", "artifact_base64": v["artifact_base64"], "expected_artifact": v["artifact_sha256"]}
	id := parse(post(freeze))
	if id["winner"] != winner || id["plan_sha256"] != candidate.PlanSHA256 {
		t.Fatal(id)
	}
	hold := read("holdout.json")
	verify := al.Inputs{"action": "lab_literal_experiment_verify", "artifact_base64": v["artifact_base64"], "expected_artifact": v["artifact_sha256"], "expected_plan": id["plan_sha256"], "expected_holdout": id["holdout_sha256"], "holdout_base64": b64(hold)}
	ev := parse(post(verify))["evaluation"].(al.Inputs)
	if ev["status"] != "passed" || ev["correct"] != int64(2) || ev["plan_sha256"] != candidate.PlanSHA256 {
		t.Fatal(ev)
	}
	for _, x := range []struct {
		base, obs string
		want      int64
	}{
		{"2025-01-05T01:00:00+01:00", "2025-01-05T03:00:00+01:00", 7200},
		{"2025-01-06T04:00:00+02:00", "2025-01-06T01:00:00Z", -3600},
	} {
		p, _, e := wb.compilePreviewDocument(candidate.FormulaJSON)
		if e != nil {
			t.Fatal(e)
		}
		o, e := p.Execute(t.Context(), al.Inputs{"record": al.Inputs{"observed_at": x.obs}, "baseline": x.base}, al.Limits{})
		if e != nil || o["result"] != x.want {
			t.Fatal(o, e)
		}
	}
	expect := func(m al.Inputs, status int) {
		t.Helper()
		w := post(m)
		if w.Code != status || strings.Contains(w.Body.String(), "candidates") || strings.Contains(w.Body.String(), "selection") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	m := mapsClone(gen)
	m["action"] = "lab_literal_chain_candidates"
	expect(m, 422)
	m = mapsClone(gen)
	m["expected_goal"] = strings.Repeat("0", 64)
	expect(m, 409)
	m = mapsClone(body)
	m["action"] = "lab_literal_experiment_select"
	expect(m, 422)
	m = mapsClone(body)
	m["candidates"] = []any{cs[0], cs[0]}
	expect(m, 409)
	sr := read("contrast-spec.json")
	for _, bad := range []string{
		strings.Replace(string(sr), `"record": "object"`, `"wrong": "object"`, 1),
		strings.Replace(string(sr), `"baseline": "string"`, `"baseline": "int64"`, 1),
		strings.Replace(string(sr), `"record": "object"`, `"record": "string"`, 1),
	} {
		m = mapsClone(body)
		m["spec_base64"] = b64([]byte(bad))
		m["expected_spec"] = studioExperimentDigest([]byte(bad))
		expect(m, 409)
	}
	empty := strings.Replace(string(raw), `"max_calls": 2`, `"max_calls": 1`, 1)
	m = mapsClone(gen)
	m["goal_base64"] = b64([]byte(empty))
	m["expected_goal"] = studioExperimentDigest([]byte(empty))
	emptyRep := parse(post(m))["report"].(al.Inputs)
	if emptyRep["search_states"] != int64(0) || len(emptyRep["candidates"].([]any)) != 0 {
		t.Fatal(emptyRep)
	}
}

func TestStudioLiteralExpressionProfileAdmissionBeforeHandlers(t *testing.T) {
	count := 0
	r := new(al.Registry)
	add := func(name string, in al.Ports, out al.Kind, fn func(al.Inputs) any) {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: in, Output: out, Effect: al.Pure},
			Apply: func(_ context.Context, x al.Inputs) (any, error) { count++; return fn(x), nil }}); e != nil {
			t.Fatal(e)
		}
	}
	add("test.lookup", al.Ports{"row": al.Object, "field": al.String}, al.Int, func(x al.Inputs) any { return x["row"].(al.Inputs)[x["field"].(string)] })
	add("test.compare", al.Ports{"left": al.Int, "right": al.Int}, al.Bool, func(x al.Inputs) any { return x["left"].(int64) > x["right"].(int64) })
	s := r.Snapshot()
	wb := &local{snapshot: s, slots: make(chan struct{}, 1)}
	gRaw := []byte(`{"schema":1,"inputs":{"record":"object","baseline":"int64"},"output":"bool","allow":["test.lookup@1.0.0","test.compare@1.0.0"],"literals":[{"kind":"string","value":"x"}],"max_calls":2,"max_states":4096,"max_candidates":8}`)
	g, e := lab.ParseLiteralExpressionGoal(gRaw)
	if e != nil {
		t.Fatal(e)
	}
	rep, e := lab.GenerateLiteralExpressionCandidates(t.Context(), s, g)
	if e != nil || len(rep.Candidates) != 2 || count != 0 {
		t.Fatal(rep, e, count)
	}
	cs := []any{}
	for _, c := range rep.Candidates {
		cs = append(cs, al.Inputs{"id": c.ID, "formula_sha256": c.FormulaSHA256, "plan_sha256": c.PlanSHA256})
	}
	mk := func(id string, timestamp int64, measure, baseline int64, want bool) al.Inputs {
		return al.Inputs{"id": id, "group": id, "as_of_unix": timestamp,
			"input": al.Inputs{"record": al.Inputs{"x": measure}, "baseline": baseline}, "expected": al.Inputs{"result": want}}
	}
	split := func(which string, rows []any) []byte {
		b, e := json.Marshal(al.Inputs{"schema": 1, "dataset": "synthetic", "revision": "v1", "split": which, "cases": rows})
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	val := split("validation", []any{mk("v_a", 1, 3, 1, true), mk("v_b", 2, 1, 2, false)})
	hold := split("holdout", []any{mk("h_a", 3, 8, 2, true), mk("h_b", 4, 2, 9, false)})
	spec := lab.ExperimentSpec{Schema: 1, Dataset: "synthetic", Revision: "v1", ValidationSHA256: studioExperimentDigest(val), HoldoutSHA256: studioExperimentDigest(hold), CutoffUnix: 3, MinCorrect: 2, Contract: lab.DraftContract{Description: "fictional comparison", Inputs: g.Inputs, Outputs: al.Ports{"result": g.Output}, Allow: g.Allow}}
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	bodyFor := func(sp lab.ExperimentSpec) al.Inputs {
		sr, e := json.Marshal(sp)
		if e != nil {
			t.Fatal(e)
		}
		return al.Inputs{"action": "lab_literal_expression_experiment_select", "goal_base64": b64(gRaw), "expected_goal": studioExperimentDigest(gRaw),
			"spec_base64": b64(sr), "expected_spec": studioExperimentDigest(sr), "validation_base64": b64(val), "candidates": cs}
	}
	post := func(b al.Inputs) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", []string{"http://127.0.0.1:7071"}, studioMaterializationJSON(t, b))
	}
	for _, bad := range []al.Ports{{"wrong": al.Object, "baseline": al.Int}, {"record": al.Int, "baseline": al.Object}, {"value": al.Object}} {
		x := spec
		x.Contract.Inputs = bad
		if w := post(bodyFor(x)); w.Code != 409 || count != 0 {
			t.Fatal(w.Code, w.Body.String(), count)
		}
	}
	body := bodyFor(spec)
	bad := mapsClone(body)
	pin := mapsClone(cs[0].(al.Inputs))
	pin["plan_sha256"] = strings.Repeat("0", 64)
	bad["candidates"] = []any{pin, cs[1]}
	if w := post(bad); w.Code != 409 || count != 0 {
		t.Fatal(w.Code, count)
	}
	bad = mapsClone(body)
	bad["action"] = "lab_literal_experiment_select"
	if w := post(bad); w.Code != 422 || count != 0 {
		t.Fatal(w.Code, count)
	}
	w := post(body)
	if w.Code != 200 || count != 8 {
		t.Fatal(w.Code, w.Body.String(), count)
	}
	x, e := al.Decode(w.Body.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	v := x.(al.Inputs)
	freeze := al.Inputs{"action": "lab_literal_experiment_freeze", "artifact_base64": v["artifact_base64"], "expected_artifact": v["artifact_sha256"]}
	w = post(freeze)
	if w.Code != 200 || count != 8 {
		t.Fatal(w.Code, count)
	}
	x, e = al.Decode(w.Body.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	id := x.(al.Inputs)
	verify := al.Inputs{"action": "lab_literal_experiment_verify", "artifact_base64": v["artifact_base64"], "expected_artifact": v["artifact_sha256"], "expected_plan": id["plan_sha256"], "expected_holdout": id["holdout_sha256"], "holdout_base64": b64(hold)}
	bad = mapsClone(verify)
	bad["expected_plan"] = strings.Repeat("0", 64)
	if w := post(bad); w.Code != 409 || count != 8 {
		t.Fatal(w.Code, count)
	}
	if w := post(verify); w.Code != 200 || count != 12 {
		t.Fatal(w.Code, w.Body.String(), count)
	}
}
