package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestHubPackReviewClosedNeverDispatches(t *testing.T) {
	reg := new(al.Registry)
	calls := 0
	for _, e := range []al.Effect{al.Pure, al.Write} {
		name, caps := "review.spy", []string(nil)
		if e == al.Write {
			name, caps = "review.write", []string{"review.write"}
		}
		e := reg.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: e, Capabilities: caps}, Apply: func(ctx context.Context, i al.Inputs) (any, error) { calls++; return i["n"], nil }})
		if e != nil {
			t.Fatal(e)
		}
	}
	atoms := reg.Snapshot()
	stage := func(id string, programs map[string]string) []string {
		t.Helper()
		fs := map[string]al.Formula{}
		for k, x := range programs {
			f, e := textdsl.Parse([]byte(x))
			if e != nil {
				t.Fatal(e)
			}
			fs[k] = f
		}
		raw, e := json.Marshal(al.Inputs{"schema": 1, "id": id + "@1.0.0", "operations": fs})
		if e != nil {
			t.Fatal(e)
		}
		file := filepath.Join(t.TempDir(), "withheld-author-path-"+id)
		if e = os.WriteFile(file, raw, 0600); e != nil {
			t.Fatal(e)
		}
		return []string{file, appShadowSHA(raw)}
	}
	const main = `loom 1; formula approved; input n:int64; let a=review.spy@1.0.0(n=$inputs.n); output n=$steps.a;`
	const inactive = `loom 1; formula unsafe; input n:int64; if selected when true then review.spy@1.0.0 else review.write@1.0.0(n=$inputs.n); output n=$steps.selected;`
	const second = `loom 1; formula text; input label:string; output label=$inputs.label;`
	target := stage("local.target", map[string]string{"local.target.first@1.0.0": main, "local.target.second@1.0.0": second})
	effect := stage("local.target", map[string]string{"local.target.first@1.0.0": main, "local.target.second@1.0.0": inactive})
	unrelated := stage("local.other", map[string]string{"local.other.first@1.0.0": main})
	run := func(file []string, code al.Code, extras ...string) {
		t.Helper()
		args := append([]string{"hub-pack-review", "--profile", "v1", "--target"}, file...)
		v, e := hubPackReviewCommand(t.Context(), atoms, append(args, extras...))
		if calls != 0 || code == "" && (e != nil || v == nil) || code != "" && (!al.Is(e, code) || v != nil) {
			t.Fatal(calls, code, e)
		}
		if code == "" {
			var view hubPackReviewReceipt
			if e := json.Unmarshal(v.(json.RawMessage), &view); e != nil || len(view.Operations) != 2 || len(view.Dependencies) != 0 || view.Target.Requires == nil || view.Schema != 1 {
				t.Fatal(view, e)
			}
		}
	}
	run(target, "")
	run(effect, al.Denied)
	run(target, al.Conflict, "--pack", unrelated[0], unrelated[1])
	run(target, al.Invalid, "--pack", target[0], target[1])
}
