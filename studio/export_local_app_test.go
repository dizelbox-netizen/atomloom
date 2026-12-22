package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioExportLocalAppCompileOnly(t *testing.T) {
	const source = `loom 1; formula artifact; input n:int64;
 if selected when true then test.spy@1.0.0 else test.spy@1.0.0(n=$inputs.n);
 output public=$steps.selected; output unrelated="literal in manifest";`
	const sentinel = "not-a-formula-sample-value"
	r := new(al.Registry)
	calls := 0
	for _, effect := range []al.Effect{al.Pure, al.Write} {
		spec := al.Spec{Name: "test.spy", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: effect}
		if effect == al.Write {
			spec.Name = "test.write"
			spec.Capabilities = []string{"test.write"}
		}
		if e := r.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); e != nil {
			t.Fatal(e)
		}
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	p, _, e := wb.compilePreviewDocument(source)
	if e != nil {
		t.Fatal(e)
	}
	call := func(body al.Inputs, origin, path string, status int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status || calls != 0 || strings.Contains(w.Body.String(), sentinel) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("response %d / %d, calls %d: %s", w.Code, status, calls, w.Body.String())
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		out := v.(al.Inputs)
		if status != 200 && (len(out) != 1 || out["error"] == nil) {
			t.Fatal("unexpected response on refusal")
		}
		return out
	}
	request := func(s, pin, out string) al.Inputs {
		return al.Inputs{"action": "export_local_app", "formula": s, "expected_plan": pin, "output": out}
	}
	res := call(request(source, p.Hash(), "public"), "http://127.0.0.1:7071", "/api/authoring", 200)
	manifest := res["manifest"].(string)
	if len(res) != 3 || res["hash"] != p.Hash() || res["output"] != "public" ||
		!strings.Contains(manifest, "literal in manifest") || strings.HasSuffix(manifest, "\n") {
		t.Fatal("wrong response or omitted source literal")
	}
	if portable := call(request(string(p.Canonical()), p.Hash(), "public"), "", "/api/authoring", 200); portable["manifest"] != manifest {
		t.Fatal("portable drift")
	}
	call(request(source, strings.Repeat("0", 64), "public"), "", "/api/authoring", 422)
	call(request(source, p.Hash(), "nonexistent"), "", "/api/authoring", 422)
	call(request(source, p.Hash(), "public"), "http://127.0.0.1:7072", "/api/authoring", 403)
	call(request(source, p.Hash(), "public"), "", "/api/authoring?", 400)
	call(request(strings.Replace(source, "else test.spy", "else test.write", 1), p.Hash(), "public"), "", "/api/authoring", 422)
	call(request("loom bundle 1; entry {"+source+"\n}", p.Hash(), "public"), "", "/api/authoring", 422)
	call(request(`{"schema":1,"definitions":{},"entry":`+string(p.Canonical())+`}`, p.Hash(), "public"), "", "/api/authoring", 422)
	forged := request(source, p.Hash(), "public")
	forged["inputs"] = sentinel
	call(forged, "", "/api/authoring", 400)
	call(request(source+strings.Repeat(" ", maxFormula), p.Hash(), "public"), "", "/api/authoring", 413)
	app, e := apphost.Compile([]byte(manifest), wb.snapshot)
	if e != nil {
		t.Fatal(e)
	}
	got, e := app.InvokeRoute(t.Context(), "POST", "/api/run", p.Hash(), al.Inputs{"n": int64(9223372036854775807)})
	if e != nil || len(got) != 1 || got["public"] != int64(9223372036854775807) || calls != 1 {
		t.Fatalf("wrong actual route output: %v", e)
	}
}

func TestStudioExportLocalBundleAppCompileOnly(t *testing.T) {
	const a = `def local.first@1.0.0 { loom 1; formula first; input n:int64; let s=test.spy@1.0.0(n=$inputs.n); output n=$steps.s; }`
	const b = `def local.second@1.0.0 { loom 1; formula second; input n:int64; let s=test.spy@1.0.0(n=$inputs.n); output n=$steps.s; }`
	const entry = `entry { loom 1; formula picked; input n:int64;
 if result when true then local.first@1.0.0 else local.second@1.0.0(n=$inputs.n);
 let scalar=object.get_int64@1.0.0(object=$steps.result,field="n"); output picked=$steps.scalar; output hidden="source survives"; }`
	const source = "loom bundle 1; " + a + b + entry
	r := std.Registry()
	calls := 0
	for _, spec := range []al.Spec{
		{Name: "test.spy", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		{Name: "test.write", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Write, Capabilities: []string{"test.write"}},
	} {
		if e := r.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); e != nil {
			t.Fatal(e)
		}
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	p, bundle, e := wb.compilePreviewDocument(source)
	if e != nil || !bundle {
		t.Fatal(e, bundle)
	}
	post := func(s, pin, output string, want int) al.Inputs {
		t.Helper()
		body, _ := json.Marshal(al.Inputs{"action": "export_local_bundle_app", "formula": s, "expected_plan": pin, "output": output})
		q := httptest.NewRequest("POST", "http://127.0.0.1:7071/api/authoring", bytes.NewReader(body))
		q.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, q)
		if w.Code != want || calls != 0 {
			t.Fatalf("%d, calls %d: %s", w.Code, calls, w.Body.String())
		}
		out, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return out.(al.Inputs)
	}
	res := post(source, p.Hash(), "picked", 200)
	manifest := res["manifest"].(string)
	if len(res) != 3 || res["hash"] != p.Hash() || !strings.Contains(manifest, "local.second@1.0.0") || !strings.Contains(manifest, "source survives") {
		t.Fatal(res)
	}
	post(source, strings.Repeat("0", 64), "picked", 422)
	post(source, p.Hash(), "nonexistent", 422)
	post("loom bundle 1; "+a+b+strings.Replace(a, "local.first@", "local.unused@", 1)+entry, p.Hash(), "picked", 422)
	post("loom bundle 1; "+a+b+strings.Replace(a, "local.first@", "local.workspace_entry@", 1)+entry, p.Hash(), "picked", 422)
	effect := "loom bundle 1; " + a + strings.Replace(b, "test.spy@", "test.write@", 1) + entry
	if hit := post(effect, p.Hash(), "picked", 422); hit["error"].(al.Inputs)["code"] != string(al.Denied) {
		t.Fatal(hit)
	}
	portable, e := p.PortableJSON()
	if e != nil {
		t.Fatal(e)
	}
	post(string(portable), p.Hash(), "picked", 422)
	app, e := apphost.Compile([]byte(manifest), wb.snapshot)
	if e != nil {
		t.Fatal(e)
	}
	out, e := app.InvokeRoute(t.Context(), "POST", "/api/run", p.Hash(), al.Inputs{"n": int64(9223372036854775807)})
	if e != nil || len(out) != 1 || out["picked"] != int64(9223372036854775807) || calls != 1 {
		t.Fatal(out, e, calls)
	}
}
