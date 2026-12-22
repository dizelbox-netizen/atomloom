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
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioCheckpointPreflightMemoryOnly(t *testing.T) {
	var registry al.Registry
	calls := 0
	for _, spec := range []al.Spec{
		{Name: "test.pure", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		{Name: "test.effect", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Write, Capabilities: []string{"test.write"}},
	} {
		if err := registry.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			return in["n"], nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	wb := local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	const simple = `loom bundle 1;
def local.child@1.0.0 { loom 1; formula child; input n:int64;
 let value=test.pure@1.0.0(n=$inputs.n); output n=$steps.value; }
entry { loom 1; formula main; input n:int64; input private:string;
 let n=local.child@1.0.0(n=$inputs.n); output result=$steps.n; output literal="no-reflection-sentinel"; }`
	const effect = `loom 1; formula main; input n:int64;
 if value when true then test.pure@1.0.0 else test.effect@1.0.0(n=$inputs.n);
 output result=$steps.value;`
	compile := func(s string) *al.Plan {
		p, e := textdsl.CompileWorkflowDocument([]byte(s), al.Compiler{Atoms: wb.snapshot})
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	p := compile(simple)
	limits := func() al.Inputs {
		return al.Inputs{"steps": int64(10), "bytes": int64(1024), "retries": int64(2), "timeout_ms": int64(1000), "workers": int64(2)}
	}
	fresh := func() al.Inputs {
		return al.Inputs{"action": "check_pure_checkpoint_start", "formula": simple,
			"inputs": `{"n":9223372036854775807,"private":"input-sentinel"}`, "expected_plan": p.Hash(), "limits": limits()}
	}
	request := func(m al.Inputs, status int, origin string, canceled bool) al.Inputs {
		raw, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "http://127.0.0.1/api/authoring", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if canceled {
			ctx, cancel := context.WithCancel(r.Context())
			cancel()
			r = r.WithContext(ctx)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != status || calls != 0 || strings.Contains(w.Body.String(), "sentinel") || strings.Contains(w.Body.String(), "922337203") {
			t.Fatalf("want %d no execution/redaction; got %d calls %d: %s", status, w.Code, calls, w.Body.String())
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	const origin = "http://127.0.0.1"
	want := al.Inputs{"plan_sha256": p.Hash(), "total_steps": int64(1), "limits": limits()}
	for range 2 {
		if got := request(fresh(), 200, origin, false); !reflect.DeepEqual(got, want) {
			t.Fatal(got)
		}
	}
	for _, tc := range []struct {
		k      string
		v      any
		status int
	}{
		{"expected_plan", strings.Repeat("0", 64), 409}, {"inputs", `{}`, 422}, {"inputs", `{"n":1,"n":2}`, 400},
		{"inputs", `{"n":9223372036854775808,"private":"input-sentinel"}`, 400},
		{"inputs", `{"n":1,"private":false}`, 422}, {"inputs", strings.Repeat("x", checkpointPreflightInputBytes+1), 413},
		{"store", "do-not-open", 400}, {"limits", al.Inputs{"workers": 129}, 400},
	} {
		m := fresh()
		m[tc.k] = tc.v
		got := request(m, tc.status, origin, false)
		if len(got) != 1 || got["error"] == nil {
			t.Fatal(got)
		}
	}
	m := fresh()
	m["formula"] = effect
	// Effects under a control may be refused at compilation itself. In both
	// cases a legitimate resolved inactive effect is never treated as pure.
	effectPlan, e := textdsl.CompileWorkflowDocument([]byte(effect), al.Compiler{Atoms: wb.snapshot})
	if e == nil {
		m["expected_plan"] = effectPlan.Hash()
	} else if al.CodeOf(e) != al.Denied {
		t.Fatal(e)
	}
	got := request(m, 422, origin, false)
	if got["error"].(al.Inputs)["code"] != string(al.Denied) {
		t.Fatal(got)
	}
	request(fresh(), 403, "", false)
	request(fresh(), 403, "http://different.invalid", false)
	request(fresh(), 422, origin, true)
}
