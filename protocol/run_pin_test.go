package protocol

import (
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPinnedInvokeRejectsChangedPlanBeforeDispatch(t *testing.T) {
	var r al.Registry
	calls := 0
	spec := al.Spec{Name: "fixture.identity", Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{"n": al.Int}, Output: al.Int}
	if err := r.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, inputs al.Inputs) (any, error) {
		calls++
		return inputs["n"], nil
	}}); err != nil {
		t.Fatal(err)
	}
	adapter := Adapter{Atoms: r.Snapshot()}
	ctx := context.Background()
	f := al.New("pinned", al.Ports{"n": al.Int})
	f.Add("compute", "fixture.identity@1.0.0", al.Args{"n": al.Ref("inputs.n")})
	f.Outputs = al.Args{"value": al.Ref("steps.compute")}
	const n = int64(9223372036854775807)
	payload := al.Inputs{"formula": f, "inputs": al.Inputs{"n": n}}
	validated, _ := invokeTraceFixture(t, adapter, ctx, "validate", payload)
	hash, ok := validated["plan_hash"].(string)
	if !ok || !planPin.MatchString(hash) || calls != 0 {
		t.Fatal(validated, calls)
	}
	for _, trial := range []struct {
		op, code string
		pin      any
	}{
		{"validate", string(al.Invalid), hash},
		{"run", string(al.Invalid), nil},
		{"run", string(al.Invalid), strings.ToUpper(hash)},
		{"run", string(al.Version), strings.Repeat("0", 64)},
	} {
		payload["expect_plan"] = trial.pin
		got, _ := invokeTraceFixture(t, adapter, ctx, trial.op, payload)
		if got["state"] != "failed" || got["error"].(al.Inputs)["code"] != trial.code || got["outputs"] != nil || calls != 0 {
			t.Fatal(got, calls)
		}
	}
	payload["expect_plan"] = hash
	got, _ := invokeTraceFixture(t, adapter, ctx, "run", payload)
	if got["state"] != "completed" || got["plan_hash"] != hash || got["outputs"].(al.Inputs)["value"] != n || calls != 1 {
		t.Fatal(got, calls)
	}
}
