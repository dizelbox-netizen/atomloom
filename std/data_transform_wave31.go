package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
	"sort"
)

func registerDataTransformWave31(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.build_labeled_sparse_matrix_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Array, "columns": al.Array, "entries": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: buildLabeledSparseMatrix},
		{Descriptor: al.Spec{Name: "records.materialize_labeled_sparse_matrix_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: materializeLabeledSparseMatrix},
		{Descriptor: al.Spec{Name: "records.add_labeled_sparse_matrices_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Object, "right": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: addLabeledSparseMatrices},
		{Descriptor: al.Spec{Name: "records.multiply_labeled_sparse_matrices_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Object, "right": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: multiplyLabeledSparseMatrices},
		{Descriptor: al.Spec{Name: "records.slice_labeled_sparse_matrix_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Object, "rows": al.Array, "columns": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: sliceLabeledSparseMatrix},
		{Descriptor: al.Spec{Name: "records.merge_labeled_sparse_matrix_tiles_int", Version: "1.0.0", Inputs: al.Ports{"tiles": al.Array, "rows": al.Array, "columns": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: mergeLabeledSparseMatrixTiles},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave31Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}

type wave31Coord struct{ r, c int }
type wave31Matrix struct {
	rows, cols []string
	cells      map[wave31Coord]*big.Int
}

func wave31Labels(raw any) ([]string, error) {
	a, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]string, 0, len(a))
	seen := map[string]bool{}
	for _, raw := range a {
		s, e := wave12Text(raw)
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}
func wave31Index(labels []string) map[string]int {
	m := map[string]int{}
	for i, s := range labels {
		m[s] = i
	}
	return m
}
func wave31Values(xs []string) []any {
	a := make([]any, len(xs))
	for i, s := range xs {
		a[i] = s
	}
	return a
}
func wave31Decimal(v any) (*big.Int, error) {
	s, ok := v.(string)
	if !ok || len(s) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	digits := len(s)
	if s[0] == '-' {
		digits--
	}
	if digits > 80 {
		return nil, al.Reject(al.Limit)
	}
	n, ok := new(big.Int).SetString(s, 10)
	if !ok || n.String() != s {
		return nil, al.Reject(al.Invalid)
	}
	return n, nil
}
func wave31Read(ctx context.Context, raw any) (wave31Matrix, error) {
	r, ok := raw.(al.Inputs)
	if !ok || len(r) != 3 {
		return wave31Matrix{}, al.Reject(al.Invalid)
	}
	rows, e := wave31Labels(r["rows"])
	if e != nil {
		return wave31Matrix{}, e
	}
	cols, e := wave31Labels(r["columns"])
	if e != nil {
		return wave31Matrix{}, e
	}
	cells, e := wave12Rows(r["cells"])
	if e != nil {
		return wave31Matrix{}, e
	}
	m := wave31Matrix{rows, cols, map[wave31Coord]*big.Int{}}
	prev := wave31Coord{-1, -1}
	for _, raw := range cells {
		if ctx.Err() != nil {
			return wave31Matrix{}, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return wave31Matrix{}, al.Reject(al.Invalid)
		}
		i, p := r["row"].(int64)
		j, q := r["column"].(int64)
		if !p || !q || i < 0 || i >= int64(len(rows)) || j < 0 || j >= int64(len(cols)) {
			return wave31Matrix{}, al.Reject(al.Invalid)
		}
		k := wave31Coord{int(i), int(j)}
		if k.r < prev.r || k.r == prev.r && k.c <= prev.c {
			return wave31Matrix{}, al.Reject(al.Conflict)
		}
		prev = k
		v, e := wave31Decimal(r["value"])
		if e != nil {
			return wave31Matrix{}, e
		}
		if v.Sign() == 0 {
			return wave31Matrix{}, al.Reject(al.Invalid)
		}
		m.cells[k] = v
	}
	return m, nil
}
func wave31Finish(ctx context.Context, m wave31Matrix) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	keys := make([]wave31Coord, 0, len(m.cells))
	for k, v := range m.cells {
		if v.Sign() != 0 {
			if len(keys) == 4096 {
				return nil, al.Reject(al.Limit)
			}
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.r != b.r {
			return a.r < b.r
		}
		return a.c < b.c
	})
	cells := make([]any, 0, len(keys))
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := m.cells[k].String()
		if _, e := wave31Decimal(s); e != nil {
			return nil, e
		}
		cells = append(cells, al.Inputs{"row": int64(k.r), "column": int64(k.c), "value": s})
	}
	return wave12Finish(ctx, al.Inputs{"rows": wave31Values(m.rows), "columns": wave31Values(m.cols), "cells": cells})
}
func buildLabeledSparseMatrix(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave31Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave31Labels(in["rows"])
	if e != nil {
		return nil, e
	}
	cols, e := wave31Labels(in["columns"])
	if e != nil {
		return nil, e
	}
	entries, e := wave12Rows(in["entries"])
	if e != nil {
		return nil, e
	}
	ri, ci := wave31Index(rows), wave31Index(cols)
	m := wave31Matrix{rows, cols, map[wave31Coord]*big.Int{}}
	for _, raw := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		a, p := r["row"].(string)
		b, q := r["column"].(string)
		n, z := r["value"].(int64)
		i, x := ri[a]
		j, y := ci[b]
		if !p || !q || !z || !x || !y {
			return nil, al.Reject(al.Invalid)
		}
		k := wave31Coord{i, j}
		if _, p := m.cells[k]; p {
			return nil, al.Reject(al.Conflict)
		}
		m.cells[k] = big.NewInt(n)
	}
	return wave31Finish(ctx, m)
}
func materializeLabeledSparseMatrix(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave31Start(ctx, in, 1); e != nil {
		return nil, e
	}
	m, e := wave31Read(ctx, in["matrix"])
	if e != nil {
		return nil, e
	}
	if len(m.rows)*len(m.cols) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	values := make([]any, 0, len(m.rows))
	for i := range m.rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		line := make([]any, len(m.cols))
		for j := range line {
			v := m.cells[wave31Coord{i, j}]
			s := "0"
			if v != nil {
				s = v.String()
			}
			line[j] = s
		}
		values = append(values, line)
	}
	return wave12Finish(ctx, al.Inputs{"rows": wave31Values(m.rows), "columns": wave31Values(m.cols), "values": values})
}
func addLabeledSparseMatrices(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave31Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := wave31Read(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, e := wave31Read(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	if !slices.Equal(a.rows, b.rows) || !slices.Equal(a.cols, b.cols) {
		return nil, al.Reject(al.Conflict)
	}
	for k, v := range b.cells {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if old := a.cells[k]; old != nil {
			old.Add(old, v)
		} else {
			a.cells[k] = v
		}
	}
	return wave31Finish(ctx, a)
}
func multiplyLabeledSparseMatrices(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave31Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := wave31Read(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, e := wave31Read(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	if !slices.Equal(a.cols, b.rows) {
		return nil, al.Reject(al.Conflict)
	}
	type entry struct {
		c int
		v *big.Int
	}
	idx := map[int][]entry{}
	for k, v := range b.cells {
		idx[k.r] = append(idx[k.r], entry{k.c, v})
	}
	out := wave31Matrix{a.rows, b.cols, map[wave31Coord]*big.Int{}}
	work := 0
	for k, v := range a.cells {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, x := range idx[k.c] {
			work++
			if work > 1<<20 {
				return nil, al.Reject(al.Limit)
			}
			c := wave31Coord{k.r, x.c}
			term := new(big.Int).Mul(v, x.v)
			if old := out.cells[c]; old != nil {
				old.Add(old, term)
			} else {
				if len(out.cells) == 32768 {
					return nil, al.Reject(al.Limit)
				}
				out.cells[c] = term
			}
		}
	}
	return wave31Finish(ctx, out)
}
func sliceLabeledSparseMatrix(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave31Start(ctx, in, 3); e != nil {
		return nil, e
	}
	m, e := wave31Read(ctx, in["matrix"])
	if e != nil {
		return nil, e
	}
	rows, e := wave31Labels(in["rows"])
	if e != nil {
		return nil, e
	}
	cols, e := wave31Labels(in["columns"])
	if e != nil {
		return nil, e
	}
	oldR, oldC := wave31Index(m.rows), wave31Index(m.cols)
	ri, ci := map[int]int{}, map[int]int{}
	for i, k := range rows {
		j, p := oldR[k]
		if !p {
			return nil, al.Reject(al.Invalid)
		}
		ri[j] = i
	}
	for i, k := range cols {
		j, p := oldC[k]
		if !p {
			return nil, al.Reject(al.Invalid)
		}
		ci[j] = i
	}
	out := wave31Matrix{rows, cols, map[wave31Coord]*big.Int{}}
	for k, v := range m.cells {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i, p := ri[k.r]
		j, q := ci[k.c]
		if p && q {
			out.cells[wave31Coord{i, j}] = v
		}
	}
	return wave31Finish(ctx, out)
}
func mergeLabeledSparseMatrixTiles(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave31Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave31Labels(in["rows"])
	if e != nil {
		return nil, e
	}
	cols, e := wave31Labels(in["columns"])
	if e != nil {
		return nil, e
	}
	tiles, ok := in["tiles"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(tiles) > 32 {
		return nil, al.Reject(al.Limit)
	}
	ri, ci := wave31Index(rows), wave31Index(cols)
	out := wave31Matrix{rows, cols, map[wave31Coord]*big.Int{}}
	for _, raw := range tiles {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m, e := wave31Read(ctx, raw)
		if e != nil {
			return nil, e
		}
		rmap, cmap := make([]int, len(m.rows)), make([]int, len(m.cols))
		for i, k := range m.rows {
			j, p := ri[k]
			if !p {
				return nil, al.Reject(al.Invalid)
			}
			rmap[i] = j
		}
		for i, k := range m.cols {
			j, p := ci[k]
			if !p {
				return nil, al.Reject(al.Invalid)
			}
			cmap[i] = j
		}
		for k, v := range m.cells {
			c := wave31Coord{rmap[k.r], cmap[k.c]}
			if _, p := out.cells[c]; p {
				return nil, al.Reject(al.Conflict)
			}
			if len(out.cells) == 4096 {
				return nil, al.Reject(al.Limit)
			}
			out.cells[c] = v
		}
	}
	return wave31Finish(ctx, out)
}
