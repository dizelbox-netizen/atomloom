package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func r54TestB(rows ...string) []any {
	o := []any{}
	for _, s := range rows {
		r := []any{}
		for _, c := range s {
			r = append(r, c == '1')
		}
		o = append(o, r)
	}
	return o
}
func r54TestI(rows ...[]int64) []any {
	o := []any{}
	for _, row := range rows {
		r := []any{}
		for _, v := range row {
			r = append(r, v)
		}
		o = append(o, r)
	}
	return o
}
func r54TestOffset(y, x int64) al.Inputs { return al.Inputs{"dy": y, "dx": x} }
func r54TestPoint(y, x int64) al.Inputs  { return al.Inputs{"row": y, "col": x} }
func r54TestRect(t, l, b, r int64) al.Inputs {
	return al.Inputs{"top": t, "left": l, "bottom": b, "right": r}
}
func TestRasterMaskWave54Exact(t *testing.T) {
	i := func(v int) int64 { return int64(v) }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	mask := r54TestB("10", "01")
	ring := r54TestB("111", "101", "111")
	for _, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{r54Morph, al.Inputs{"grid": mask, "offsets": []any{r54TestOffset(0, 0), r54TestOffset(0, 1)}, "operation": "dilate"}, r54TestB("11", "01")},
		{r54Morph, al.Inputs{"grid": r54TestB("111"), "offsets": []any{r54TestOffset(0, 0), r54TestOffset(0, 1)}, "operation": "erode"}, r54TestB("110")},
		{r54Fill, al.Inputs{"grid": ring, "background_connectivity": i(4), "max_area": i(1)}, al.Inputs{"grid": r54TestB("111", "111", "111"), "holes": []any{al.Inputs{"row": i(1), "col": i(1), "area": i(1), "filled": true}}, "filled_cells": i(1)}},
		{r54Fill, al.Inputs{"grid": r54TestB("011", "101", "111"), "background_connectivity": i(8), "max_area": i(1)}, al.Inputs{"grid": r54TestB("011", "101", "111"), "holes": []any{}, "filled_cells": i(0)}},
		{r54Distance, al.Inputs{"grid": mask}, al.Inputs{"distance_squared": r54TestI([]int64{0, 1}, []int64{1, 0}), "nearest": []any{[]any{r54TestPoint(0, 0), r54TestPoint(0, 0)}, []any{r54TestPoint(0, 0), r54TestPoint(1, 1)}}}},
		{r54Distance, al.Inputs{"grid": r54TestB("0")}, al.Inputs{"distance_squared": []any{[]any{nil}}, "nearest": []any{[]any{nil}}}},
		{r54Otsu, al.Inputs{"grid": r54TestI([]int64{0, 1, 2})}, al.Inputs{"threshold": i(0), "maximizers": []any{i(0), i(1)}, "between_class_score": rat("9", "2"), "mask": r54TestB("011")}},
		{r54Otsu, al.Inputs{"grid": r54TestI([]int64{math.MinInt64, math.MaxInt64})}, al.Inputs{"threshold": int64(math.MinInt64), "maximizers": []any{int64(math.MinInt64)}, "between_class_score": rat("340282366920938463426481119284349108225", "1"), "mask": r54TestB("01")}},
		{r54Summed, al.Inputs{"grid": r54TestI([]int64{math.MinInt64, math.MaxInt64}), "rectangles": []any{r54TestRect(0, 0, 1, 2)}}, []any{al.Inputs{"ordinal": i(0), "cells": i(2), "sum": "-1", "sum_squares": "170141183460469231713240559642174554113"}}},
		{r54Adjacency, al.Inputs{"grid": r54TestI([]int64{1, 2}, []int64{2, 2})}, al.Inputs{"labels": []any{al.Inputs{"label": i(1), "cells": i(1), "outer_edges": i(2)}, al.Inputs{"label": i(2), "cells": i(3), "outer_edges": i(6)}}, "adjacencies": []any{al.Inputs{"left": i(1), "right": i(2), "shared_edges": i(2)}}}},
		{r54Loops, al.Inputs{"grid": mask}, []any{al.Inputs{"vertices": []any{r54TestPoint(0, 0), r54TestPoint(0, 1), r54TestPoint(1, 1), r54TestPoint(1, 0)}, "perimeter": i(4), "signed_area_twice": i(2)}, al.Inputs{"vertices": []any{r54TestPoint(1, 1), r54TestPoint(1, 2), r54TestPoint(2, 2), r54TestPoint(2, 1)}, "perimeter": i(4), "signed_area_twice": i(2)}}},
		{r54Convolve, al.Inputs{"grid": r54TestI([]int64{1, 2, 3}), "kernel": r54TestI([]int64{4, 5}), "anchor_row": i(0), "anchor_col": i(0)}, []any{[]any{"4", "13", "22"}}},
		{r54Convolve, al.Inputs{"grid": r54TestI([]int64{math.MinInt64}), "kernel": r54TestI([]int64{math.MinInt64}), "anchor_row": i(0), "anchor_col": i(0)}, []any{[]any{"85070591730234615865843651857942052864"}}},
		{r54Thin, al.Inputs{"grid": r54TestB("010", "010", "010")}, al.Inputs{"grid": r54TestB("010", "010", "010"), "deleted_cells": i(0), "rounds": i(1), "converged": true}},
		{r54Align, al.Inputs{"reference": r54TestB("10"), "moving": r54TestB("01"), "shifts": []any{r54TestOffset(0, 0), r54TestOffset(0, -1)}}, al.Inputs{"ordinal": i(1), "dy": i(0), "dx": i(-1), "intersection": i(1), "union": i(1), "iou": rat("1", "1"), "tied_ordinals": []any{i(1)}}},
		{r54Align, al.Inputs{"reference": r54TestB("0"), "moving": r54TestB("0"), "shifts": []any{r54TestOffset(0, 0), r54TestOffset(1, -1)}}, al.Inputs{"ordinal": i(0), "dy": i(0), "dx": i(0), "intersection": i(0), "union": i(0), "iou": nil, "tied_ordinals": []any{i(0), i(1)}}},
	} {
		got, e := tt.fn(t.Context(), tt.in)
		if e != nil || !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("input %#v got %#v want %#v error=%v", tt.in, got, tt.want, e)
		}
	}
}

// Exhaustive tiny contour conservation: each oriented boundary edge occurs
// once, loops are closed unit steps, and net signed area equals true cells.
func TestRasterMaskWave54ContourExhaustive(t *testing.T) {
	for m := 0; m < 512; m++ {
		g := r54Grid[bool]{3, 3, make([]bool, 9)}
		want := map[[4]int64]bool{}
		cells := int64(0)
		for i := 0; i < 9; i++ {
			g.v[i] = m&(1<<i) != 0
			if g.v[i] {
				cells++
			}
		}
		for y := 0; y < 3; y++ {
			for x := 0; x < 3; x++ {
				if !g.get(y, x) {
					continue
				}
				Y, X := int64(y), int64(x)
				if !g.get(y-1, x) {
					want[[4]int64{Y, X, Y, X + 1}] = true
				}
				if !g.get(y, x+1) {
					want[[4]int64{Y, X + 1, Y + 1, X + 1}] = true
				}
				if !g.get(y+1, x) {
					want[[4]int64{Y + 1, X + 1, Y + 1, X}] = true
				}
				if !g.get(y, x-1) {
					want[[4]int64{Y + 1, X, Y, X}] = true
				}
			}
		}
		got, e := r54Loops(t.Context(), al.Inputs{"grid": g.array()})
		if e != nil {
			t.Fatal(m, e)
		}
		area := int64(0)
		for _, v := range got.([]any) {
			l := v.(al.Inputs)
			pts := l["vertices"].([]any)
			if len(pts) < 4 || l["perimeter"] != int64(len(pts)) {
				t.Fatal(m, l)
			}
			var loopArea int64
			for i, a := range pts {
				p, q := a.(al.Inputs), pts[(i+1)%len(pts)].(al.Inputs)
				edge := [4]int64{p["row"].(int64), p["col"].(int64), q["row"].(int64), q["col"].(int64)}
				if !want[edge] {
					t.Fatal(m, edge)
				}
				delete(want, edge)
				loopArea += edge[1]*edge[2] - edge[3]*edge[0]
			}
			if loopArea != l["signed_area_twice"] {
				t.Fatal(m, loopArea, l)
			}
			area += loopArea
		}
		if len(want) != 0 || area != 2*cells {
			t.Fatal(m, want, area, cells)
		}
	}
}

// A maximal 64x64 alternating mask has 2048 disconnected unit-cell
// boundary loops and 8192 unit edges. Prove exact vertices and output size
// independent of the tracing algorithm; the CLI checker exercises the same
// whole maximum-size fixture.
func TestRasterMaskWave54CheckerboardMaximum(t *testing.T) {
	grid := r54Grid[bool]{64, 64, make([]bool, 4096)}
	want := []any{}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			if (y+x)%2 == 0 {
				grid.v[y*64+x] = true
				Y, X := int64(y), int64(x)
				want = append(want, al.Inputs{"vertices": []any{r54TestPoint(Y, X), r54TestPoint(Y, X+1), r54TestPoint(Y+1, X+1), r54TestPoint(Y+1, X)}, "perimeter": int64(4), "signed_area_twice": int64(2)})
			}
		}
	}
	got, err := r54Loops(t.Context(), al.Inputs{"grid": grid.array()})
	if err != nil || !reflect.DeepEqual(got, want) || len(want) != 2048 {
		t.Fatalf("checkerboard loops=%d err=%v", len(want), err)
	}
	data, err := json.Marshal(got)
	if err != nil || len(data) > 1<<20 {
		t.Fatalf("checkerboard bytes=%d err=%v", len(data), err)
	}
}

func TestRasterMaskWave54Refusals(t *testing.T) {
	g := r54TestB("1")
	ig := r54TestI([]int64{1})
	cases := []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{r54Morph, al.Inputs{"grid": g, "offsets": []any{r54TestOffset(0, 1)}, "operation": "dilate"}, al.Invalid},
		{r54Morph, al.Inputs{"grid": g, "offsets": []any{r54TestOffset(0, 0), r54TestOffset(0, 0)}, "operation": "open"}, al.Invalid},
		{r54Fill, al.Inputs{"grid": g, "background_connectivity": int64(6), "max_area": int64(1)}, al.Invalid},
		{r54Fill, al.Inputs{"grid": g, "background_connectivity": int64(4), "max_area": int64(4097)}, al.Limit},
		{r54Distance, al.Inputs{"grid": []any{[]any{int64(1)}}}, al.Invalid},
		{r54Otsu, al.Inputs{"grid": g}, al.Invalid},
		{r54Summed, al.Inputs{"grid": ig, "rectangles": []any{r54TestRect(0, 0, 2, 1)}}, al.Invalid},
		{r54Adjacency, al.Inputs{"grid": []any{[]any{int64(1)}, []any{int64(1), int64(2)}}}, al.Invalid},
		{r54Loops, al.Inputs{"grid": make([]any, 65)}, al.Limit},
		{r54Convolve, al.Inputs{"grid": ig, "kernel": ig, "anchor_row": int64(1), "anchor_col": int64(0)}, al.Invalid},
		{r54Thin, al.Inputs{"grid": []any{[]any{}}}, al.Invalid},
		{r54Align, al.Inputs{"reference": g, "moving": g, "shifts": []any{r54TestOffset(65, 0)}}, al.Invalid},
	}
	for _, tt := range cases {
		got, e := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(e, tt.code) {
			t.Fatal(got, e, tt.code)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := r54Bool(ctx, g); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
}
