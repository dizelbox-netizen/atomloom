package std

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const pairedClassificationKey = "metrics.paired_classification_transitions@1.0.0"

func pairedClassificationRow(id, actual, baseline, candidate string) al.Inputs {
	return al.Inputs{"id": id, "actual": actual, "baseline": baseline, "candidate": candidate}
}

func pairedClassificationWant(total, both, base, cand, wrong, changed int64) al.Inputs {
	return al.Inputs{"total": total, "both_correct": both, "baseline_only_correct": base,
		"candidate_only_correct": cand, "both_wrong": wrong, "both_wrong_changed": changed}
}

func TestPairedClassificationExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(pairedClassificationKey)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.Object ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"classes": al.Array, "rows": al.Records, "witness_limit": al.Int}) {
		t.Fatal("unexpected descriptor")
	}
	labels := []any{"C", "B", "A", "D"}
	rows := []any{
		pairedClassificationRow("private-id-0", "A", "A", "A"),
		pairedClassificationRow("private-id-1", "A", "A", "B"),
		pairedClassificationRow("private-id-2", "B", "C", "B"),
		pairedClassificationRow("private-id-3", "B", "C", "C"),
		pairedClassificationRow("private-id-4", "B", "C", "A"),
	}
	call := func(rows []any, limit int64) al.Inputs {
		t.Helper()
		got, err := c.Invoke(t.Context(), pairedClassificationKey,
			al.Inputs{"classes": labels, "rows": rows, "witness_limit": limit}, al.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		return got.(al.Inputs)
	}
	class := func(name string, counts al.Inputs) al.Inputs {
		counts["class"] = name
		return counts
	}
	want := al.Inputs{"counts": pairedClassificationWant(5, 1, 1, 1, 2, 1),
		"per_class": []any{
			class("C", pairedClassificationWant(0, 0, 0, 0, 0, 0)),
			class("B", pairedClassificationWant(3, 0, 0, 1, 2, 1)),
			class("A", pairedClassificationWant(2, 1, 1, 0, 0, 0)),
			class("D", pairedClassificationWant(0, 0, 0, 0, 0, 0)),
		},
		"witness_ordinals": []any{int64(1), int64(2)},
	}
	if got := call(rows, 2); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v; want %#v", got, want)
	}
	if got := call(rows, 64)["witness_ordinals"]; !reflect.DeepEqual(got, []any{int64(1), int64(2), int64(4)}) {
		t.Fatalf("all witnesses: %#v", got)
	}
	if got := call(rows, 0)["witness_ordinals"]; !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("disabled witnesses: %#v", got)
	}
	both, separated := []any{
		pairedClassificationRow("x", "A", "A", "A"),
		pairedClassificationRow("y", "A", "B", "B"),
	}, []any{
		pairedClassificationRow("x", "A", "A", "B"),
		pairedClassificationRow("y", "A", "B", "A"),
	}
	if got := call(both, 0)["counts"]; !reflect.DeepEqual(got, pairedClassificationWant(2, 1, 0, 0, 1, 0)) {
		t.Fatalf("coupled marginals: %#v", got)
	}
	if got := call(separated, 0)["counts"]; !reflect.DeepEqual(got, pairedClassificationWant(2, 0, 1, 1, 0, 0)) {
		t.Fatalf("decoupled marginals: %#v", got)
	}
	swapped := make([]any, len(rows))
	for i, item := range rows {
		r := item.(al.Inputs)
		swapped[i] = pairedClassificationRow(r["id"].(string), r["actual"].(string),
			r["candidate"].(string), r["baseline"].(string))
	}
	byClass := call(swapped, 64)["per_class"].([]any)
	if !reflect.DeepEqual(byClass[1], class("B", pairedClassificationWant(3, 0, 1, 0, 2, 1))) ||
		!reflect.DeepEqual(byClass[2], class("A", pairedClassificationWant(2, 1, 0, 1, 0, 0))) {
		t.Fatalf("swap did not swap only-correct totals: %#v", byClass)
	}
	if empty := call([]any{}, 64); !reflect.DeepEqual(empty["counts"], pairedClassificationWant(0, 0, 0, 0, 0, 0)) ||
		len(empty["per_class"].([]any)) != len(labels) || !reflect.DeepEqual(empty["witness_ordinals"], []any{}) {
		t.Fatalf("empty: %#v", empty)
	}
}

func TestPairedClassificationBoundsAndReject(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	labels := []any{"a", " a", "é", "e\u0301"}
	good := pairedClassificationRow("x", "a", " a", "é")
	call := func(ctx context.Context, labels, rows []any, limit int64) (any, error) {
		t.Helper()
		return c.Invoke(ctx, pairedClassificationKey, al.Inputs{"classes": labels,
			"rows": rows, "witness_limit": limit}, al.Limits{})
	}
	check := func(ctx context.Context, labels, rows []any, limit int64, code al.Code) {
		t.Helper()
		got, err := call(ctx, labels, rows, limit)
		if got != nil || err == nil || !al.Is(err, code) || strings.Contains(err.Error(), "private-id") {
			t.Fatalf("want opaque atomic %s; got %#v %v", code, got, err)
		}
	}
	ctx := t.Context()
	for _, badLabels := range [][]any{{}, {"a"}, {"a", "a"}, {" ", "a"}, {"a\nb", "a"},
		{int64(1), "a"}, {"a", strings.Repeat("é", 33)}} {
		check(ctx, badLabels, []any{}, 0, al.Invalid)
	}
	for _, badRow := range []any{
		pairedClassificationRow("private-id", "é", "e\u0301", "E"),
		pairedClassificationRow("x", "a", " a", "a"),
		pairedClassificationRow(strings.Repeat("é", 65), "a", " a", "a"),
		al.Inputs{"id": "private-id", "actual": "a", "baseline": "a", "candidate": nil},
		al.Inputs{"id": "private-id", "actual": "a", "baseline": "a", "extra": "a"},
		al.Inputs{"id": "private-id", "actual": "a", "baseline": "a", "candidate": "a", "extra": "a"},
	} {
		check(ctx, labels, []any{good, badRow}, 64, al.Invalid)
	}
	check(ctx, labels, []any{}, -1, al.Invalid)
	check(ctx, labels, []any{}, 65, al.Limit)
	largeClasses := make([]any, 17)
	for i := range largeClasses {
		largeClasses[i] = strconv.Itoa(i)
	}
	check(ctx, largeClasses, []any{}, 0, al.Limit)
	largeRows := make([]any, 4097)
	for i := range largeRows {
		largeRows[i] = pairedClassificationRow(strconv.Itoa(i), "a", " a", "é")
	}
	check(ctx, labels, largeRows, 0, al.Limit)
	got, err := call(ctx, labels, largeRows[:4096], 64)
	if err != nil || !reflect.DeepEqual(got.(al.Inputs)["counts"], pairedClassificationWant(4096, 0, 0, 0, 4096, 4096)) {
		t.Fatalf("maximum accepted rows: %#v %v", got, err)
	}
	w := got.(al.Inputs)["witness_ordinals"].([]any)
	if len(w) != 64 || w[0] != int64(0) || w[63] != int64(63) {
		t.Fatalf("bounded ordinal witnesses: %#v", w)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	check(cancelled, labels, []any{good}, 64, al.Canceled)
}
