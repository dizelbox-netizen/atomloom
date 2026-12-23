package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioInspectProjectedDeclaredOutput(t *testing.T) {
	const source = `loom bundle 1;
def local.left@1.0.0 { loom 1; formula left; let a = test.observe@1.0.0(n=25); output first=$steps.a; output second=51; }
def local.right@1.0.0 { loom 1; formula right; output first=37; output second=90; }
entry { loom 1; formula root; input dynamic: string;
let a=local.left@1.0.0(); let b=local.right@1.0.0();
let good=object.get_int64@1.0.0(object=$steps.a,field="second");
let other=object.get_int64@1.0.0(object=$steps.b,field="second");
let no=object.get_string@1.0.0(object=$steps.a,field="second");
let hidden=object.get_int64@1.0.0(object=$steps.a,field="private_literal");
let indirect=object.get_int64@1.0.0(object=$steps.a,field=$inputs.dynamic);
output one=$steps.good; output two=$steps.other; }`
	var calls atomic.Int64
	reg := std.Registry()
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: "test.observe", Version: "1.0.0",
		Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return in["n"], nil
		}}); err != nil {
		t.Fatal(err)
	}
	snapshot := reg.Snapshot()
	b, err := textdsl.ParseBundle([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := b.Compile(al.Compiler{Atoms: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	portable, err := plan.PortableJSON()
	if err != nil {
		t.Fatal(err)
	}
	wb := &local{snapshot: snapshot, slots: make(chan struct{}, 1)}
	raw, _ := json.Marshal(al.Inputs{"formula": string(portable), "inputs": "", "execute": false})
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/preview", bytes.NewReader(raw))
	request.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	wb.ServeHTTP(rec, request)
	var reply struct {
		Hash string                `json:"hash"`
		Rows []inspectedProjection `json:"projected_outputs"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &reply) != nil || reply.Hash != plan.Hash() ||
		len(reply.Rows) != 2 || calls.Load() != 0 {
		t.Fatalf("inspect did not yield exactly two static projections: %d %#v calls=%d", rec.Code, reply, calls.Load())
	}
	want := map[string]string{"good": "a", "other": "b"}
	plans := map[string]string{}
	for _, row := range reply.Rows {
		call, exists := want[row.Step]
		if !exists || row.Call != call || row.Output != "second" || row.Kind != al.Int || !labSplitPin(row.Plan) {
			t.Fatalf("wrong exact projection: %#v", row)
		}
		delete(want, row.Step)
		plans[row.Call] = row.Plan
	}
	if plans["a"] == plans["b"] || len(want) != 0 {
		t.Fatal("two scopes were conflated")
	}
	rows, _ := json.Marshal(reply.Rows)
	if bytes.Contains(rows, []byte("private_literal")) || bytes.Contains(rows, []byte("first")) {
		t.Fatal("undisclosed literals/output leaked")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if output := inspectProjectedOutputs(ctx, plan, string(portable), snapshot); output != nil || calls.Load() != 0 {
		t.Fatal("canceled metadata read did not close")
	}
}
