package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
	"strings"
	"unicode/utf8"
)

const wave12Limit = 4096
const wave12Wire = 1 << 20

func registerDataTransformWave12(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.reassemble_parallel_arrays", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "row_count": al.Int, "fields": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: reassembleParallelArrays},
		{Descriptor: al.Spec{Name: "records.reassemble_interval_pieces_int", Version: "1.0.0", Inputs: al.Ports{"pieces": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: reassembleIntervalPieces},
		{Descriptor: al.Spec{Name: "records.unfactor_common_fields", Version: "1.0.0", Inputs: al.Ports{"data": al.Object}, Output: al.Records, Effect: al.Pure}, Apply: unfactorCommonFields},
		{Descriptor: al.Spec{Name: "records.merge_sparse_column_tables", Version: "1.0.0", Inputs: al.Ports{"tables": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: mergeSparseColumnTables},
		{Descriptor: al.Spec{Name: "records.pivot_sum_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "columns": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: pivotSum},
		{Descriptor: al.Spec{Name: "records.select_rows_in_windows_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "field": al.String, "windows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: selectRowsInWindows},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave12Text(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave12Cap(v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(b) > wave12Wire {
		return al.Reject(al.Limit)
	}
	return nil
}
func wave12Finish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if e := wave12Cap(v); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func wave12Rows(v any) ([]any, error) {
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave12Limit {
		return nil, al.Reject(al.Limit)
	}
	for _, r := range rows {
		if _, ok := r.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return rows, nil
}
func wave12Names(raw any, cap int, empty bool) ([]string, error) {
	a, ok := raw.([]any)
	if !ok || !empty && len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	out := make([]string, len(a))
	for i, v := range a {
		s, e := wave12Text(v)
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		out[i] = s
	}
	return out, nil
}

type wave12Out struct {
	rows []any
	size int
}

func wave12New() *wave12Out { return &wave12Out{rows: make([]any, 0), size: 2} }
func (o *wave12Out) add(v any) error {
	if len(o.rows) >= wave12Limit {
		return al.Reject(al.Limit)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	o.size += len(b)
	if len(o.rows) > 0 {
		o.size++
	}
	if o.size > wave12Wire {
		return al.Reject(al.Limit)
	}
	o.rows = append(o.rows, v)
	return nil
}
func reassembleParallelArrays(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	if e := wave12Cap(rows); e != nil {
		return nil, e
	}
	n, ok := in["row_count"].(int64)
	if !ok || n < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if n > wave12Limit {
		return nil, al.Reject(al.Limit)
	}
	fields, e := wave12Names(in["fields"], 16, false)
	if e != nil {
		return nil, e
	}
	out := make([]any, int(n))
	for i := range out {
		row := al.Inputs{}
		for _, f := range fields {
			row[f] = []any{}
		}
		out[i] = row
	}
	var prior int64 = -1
	var next int64
	cells := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		i, iok := r["row_ordinal"].(int64)
		j, jok := r["element_ordinal"].(int64)
		v, vok := r["values"].(al.Inputs)
		if !iok || !jok || !vok || i < 0 || i >= n || i < prior || len(v) != len(fields) {
			return nil, al.Reject(al.Invalid)
		}
		if i != prior {
			next = 0
			prior = i
		}
		if j != next {
			return nil, al.Reject(al.Invalid)
		}
		next++
		cells += len(fields)
		if cells > 65536 {
			return nil, al.Reject(al.Limit)
		}
		row := out[i].(al.Inputs)
		for _, f := range fields {
			x, ok := v[f]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			row[f] = append(row[f].([]any), x)
		}
	}
	return wave12Finish(ctx, out)
}
func reassembleIntervalPieces(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave12Rows(in["pieces"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	var ordinal int64 = -1
	var next int64
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		i, iok := r["interval_ordinal"].(int64)
		p, pok := r["piece"].(int64)
		a, aok := r["start"].(int64)
		b, bok := r["end"].(int64)
		if !iok || !pok || !aok || !bok || a >= b {
			return nil, al.Reject(al.Invalid)
		}
		if i == ordinal+1 {
			if p != 0 {
				return nil, al.Reject(al.Invalid)
			}
			ordinal = i
			next = 1
			out = append(out, al.Inputs{"start": a, "end": b})
			continue
		}
		if i != ordinal || ordinal < 0 || p != next {
			return nil, al.Reject(al.Invalid)
		}
		last := out[len(out)-1].(al.Inputs)
		if last["end"] != a {
			return nil, al.Reject(al.Invalid)
		}
		last["end"] = b
		next++
	}
	return wave12Finish(ctx, out)
}
func unfactorCommonFields(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	d, ok := in["data"].(al.Inputs)
	if !ok || len(d) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	shared, sok := d["shared"].(al.Inputs)
	if !sok {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave12Rows(d["residual"])
	if e != nil {
		return nil, e
	}
	if len(shared) > 128 {
		return nil, al.Reject(al.Limit)
	}
	if len(rows) == 0 && len(shared) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	if e := wave12Cap(d); e != nil {
		return nil, e
	}
	out := wave12New()
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		if len(row)+len(shared) > 128 {
			return nil, al.Reject(al.Limit)
		}
		result := al.Inputs{}
		for k, v := range shared {
			result[k] = v
		}
		for k, v := range row {
			if _, dup := result[k]; dup {
				return nil, al.Reject(al.Conflict)
			}
			result[k] = v
		}
		if e := out.add(result); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
func mergeSparseColumnTables(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	tables, ok := in["tables"].([]any)
	if !ok || len(tables) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(tables) > 32 {
		return nil, al.Reject(al.Limit)
	}
	if e := wave12Cap(tables); e != nil {
		return nil, e
	}
	var count int64 = -1
	seen := map[string]bool{}
	cols := make([]any, 0)
	cells := 0
	for _, raw := range tables {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t, ok := raw.(al.Inputs)
		if !ok || len(t) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		n, nok := t["row_count"].(int64)
		a, aok := t["columns"].([]any)
		if !nok || !aok || n < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if n > wave12Limit || len(cols)+len(a) > 128 {
			return nil, al.Reject(al.Limit)
		}
		if count < 0 {
			count = n
		} else if count != n {
			return nil, al.Reject(al.Invalid)
		}
		for _, raw := range a {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			c, ok := raw.(al.Inputs)
			if !ok || len(c) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			f, e := wave12Text(c["field"])
			if e != nil {
				return nil, e
			}
			if seen[f] {
				return nil, al.Reject(al.Conflict)
			}
			seen[f] = true
			ord, ook := c["ordinals"].([]any)
			vals, vok := c["values"].([]any)
			if !ook || !vok || len(ord) != len(vals) {
				return nil, al.Reject(al.Invalid)
			}
			cells += len(ord)
			if cells > 65536 {
				return nil, al.Reject(al.Limit)
			}
			prev := int64(-1)
			for _, v := range ord {
				i, ok := v.(int64)
				if !ok || i <= prev || i < 0 || i >= n {
					return nil, al.Reject(al.Invalid)
				}
				prev = i
			}
			cols = append(cols, c)
		}
	}
	return wave12Finish(ctx, al.Inputs{"row_count": count, "columns": cols})
}
func pivotSum(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	cols, e := wave12Names(in["columns"], 128, false)
	if e != nil {
		return nil, e
	}
	allowed := map[string]bool{}
	for _, c := range cols {
		allowed[c] = true
	}
	type total struct {
		count int64
		sum   *big.Int
	}
	groups := map[string]map[string]total{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		c, e := wave12Text(r["column"])
		if e != nil {
			return nil, e
		}
		v, vok := r["value"].(int64)
		if !vok || !allowed[c] {
			return nil, al.Reject(al.Invalid)
		}
		g := groups[k]
		if g == nil {
			if len(groups) >= 16384/len(cols) {
				return nil, al.Reject(al.Limit)
			}
			g = map[string]total{}
			groups[k] = g
		}
		t := g[c]
		if t.sum == nil {
			t.sum = new(big.Int)
		}
		t.sum.Add(t.sum, big.NewInt(v))
		t.count++
		g[c] = t
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := wave12New()
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		cells := make([]any, 0, len(cols))
		for _, c := range cols {
			t := groups[k][c]
			var sum any
			if t.sum != nil {
				sum = t.sum.String()
			}
			cells = append(cells, al.Inputs{"column": c, "count": t.count, "sum": sum})
		}
		if e := out.add(al.Inputs{"key": k, "cells": cells}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
func selectRowsInWindows(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	windows, e := wave12Rows(in["windows"])
	if e != nil {
		return nil, e
	}
	if e := wave12Cap(rows); e != nil {
		return nil, e
	}
	field, e := wave12Text(in["field"])
	if e != nil {
		return nil, e
	}
	if len(rows)*len(windows) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	ticks := make([]int64, len(rows))
	for i, r := range rows {
		t, ok := r.(al.Inputs)[field].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		ticks[i] = t
	}
	out := wave12New()
	count := 0
	for i, raw := range windows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, aok := r["start"].(int64)
		b, bok := r["end"].(int64)
		if !aok || !bok || a >= b {
			return nil, al.Reject(al.Invalid)
		}
		selected := make([]any, 0)
		for j, t := range ticks {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if a <= t && t < b {
				count++
				if count > 65536 {
					return nil, al.Reject(al.Limit)
				}
				selected = append(selected, al.Inputs{"ordinal": int64(j), "row": rows[j]})
			}
		}
		if e := out.add(al.Inputs{"window_ordinal": int64(i), "rows": selected}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
