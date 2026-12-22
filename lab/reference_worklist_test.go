package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func referenceWorklistFixture(t *testing.T) (al.Snapshot, DraftContract, *atomic.Int32) {
	t.Helper()
	var r al.Registry
	calls := new(atomic.Int32)
	if e := r.Register(al.Func{
		Descriptor: al.Spec{Name: "test.ordered", Version: "1.0.0", Inputs: al.Ports{"left": al.Int, "right": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply:      func(context.Context, al.Inputs) (any, error) { calls.Add(1); return int64(0), nil },
	}); e != nil {
		t.Fatal(e)
	}
	return r.Snapshot(), DraftContract{Description: "synthetic fixture", Inputs: al.Ports{"a": al.Int, "b": al.Int}, Outputs: al.Ports{"value": al.Int}, Allow: []string{"test.ordered@1.0.0"}}, calls
}

func referenceWorklistObservation(i int, family, outcome string, swap bool) ReferenceObservation {
	id := fmt.Sprintf("internal-step-%d", i)
	a, b := "inputs.a", "inputs.b"
	if swap {
		a, b = b, a
	}
	return ReferenceObservation{Outcome: outcome, Trace: ReferenceTrace{ID: fmt.Sprintf("secret-case-%d", i), Family: family,
		Steps:   []ReferenceStep{{ID: id, Use: "test.ordered@1.0.0", Bindings: map[string]string{"left": a, "right": b}}},
		Outputs: map[string]string{"value": "steps." + id}}}
}

func TestReferenceWorklistDistinctShapesAndNoExecution(t *testing.T) {
	s, c, calls := referenceWorklistFixture(t)
	opts := ReferenceWorklistOptions{MinCases: 3, MinFamilies: 3, MaxResults: 8}
	obs := []ReferenceObservation{
		referenceWorklistObservation(0, "private-x", "succeeded", false),
		referenceWorklistObservation(1, "private-y", "succeeded", false),
		referenceWorklistObservation(2, "private-z", "succeeded", false),
		referenceWorklistObservation(3, "private-z", "succeeded", false),
		referenceWorklistObservation(4, "private-other", "failed", false),
		referenceWorklistObservation(5, "private-x", "succeeded", true),
		referenceWorklistObservation(6, "private-y", "succeeded", true),
		referenceWorklistObservation(7, "private-z", "succeeded", true),
		referenceWorklistObservation(8, "private-other", "succeeded", true),
	}
	ctx := context.Background()
	got, e := BuildReferenceWorklist(ctx, s, c, obs, opts)
	if e != nil || len(got) != 2 || got[0].FamilyCount != 4 || got[1].FamilyCount != 3 || got[0].CaseCount != 4 || got[1].CaseCount != 4 ||
		got[0].Status != "review_only" || got[1].Status != "review_only" || got[0].PlanHash == got[1].PlanHash || calls.Load() != 0 {
		t.Fatal(got, e, calls.Load())
	}
	wire, e := json.Marshal(got)
	if e != nil || !bytes.Contains(wire, []byte("step1")) {
		t.Fatal(string(wire), e)
	}
	for _, secret := range []string{"secret-case-", "private-", "internal-step-", "synthetic fixture"} {
		if bytes.Contains(wire, []byte(secret)) {
			t.Fatal("source metadata leaked", secret)
		}
	}
	slices.Reverse(obs)
	again, e := BuildReferenceWorklist(ctx, s, c, obs, opts)
	if e != nil || !reflect.DeepEqual(got, again) || calls.Load() != 0 {
		t.Fatal(again, e, calls.Load())
	}
	opts.MaxResults = 1
	limited, e := BuildReferenceWorklist(ctx, s, c, obs, opts)
	if e != nil || !reflect.DeepEqual(limited, got[:1]) {
		t.Fatal(limited, e)
	}
	opts.MinFamilies = 5
	if empty, e := BuildReferenceWorklist(ctx, s, c, obs, opts); e != nil || empty == nil || len(empty) != 0 {
		t.Fatal(empty, e)
	}
}

func TestReferenceWorklistRejectsMalformedFailuresAndBounds(t *testing.T) {
	s, c, calls := referenceWorklistFixture(t)
	ctx := context.Background()
	opts := ReferenceWorklistOptions{MinCases: 3, MinFamilies: 3, MaxResults: 4}
	a := referenceWorklistObservation(0, "private-x", "succeeded", false)
	duplicate := a
	duplicate.Outcome = "failed"
	unknown := referenceWorklistObservation(1, "private-y", "failed", false)
	unknown.Trace.Steps[0].Use = "not.allowed@1.0.0"
	literal := referenceWorklistObservation(1, "private-y", "failed", false)
	literal.Trace.Steps[0].Bindings["left"] = "7"
	malformed := referenceWorklistObservation(1, "private-y", "partial", false)
	for _, tc := range []struct {
		set  []ReferenceObservation
		code al.Code
	}{
		{[]ReferenceObservation{a, duplicate}, al.Invalid},
		{[]ReferenceObservation{a, unknown}, al.Denied},
		{[]ReferenceObservation{a, literal}, al.Invalid},
		{[]ReferenceObservation{a, malformed}, al.Invalid},
		{make([]ReferenceObservation, MaxReferenceWorklistObservations+1), al.Limit},
	} {
		got, e := BuildReferenceWorklist(ctx, s, c, tc.set, opts)
		if got != nil || !al.Is(e, tc.code) || calls.Load() != 0 {
			t.Fatalf("got %v (%v), want %v; %d calls", got, e, tc.code, calls.Load())
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if out, e := BuildReferenceWorklist(ctx, s, c, []ReferenceObservation{a}, opts); out != nil || !al.Is(e, al.Canceled) || strings.Contains(e.Error(), "secret") {
		t.Fatal(out, e)
	}
}
