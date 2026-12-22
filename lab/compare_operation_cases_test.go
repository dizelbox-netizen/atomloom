package lab

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestComparePinnedOperationCasesPreflightAndRedaction(t *testing.T) {
	var reg al.Registry
	calls := [2]int{}
	for i, name := range []string{"test.old", "test.new"} {
		e := reg.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				calls[i]++
				n := in["n"].(int64)
				if i == 1 && n == -2 {
					return nil, &al.Error{Code: al.Limit, Message: "private-limit"}
				}
				if i == 1 && n < 0 {
					return nil, &al.Error{Code: al.Invalid, Message: "private-error"}
				}
				if i == 1 && n == 9223372036854775807 {
					return n - 1, nil
				}
				return n, nil
			}})
		if e != nil {
			t.Fatal(e)
		}
	}
	s := reg.Snapshot()
	compile := func(src string) *al.Plan {
		t.Helper()
		plan, e := textdsl.CompileWorkflowDocument([]byte(src), al.Compiler{Atoms: s})
		if e != nil {
			t.Fatal(e)
		}
		return plan
	}
	left := compile("loom 1; formula fixture; input n: int64; let x = test.old@1.0.0(n = $inputs.n); output out = $steps.x;")
	right := compile("loom 1; formula fixture; input n: int64; let x = test.new@1.0.0(n = $inputs.n); output out = $steps.x;")
	mismatched := compile("loom 1; formula fixture; input n: int64; let x = test.new@1.0.0(n = $inputs.n); output other = $steps.x;")
	const key = "demo.closed@1.0.0"
	raw := []byte(`[{"case_id":"private-a","input":{"n":9223372036854775807},"expected":{"out":9223372036854775807}},{"case_id":"private-b","input":{"n":-1},"expected":{"out":-1}},{"case_id":"private-c","input":{"n":5},"expected":{"out":5}}]`)
	badTail := []byte(`[{"case_id":"valid","input":{"n":4},"expected":{"out":4}},{"case_id":"invalid","input":{"n":3},"expected":{"out":false}}]`)
	limitTail := []byte(`[{"case_id":"valid","input":{"n":4},"expected":{"out":4}},{"case_id":"limit","input":{"n":-2},"expected":{"out":-2}}]`)
	check := func(ctx context.Context, candidate *al.Plan, b []byte, pin string, code al.Code, wantCalls [2]int) {
		t.Helper()
		calls = [2]int{}
		got, e := ComparePinnedOperationCases(ctx, s, key, left, left.Hash(), candidate, candidate.Hash(), b, pin)
		if al.CodeOf(e) != code || !reflect.DeepEqual(got, OperationCasesReport{}) || calls != wantCalls {
			t.Fatal("unexpected comparison refusal", al.CodeOf(e), calls)
		}
	}
	check(t.Context(), right, raw, chainDigest(badTail), al.Conflict, [2]int{})
	check(t.Context(), right, badTail, chainDigest(badTail), al.Invalid, [2]int{})
	check(t.Context(), mismatched, raw, chainDigest(raw), al.Conflict, [2]int{})
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	check(canceled, right, raw, chainDigest(raw), al.Canceled, [2]int{})
	check(t.Context(), right, limitTail, chainDigest(limitTail), al.Limit, [2]int{2, 2})
	calls = [2]int{}
	want := OperationCasesReport{Schema: 1, Operation: key, BaselinePlanSHA256: left.Hash(), CandidatePlanSHA256: right.Hash(),
		CasesSHA256: chainDigest(raw), Regressions: 2, Cases: []OperationCaseComparison{{0, "correct", "wrong"}, {1, "correct", "rejected"}, {2, "correct", "correct"}}}
	got, e := ComparePinnedOperationCases(t.Context(), s, key, left, left.Hash(), right, right.Hash(), raw, chainDigest(raw))
	if e != nil || !reflect.DeepEqual(got, want) || calls != [2]int{3, 3} {
		t.Fatal("wrong typed case comparison", got, e, calls)
	}
}
