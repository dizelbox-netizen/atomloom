package lab

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func motifTestSnapshot(t *testing.T) al.Snapshot {
	t.Helper()
	var r al.Registry
	for _, name := range []string{"sample.alpha", "sample.beta", "sample.gamma", "sample.send"} {
		effect := al.Pure
		var caps []string
		if name == "sample.send" {
			effect = al.External
			caps = []string{"test.send"}
		}
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{}, Output: al.String, Effect: effect, Capabilities: caps},
			Apply: func(_ context.Context, _ al.Inputs) (any, error) { t.Fatal("mining ran an atom"); return nil, nil }}); e != nil {
			t.Fatal(e)
		}
	}
	return r.Snapshot()
}

func TestTraceMotifDeterminismAndDistinctSupport(t *testing.T) {
	a, b := "sample.alpha@1.0.0", "sample.beta@1.0.0"
	trace := func(i int, f string, ops ...string) TraceShape {
		return TraceShape{fmt.Sprintf("private-id-%d", i), f, ops}
	}
	data := []TraceShape{
		trace(1, "family-x", a, b, a, b, a),
		trace(2, "family-x", a, b, a),
		trace(3, "family-y", a, b, a),
		trace(4, "family-z", a, b),
	}
	g := MotifGoal{MinLength: 2, MaxLength: 8, MinTraces: 2, MinFamilies: 2, MaxResults: 64}
	s := motifTestSnapshot(t)
	expected := []TraceMotif{
		{Operations: []string{a, b}, Traces: 4, Families: 3},
		{Operations: []string{a, b, a}, Traces: 3, Families: 2},
		{Operations: []string{b, a}, Traces: 3, Families: 2},
	}
	got, e := MineTraceMotifs(context.Background(), s, g, data)
	if e != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("got %+v %v want %+v", got, e, expected)
	}
	permuted := slices.Clone(data)
	slices.Reverse(permuted)
	got, e = MineTraceMotifs(context.Background(), s, g, permuted)
	if e != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("reorder: %+v %v", got, e)
	}
	g.MaxResults = 1
	got, e = MineTraceMotifs(context.Background(), s, g, data)
	if e != nil || !reflect.DeepEqual(got, expected[:1]) {
		t.Fatalf("top-1: %+v %v", got, e)
	}
	g.MaxResults = 64
	got, e = MineTraceMotifs(context.Background(), s, g, data[:2])
	if e != nil || !reflect.DeepEqual(got, []TraceMotif{}) {
		t.Fatalf("same-family support: %+v %v", got, e)
	}
	g.MaxLength = 2
	got, e = MineTraceMotifs(context.Background(), s, g, []TraceShape{trace(1, "X", a, b, a), trace(2, "Y", a, b, a)})
	expected = []TraceMotif{{[]string{a, b}, 2, 2}, {[]string{b, a}, 2, 2}}
	if e != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("lexical tie: %+v %v", got, e)
	}
	got, e = MineTraceMotifs(context.Background(), s, g, []TraceShape{trace(1, "X", a, "sample.gamma@1.0.0", b), trace(2, "Y", a, b)})
	if e != nil || len(got) != 0 {
		t.Fatalf("matched across gap: %+v %v", got, e)
	}
}

func TestTraceMotifBoundsAndPolicy(t *testing.T) {
	s := motifTestSnapshot(t)
	g := MotifGoal{2, 8, 2, 2, 64}
	a := "sample.alpha@1.0.0"
	ctx := context.Background()
	data := make([]TraceShape, motifMaxTraces)
	for i := range data {
		data[i] = TraceShape{fmt.Sprint(i), fmt.Sprintf("family-%d", i), make([]string, motifMaxSteps)}
		for j := range data[i].Operations {
			data[i].Operations[j] = a
		}
	}
	got, e := MineTraceMotifs(ctx, s, g, data)
	if e != nil || len(got) != 7 || got[0].Traces != 128 || got[0].Families != 128 || len(got[0].Operations) != 8 {
		t.Fatalf("at bound: %+v %v", got, e)
	}
	for _, tc := range []struct {
		shapes []TraceShape
		code   al.Code
	}{
		{nil, al.Invalid},
		{append(slices.Clone(data), data[0]), al.Limit},
		{[]TraceShape{data[0], data[0]}, al.Invalid},
		{[]TraceShape{{"id", "", []string{a}}}, al.Invalid},
		{[]TraceShape{{"id", "family", nil}}, al.Invalid},
		{[]TraceShape{{"id", strings.Repeat("a", 257), []string{a}}}, al.Limit},
		{[]TraceShape{{"id", "family", append(slices.Clone(data[0].Operations), a)}}, al.Limit},
		{[]TraceShape{{"id", "family", []string{a, "sample.send@1.0.0", a}}}, al.Denied},
		{[]TraceShape{{"id", "family", []string{a, "sample.alpha@2.0.0", a}}}, al.Version},
		{[]TraceShape{{"id", "family", []string{"sample.alpha"}}}, al.Invalid},
	} {
		if got, e := MineTraceMotifs(ctx, s, g, tc.shapes); got != nil || !al.Is(e, tc.code) {
			t.Fatalf("wanted %s got %+v %v", tc.code, got, e)
		}
	}
	bad := g
	bad.MaxResults = 65
	if _, e := MineTraceMotifs(ctx, s, bad, data[:2]); !al.Is(e, al.Invalid) {
		t.Fatalf("bad goal: %v", e)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, e := MineTraceMotifs(ctx, s, g, data[:2]); !al.Is(e, al.Canceled) {
		t.Fatalf("canceled: %v", e)
	}
}
