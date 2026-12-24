package studio

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/serviceartifact"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioPrepareDurableReducer(t *testing.T) {
	b64 := func(s []byte) string { return base64.StdEncoding.EncodeToString(s) }
	read := func(name string) []byte {
		t.Helper()
		b, e := os.ReadFile("../examples/durable-reducer-counter/" + name)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	initial := read("initial.json")
	stock := std.Registry()
	// A Studio-only atom must not be admitted by the stock CLI profile,
	// even if its descriptor says pure. Any invocation is a test failure.
	if e := stock.Register(al.Func{Descriptor: al.Spec{Name: "fixture.studio_only", Version: "1.0.0", Inputs: al.Ports{"n": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: func(context.Context, al.Inputs) (any, error) { t.Fatal("atom executed"); return nil, nil }}); e != nil {
		t.Fatal(e)
	}
	wb := &local{snapshot: stock.Snapshot(), slots: make(chan struct{}, 1)}
	origin := []string{"http://127.0.0.1:7071"}
	reqFor := func(formula, init []byte, atoms al.Snapshot) al.Inputs {
		t.Helper()
		p, e := textdsl.CompileWorkflowDocument(formula, al.Compiler{Atoms: atoms})
		if e != nil {
			t.Fatal(e)
		}
		return al.Inputs{"action": "prepare_durable_reducer", "formula_base64": b64(formula), "initial_base64": b64(init), "expected_formula": serviceartifact.Digest(formula), "expected_initial": serviceartifact.Digest(init), "expected_plan": p.Hash(), "max_receipts": int64(2)}
	}
	var plan string
	for _, name := range []string{"flow.loom", "flow.loom.json"} {
		formula := read(name)
		req := reqFor(formula, initial, std.Registry().Snapshot())
		if plan == "" {
			plan = req["expected_plan"].(string)
		} else if plan != req["expected_plan"] {
			t.Fatal("DSL plan mismatch")
		}
		res := studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, req)
		want := al.Inputs{"schema": int64(1), "profile": "durable-reducer-local-v1", "status": "prepared", "formula_sha256": req["expected_formula"], "initial_sha256": req["expected_initial"], "plan_sha256": plan, "max_receipts": int64(2), "inputs": al.Inputs{"request": "object", "state": "object"}, "outputs": al.Inputs{"result": "int64", "state": "object"}, "method": "POST", "route": "/api/apply", "bind": "127.0.0.1:0", "auth": "bearer-native-client-only"}
		expected, _ := json.Marshal(want)
		if res.Code != 200 || !bytes.Equal(res.Body.Bytes(), expected) || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("receipt %d %s", res.Code, res.Body.String())
		}
	}
	req := reqFor(read("flow.loom"), initial, std.Registry().Snapshot())
	bad := func(m al.Inputs, o []string, ctx context.Context, path string, status int, code al.Code) {
		t.Helper()
		r := studioOutputDraftPost(t, wb, ctx, http.MethodPost, path, "same-origin", o, m)
		expected, _ := json.Marshal(al.Inputs{"error": al.Inputs{"code": code}})
		if r.Code != status || !bytes.Equal(bytes.TrimSpace(r.Body.Bytes()), expected) {
			t.Fatalf("wanted %d/%s got %d %s", status, code, r.Code, r.Body.String())
		}
	}
	for _, o := range [][]string{nil, {"http://other.invalid"}, {origin[0], origin[0]}} {
		bad(req, o, t.Context(), "/api/authoring", 403, al.Denied)
	}
	if r := studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring?x=1", "same-origin", origin, req); r.Code != 404 {
		t.Fatal("query alias accepted")
	}
	for _, field := range []string{"expected_formula", "expected_initial", "expected_plan"} {
		q := maps.Clone(req)
		q[field] = strings.Repeat("0", 64)
		bad(q, origin, t.Context(), "/api/authoring", 409, al.Conflict)
	}
	for _, field := range []string{"token", "store", "request"} {
		q := maps.Clone(req)
		q[field] = "not allowed"
		bad(q, origin, t.Context(), "/api/authoring", 400, al.Invalid)
	}
	for _, n := range []int64{0, 33} {
		q := maps.Clone(req)
		q["max_receipts"] = n
		bad(q, origin, t.Context(), "/api/authoring", 400, al.Invalid)
	}
	for _, raw := range [][]byte{[]byte(`{"x":1,"x":2}`), []byte(`{"x":9223372036854775808}`), []byte(`[]`)} {
		q := maps.Clone(req)
		q["initial_base64"] = b64(raw)
		q["expected_initial"] = serviceartifact.Digest(raw)
		bad(q, origin, t.Context(), "/api/authoring", 422, al.Invalid)
	}
	q := maps.Clone(req)
	q["formula_base64"] = b64(bytes.Repeat([]byte{'x'}, maxFormula+1))
	bad(q, origin, t.Context(), "/api/authoring", 413, al.Limit)
	q = maps.Clone(req)
	q["initial_base64"] = "e31="
	bad(q, origin, t.Context(), "/api/authoring", 422, al.Invalid)
	wrong := []byte(`loom 1;formula wrong;input state:object;input request:object;output result=$inputs.request;`)
	bad(reqFor(wrong, initial, std.Registry().Snapshot()), origin, t.Context(), "/api/authoring", 422, al.Invalid)
	// This valid reducer would fail if executed with a missing count; admission
	// checks the initial object contract, not request-dependent atom behavior.
	q = reqFor(read("flow.loom"), []byte(`{}`), std.Registry().Snapshot())
	if r := studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, q); r.Code != 200 {
		t.Fatal("preflight unexpectedly executed", r.Code, r.Body.String())
	}
	custom := []byte(`loom 1;formula custom;input state:object;input request:object;let next=fixture.studio_only@1.0.0(n=$inputs.state);output state=$steps.next;output result=$inputs.request;`)
	q = reqFor(custom, initial, wb.snapshot)
	// Compile against the same native stock catalog to determine the exact
	// refusal code, never against the broader Studio snapshot.
	_, e := textdsl.CompileWorkflowDocument(custom, al.Compiler{Atoms: std.Registry().Snapshot()})
	if e == nil {
		t.Fatal("custom atom unexpectedly stock")
	}
	bad(q, origin, t.Context(), "/api/authoring", 422, al.CodeOf(e))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	bad(req, origin, ctx, "/api/authoring", 422, al.Canceled)
}
