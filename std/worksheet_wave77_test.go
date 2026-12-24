package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func w77A(v ...any) []any {
	if v == nil {
		return []any{}
	}
	return v
}
func w77V(c string, v int64) al.Inputs { return al.Inputs{"cell": c, "value": v} }
func w77F(c, f string) al.Inputs       { return al.Inputs{"cell": c, "formula": f} }
func w77T(c, t string) al.Inputs       { return al.Inputs{"cell": c, "text": t} }
func TestWorksheetWave77(t *testing.T) {
	a := w77A
	cells := a(w77V("A1", 2), w77V("A2", 3), w77F("B1", "=SUM(A1:A2)/2"), w77F("B2", "=B1+A2"))
	for _, r := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		key  string
		want any
	}{
		{w77Copy, al.Inputs{"formula": "=SUM(A1:$B$2) + $A1 + B$1", "source": "C3", "target": "D4"}, "formula", "=SUM(B2:$B$2) + $A2 + C$1"},
		{w77Axis, al.Inputs{"formula": "=SUM($A$1:B4)+C7", "axis": "row", "kind": "delete", "index": int64(2), "count": int64(2)}, "formula", "=SUM($A$1:B2)+C5"},
		{w77Audit, al.Inputs{"cells": cells}, "evaluation_order", a("A1", "A2", "B1", "B2")},
		{w77Evaluate, al.Inputs{"cells": cells}, "values", a(al.Inputs{"cell": "A1", "value": "2"}, al.Inputs{"cell": "B1", "value": "5/2"}, al.Inputs{"cell": "A2", "value": "3"}, al.Inputs{"cell": "B2", "value": "11/2"})},
		{w77Incremental, al.Inputs{"cells": cells, "changed": a("A1")}, "recalculate", a("B1", "B2")},
		{w77Families, al.Inputs{"cells": a(w77F("B1", "=A1+1"), w77F("B2", "= A2 + 1"))}, "families", a(al.Inputs{"pattern": "+(r0c-1,n1)", "cells": a("B1", "B2")})},
		{w77Leaves, al.Inputs{"cells": cells, "targets": a("B2")}, "targets", a(al.Inputs{"cell": "B2", "input_leaves": a("A1", "A2")})},
		{w77Merged, al.Inputs{"merges": a("A1:B2", "B2:C3"), "occupied": a("B2")}, "covered_occupied", a(al.Inputs{"merge": int64(0), "cell": "B2"})},
		{w77Headers, al.Inputs{"rows": int64(2), "columns": int64(2), "cells": a(w77T("A1", "Group"), w77T("A2", "X"), w77T("B2", "Y")), "merges": a("A1:B1")}, "columns", a(al.Inputs{"column": "A", "path": a("Group", "X")}, al.Inputs{"column": "B", "path": a("Group", "Y")})},
		{w77Regions, al.Inputs{"occupied": a("A1", "B1", "B2", "D4")}, "regions", a(al.Inputs{"first": "A1", "top_left": "A1", "bottom_right": "B2", "occupied_count": int64(3), "bounding_noncomponent_count": int64(1)}, al.Inputs{"first": "D4", "top_left": "D4", "bottom_right": "D4", "occupied_count": int64(1), "bounding_noncomponent_count": int64(0)})},
		{w77Pages, al.Inputs{"heights": a(int64(2), int64(3), int64(3), int64(2)), "header_rows": int64(1), "page_height": int64(8), "keep_together": a(al.Inputs{"start": int64(1), "end": int64(3)})}, "pages", a(al.Inputs{"start": int64(1), "end": int64(3), "used_height": int64(8)}, al.Inputs{"start": int64(3), "end": int64(4), "used_height": int64(4)})},
	} {
		got, e := r.fn(t.Context(), r.in)
		if e != nil || !reflect.DeepEqual(got.(al.Inputs)[r.key], r.want) {
			t.Fatal(r.key, got, e, r.want)
		}
	}
	// Exhaustive single-axis deletions within a short finite reference range.
	for lo := 1; lo <= 5; lo++ {
		for hi := lo; hi <= 5; hi++ {
			for start := 1; start <= 5; start++ {
				for count := 1; count <= 6-start; count++ {
					s := "=SUM(A" + w77Name(w77Cell{lo, 1})[1:] + ":A" + w77Name(w77Cell{hi, 1})[1:] + ")"
					got, e := w77Axis(t.Context(), al.Inputs{"formula": s, "axis": "row", "kind": "delete", "index": int64(start), "count": int64(count)})
					survive := []int{}
					for i := lo; i <= hi; i++ {
						if i < start {
							survive = append(survive, i)
						} else if i >= start+count {
							survive = append(survive, i-count)
						}
					}
					if len(survive) == 0 {
						if e == nil {
							t.Fatal("deleted range admitted", s, start, count)
						}
						continue
					}
					want := "=SUM(" + w77Name(w77Cell{survive[0], 1}) + ":" + w77Name(w77Cell{survive[len(survive)-1], 1}) + ")"
					if e != nil || got.(al.Inputs)["formula"] != want {
						t.Fatal(s, start, count, got, e, want)
					}
				}
			}
		}
	}
	got, e := w77Audit(t.Context(), al.Inputs{"cells": a(w77F("A1", "=B1"), w77F("B1", "=A1"), w77F("C1", "=D1"))})
	if e != nil || !reflect.DeepEqual(got.(al.Inputs)["cycles"], a(a("A1", "B1"))) || !reflect.DeepEqual(got.(al.Inputs)["missing"], a(al.Inputs{"cell": "C1", "missing": "D1"})) {
		t.Fatal(got, e)
	}
	got, e = w77Pages(t.Context(), al.Inputs{"heights": a(int64(math.MaxInt64), int64(1)), "header_rows": int64(0), "page_height": int64(math.MaxInt64), "keep_together": a()})
	if e != nil || len(got.(al.Inputs)["pages"].([]any)) != 2 {
		t.Fatal(got, e)
	}
	for _, r := range []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w77Copy, al.Inputs{"formula": "=A1", "source": "B2", "target": "A1"}},
		{w77Evaluate, al.Inputs{"cells": a(w77F("A1", "=1/0"))}},
		{w77Evaluate, al.Inputs{"cells": a(w77F("A1", "=SUM(B1:B2)"), w77V("B1", 1))}},
		{w77Headers, al.Inputs{"rows": int64(2), "columns": int64(2), "cells": a(w77T("B1", "covered")), "merges": a("A1:B1")}},
	} {
		if _, e := r.fn(t.Context(), r.in); e == nil {
			t.Fatal("invalid admitted", r.in)
		}
	}
}
