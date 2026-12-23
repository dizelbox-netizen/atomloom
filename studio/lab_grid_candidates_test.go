package studio

import (
	"encoding/base64"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestStudioGridProfile(t *testing.T) {
	read := func(n string) []byte {
		b, e := os.ReadFile("../examples/int-literal-grid-candidates/" + n)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	base, req := read("base.json"), read("request.json")
	r, e := lab.ParseIntGridCandidateRequest(req)
	if e != nil {
		t.Fatal(e)
	}
	contract, e := json.Marshal(r.Contract)
	if e != nil {
		t.Fatal(e)
	}
	s := std.Registry().Snapshot()
	wb := &local{snapshot: s, slots: make(chan struct{}, 1)}
	post := func(b al.Inputs) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", []string{"http://127.0.0.1:7071"}, studioMaterializationJSON(t, b))
	}
	parse := func(w *httptest.ResponseRecorder) al.Inputs {
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	bp, rp := studioExperimentDigest(base), studioExperimentDigest(req)
	slots := al.Inputs{"action": "lab_int_grid_slots", "base_base64": b64(base), "expected_base": bp, "expected_plan": r.IncumbentPlan,
		"contract_base64": b64(contract), "expected_contract": studioExperimentDigest(contract)}
	inv := parse(post(slots))
	if len(inv["slots"].([]any)) != 2 || inv["incumbent_plan"] != r.IncumbentPlan {
		t.Fatal(inv)
	}
	for _, x := range inv["slots"].([]any) {
		if _, ok := x.(al.Inputs)["value"].(string); !ok {
			t.Fatal(x)
		}
	}
	gen := al.Inputs{"action": "lab_int_grid_candidates", "base_base64": b64(base), "expected_base": bp, "request_base64": b64(req), "expected_request": rp}
	result := parse(post(gen))
	rep, e := lab.GenerateIntGridCandidates(t.Context(), s, base, bp, req, rp)
	if e != nil {
		t.Fatal(e)
	}
	cs := []any{}
	for i, x := range result["candidates"].([]any) {
		c := x.(al.Inputs)
		want := rep.Candidates[i]
		if c["formula_json"] != want.FormulaJSON || c["formula_sha256"] != want.FormulaSHA256 || c["plan_sha256"] != want.PlanSHA256 {
			t.Fatal(c)
		}
		cs = append(cs, al.Inputs{"id": c["id"], "formula_sha256": c["formula_sha256"], "plan_sha256": c["plan_sha256"]})
	}
	body := func(name string) al.Inputs {
		b := mapsClone(gen)
		b["action"] = "lab_int_grid_experiment_select"
		b["candidates"] = cs
		sr, vr := read(name+"-spec.json"), read(name+"-validation.json")
		b["spec_base64"], b["expected_spec"], b["validation_base64"] = b64(sr), studioExperimentDigest(sr), b64(vr)
		return b
	}
	tie := parse(post(body("tie")))
	if tie["selection"].(al.Inputs)["status"] != "ambiguous" || tie["artifact_base64"] != nil {
		t.Fatal(tie)
	}
	selected := parse(post(body("contrast")))
	if selected["selection"].(al.Inputs)["winner"] != "candidate4" || selected["base_sha256"] != bp {
		t.Fatal(selected)
	}
	freeze := al.Inputs{"action": "lab_literal_experiment_freeze", "artifact_base64": selected["artifact_base64"], "expected_artifact": selected["artifact_sha256"]}
	id := parse(post(freeze))
	hold := read("holdout.json")
	verify := al.Inputs{"action": "lab_literal_experiment_verify", "artifact_base64": selected["artifact_base64"], "expected_artifact": selected["artifact_sha256"], "expected_plan": id["plan_sha256"], "expected_holdout": id["holdout_sha256"], "holdout_base64": b64(hold)}
	ev := parse(post(verify))["evaluation"].(al.Inputs)
	if ev["correct"] != int64(2) || ev["status"] != "passed" {
		t.Fatal(ev)
	}
	for _, key := range []string{"expected_base", "expected_request"} {
		b := mapsClone(gen)
		b[key] = strings.Repeat("0", 64)
		if w := post(b); w.Code != 409 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	b := body("contrast")
	b["candidates"] = []any{cs[0], cs[0]}
	if w := post(b); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	b = mapsClone(slots)
	b["expected_plan"] = strings.Repeat("0", 64)
	if w := post(b); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
}
