package lab

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestDraftRelationsControlledExact(t *testing.T) {
	atoms := new(al.Registry)
	calls := 0
	add := func(key string, effect al.Effect, fail bool) {
		t.Helper()
		spec := al.Spec{Name: key, Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: effect}
		if effect != al.Pure {
			spec.Capabilities = []string{"test.write"}
		}
		if e := atoms.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			if fail && in["n"] == int64(math.MinInt64) {
				return nil, al.Reject(al.Invalid)
			}
			return in["n"], nil
		}}); e != nil {
			t.Fatal(e)
		}
	}
	add("test.identity", al.Pure, false)
	add("test.might_fail", al.Pure, true)
	add("test.other", al.Pure, false)
	add("test.write", al.Write, false)
	s := atoms.Snapshot()
	doc := func(op string) string {
		return "loom 1; formula probe; input n:int64; input tag:string; let answer=" + op + "@1.0.0(n=$inputs.n); output value=$steps.answer;"
	}
	pin := func(source string) string {
		t.Helper()
		form, e := textdsl.Parse([]byte(source))
		if e != nil {
			t.Fatal(e)
		}
		p, e := al.Compile(s, form)
		if e != nil {
			t.Fatal(e)
		}
		return p.Hash()
	}
	policy := []byte(`{"output":"value","relations":[{"id":"keep","kind":"unchanged"},{"id":"drop","kind":"delta_int64","delta":-9223372036854775808}]}`)
	contract := []byte(`{"description":"independent synthetic","inputs":{"n":"int64","tag":"string"},"outputs":{"value":"int64"},"allow":["test.identity@1.0.0","test.might_fail@1.0.0","test.other@1.0.0"]}`)
	roster := func(second, pinSecond string) []byte {
		a := doc("test.identity")
		r, _ := json.Marshal(al.Inputs{"schema": int64(1), "contract_sha256": chainDigest(contract), "candidates": []al.Inputs{
			{"document": a, "expected_plan": pin(a)}, {"document": second, "expected_plan": pinSecond},
		}})
		return r
	}
	makeReview := func(second string) (*DraftRelationReview, error) {
		r := roster(second, pin(second))
		return OpenDraftRelationReview(t.Context(), s, contract, policy, r, chainDigest(policy), chainDigest(r))
	}
	r, e := makeReview(doc("test.might_fail"))
	if e != nil || calls != 0 {
		t.Fatal(e, calls)
	}
	for _, input := range []string{
		`[{"case_id":"public","family":"a","relation_id":"keep","base":{"n":7,"tag":"A"},"variant":{"tag":"A_","n":7}},{"case_id":"public_","family":"b","relation_id":"drop","base":{"tag":"A","n":7},"variant":{"n":-1,"tag":"B"}}]`,
		`[{"case_id":"ok","family":"a","relation_id":"keep","base":{"n":7,"tag":"A"},"variant":{"tag":"A_","n":7}},{"case_id":"later","family":"b","relation_id":"drop","base":{"tag":"A__","n":7},"variant":{"n":"wrong","tag":"B"}}]`,
		`[{"case_id":"ok","family":"a","relation_id":"keep","base":{"n":7,"tag":"A"},"variant":{"tag":"A_","n":7}}]`,
	} {
		if v, e := r.Evaluate(t.Context(), []byte(input), chainDigest([]byte(input))); e == nil || calls != 0 || v.Schema != 0 {
			t.Fatal(v, e, calls)
		}
	}
	blind := []byte(`[{"case_id":"case","family":"family","relation_id":"keep","base":{"n":7,"tag":"X"},"variant":{"tag":"X_","n":7}},{"case_id":"case_","family":"family_","relation_id":"drop","base":{"n":0,"tag":"X"},"variant":{"n":-9223372036854775808,"tag":"X"}}]`)
	result, e := r.Evaluate(t.Context(), blind, chainDigest(blind))
	if e != nil || calls != 8 {
		t.Fatal(result, e, calls)
	}
	if result.Comparable || result.Candidates[0].Passed != 2 || result.Candidates[1].Incomplete != 1 || result.Candidates[0].NativeCalls != nil || result.Candidates[1].NativeCalls != nil {
		t.Fatal(result)
	}
	calls = 0
	r, e = makeReview(doc("test.other"))
	if e != nil {
		t.Fatal(e)
	}
	result, e = r.Evaluate(t.Context(), blind, chainDigest(blind))
	if e != nil || calls != 8 || !result.Comparable || *result.Candidates[0].NativeCalls != 4 || *result.Candidates[1].NativeCalls != 4 {
		t.Fatal(result, e, calls)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if v, e := r.Evaluate(cancelled, blind, chainDigest(blind)); al.CodeOf(e) != al.Canceled || v.Schema != 0 || calls != 8 {
		t.Fatal(v, e, calls)
	}
	for _, c := range []struct {
		document, expected string
		code               al.Code
	}{
		{doc("test.other"), strings.Repeat("0", 64), al.Conflict},
		{doc("test.write"), strings.Repeat("1", 64), al.Denied},
	} {
		raw := roster(c.document, c.expected)
		if _, e = OpenDraftRelationReview(t.Context(), s, contract, policy, raw, chainDigest(policy), chainDigest(raw)); al.CodeOf(e) != c.code || calls != 8 {
			t.Fatal(e, calls)
		}
	}
}

func TestExactRelationDeltaOverflow(t *testing.T) {
	for _, c := range []struct {
		a, b, d int64
		want    bool
	}{
		{math.MinInt64, math.MaxInt64, -1, false}, {math.MaxInt64, math.MinInt64, 1, false},
		{0, math.MinInt64, math.MinInt64, true}, {-1, math.MaxInt64, math.MaxInt64, false},
		{0, math.MaxInt64, math.MaxInt64, true}, {math.MinInt64, -1, math.MaxInt64, true},
		{math.MaxInt64, -1, math.MinInt64, true}, {3, 3, 0, true}, {3, 4, 0, false},
	} {
		if got := exactRelationDelta(c.a, c.b, c.d); got != c.want {
			t.Fatal(c, got)
		}
	}
}
