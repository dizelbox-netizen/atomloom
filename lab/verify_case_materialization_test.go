package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestVerifyCaseMaterializationExactOnePass(t *testing.T) {
	r := new(al.Registry)
	calls := 0
	for _, effect := range []al.Effect{al.Pure, al.Write} {
		name, caps := "materialize.build", []string(nil)
		if effect != al.Pure {
			name, caps = "materialize.write", []string{"materialize.write"}
		}
		e := r.Register(al.Func{
			Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"reading": al.Int}, Output: al.Records, Effect: effect, Capabilities: caps},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				calls++
				if in["reading"] == int64(-1) {
					return nil, fmt.Errorf("withheld-dataset-label: %w", al.Reject(al.Invalid))
				}
				return []any{
					al.Inputs{"case_id": "earlier", "input": al.Inputs{"reading": int64(8)}, "expected": al.Inputs{"needs_service": false}},
					al.Inputs{"case_id": "later", "input": al.Inputs{"reading": in["reading"]}, "expected": al.Inputs{"needs_service": true}},
				}, nil
			},
		})
		if e != nil {
			t.Fatal(e)
		}
	}
	const flat = `loom 1; formula flat_cases; input corrected:int64; let rows=materialize.build@1.0.0(reading=$inputs.corrected); output cases=$steps.rows;`
	const nested = `loom bundle 1;
def local.produce@1.0.0 { loom 1; formula produce; input corrected:int64; let rows=materialize.build@1.0.0(reading=$inputs.corrected); output cases=$steps.rows; }
entry { loom 1; formula nested_cases; input corrected:int64; let review=local.produce@1.0.0(corrected=$inputs.corrected); let rows=object.get_array@1.0.0(object=$steps.review,field="cases"); output cases=$steps.rows; }`
	// A minimal synthetic pure bridge tracks no dispatch itself.
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "object.get_array", Version: "1.0.0", Inputs: al.Ports{"object": al.Object, "field": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			return in["object"].(al.Inputs)[in["field"].(string)], nil
		}}); e != nil {
		t.Fatal(e)
	}
	stock := r.Snapshot()

	input := []byte(`{"corrected":9007199254740993}`)
	suite := []byte(`[
	 {"expected":{"needs_service":false},"case_id":"earlier","input":{"reading":8}},
	 {"input":{"reading":9007199254740993},"case_id":"later","expected":{"needs_service":true}}
	]`)
	pin := func(d, i, s []byte) MaterializationPins {
		t.Helper()
		p, e := textdsl.CompileWorkflowDocument(d, al.Compiler{Atoms: stock})
		if e != nil {
			t.Fatal(e)
		}
		return MaterializationPins{PlanSHA256: p.Hash(), InputsSHA256: chainDigest(i), CasesSHA256: chainDigest(s)}
	}
	verify := func(d, i, s []byte, p MaterializationPins, code al.Code, dispatches int) {
		t.Helper()
		before := calls
		got, e := VerifyCaseMaterialization(t.Context(), stock, d, i, s, p)
		if calls-before != dispatches {
			t.Fatal("unexpected executions", calls-before, dispatches)
		}
		if code != "" {
			if !al.Is(e, code) || got != (MaterializationReport{}) {
				t.Fatalf("refusal %s: %v %+v", code, e, got)
			}
			return
		}
		b, j := json.Marshal(got)
		if e != nil || j != nil || string(b) != `{"schema":1,"status":"reproduced","case_count":2}` {
			t.Fatal(e, j, string(b))
		}
	}
	for _, src := range []string{flat, nested} {
		doc := []byte(src)
		p := pin(doc, input, suite)
		verify(doc, input, suite, p, "", 1)
		plan, e := textdsl.CompileWorkflowDocument(doc, al.Compiler{Atoms: stock})
		if e != nil {
			t.Fatal(e)
		}
		portable, e := plan.PortableJSON()
		if e != nil {
			t.Fatal(e)
		}
		verify(portable, input, suite, p, "", 1)
	}
	doc := []byte(flat)
	p := pin(doc, input, suite)
	stale := strings.Repeat("0", 64)
	verify(doc, input, suite, MaterializationPins{stale, p.InputsSHA256, p.CasesSHA256}, al.Conflict, 0)
	verify(doc, input, suite, MaterializationPins{p.PlanSHA256, stale, p.CasesSHA256}, al.Conflict, 0)
	verify(doc, input, suite, MaterializationPins{p.PlanSHA256, p.InputsSHA256, stale}, al.Conflict, 0)
	inputDrift := []byte(`{"corrected":9007199254740992}`)
	verify(doc, inputDrift, suite, pin(doc, inputDrift, suite), al.Conflict, 1)
	labelDrift := []byte(strings.Replace(string(suite), `"needs_service":true`, `"needs_service":false`, 1))
	verify(doc, input, labelDrift, pin(doc, input, labelDrift), al.Conflict, 1)
	reordered := []byte(`[{"case_id":"later","input":{"reading":9007199254740993},"expected":{"needs_service":true}},{"case_id":"earlier","input":{"reading":8},"expected":{"needs_service":false}}]`)
	verify(doc, input, reordered, pin(doc, input, reordered), al.Conflict, 1)
	for _, bad := range [][]byte{[]byte(`[{"case_id":"bad","input":{},"expected":[] }]`), []byte(strings.Replace(string(suite), `"later"`, `"earlier"`, 1))} {
		verify(doc, input, bad, pin(doc, input, bad), al.Invalid, 0)
	}
	unsafe := []byte(`loom bundle 1;
def local.unused@1.0.0 { loom 1; formula unused; input x:int64; let a=materialize.write@1.0.0(reading=$inputs.x); output cases=$steps.a; }
entry { ` + flat + ` }`)
	verify(unsafe, input, suite, p, al.Denied, 0)
	inactive := []byte(`loom 1; formula inactive; input corrected:int64; if choose when true then materialize.build@1.0.0 else materialize.write@1.0.0(reading=$inputs.corrected); output cases=$steps.choose;`)
	verify(inactive, input, suite, p, al.Denied, 0)
	extra := []byte(flat + ` output hidden=$inputs.corrected;`)
	verify(extra, input, suite, pin(extra, input, suite), al.Invalid, 0)
	runError := []byte(`{"corrected":-1}`)
	count := calls
	got, e := VerifyCaseMaterialization(t.Context(), stock, doc, runError, suite, pin(doc, runError, suite))
	if !al.Is(e, al.Invalid) || got != (MaterializationReport{}) || strings.Contains(e.Error(), "withheld-dataset-label") || calls != count+1 {
		t.Fatal("unsanitized runtime refusal", e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	count = calls
	if got, e := VerifyCaseMaterialization(ctx, stock, doc, input, suite, p); !al.Is(e, al.Canceled) || got != (MaterializationReport{}) || calls != count {
		t.Fatal("canceled materializer opened", e)
	}
	badInput := []byte(`{"corrected":"non-numeric"}`)
	verify(doc, badInput, suite, pin(doc, badInput, suite), al.Invalid, 0)
}
