package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioInspectPortableBundleSection(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const source = `loom bundle 1;
def local.leaf@1.0.0 { loom 1; formula leaf; let dup=sample.observe@1.0.0(n=9223372036854775807); output result=$steps.dup; }
def local.alpha@1.0.0 { loom 1; formula alpha; let dup=local.leaf@1.0.0(); output result=$steps.dup; }
def local.beta@1.0.0 { loom 1; formula beta; let dup=sample.observe@1.0.0(n=-9223372036854775808); output result=$steps.dup; }
def local.dormant@1.0.0 { loom 1; formula dormant; output ignored="SYNTHETIC_UNREACHABLE"; }
entry { loom 1; formula root;
parallel fan workers 2 first local.leaf@1.0.0 case alpha=local.alpha@1.0.0 case beta=local.beta@1.0.0();
let direct=local.leaf@1.0.0() after fan;
output result=$steps.direct; }`
	var calls atomic.Int64
	var reg al.Registry
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: "sample.observe", Version: "1.0.0",
		Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return in["n"], nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	snapshot := reg.Snapshot()
	wb := &local{snapshot: snapshot, slots: make(chan struct{}, 1)}
	bundle, err := textdsl.ParseBundle([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	entry, err := bundle.Compile(al.Compiler{Atoms: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(bundle.JSONDocument(entry))
	if err != nil || !bytes.Contains(raw, []byte("9223372036854775807")) || !bytes.Contains(raw, []byte("local.dormant@1.0.0")) {
		t.Fatal("fixture did not preserve the exact integer and unused definition")
	}
	marshal := func(m al.Inputs) []byte {
		t.Helper()
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	post := func(where, site string, b []byte, status int) al.Inputs {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, origin+"/api/"+where, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		if site != "" {
			req.Header.Set("Origin", site)
		}
		rec := httptest.NewRecorder()
		wb.ServeHTTP(rec, req)
		out, err := al.Decode(rec.Body.Bytes())
		if rec.Code != status || err != nil {
			t.Fatalf("%s status=%d want=%d decode=%v", where, rec.Code, status, err)
		}
		reveal := bytes.Contains(b, []byte(`"action":"inspect_portable_bundle_step_expression"`)) && status == 200
		if where == "authoring" && ((!reveal && bytes.Contains(rec.Body.Bytes(), []byte("9223372036854775807"))) ||
			bytes.Contains(rec.Body.Bytes(), []byte("SYNTHETIC_UNREACHABLE"))) {
			t.Fatal("section endpoint leaked fixture data")
		}
		return out.(al.Inputs)
	}
	item := func(step, role, op string) al.Inputs {
		return al.Inputs{"step": step, "role": role, "operation": op}
	}
	request := func(items ...any) al.Inputs {
		return al.Inputs{"action": "inspect_portable_bundle_section", "formula": string(raw),
			"expected_source": visualBundleIdentity(string(raw)), "expected_entry": entry.Hash(), "path": items}
	}
	const leaf = "local.leaf@1.0.0"
	const alpha = "local.alpha@1.0.0"
	const beta = "local.beta@1.0.0"
	direct := item("direct", "call", leaf)
	left := item("fan", "alpha", alpha)
	right := item("fan", "beta", beta)
	child := item("dup", "call", leaf)
	check := func(terminal, operation string, children []any, items ...any) al.Inputs {
		t.Helper()
		out := post("authoring", origin, marshal(request(items...)), 200)
		graph := out["graph"].(al.Inputs)
		steps := graph["steps"].([]any)
		if len(out) != 7 || out["section"] != terminal || out["source_sha256"] != visualBundleIdentity(string(raw)) ||
			out["entry_plan_sha256"] != entry.Hash() || out["depth_limit_reached"] != false ||
			len(steps) != 1 || steps[0].(al.Inputs)["id"] != "dup" || steps[0].(al.Inputs)["operation"] != operation ||
			!reflect.DeepEqual(graph["output_refs"], al.Inputs{"result": "steps.dup"}) ||
			!reflect.DeepEqual(out["children"], children) {
			t.Fatal("wrong compiled call-site metadata")
		}
		return out
	}
	a := check(leaf, "sample.observe@1.0.0", []any{}, direct)
	check(alpha, leaf, []any{child}, left)
	b := check(beta, "sample.observe@1.0.0", []any{}, right)
	deep := check(leaf, "sample.observe@1.0.0", []any{}, left, child)
	if a["section_plan_sha256"] != deep["section_plan_sha256"] || a["section_plan_sha256"] == b["section_plan_sha256"] {
		t.Fatal("same definition via two paths or distinct signed-literal plan mismatch")
	}
	graph := a["graph"].(al.Inputs)
	bindings := graph["port_bindings"].(al.Inputs)["dup"].([]any)
	if len(bindings) != 1 || bindings[0].(al.Inputs)["port"] != "n" ||
		bindings[0].(al.Inputs)["kind"] != "int64" || bindings[0].(al.Inputs)["ref"] != nil {
		t.Fatal("literal port must show exact type and no value")
	}
	expression := func(path any, section any, step string) al.Inputs {
		return al.Inputs{"action": "inspect_portable_bundle_step_expression", "formula": string(raw),
			"expected_source": visualBundleIdentity(string(raw)), "expected_entry": entry.Hash(),
			"path": path, "expected_section": section, "step": step}
	}
	expressions := post("authoring", origin, marshal(expression([]any{direct}, a["section_plan_sha256"], "dup")), 200)
	if len(expressions) != 6 || expressions["step"] != "dup" ||
		!reflect.DeepEqual(expressions["arguments"], al.Inputs{"n": al.Inputs{"kind": "int64", "expression": "9223372036854775807"}}) {
		t.Fatal("explicit selected expression not exact")
	}
	for _, wrong := range []al.Inputs{
		expression([]any{direct}, b["section_plan_sha256"], "dup"),
		expression([]any{direct}, a["section_plan_sha256"], "missing"),
		expression([]any{item("direct", "call", "local.dormant@1.0.0")}, a["section_plan_sha256"], "dup"),
	} {
		post("authoring", origin, marshal(wrong), 422)
	}
	noInputs := expression([]any{direct}, a["section_plan_sha256"], "dup")
	noInputs["inputs"] = "{}"
	post("authoring", origin, marshal(noInputs), 400)
	for _, wrong := range []al.Inputs{
		request(item("fan", "beta", alpha)), request(item("fan", "missing", beta)),
		request(item("direct", "call", "local.dormant@1.0.0")),
		request(direct, item("dup", "call", "sample.observe@1.0.0")),
	} {
		post("authoring", origin, marshal(wrong), 422)
	}
	stale := request(direct)
	stale["formula"] = string(raw) + " "
	post("authoring", origin, marshal(stale), 422)
	stale = request(direct)
	stale["expected_entry"] = strings.Repeat("0", 64)
	post("authoring", origin, marshal(stale), 422)
	extra := request(direct)
	extra["inputs"] = "{}"
	post("authoring", origin, marshal(extra), 400)
	post("authoring", "", marshal(request(direct)), 403)
	duplicate := append([]byte(`{"action":"inspect_portable_bundle_section",`), marshal(request(direct))[1:]...)
	post("authoring", origin, duplicate, 400)
	if calls.Load() != 0 {
		t.Fatal("compile-only paths dispatched an atom")
	}
	preview := post("preview", origin, marshal(al.Inputs{"formula": string(raw), "inputs": "{}", "execute": true}), 200)
	result, err := al.Decode([]byte(preview["outputs"].(string)))
	// A local formula call returns its complete named output object;
	// the root output is the call itself, not the child’s result field.
	wantResult := al.Inputs{"result": al.Inputs{"result": int64(9223372036854775807)}}
	if err != nil || !reflect.DeepEqual(result, wantResult) || calls.Load() != 4 ||
		preview["hash"] != entry.Hash() {
		t.Fatalf("ordinary Preview: result_match=%t calls=%d hash_match=%t decode_ok=%t",
			reflect.DeepEqual(result, wantResult), calls.Load(), preview["hash"] == entry.Hash(), err == nil)
	}
}

func TestPortableStepExpressionsSelected(t *testing.T) {
	raw := []byte(`{"steps":[{"id":"first","with":{"x":{"value":{"min":-9223372036854775808,"nil":null}},"y":{"ref":"inputs.n"}}},{"id":"other","with":{"hidden":{"value":"SYNTHETIC_UNRELATED"}}}]}`)
	graph := graphView{PortBindings: map[string][]compiledPortBinding{
		"first": {{Port: "x", Kind: al.Object}, {Port: "y", Kind: al.Int, Ref: "inputs.n"}},
		"other": {{Port: "hidden", Kind: al.String}},
	}}
	got, err := portableStepExpressions(raw, graph, "first")
	want := al.Inputs{"x": al.Inputs{"kind": al.Object, "expression": `{"min":-9223372036854775808,"nil":null}`},
		"y": al.Inputs{"kind": al.Int, "expression": "$inputs.n"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("selected source mismatch: %v, %v", got, err)
	}
	graph.PortBindings["first"][1].Ref = "inputs.other"
	if _, err := portableStepExpressions(raw, graph, "first"); !al.Is(err, al.Invalid) {
		t.Fatal("binding mismatch accepted", err)
	}
	raw = []byte(`{"steps":[{"id":"first","with":{"x":{"value":"` + strings.Repeat("x", 4097) + `"}}}]}`)
	graph.PortBindings["first"] = []compiledPortBinding{{Port: "x", Kind: al.String}}
	if _, err := portableStepExpressions(raw, graph, "first"); !al.Is(err, al.Limit) {
		t.Fatal("oversize expression accepted", err)
	}
}
