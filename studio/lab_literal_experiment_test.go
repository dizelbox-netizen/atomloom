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

func TestStudioLiteralExperiment(t *testing.T) {
	const dir = "../examples/literal-chain-lab/"
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	read := func(name string) []byte {
		b, e := os.ReadFile(dir + name)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	gRaw := read("goal.json")
	s := std.Registry().Snapshot()
	wb := &local{snapshot: s, slots: make(chan struct{}, 1)}
	goal, e := lab.ParseLiteralChainGoal(gRaw)
	if e != nil {
		t.Fatal(e)
	}
	rep, e := lab.GenerateLiteralChainCandidates(t.Context(), s, goal)
	if e != nil || len(rep.Candidates) != 4 {
		t.Fatal(e)
	}
	cands := []any{}
	for _, c := range rep.Candidates[2:] {
		cands = append(cands, al.Inputs{"id": c.ID, "formula_sha256": c.FormulaSHA256, "plan_sha256": c.PlanSHA256})
	}
	makeBody := func(name string) al.Inputs {
		sr, vr := read("studio-experiment/"+name+"-spec.json"), read("studio-experiment/"+name+"-validation.json")
		return al.Inputs{"action": "lab_literal_experiment_select", "goal_base64": b64(gRaw), "expected_goal": studioExperimentDigest(gRaw), "spec_base64": b64(sr), "expected_spec": studioExperimentDigest(sr), "validation_base64": b64(vr), "candidates": cands}
	}
	post := func(ctx context.Context, body al.Inputs) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, wb, ctx, http.MethodPost, "/api/authoring", "same-origin", []string{"http://127.0.0.1:7071"}, studioMaterializationJSON(t, body))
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
	for i := 0; i < 2; i++ {
		body := makeBody("tie")
		if i == 1 {
			body["candidates"] = []any{cands[1], cands[0]}
		}
		v := parse(post(t.Context(), body))
		sel := v["selection"].(al.Inputs)
		if len(v) != 4 || sel["status"] != "ambiguous" || sel["winner"] != nil {
			t.Fatal(v)
		}
		for _, row := range sel["scores"].([]any) {
			if row.(al.Inputs)["correct"] != int64(2) {
				t.Fatal(row)
			}
		}
	}
	body := makeBody("contrast")
	v := parse(post(t.Context(), body))
	sel := v["selection"].(al.Inputs)
	if sel["status"] != "selected" || sel["winner"] != "candidate4" {
		t.Fatal(v)
	}
	scores := sel["scores"].([]any)
	if scores[0].(al.Inputs)["correct"] != int64(2) || scores[1].(al.Inputs)["correct"] != int64(4) {
		t.Fatal(scores)
	}
	aRaw, e := base64.StdEncoding.DecodeString(v["artifact_base64"].(string))
	if e != nil || studioExperimentDigest(aRaw) != v["artifact_sha256"] {
		t.Fatal(e)
	}
	pin := v["artifact_sha256"].(string)
	artifact := v["artifact_base64"]
	freeze := al.Inputs{"action": "lab_literal_experiment_freeze", "artifact_base64": artifact, "expected_artifact": pin}
	id := parse(post(t.Context(), freeze))
	if id["status"] != "frozen_experiment" || id["winner"] != "candidate4" || id["plan_sha256"] != rep.Candidates[3].PlanSHA256 {
		t.Fatal(id)
	}
	h := read("studio-experiment/holdout.json")
	verify := al.Inputs{"action": "lab_literal_experiment_verify", "artifact_base64": artifact, "expected_artifact": pin, "expected_plan": id["plan_sha256"], "expected_holdout": id["holdout_sha256"], "holdout_base64": b64(h)}
	eval := parse(post(t.Context(), verify))["evaluation"].(al.Inputs)
	if eval["status"] != "passed" || eval["correct"] != int64(2) || eval["plan_sha256"] != id["plan_sha256"] {
		t.Fatal(eval)
	}
	expect := func(m al.Inputs, status int) {
		t.Helper()
		w := post(t.Context(), m)
		if w.Code != status || strings.Contains(w.Body.String(), "selection") || strings.Contains(w.Body.String(), "evaluation") {
			t.Fatal(status, w.Code, w.Body.String())
		}
	}
	for _, key := range []string{"expected_artifact", "expected_plan", "expected_holdout"} {
		m := mapsClone(verify)
		m[key] = strings.Repeat("0", 64)
		m["holdout_base64"] = "not even base64"
		expect(m, 409)
	}
	m := mapsClone(verify)
	m["holdout_base64"] = b64([]byte("wrong"))
	expect(m, 409)
	m = mapsClone(freeze)
	m["holdout_base64"] = b64(h)
	expect(m, 400)
	m = mapsClone(body)
	m["expected_spec"] = strings.Repeat("0", 64)
	expect(m, 409)
	m = mapsClone(body)
	m["candidates"] = []any{cands[0], cands[0]}
	expect(m, 409)
	m = mapsClone(body)
	m["holdout_base64"] = b64(h)
	expect(m, 422)
	m = mapsClone(body)
	m["goal_base64"] = "YQ==\n"
	expect(m, 422)
	m = mapsClone(body)
	m["spec_base64"] = b64([]byte(strings.Repeat(" ", (32<<10)+1)))
	expect(m, 413)
	bad := strings.Replace(string(read("studio-experiment/contrast-spec.json")), `"saved_readings"`, `"\ud800"`, 1)
	m = mapsClone(body)
	m["spec_base64"] = b64([]byte(bad))
	m["expected_spec"] = studioExperimentDigest([]byte(bad))
	expect(m, 422)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if w := post(ctx, body); w.Code != 422 {
		t.Fatal(w.Code, w.Body.String())
	}
	// Even a fully pinned holdout cannot reuse groups/time or silently normalize
	// invalid surrogate escapes; native split admission occurs before execution.
	for _, hold := range []string{
		strings.Replace(string(h), "family_boundary_a", "family_equal_a", 1),
		strings.Replace(string(h), `"as_of_unix": 100`, `"as_of_unix": 99`, 1),
		strings.Replace(string(h), `"reading": "9223372036854775807"`, `"reading": "\ud800"`, 1),
	} {
		specRaw := strings.Replace(string(read("studio-experiment/contrast-spec.json")), studioExperimentDigest(h), studioExperimentDigest([]byte(hold)), 1)
		m := mapsClone(body)
		m["spec_base64"], m["expected_spec"] = b64([]byte(specRaw)), studioExperimentDigest([]byte(specRaw))
		selected := parse(post(t.Context(), m))
		av := mapsClone(verify)
		av["artifact_base64"], av["expected_artifact"] = selected["artifact_base64"], selected["artifact_sha256"]
		av["expected_holdout"], av["holdout_base64"] = studioExperimentDigest([]byte(hold)), b64([]byte(hold))
		want := 409
		if strings.Contains(hold, `\ud800`) {
			want = 422
		}
		expect(av, want)
	}
	requestRaw := studioMaterializationJSON(t, body)
	for _, tc := range []struct {
		method, path, site string
		origins            []string
		status             int
	}{
		{http.MethodGet, "/api/authoring", "same-origin", []string{"http://127.0.0.1:7071"}, 405},
		{http.MethodPost, "/api/authoring?", "same-origin", []string{"http://127.0.0.1:7071"}, 400},
		{http.MethodPost, "/api/authoring", "cross-site", []string{"http://127.0.0.1:7071"}, 403},
		{http.MethodPost, "/api/authoring", "same-origin", []string{"http://example.invalid"}, 403},
	} {
		w := studioMaterializationPost(t, wb, t.Context(), tc.method, tc.path, tc.site, tc.origins, requestRaw)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "selection") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	// Artifact is the actual native experiment artifact: canonical, and same selected native identity.
	f, e := lab.OpenExperiment(s, aRaw, pin)
	if e != nil {
		t.Fatal(e)
	}
	if identity, e := f.Identity(); e != nil || identity.PlanSHA256 != id["plan_sha256"] {
		t.Fatal(identity, e)
	}
}

func mapsClone(in al.Inputs) al.Inputs {
	out := al.Inputs{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

func TestStudioLiteralExperimentNoPrematureHandlers(t *testing.T) {
	calls := 0
	r := new(al.Registry)
	for _, name := range []string{"test.a", "test.b"} {
		n := name
		e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"x": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: func(_ context.Context, i al.Inputs) (any, error) {
			calls++
			if n == "test.a" {
				return i["x"], nil
			}
			return int64(0), nil
		}})
		if e != nil {
			t.Fatal(e)
		}
	}
	s := r.Snapshot()
	wb := &local{snapshot: s, slots: make(chan struct{}, 1)}
	g := []byte(`{"schema":1,"input":"int64","output":"int64","allow":["test.a@1.0.0","test.b@1.0.0"],"literals":[{"kind":"int64","value":0}],"max_depth":1,"max_states":8,"max_candidates":8}`)
	goal, e := lab.ParseLiteralChainGoal(g)
	if e != nil {
		t.Fatal(e)
	}
	rep, e := lab.GenerateLiteralChainCandidates(t.Context(), s, goal)
	if e != nil {
		t.Fatal(e)
	}
	cs := []any{}
	for _, c := range rep.Candidates {
		cs = append(cs, al.Inputs{"id": c.ID, "formula_sha256": c.FormulaSHA256, "plan_sha256": c.PlanSHA256})
	}
	if len(cs) != 2 || calls != 0 {
		t.Fatal(cs, calls)
	}
	mk := func(x int, group string, timestamp int) al.Inputs {
		return al.Inputs{"id": group, "group": group, "as_of_unix": timestamp, "input": al.Inputs{"value": x}, "expected": al.Inputs{"result": x}}
	}
	split := func(which string, rows []any) []byte {
		b, e := json.Marshal(al.Inputs{"schema": 1, "dataset": "sample", "revision": "v1", "split": which, "cases": rows})
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	v := split("validation", []any{mk(1, "va", 1), mk(2, "vb", 2)})
	h := split("holdout", []any{mk(3, "ha", 3), mk(4, "hb", 4)})
	spec, e := json.Marshal(lab.ExperimentSpec{Schema: 1, Dataset: "sample", Revision: "v1", ValidationSHA256: studioExperimentDigest(v), HoldoutSHA256: studioExperimentDigest(h), CutoffUnix: 3, MinCorrect: 2, Contract: lab.DraftContract{Description: "fake exact", Inputs: al.Ports{"value": al.Int}, Outputs: al.Ports{"result": al.Int}, Allow: goal.Allow}})
	if e != nil {
		t.Fatal(e)
	}
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	body := al.Inputs{"action": "lab_literal_experiment_select", "goal_base64": b64(g), "expected_goal": studioExperimentDigest(g), "spec_base64": b64(spec), "expected_spec": studioExperimentDigest(spec), "validation_base64": b64(v), "candidates": cs}
	post := func(b al.Inputs) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", []string{"http://127.0.0.1:7071"}, studioMaterializationJSON(t, b))
	}
	bad := mapsClone(body)
	bad["candidates"] = []any{cs[0], cs[0]}
	if w := post(bad); w.Code != 409 || calls != 0 {
		t.Fatal(w.Code, calls)
	}
	w := post(body)
	if w.Code != 200 || calls != 4 {
		t.Fatal(w.Code, w.Body.String(), calls)
	}
	x, e := al.Decode(w.Body.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	res := x.(al.Inputs)
	freeze := al.Inputs{"action": "lab_literal_experiment_freeze", "artifact_base64": res["artifact_base64"], "expected_artifact": res["artifact_sha256"]}
	w = post(freeze)
	if w.Code != 200 || calls != 4 {
		t.Fatal(w.Code, calls)
	}
	x, e = al.Decode(w.Body.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	id := x.(al.Inputs)
	verify := al.Inputs{"action": "lab_literal_experiment_verify", "artifact_base64": res["artifact_base64"], "expected_artifact": res["artifact_sha256"], "expected_plan": id["plan_sha256"], "expected_holdout": id["holdout_sha256"], "holdout_base64": b64(h)}
	bad = mapsClone(verify)
	bad["expected_plan"] = strings.Repeat("0", 64)
	if w := post(bad); w.Code != 409 || calls != 4 {
		t.Fatal(w.Code, calls)
	}
	if w := post(verify); w.Code != 200 || calls != 6 {
		t.Fatal(w.Code, w.Body.String(), calls)
	}
}
