package lab

import (
	"context"
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestAuditValidationBehaviorFullPreflightAndClosedGroups(t *testing.T) {
	var r al.Registry
	var calls atomic.Int32
	for _, def := range []struct {
		name   string
		effect al.Effect
		cap    []string
		f      func(int64) (int64, error)
	}{
		{"test.echo", al.Pure, nil, func(n int64) (int64, error) { return n, nil }},
		{"test.square", al.Pure, nil, func(n int64) (int64, error) { return n * n, nil }},
		{"test.reverse", al.Pure, nil, func(n int64) (int64, error) { return 1 - n, nil }},
		{"test.double_reverse", al.Pure, nil, func(n int64) (int64, error) { return 2 - 2*n, nil }},
		{"test.rejected", al.Pure, nil, func(n int64) (int64, error) { return 0, al.Reject(al.Invalid) }},
		{"test.limit", al.Pure, nil, func(n int64) (int64, error) { return 0, al.Reject(al.Limit) }},
		{"test.read", al.Read, []string{"fixture.read"}, func(n int64) (int64, error) { return 0, nil }},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: def.name, Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: def.effect, Capabilities: def.cap},
			Apply: func(_ context.Context, in al.Inputs) (any, error) { calls.Add(1); return def.f(in["value"].(int64)) }}); e != nil {
			t.Fatal(e)
		}
	}
	s := r.Snapshot()
	contract := DraftContract{Description: "Synthetic equipment codes", Inputs: al.Ports{"reading": al.Int}, Outputs: al.Ports{"result": al.Int},
		Allow: []string{"test.echo@1.0.0", "test.square@1.0.0", "test.reverse@1.0.0", "test.double_reverse@1.0.0", "test.rejected@1.0.0", "test.limit@1.0.0"}}
	doc := func(op string) []byte {
		return []byte("loom 1; formula sample; input reading:int64; let measured = " + op + "@1.0.0(value=$inputs.reading); output result=$steps.measured;")
	}
	candidate := func(op string, native bool) ValidationBehaviorCandidate {
		t.Helper()
		b := doc(op)
		f, e := textdsl.Parse(b)
		if e != nil {
			t.Fatal(e)
		}
		p, e := (al.Compiler{Atoms: s}).Compile(f)
		if e != nil {
			t.Fatal(e)
		}
		if native {
			b = p.Canonical()
		}
		return ValidationBehaviorCandidate{b, p.Hash()}
	}
	candidates := []ValidationBehaviorCandidate{candidate("test.echo", false), candidate("test.square", true), candidate("test.reverse", false), candidate("test.double_reverse", true), candidate("test.rejected", false)}
	data := []byte(`[{"case_id":"a","input":{"reading":0},"expected":{"result":0}},{"case_id":"b","input":{"reading":1},"expected":{"result":0}}]`)
	pin := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	ctx := t.Context()
	zero := ValidationBehaviorReport{}
	checkDenied := func(ctx context.Context, roster []ValidationBehaviorCandidate, raw []byte, expected string, code al.Code, dispatched int32) {
		t.Helper()
		calls.Store(0)
		report, e := AuditValidationBehavior(ctx, s, contract, roster, raw, expected)
		if !reflect.DeepEqual(report, zero) || !al.Is(e, code) || calls.Load() != dispatched {
			t.Fatal(report, e, calls.Load())
		}
	}
	checkDenied(ctx, candidates, data, strings.Repeat("0", 64), al.Conflict, 0)
	bad := []byte(strings.Replace(string(data), `"reading":1`, `"reading":"private-invalid"`, 1))
	checkDenied(ctx, candidates, bad, pin(bad), al.Invalid, 0)
	duplicated := []byte(strings.Replace(string(data), `"reading":1`, `"reading":0`, 1))
	checkDenied(ctx, candidates, duplicated, pin(duplicated), al.Conflict, 0)
	wrong := append([]ValidationBehaviorCandidate(nil), candidates...)
	wrong[4].ExpectedPlan = strings.Repeat("0", 64)
	checkDenied(ctx, wrong, data, pin(data), al.Conflict, 0)
	wrong[4] = wrong[0]
	checkDenied(ctx, wrong, data, pin(data), al.Conflict, 0)
	wrong[4].Document = []byte(`loom 1; formula sample; input reading:int64; if measured when false then test.read@1.0.0 else test.echo@1.0.0(value=$inputs.reading); output result=$steps.measured;`)
	checkDenied(ctx, wrong, data, pin(data), al.Denied, 0)
	wrong[4] = candidate("test.limit", false)
	checkDenied(ctx, wrong, data, pin(data), al.Limit, 5)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	checkDenied(canceled, candidates, data, pin(data), al.Canceled, 0)
	got, e := AuditValidationBehavior(ctx, s, contract, candidates, data, pin(data))
	if e != nil || calls.Load() != 10 || !reflect.DeepEqual(got.Classes, []ValidationBehaviorClass{{[]int{0, 1}}, {[]int{2}}, {[]int{3}}}) ||
		!reflect.DeepEqual(got.Witnesses, []ValidationBehaviorWitness{{0, 1, 0}, {0, 2, 0}, {1, 2, 0}}) {
		t.Fatal(got, e, calls.Load())
	}
	for i, row := range got.Candidates {
		if i == 4 {
			if row.Status != "incomplete" || row.Class != nil || row.Failed != 2 || row.FirstFailedCase == nil || *row.FirstFailedCase != 0 {
				t.Fatal(row)
			}
		} else if row.Status != "draft" || row.Correct != 1 || row.Wrong != 1 || row.Failed != 0 || row.FirstFailedCase != nil || row.Class == nil {
			t.Fatal(row)
		}
	}
}
