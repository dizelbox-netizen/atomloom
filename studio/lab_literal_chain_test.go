package studio

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioLabLiteralChain(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	makeBody := func(raw string) al.Inputs {
		return al.Inputs{"action": "lab_literal_chain_candidates", "goal_base64": base64.StdEncoding.EncodeToString([]byte(raw)), "expected_goal": studioMaterializationSHA(raw)}
	}
	raw, err := os.ReadFile("../examples/literal-chain-lab/goal.json")
	if err != nil {
		t.Fatal(err)
	}
	atoms := std.Registry().Snapshot()
	wb := &local{snapshot: atoms, slots: make(chan struct{}, 1)}
	post := func(body al.Inputs) (int, string) {
		w := studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", []string{origin}, studioMaterializationJSON(t, body))
		return w.Code, w.Body.String()
	}
	goal, err := lab.ParseLiteralChainGoal(raw)
	if err != nil {
		t.Fatal(err)
	}
	report, err := lab.GenerateLiteralChainCandidates(t.Context(), atoms, goal)
	if err != nil || len(report.Candidates) != 4 {
		t.Fatal(report, err)
	}
	expected := studioMaterializationJSON(t, al.Inputs{"schema": 1, "goal_sha256": studioMaterializationSHA(string(raw)), "report": report})
	n, reply := post(makeBody(string(raw)))
	if n != 200 || reply != string(expected) {
		t.Fatalf("native parity %d %s", n, reply)
	}
	for _, candidate := range report.Candidates {
		// These are exact native atom plans; Inspect has no sample data.
		p, _, e := wb.compilePreviewDocument(candidate.FormulaJSON)
		if e != nil || p.Hash() != candidate.PlanSHA256 {
			t.Fatal(candidate.ID, e)
		}
	}
	c := report.Candidates[3]
	inspect := studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/preview", "same-origin", []string{origin},
		studioMaterializationJSON(t, al.Inputs{"formula": c.FormulaJSON, "inputs": "", "execute": false}))
	if inspect.Code != 200 {
		t.Fatal("inspect", inspect.Code, inspect.Body.String())
	}
	// Explicit separate preview with caller data is a real native execution.
	for _, x := range []struct {
		text  string
		value int64
	}{{"9223372036854775807", math.MaxInt64}, {"-9223372036854775808", math.MinInt64}} {
		sample := studioMaterializationJSON(t, al.Inputs{"value": al.Inputs{"reading": x.text, "other": "7"}})
		w := studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/preview", "same-origin", []string{origin},
			studioMaterializationJSON(t, al.Inputs{"formula": c.FormulaJSON, "inputs": string(sample), "execute": true}))
		var out struct {
			Outputs string `json:"outputs"`
		}
		var values map[string]int64
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || json.Unmarshal([]byte(out.Outputs), &values) != nil || values["result"] != x.value {
			t.Fatal("explicit preview", w.Code, w.Body.String())
		}
	}
	for _, check := range []struct {
		raw  string
		code int
	}{
		{strings.Replace(string(raw), `"reading"`, `"\ud800"`, 1), 422},
		{strings.Replace(string(raw), `"max_candidates": 8`, `"max_candidates": 3`, 1), 413},
		{strings.Replace(string(raw), `"max_depth": 2`, `"max_depth": true`, 1), 422},
		{strings.Repeat(" ", lab.MaxLiteralChainGoalBytes+1), 413},
	} {
		n, reply := post(makeBody(check.raw))
		if n != check.code || strings.Contains(reply, "candidates") {
			t.Fatal(n, reply)
		}
	}
	body := makeBody(string(raw))
	body["expected_goal"] = strings.Repeat("0", 64)
	if n, reply := post(body); n != 409 || strings.Contains(reply, "candidates") {
		t.Fatal(n, reply)
	}
	body = makeBody(string(raw))
	body["goal_base64"] = "YQ==\n"
	if n, reply := post(body); n != 422 || strings.Contains(reply, "candidates") {
		t.Fatal(n, reply)
	}
	body = makeBody(string(raw))
	body["inputs"] = "{}"
	if n, reply := post(body); n != 400 || strings.Contains(reply, "candidates") {
		t.Fatal(n, reply)
	}
	for _, origins := range [][]string{nil, {"http://example.invalid"}, {origin, origin}} {
		w := studioMaterializationPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origins, studioMaterializationJSON(t, makeBody(string(raw))))
		if w.Code != 403 || strings.Contains(w.Body.String(), "candidates") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	bodyRaw := studioMaterializationJSON(t, makeBody(string(raw)))
	for _, tc := range []struct {
		method, path, site string
		raw                []byte
		status             int
	}{
		{http.MethodGet, "/api/authoring", "same-origin", bodyRaw, 405},
		{http.MethodPost, "/api/authoring?", "same-origin", bodyRaw, 400},
		{http.MethodPost, "/api/authoring", "cross-site", bodyRaw, 403},
		{http.MethodPost, "/api/authoring", "same-origin", []byte(strings.Replace(string(bodyRaw), `"action":`, `"action":"lab_literal_chain_candidates","action":`, 1)), 400},
	} {
		w := studioMaterializationPost(t, wb, t.Context(), tc.method, tc.path, tc.site, []string{origin}, tc.raw)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "candidates") {
			t.Fatal(tc.path, tc.method, tc.site, w.Code, w.Body.String())
		}
	}

}

func TestStudioLabLiteralChainNoHandlers(t *testing.T) {
	calls := 0
	r := new(al.Registry)
	for _, effect := range []al.Effect{al.Pure, al.Write} {
		name := "test.pure"
		var caps []string
		if effect != al.Pure {
			name = "test.write"
			caps = []string{"test.write"}
		}
		e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"a": al.Int, "b": al.Int}, Output: al.Int, Effect: effect, Capabilities: caps},
			Apply: func(context.Context, al.Inputs) (any, error) { calls++; return int64(0), nil }})
		if e != nil {
			t.Fatal(e)
		}
	}
	wb := &local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	const raw = `{"schema":1,"input":"int64","output":"int64","allow":["test.pure@1.0.0"],"literals":[{"kind":"int64","value":9223372036854775807}],"max_depth":1,"max_states":8,"max_candidates":8}`
	post := func(ctx context.Context, g string) *httptest.ResponseRecorder {
		return studioMaterializationPost(t, wb, ctx, http.MethodPost, "/api/authoring", "same-origin", []string{"http://127.0.0.1:7071"},
			studioMaterializationJSON(t, al.Inputs{"action": "lab_literal_chain_candidates", "goal_base64": base64.StdEncoding.EncodeToString([]byte(g)), "expected_goal": studioMaterializationSHA(g)}))
	}
	w := post(t.Context(), raw)
	if w.Code != 200 || strings.Count(w.Body.String(), `"formula_sha256"`) != 2 || calls != 0 {
		t.Fatal(w.Code, w.Body.String(), calls)
	}
	w = post(t.Context(), strings.Replace(raw, "test.pure", "test.write", 1))
	if w.Code != 422 || strings.Contains(w.Body.String(), "candidates") || calls != 0 {
		t.Fatal(w.Code, w.Body.String(), calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w = post(ctx, raw)
	if w.Code != 422 || strings.Contains(w.Body.String(), "candidates") || calls != 0 {
		t.Fatal(w.Code, w.Body.String(), calls)
	}
}
