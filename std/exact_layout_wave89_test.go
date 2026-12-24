package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestLayoutWave89Fixture(t *testing.T) {
	load := func(name string) al.Inputs {
		b, e := os.ReadFile("../examples/layout-wave89/" + name)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	in, want := load("input.json"), load("expected.json")
	fns := []struct {
		k      string
		fields []string
		f      func(context.Context, al.Inputs) (any, error)
	}{
		{"lines", []string{"tokens", "tolerance"}, l89Lines},
		{"xy", []string{"boxes", "minimum_gap"}, l89XY},
		{"grid", []string{"x_edges", "y_edges", "horizontal", "vertical"}, l89Grid},
		{"margins", []string{"page_heights", "tokens", "band_numerator", "band_denominator", "minimum_pages"}, l89Margins},
		{"precedence", []string{"boxes"}, l89Precedence},
		{"captions", []string{"figures", "captions", "direction", "maximum_gap", "minimum_numerator", "minimum_denominator"}, l89Captions},
		{"breaks", []string{"widths", "line_width", "gap"}, l89Breaks},
		{"align", []string{"left", "right", "minimum_numerator", "minimum_denominator"}, l89Align},
		{"selection", []string{"runs", "start", "end"}, l89Selection},
		{"empty", []string{"page", "obstacles"}, l89Empty},
	}
	result := map[string]any{}
	eq := func(k string, v any) {
		a, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		b, e := json.Marshal(want[k])
		if e != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s got=%s want=%s err=%v", k, a, b, e)
		}
	}
	for _, f := range fns {
		x := al.Inputs{}
		for _, p := range f.fields {
			x[p] = in[f.k+"_"+p]
		}
		v, e := f.f(t.Context(), x)
		if e != nil {
			t.Fatal(f.k, e)
		}
		eq(f.k, v)
		result[f.k] = v
	}
	cells := []any{}
	for _, r := range result["grid"].(al.Inputs)["cells"].([]any) {
		cells = append(cells, r.(al.Inputs)["box"])
	}
	v, e := l89Assign(t.Context(), al.Inputs{"boxes": in["assign_boxes"], "cells": cells, "minimum_numerator": in["assign_minimum_numerator"], "minimum_denominator": in["assign_minimum_denominator"]})
	if e != nil {
		t.Fatal(e)
	}
	eq("assign", v)
}
func TestLayoutWave89Bounds(t *testing.T) {
	box := func(x0, y0, x1, y1 int64) al.Inputs { return al.Inputs{"x0": x0, "y0": y0, "x1": x1, "y1": y1} }
	ints := func(a ...int64) []any { return r80IntWire(a) }
	cases := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{l89Lines, al.Inputs{"tokens": []any{al.Inputs{"x0": int64(0), "y0": int64(0), "x1": int64(1), "y1": int64(1), "baseline": int64(2)}}, "tolerance": int64(1)}},
		{l89XY, al.Inputs{"boxes": []any{}, "minimum_gap": int64(0)}},
		{l89Grid, al.Inputs{"x_edges": ints(0, 1), "y_edges": ints(0, 1), "horizontal": []any{}, "vertical": []any{}}},
		{l89Assign, al.Inputs{"boxes": []any{}, "cells": []any{}, "minimum_numerator": int64(2), "minimum_denominator": int64(1)}},
		{l89Margins, al.Inputs{"page_heights": ints(10), "tokens": []any{}, "band_numerator": int64(2), "band_denominator": int64(3), "minimum_pages": int64(1)}},
		{l89Precedence, al.Inputs{"boxes": []any{box(0, 0, 0, 1)}}},
		{l89Captions, al.Inputs{"figures": []any{}, "captions": []any{}, "direction": "left", "maximum_gap": int64(1), "minimum_numerator": int64(0), "minimum_denominator": int64(1)}},
		{l89Breaks, al.Inputs{"widths": ints(4), "line_width": int64(3), "gap": int64(1)}},
		{l89Align, al.Inputs{"left": []any{}, "right": []any{}, "minimum_numerator": int64(1), "minimum_denominator": int64(0)}},
		{l89Selection, al.Inputs{"runs": []any{}, "start": int64(1), "end": int64(1)}},
		{l89Empty, al.Inputs{"page": box(0, 0, 1, 1), "obstacles": []any{box(0, 0, 2, 2)}}},
	}
	for i, c := range cases {
		v, e := c.f(t.Context(), c.in)
		if e == nil || v != nil {
			t.Fatalf("case%d did not wholly refuse: %v %v", i, v, e)
		}
	}
	v, e := l89Empty(t.Context(), al.Inputs{"page": box(-1000000000, -1000000000, 1000000000, 1000000000), "obstacles": []any{}})
	if e != nil || v.(al.Inputs)["area"] != int64(4000000000000000000) {
		t.Fatal(v, e)
	}
	// One internal border segment leaves all four 2x2 cells connected by a bypass.
	// A rectangular component with a surviving internal wall is invalid, not a merged cell.
	h := func(r, s, e int64) al.Inputs { return al.Inputs{"row": r, "start_col": s, "end_col": e} }
	vert := func(c, s, e int64) al.Inputs { return al.Inputs{"col": c, "start_row": s, "end_row": e} }
	v, e = l89Grid(t.Context(), al.Inputs{"x_edges": ints(0, 1, 2), "y_edges": ints(0, 1, 2), "horizontal": []any{h(0, 0, 2), h(2, 0, 2), h(1, 0, 1)}, "vertical": []any{vert(0, 0, 2), vert(2, 0, 2)}})
	if e == nil || v != nil {
		t.Fatal("internal wall admitted", v, e)
	}
}
