package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
)

func registerDataTransformWave29(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.extract_nested_object_columns", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "columns": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: extractNestedObjectColumns},
		{Descriptor: al.Spec{Name: "records.restore_nested_object_columns", Version: "1.0.0", Inputs: al.Ports{"data": al.Object}, Output: al.Records, Effect: al.Pure}, Apply: restoreNestedObjectColumns},
		{Descriptor: al.Spec{Name: "records.partition_scalar_collections", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "field": al.String, "needles": al.Array, "mode": al.String}, Output: al.Object, Effect: al.Pure}, Apply: partitionScalarCollections},
		{Descriptor: al.Spec{Name: "records.group_array_category_counts", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "array_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: groupArrayCategoryCounts},
		{Descriptor: al.Spec{Name: "records.align_nested_child_arrays", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "left_array": al.String, "right_array": al.String, "left_fields": al.Array, "right_fields": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: alignNestedChildArrays},
		{Descriptor: al.Spec{Name: "records.flatten_rectangular_tensor_field_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "field": al.String, "shape": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: flattenRectangularTensorField},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave29Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave29Names(v any, cap int, unique bool) ([]string, error) {
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	out := make([]string, 0, len(a))
	seen := map[string]bool{}
	for _, raw := range a {
		s, e := wave12Text(raw)
		if e != nil {
			return nil, e
		}
		if unique && seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}

type wave29Column struct {
	name string
	path []string
}

func wave29Columns(raw any) ([]wave29Column, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, e
	}
	if len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 32 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]wave29Column, 0, len(rows))
	seen := map[string]bool{}
	for _, raw := range rows {
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		name, e := wave12Text(r["name"])
		if e != nil {
			return nil, e
		}
		path, e := wave29Names(r["path"], 8, false)
		if e != nil {
			return nil, e
		}
		if seen[name] {
			return nil, al.Reject(al.Conflict)
		}
		seen[name] = true
		for _, old := range out {
			same := true
			for i := 0; i < min(len(path), len(old.path)); i++ {
				if path[i] != old.path[i] {
					same = false
					break
				}
			}
			if same {
				return nil, al.Reject(al.Conflict)
			}
		}
		out = append(out, wave29Column{name, path})
	}
	return out, nil
}
func wave29Copy(r al.Inputs) al.Inputs {
	out := al.Inputs{}
	for k, v := range r {
		out[k] = v
	}
	return out
}

// Return a copied path parent. Missing intermediate parent is not fabricated.
func wave29Parent(r al.Inputs, path []string) (al.Inputs, bool, error) {
	current := r
	for _, part := range path[:len(path)-1] {
		v, p := current[part]
		if !p {
			return nil, false, nil
		}
		child, ok := v.(al.Inputs)
		if !ok {
			return nil, false, al.Reject(al.Invalid)
		}
		copyChild := wave29Copy(child)
		current[part] = copyChild
		current = copyChild
	}
	return current, true, nil
}
func extractNestedObjectColumns(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave29Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	cols, e := wave29Columns(in["columns"])
	if e != nil {
		return nil, e
	}
	if len(rows)*len(cols) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		residual := wave29Copy(raw.(al.Inputs))
		cells := make([]any, 0, len(cols))
		for _, c := range cols {
			parent, p, e := wave29Parent(residual, c.path)
			if e != nil {
				return nil, e
			}
			var v any
			present := false
			if p {
				leaf := c.path[len(c.path)-1]
				v, present = parent[leaf]
				if present {
					delete(parent, leaf)
				}
			}
			cells = append(cells, al.Inputs{"present": present, "value": v})
		}
		out = append(out, al.Inputs{"residual": residual, "cells": cells})
	}
	return wave12Finish(ctx, al.Inputs{"columns": in["columns"], "rows": out})
}
func restoreNestedObjectColumns(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave29Start(ctx, in, 1); e != nil {
		return nil, e
	}
	data, ok := in["data"].(al.Inputs)
	if !ok || len(data) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	cols, e := wave29Columns(data["columns"])
	if e != nil {
		return nil, e
	}
	rows, e := wave12Rows(data["rows"])
	if e != nil {
		return nil, e
	}
	if len(rows)*len(cols) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		res, p := r["residual"].(al.Inputs)
		cells, q := r["cells"].([]any)
		if !p || !q || len(cells) != len(cols) {
			return nil, al.Reject(al.Invalid)
		}
		residual := wave29Copy(res)
		for j, c := range cols {
			cell, ok := cells[j].(al.Inputs)
			if !ok || len(cell) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			present, p := cell["present"].(bool)
			v, q := cell["value"]
			if !p || !q || !present && v != nil {
				return nil, al.Reject(al.Invalid)
			}
			parent, exists, e := wave29Parent(residual, c.path)
			if e != nil {
				return nil, e
			}
			if !exists {
				if present {
					return nil, al.Reject(al.Conflict)
				}
				continue
			}
			leaf := c.path[len(c.path)-1]
			if _, p := parent[leaf]; p {
				return nil, al.Reject(al.Conflict)
			}
			if present {
				parent[leaf] = v
			}
		}
		out = append(out, residual)
	}
	return wave12Finish(ctx, out)
}
func wave29Scalar(v any) (string, error) {
	switch v.(type) {
	case nil, bool, int64, string:
	default:
		return "", al.Reject(al.Invalid)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > 4096 {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}
func wave29Array(v any) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 256 {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func partitionScalarCollections(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave29Start(ctx, in, 4); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	field, e := wave12Text(in["field"])
	if e != nil {
		return nil, e
	}
	needles, e := wave29Array(in["needles"])
	if e != nil {
		return nil, e
	}
	mode, ok := in["mode"].(string)
	if !ok || (mode != "any" && mode != "all" && mode != "none") {
		return nil, al.Reject(al.Invalid)
	}
	ns := map[string]bool{}
	for _, v := range needles {
		w, e := wave29Scalar(v)
		if e != nil {
			return nil, e
		}
		if ns[w] {
			return nil, al.Reject(al.Conflict)
		}
		ns[w] = true
	}
	yes, no, unknown := make([]any, 0), make([]any, 0), make([]any, 0)
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		entry := al.Inputs{"ordinal": int64(i), "row": r}
		v, p := r[field]
		if !p || v == nil {
			reason := "missing"
			if p {
				reason = "null"
			}
			entry["reason"] = reason
			unknown = append(unknown, entry)
			continue
		}
		a, e := wave29Array(v)
		if e != nil {
			return nil, e
		}
		matched := map[string]bool{}
		for _, x := range a {
			w, e := wave29Scalar(x)
			if e != nil {
				return nil, e
			}
			if ns[w] {
				matched[w] = true
			}
		}
		pass := mode == "any" && len(matched) > 0 || mode == "all" && len(matched) == len(ns) || mode == "none" && len(matched) == 0
		if pass {
			yes = append(yes, entry)
		} else {
			no = append(no, entry)
		}
	}
	return wave12Finish(ctx, al.Inputs{"matched": yes, "unmatched": no, "unknown": unknown})
}
func groupArrayCategoryCounts(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave29Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	gf, e := wave12Text(in["group_field"])
	if e != nil {
		return nil, e
	}
	af, e := wave12Text(in["array_field"])
	if e != nil {
		return nil, e
	}
	type key struct{ g, w string }
	idx := map[key]int{}
	out := make([]any, 0)
	refs := 0
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		g, e := wave12Text(r[gf])
		if e != nil {
			return nil, e
		}
		a, e := wave29Array(r[af])
		if e != nil {
			return nil, e
		}
		refs += len(a)
		if refs > 32768 {
			return nil, al.Reject(al.Limit)
		}
		seen := map[string]bool{}
		for _, v := range a {
			w, e := wave29Scalar(v)
			if e != nil {
				return nil, e
			}
			k := key{g, w}
			i, p := idx[k]
			if !p {
				if len(out) == 4096 {
					return nil, al.Reject(al.Limit)
				}
				i = len(out)
				idx[k] = i
				out = append(out, al.Inputs{"key": g, "value": v, "occurrences": int64(0), "row_count": int64(0)})
			}
			m := out[i].(al.Inputs)
			m["occurrences"] = m["occurrences"].(int64) + 1
			if !seen[w] {
				seen[w] = true
				m["row_count"] = m["row_count"].(int64) + 1
			}
		}
	}
	return wave12Finish(ctx, out)
}
func alignNestedChildArrays(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave29Start(ctx, in, 5); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	lf, e := wave12Text(in["left_array"])
	if e != nil {
		return nil, e
	}
	rf, e := wave12Text(in["right_array"])
	if e != nil {
		return nil, e
	}
	if lf == rf {
		return nil, al.Reject(al.Invalid)
	}
	lk, e := wave29Names(in["left_fields"], 8, true)
	if e != nil {
		return nil, e
	}
	rk, e := wave29Names(in["right_fields"], 8, true)
	if e != nil {
		return nil, e
	}
	if len(lk) != len(rk) {
		return nil, al.Reject(al.Invalid)
	}
	parse := func(raw any, fields []string) ([]any, []string, map[string]int, error) {
		a, e := wave12Rows(raw)
		if e != nil {
			return nil, nil, nil, e
		}
		if len(a) > 256 {
			return nil, nil, nil, al.Reject(al.Limit)
		}
		keys := make([]string, 0, len(a))
		idx := map[string]int{}
		for i, raw := range a {
			r := raw.(al.Inputs)
			tuple := make([]any, 0, len(fields))
			for _, f := range fields {
				v, p := r[f]
				if !p {
					return nil, nil, nil, al.Reject(al.Invalid)
				}
				if _, e := wave29Scalar(v); e != nil {
					return nil, nil, nil, e
				}
				tuple = append(tuple, v)
			}
			b, e := json.Marshal(tuple)
			if e != nil {
				return nil, nil, nil, al.Reject(al.Invalid)
			}
			k := string(b)
			if _, p := idx[k]; p {
				return nil, nil, nil, al.Reject(al.Conflict)
			}
			idx[k] = i
			keys = append(keys, k)
		}
		return a, keys, idx, nil
	}
	out := make([]any, 0)
	for parent, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		a, ak, ai, e := parse(r[lf], lk)
		if e != nil {
			return nil, e
		}
		b, bk, bi, e := parse(r[rf], rk)
		if e != nil {
			return nil, e
		}
		add := func(i, j int) error {
			if len(out) == 4096 {
				return al.Reject(al.Limit)
			}
			var l, rr, lo, ro any
			if i >= 0 {
				l = a[i]
				lo = int64(i)
			}
			if j >= 0 {
				rr = b[j]
				ro = int64(j)
			}
			out = append(out, al.Inputs{"parent_ordinal": int64(parent), "left_ordinal": lo, "right_ordinal": ro, "left": l, "right": rr})
			return nil
		}
		for i, k := range ak {
			j, p := bi[k]
			if !p {
				j = -1
			}
			if e := add(i, j); e != nil {
				return nil, e
			}
		}
		for j, k := range bk {
			if _, p := ai[k]; !p {
				if e := add(-1, j); e != nil {
					return nil, e
				}
			}
		}
	}
	return wave12Finish(ctx, out)
}
func flattenRectangularTensorField(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave29Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	f, e := wave12Text(in["field"])
	if e != nil {
		return nil, e
	}
	raw, ok := in["shape"].([]any)
	if !ok || len(raw) == 0 || len(raw) > 4 {
		return nil, al.Reject(al.Invalid)
	}
	shape := make([]int, len(raw))
	prod := 1
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok || n < 1 || n > 4096 {
			return nil, al.Reject(al.Invalid)
		}
		if prod > 4096/int(n) {
			return nil, al.Reject(al.Limit)
		}
		prod *= int(n)
		shape[i] = int(n)
	}
	if len(rows)*prod > 32768 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		values := make([]any, 0, prod)
		var walk func(any, int) error
		walk = func(v any, depth int) error {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if depth == len(shape) {
				n, p := v.(int64)
				if !p {
					return al.Reject(al.Invalid)
				}
				values = append(values, n)
				return nil
			}
			a, p := v.([]any)
			if !p || len(a) != shape[depth] {
				return al.Reject(al.Invalid)
			}
			for _, x := range a {
				if e := walk(x, depth+1); e != nil {
					return e
				}
			}
			return nil
		}
		if e := walk(r[f], 0); e != nil {
			return nil, e
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "values": values})
	}
	return wave12Finish(ctx, out)
}
