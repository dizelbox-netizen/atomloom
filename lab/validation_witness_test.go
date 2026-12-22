package lab

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestValidationWitnessPinnedBoundedAndDetached(t *testing.T) {
	var r al.Registry
	var calls atomic.Int32
	mode := 0
	for _, side := range []string{"left", "right"} {
		err := r.Register(al.Func{Descriptor: al.Spec{Name: "test." + side, Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records, "flag": al.Bool}, Output: al.Int, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				calls.Add(1)
				rows := in["rows"].([]any)
				if !in["flag"].(bool) {
					return nil, al.Reject(al.Invalid)
				}
				if mode == 1 && len(rows) == 2 {
					return nil, al.Reject(al.Invalid)
				}
				required := 2
				if mode == 2 {
					required = 32
				}
				seen := map[int64]bool{}
				for _, row := range rows {
					seen[row.(al.Inputs)["id"].(int64)] = true
				}
				for j := range required {
					if !seen[int64(j)] {
						return int64(0), nil
					}
				}
				if side == "right" {
					return int64(9223372036854775807), nil
				}
				return int64(0), nil
			}})
		if err != nil {
			t.Fatal(err)
		}
	}
	atoms := r.Snapshot()
	contract := []byte(`{"description":"synthetic","inputs":{"rows":"records","flag":"bool"},"outputs":{"n":"int64"},"allow":["test.left@1.0.0","test.right@1.0.0"]}`)
	pin := func(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
	var pair [2]ValidationBehaviorCandidate
	for i, side := range []string{"left", "right"} {
		raw := []byte("loom 1; formula sample; input rows:records; input flag:bool; let calc = test." + side + "@1.0.0(rows = $inputs.rows, flag = $inputs.flag); output n = $steps.calc;")
		p, e := textdsl.CompileWorkflowDocument(raw, al.Compiler{Atoms: atoms})
		if e != nil {
			t.Fatal(e)
		}
		pair[i] = ValidationBehaviorCandidate{Document: raw, ExpectedPlan: p.Hash()}
	}
	bad := pair
	bad[1].ExpectedPlan = strings.Repeat("0", 64)
	if review, e := OpenValidationWitnessReview(t.Context(), atoms, contract, pin(contract), bad, "rows"); review != nil || !al.Is(e, al.Conflict) || calls.Load() != 0 {
		t.Fatal(review, e)
	}
	review, e := OpenValidationWitnessReview(t.Context(), atoms, contract, pin(contract), pair, "rows")
	if e != nil || calls.Load() != 0 {
		t.Fatal(e)
	}
	raw := []byte(`{"rows":[{"id":0,"private":"canary"},{"id":7},{"id":1}],"flag":true}`)
	report, e := review.Reduce(t.Context(), raw, pin(raw))
	if e != nil || report.Status != "one_row_minimal" || report.InputRows != 3 || report.Pairs != 5 || calls.Load() != 10 ||
		!reflect.DeepEqual(report.RetainedOrdinals, []int{0, 2}) {
		t.Fatal(report, e, calls.Load())
	}
	wire, _ := json.Marshal(report)
	if strings.Contains(string(wire), "canary") || strings.Contains(string(wire), "9223372036854775807") {
		t.Fatal("private values escaped")
	}
	fail := func(raw []byte, p string, code al.Code) {
		t.Helper()
		report, e := review.Reduce(t.Context(), raw, p)
		if report.Status != "" || report.RetainedOrdinals != nil || !al.Is(e, code) {
			t.Fatal(report, e)
		}
	}
	calls.Store(0)
	fail(raw, strings.Repeat("0", 64), al.Conflict)
	if calls.Load() != 0 {
		t.Fatal("stale case dispatched")
	}
	equal := []byte(`{"rows":[{"id":0}],"flag":true}`)
	fail(equal, pin(equal), al.Conflict)
	mode = 1
	fail(raw, pin(raw), al.Invalid)
	mode = 2
	sized := func(n int) []byte {
		data := make([]any, n)
		for i := range data {
			data[i] = al.Inputs{"id": int64(i)}
		}
		raw, e := json.Marshal(al.Inputs{"rows": data, "flag": true})
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	calls.Store(0)
	large := sized(65)
	fail(large, pin(large), al.Limit)
	if calls.Load() != 0 {
		t.Fatal("oversize input dispatched")
	}
	large = sized(64)
	fail(large, pin(large), al.Limit)
	if calls.Load() != 2*MaxValidationWitnessPairs {
		t.Fatal(calls.Load())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if v, e := review.Reduce(ctx, raw, pin(raw)); v.Status != "" || !al.Is(e, al.Canceled) {
		t.Fatal(v, e)
	}
}
