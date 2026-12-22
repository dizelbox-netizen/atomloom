package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestClassificationConfusionExact(t *testing.T) {
	const op = "metrics.classification_confusion@1.0.0"
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(op)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.Object ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"classes": al.Array, "rows": al.Records}) {
		t.Fatal("unexpected confusion descriptor")
	}
	pair := func(a, p string) any { return al.Inputs{"actual": a, "predicted": p} }
	call := func(ctx context.Context, classes, rows []any) (any, error) {
		return c.Invoke(ctx, op, al.Inputs{"classes": classes, "rows": rows}, al.Limits{})
	}
	rate := func(n, d int64) any { return al.Inputs{"numerator": n, "denominator": d} }
	class := func(label string, support, pred, tp, fp, fn int64, prec, rec any) any {
		return al.Inputs{"class": label, "support": support, "predicted": pred, "true_positive": tp,
			"false_positive": fp, "false_negative": fn, "precision": prec, "recall": rec}
	}
	classes := []any{"C", "A", "B", "D"}
	pairs := []any{pair("A", "A"), pair("A", "A"), pair("A", "C"), pair("B", "A")}
	got, err := call(t.Context(), classes, pairs)
	if err != nil {
		t.Fatal(err)
	}
	wantClasses := []any{class("C", 0, 1, 0, 1, 0, rate(0, 1), nil), class("A", 3, 3, 2, 1, 1, rate(2, 3), rate(2, 3)),
		class("B", 1, 0, 0, 0, 1, nil, rate(0, 1)), class("D", 0, 0, 0, 0, 0, nil, nil)}
	counts := []int64{0, 0, 0, 0, 1, 2, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	cells := make([]any, 0, len(counts))
	for i, n := range counts {
		cells = append(cells, al.Inputs{"actual": classes[i/len(classes)], "predicted": classes[i%len(classes)], "count": n})
	}
	want := al.Inputs{"total": int64(4), "correct": int64(2), "cells": cells, "per_class": wantClasses}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v; want %#v", got, want)
	}
	rev := []any{pairs[3], pairs[2], pairs[1], pairs[0]}
	if permuted, err := call(t.Context(), classes, rev); err != nil || !reflect.DeepEqual(got, permuted) {
		t.Fatalf("order-dependent: %v", err)
	}
	empty, err := call(t.Context(), []any{"A"}, []any{})
	if want := (al.Inputs{"total": int64(0), "correct": int64(0),
		"cells":     []any{al.Inputs{"actual": "A", "predicted": "A", "count": int64(0)}},
		"per_class": []any{class("A", 0, 0, 0, 0, 0, nil, nil)}}); err != nil || !reflect.DeepEqual(empty, want) {
		t.Fatalf("empty: %#v %v", empty, err)
	}
	check := func(ctx context.Context, labels, rows []any, code al.Code) {
		t.Helper()
		value, err := call(ctx, labels, rows)
		if value != nil || !al.Is(err, code) || strings.Contains(err.Error(), "private-marker") {
			t.Fatalf("expected atomic %s, got %#v %v", code, value, err)
		}
	}
	for _, labels := range [][]any{
		{}, {"A", "A"}, {" "}, {"A\nB"}, {int64(1)}, {strings.Repeat("é", 33)},
	} {
		check(t.Context(), labels, pairs, al.Invalid)
	}
	for _, bad := range []any{
		pair("private-marker", "A"), pair("A", "private-marker"), pair("a", "A"),
		al.Inputs{"actual": "A"}, al.Inputs{"actual": "A", "predicted": nil},
		al.Inputs{"actual": "A", "predicted": "A", "extra": "private-marker"},
	} {
		check(t.Context(), classes, []any{pairs[0], bad}, al.Invalid)
	}
	got, err = call(t.Context(), []any{"a", " a", "É", "E\u0301"}, []any{pair("a", " a"), pair("É", "E\u0301")})
	if err != nil || got.(al.Inputs)["correct"] != int64(0) {
		t.Fatalf("unexpected normalization: %v", err)
	}
	exact := make([]any, confusionMaxRows)
	for i := range exact {
		exact[i] = pair("A", "A")
	}
	got, err = call(t.Context(), []any{"A"}, exact)
	if err != nil || got.(al.Inputs)["correct"] != int64(confusionMaxRows) {
		t.Fatalf("row limit: %v", err)
	}
	check(t.Context(), []any{"A"}, append(exact, pair("A", "A")), al.Limit)
	many := make([]any, confusionMaxClasses)
	for i := range many {
		many[i] = string(rune('a' + i))
	}
	got, err = call(t.Context(), many, []any{})
	if err != nil || len(got.(al.Inputs)["cells"].([]any)) != 256 {
		t.Fatalf("class limit: %v", err)
	}
	check(t.Context(), append(many, "q"), []any{}, al.Limit)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check(ctx, classes, pairs, al.Canceled)
}
