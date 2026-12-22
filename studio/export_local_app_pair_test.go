package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

func TestStudioExportLocalAppPairCompileOnly(t *testing.T) {
	r := new(al.Registry)
	calls := 0
	for _, s := range []al.Spec{
		{Name: "test.pair_spy", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		{Name: "test.pair_write", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Write, Capabilities: []string{"test.pair_write"}},
	} {
		if e := r.Register(al.Func{Descriptor: s, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); e != nil {
			t.Fatal(e)
		}
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	const first = `loom 1; formula first; input n:int64; let value=test.pair_spy@1.0.0(n=$inputs.n); output public=$steps.value; output private="source literals remain";`
	const second = `loom 1; formula second; input n:int64; let value=test.pair_spy@1.0.0(n=$inputs.n); output other=$steps.value;`
	plan := func(f string) *al.Plan {
		t.Helper()
		p, b, e := wb.compilePreviewDocument(f)
		if e != nil || b {
			t.Fatal(e, b)
		}
		return p
	}
	p, q := plan(first), plan(second)
	pair := func() al.Inputs {
		return al.Inputs{"action": "export_local_app_pair", "name": "reviewed_pair", "methods": []any{
			al.Inputs{"name": "zz", "formula": first, "expected_plan": p.Hash(), "output": "public"},
			al.Inputs{"name": "aa", "formula": string(q.Canonical()), "expected_plan": q.Hash(), "output": "other"},
		}}
	}
	const path = "/api/authoring"
	request := func(in al.Inputs, route string, origins []string, want int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(in)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071"+route, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		for _, x := range origins {
			req.Header.Add("Origin", x)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != want || calls != 0 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("HTTP %d want %d; calls %d; %s", w.Code, want, calls, w.Body.String())
		}
		if want == 404 {
			return nil
		}
		decoded, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		row := decoded.(al.Inputs)
		if want != 200 && (len(row) != 1 || row["error"] == nil) {
			t.Fatal(row)
		}
		return row
	}
	origin := []string{"http://127.0.0.1:7071"}
	good := request(pair(), path, origin, 200)
	manifest, ok := good["manifest"].(string)
	if !ok || len(good) != 1 || !strings.Contains(manifest, "source literals remain") || strings.HasSuffix(manifest, "\n") {
		t.Fatal(good)
	}
	for _, tc := range []struct {
		k      string
		v      any
		status int
		code   al.Code
	}{
		{"expected_plan", strings.Repeat("0", 64), 422, al.Conflict},
		{"formula", strings.Replace(second, "formula second", "formula changed", 1), 422, al.Conflict},
		{"output", "absent", 422, al.Invalid},
		{"name", "zz", 422, al.Conflict},
		{"formula", "loom bundle 1; entry {" + second + "}", 422, al.Denied},
		{"formula", `{"schema":1,"definitions":{},"entry":` + string(q.Canonical()) + `}`, 422, al.Denied},
		{"formula", strings.Replace(second, "test.pair_spy", "test.pair_write", 1), 422, al.Denied},
		{"formula", strings.Repeat("x", maxFormula+1), 413, al.Limit},
		{"mode", "run", 400, al.Invalid},
		{"sample", "private literal never admitted", 400, al.Invalid},
		{"workspace_sha256", strings.Repeat("0", 64), 400, al.Invalid},
	} {
		m := pair()
		m["methods"].([]any)[1].(al.Inputs)[tc.k] = tc.v
		row := request(m, path, origin, tc.status)
		if row["error"].(al.Inputs)["code"] != string(tc.code) {
			t.Fatal(tc.k, row)
		}
	}
	request(pair(), path, []string{""}, 403)
	request(pair(), path, []string{origin[0], origin[0]}, 403)
	request(pair(), path, []string{"http://127.0.0.1:7072"}, 403)
	request(pair(), path+"?", origin, 400)
	request(pair(), "/api/%61uthoring", origin, 404)
	request(pair(), path+"?run=true", origin, 404)
	both := pair()
	m := both["methods"].([]any)
	m[0], m[1] = m[1], m[0]
	if got := request(both, path, origin, 200)["manifest"]; got != manifest {
		t.Fatal("method submission order changed manifest")
	}
	// Both routes choose the same name yet produce different response kinds.
	const label = `loom 1; formula labels; input label:string; output public=$inputs.label; output hidden="not a contract value";`
	l := plan(label)
	opt := pair()
	opt["include_contract"] = true
	opt["methods"].([]any)[1] = al.Inputs{"name": "aa", "formula": label, "expected_plan": l.Hash(), "output": "public"}
	got := request(opt, path, origin, 200)
	wantContracts := []any{
		al.Inputs{"method": "POST", "path": "/api/v1/aa", "plan_sha256": l.Hash(), "inputs": al.Inputs{"label": "string"}, "output": "public", "output_kind": "string"},
		al.Inputs{"method": "POST", "path": "/api/v1/zz", "plan_sha256": p.Hash(), "inputs": al.Inputs{"n": "int64"}, "output": "public", "output_kind": "int64"},
	}
	if len(got) != 2 || !reflect.DeepEqual(got["contracts"], wantContracts) {
		t.Fatal(got)
	}
	delete(opt, "include_contract")
	if legacy := request(opt, path, origin, 200); len(legacy) != 1 || legacy["manifest"] != got["manifest"] {
		t.Fatal("opt-in changed legacy artifact")
	}
	for _, bad := range []any{false, "true", int64(1), nil} {
		opt["include_contract"] = bad
		request(opt, path, origin, 400)
	}
	opt["include_contract"] = true
	opt["sample"] = "not admitted"
	request(opt, path, origin, 400)
	delete(opt, "sample")
	opt["methods"].([]any)[1].(al.Inputs)["expected_plan"] = strings.Repeat("0", 64)
	request(opt, path, origin, 422)
	app, e := apphost.Compile([]byte(manifest), wb.snapshot)
	if e != nil {
		t.Fatal(e)
	}
	if app.Report().Operations["local.workspace_zz@1.0.0"] != p.Hash() || app.Report().Operations["local.workspace_aa@1.0.0"] != q.Hash() {
		t.Fatal("plan drift")
	}
	for _, c := range []struct {
		name, out, pin string
		n              int64
	}{
		{"zz", "public", p.Hash(), 9223372036854775807}, {"aa", "other", q.Hash(), -9223372036854775808},
	} {
		result, e := app.InvokeRoute(t.Context(), "POST", "/api/v1/"+c.name, c.pin, al.Inputs{"n": c.n})
		if e != nil || len(result) != 1 || result[c.out] != c.n {
			t.Fatal(e, result)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}
