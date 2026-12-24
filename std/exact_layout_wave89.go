package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"unicode/utf8"
)

func registerLayoutWave89(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"layout.group_baseline_token_lines_int", al.Ports{"tokens": al.Records, "tolerance": al.Int}, l89Lines},
		{"layout.recursive_xy_whitespace_order_int", al.Ports{"boxes": al.Records, "minimum_gap": al.Int}, l89XY},
		{"layout.reconstruct_ruled_table_cells_int", al.Ports{"x_edges": al.Array, "y_edges": al.Array, "horizontal": al.Records, "vertical": al.Records}, l89Grid},
		{"layout.assign_boxes_to_cells_int", al.Ports{"boxes": al.Records, "cells": al.Records, "minimum_numerator": al.Int, "minimum_denominator": al.Int}, l89Assign},
		{"layout.repeated_margin_fingerprints_int", al.Ports{"page_heights": al.Array, "tokens": al.Records, "band_numerator": al.Int, "band_denominator": al.Int, "minimum_pages": al.Int}, l89Margins},
		{"layout.reading_order_precedence_int", al.Ports{"boxes": al.Records}, l89Precedence},
		{"layout.match_adjacent_captions_int", al.Ports{"figures": al.Records, "captions": al.Records, "direction": al.String, "maximum_gap": al.Int, "minimum_numerator": al.Int, "minimum_denominator": al.Int}, l89Captions},
		{"layout.minimum_ragged_line_breaks_int", al.Ports{"widths": al.Array, "line_width": al.Int, "gap": al.Int}, l89Breaks},
		{"layout.align_ordered_box_sequences_int", al.Ports{"left": al.Records, "right": al.Records, "minimum_numerator": al.Int, "minimum_denominator": al.Int}, l89Align},
		{"layout.selection_span_boxes_int", al.Ports{"runs": al.Records, "start": al.Int, "end": al.Int}, l89Selection},
		{"layout.maximum_empty_page_rectangle_int", al.Ports{"page": al.Object, "obstacles": al.Records}, l89Empty},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if e != nil {
				return nil, e
			}
			b, e := json.Marshal(v)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			if len(b) > 1<<20 {
				return nil, al.Reject(al.Limit)
			}
			return v, nil
		}}); e != nil {
			return e
		}
	}
	return nil
}

const l89CoordCap int64 = 1000000000

type l89Box struct{ x0, y0, x1, y1 int64 }

func l89Coord(x int64) bool { return x >= -l89CoordCap && x <= l89CoordCap }
func l89From(a []int64) (l89Box, error) {
	if len(a) != 4 {
		return l89Box{}, al.Reject(al.Invalid)
	}
	for _, x := range a {
		if !l89Coord(x) {
			return l89Box{}, al.Reject(al.Invalid)
		}
	}
	if a[0] >= a[2] || a[1] >= a[3] {
		return l89Box{}, al.Reject(al.Invalid)
	}
	return l89Box{a[0], a[1], a[2], a[3]}, nil
}
func l89Read(ctx context.Context, v any) (l89Box, error) {
	a, e := inferenceRow(ctx, v, "x0", "y0", "x1", "y1")
	if e != nil {
		return l89Box{}, e
	}
	return l89From(a)
}
func l89Rows(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func l89Boxes(ctx context.Context, v any, cap int) ([]l89Box, error) {
	a, e := l89Rows(v, cap)
	if e != nil {
		return nil, e
	}
	out := []l89Box{}
	for _, x := range a {
		b, e := l89Read(ctx, x)
		if e != nil {
			return nil, e
		}
		out = append(out, b)
	}
	return out, nil
}
func l89Wire(b l89Box) al.Inputs        { return al.Inputs{"x0": b.x0, "y0": b.y0, "x1": b.x1, "y1": b.y1} }
func (b l89Box) area() int64            { return (b.x1 - b.x0) * (b.y1 - b.y0) }
func l89Overlap(a, b, c, d int64) int64 { return max(int64(0), min(b, d)-max(a, c)) }
func (b l89Box) intersect(c l89Box) int64 {
	return l89Overlap(b.x0, b.x1, c.x0, c.x1) * l89Overlap(b.y0, b.y1, c.y0, c.y1)
}
func (b l89Box) join(c l89Box) l89Box {
	return l89Box{min(b.x0, c.x0), min(b.y0, c.y0), max(b.x1, c.x1), max(b.y1, c.y1)}
}
func (b l89Box) less(c l89Box) bool {
	if b.x0 != c.x0 {
		return b.x0 < c.x0
	}
	if b.y0 != c.y0 {
		return b.y0 < c.y0
	}
	if b.x1 != c.x1 {
		return b.x1 < c.x1
	}
	return b.y1 < c.y1
}
func l89Fraction(in al.Inputs, a, b string) (*big.Rat, error) {
	n, N := s82Int(in, a)
	d, D := s82Int(in, b)
	if !N || !D || d <= 0 || n < 0 || n > d {
		return nil, al.Reject(al.Invalid)
	}
	return new(big.Rat).SetFrac64(n, d), nil
}
func l89Bound(ids []int, boxes []l89Box) l89Box {
	b := boxes[ids[0]]
	for _, i := range ids[1:] {
		b = b.join(boxes[i])
	}
	return b
}

func l89Lines(ctx context.Context, in al.Inputs) (any, error) {
	a, e := l89Rows(in["tokens"], 256)
	if e != nil {
		return nil, e
	}
	tol, T := s82Int(in, "tolerance")
	if !T || tol < 0 || tol > 2*l89CoordCap {
		return r80Err(al.Invalid)
	}
	boxes := []l89Box{}
	base := []int64{}
	ids := []int{}
	for i, r := range a {
		v, e := inferenceRow(ctx, r, "x0", "y0", "x1", "y1", "baseline")
		if e != nil {
			return nil, e
		}
		b, e := l89From(v[:4])
		if e != nil {
			return nil, e
		}
		if v[4] < b.y0 || v[4] > b.y1 {
			return r80Err(al.Invalid)
		}
		boxes = append(boxes, b)
		base = append(base, v[4])
		ids = append(ids, i)
	}
	sort.SliceStable(ids, func(i, j int) bool { return base[ids[i]] < base[ids[j]] })
	out := []any{}
	for len(ids) > 0 {
		n := 1
		for n < len(ids) && base[ids[n]]-base[ids[0]] <= tol {
			n++
		}
		g := append([]int{}, ids[:n]...)
		lo, hi := base[g[0]], base[g[len(g)-1]]
		ids = ids[n:]
		sort.Slice(g, func(i, j int) bool {
			a, b := boxes[g[i]], boxes[g[j]]
			if a.x0 != b.x0 {
				return a.x0 < b.x0
			}
			if a.x1 != b.x1 {
				return a.x1 < b.x1
			}
			return g[i] < g[j]
		})
		out = append(out, al.Inputs{"members": r80Ord(g), "box": l89Wire(l89Bound(g, boxes)), "baseline_min": lo, "baseline_max": hi})
	}
	return al.Inputs{"lines": out}, nil
}
func l89XY(ctx context.Context, in al.Inputs) (any, error) {
	boxes, e := l89Boxes(ctx, in["boxes"], 128)
	if e != nil {
		return nil, e
	}
	gap, G := s82Int(in, "minimum_gap")
	if !G || gap < 1 || gap > 2*l89CoordCap {
		return r80Err(al.Invalid)
	}
	ids := []int{}
	for i := range boxes {
		ids = append(ids, i)
	}
	order := []int{}
	cuts := []any{}
	axisRange := func(b l89Box, axis int) (int64, int64) {
		if axis == 0 {
			return b.x0, b.x1
		}
		return b.y0, b.y1
	}
	var recurse func([]int) error
	recurse = func(group []int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(group) == 0 {
			return nil
		}
		bestAxis := -1
		var lo, hi, best int64
		for ax := 0; ax < 2; ax++ {
			idx := append([]int{}, group...)
			sort.Slice(idx, func(i, j int) bool {
				a, _ := axisRange(boxes[idx[i]], ax)
				b, _ := axisRange(boxes[idx[j]], ax)
				if a != b {
					return a < b
				}
				return idx[i] < idx[j]
			})
			_, end := axisRange(boxes[idx[0]], ax)
			for _, i := range idx[1:] {
				s, t := axisRange(boxes[i], ax)
				g := s - end
				if g >= gap && (g > best || g == best && (bestAxis < 0 || ax < bestAxis || ax == bestAxis && end < lo)) {
					best = g
					bestAxis = ax
					lo = end
					hi = s
				}
				end = max(end, t)
			}
		}
		if bestAxis < 0 {
			sort.Slice(group, func(i, j int) bool {
				a, b := boxes[group[i]], boxes[group[j]]
				if a.y0 != b.y0 {
					return a.y0 < b.y0
				}
				if a.x0 != b.x0 {
					return a.x0 < b.x0
				}
				return group[i] < group[j]
			})
			order = append(order, group...)
			return nil
		}
		left, right := []int{}, []int{}
		for _, i := range group {
			_, t := axisRange(boxes[i], bestAxis)
			if t <= lo {
				left = append(left, i)
			} else {
				right = append(right, i)
			}
		}
		if len(left) == 0 || len(right) == 0 {
			return al.Reject(al.Invalid)
		}
		axis := "x"
		if bestAxis == 1 {
			axis = "y"
		}
		cuts = append(cuts, al.Inputs{"axis": axis, "gap_start": lo, "gap_end": hi, "before": r80Ord(left), "after": r80Ord(right)})
		if e := recurse(left); e != nil {
			return e
		}
		return recurse(right)
	}
	if e := recurse(ids); e != nil {
		return nil, e
	}
	return al.Inputs{"order": r80Ord(order), "cuts": cuts}, nil
}
func l89Edges(ctx context.Context, v any) ([]int64, error) {
	a, e := r80Ints(ctx, v, 2, 17)
	if e != nil {
		return nil, e
	}
	for i, x := range a {
		if !l89Coord(x) || i > 0 && x <= a[i-1] {
			return nil, al.Reject(al.Invalid)
		}
	}
	return a, nil
}
func l89Grid(ctx context.Context, in al.Inputs) (any, error) {
	xs, e := l89Edges(ctx, in["x_edges"])
	if e != nil {
		return nil, e
	}
	ys, e := l89Edges(ctx, in["y_edges"])
	if e != nil {
		return nil, e
	}
	C, R := len(xs)-1, len(ys)-1
	h := make([][]bool, R+1)
	for i := range h {
		h[i] = make([]bool, C)
	}
	v := make([][]bool, C+1)
	for i := range v {
		v[i] = make([]bool, R)
	}
	for _, kind := range []string{"horizontal", "vertical"} {
		raw, e := l89Rows(in[kind], 512)
		if e != nil {
			return nil, e
		}
		grid := h
		fields := []string{"row", "start_col", "end_col"}
		if kind == "vertical" {
			grid = v
			fields = []string{"col", "start_row", "end_row"}
		}
		for _, r := range raw {
			a, e := inferenceRow(ctx, r, fields...)
			if e != nil {
				return nil, e
			}
			if a[0] < 0 || a[0] >= int64(len(grid)) || a[1] < 0 || a[2] <= a[1] || a[2] > int64(len(grid[0])) {
				return r80Err(al.Invalid)
			}
			for i := a[1]; i < a[2]; i++ {
				grid[a[0]][i] = true
			}
		}
	}
	for c := 0; c < C; c++ {
		if !h[0][c] || !h[R][c] {
			return r80Err(al.Invalid)
		}
	}
	for r := 0; r < R; r++ {
		if !v[0][r] || !v[C][r] {
			return r80Err(al.Invalid)
		}
	}
	seen := make([]int, R*C)
	for i := range seen {
		seen[i] = -1
	}
	out := []any{}
	for k := range seen {
		if seen[k] >= 0 {
			continue
		}
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		id := len(out)
		seen[k] = id
		q := []int{k}
		r0, r1, c0, c1 := k/C, k/C+1, k%C, k%C+1
		for i := 0; i < len(q); i++ {
			r, c := q[i]/C, q[i]%C
			r0 = min(r0, r)
			r1 = max(r1, r+1)
			c0 = min(c0, c)
			c1 = max(c1, c+1)
			add := func(z int) {
				if seen[z] < 0 {
					seen[z] = id
					q = append(q, z)
				}
			}
			if r > 0 && !h[r][c] {
				add((r-1)*C + c)
			}
			if r+1 < R && !h[r+1][c] {
				add((r+1)*C + c)
			}
			if c > 0 && !v[c][r] {
				add(r*C + c - 1)
			}
			if c+1 < C && !v[c+1][r] {
				add(r*C + c + 1)
			}
		}
		if len(q) != (r1-r0)*(c1-c0) {
			return r80Err(al.Invalid)
		}
		for r := r0; r < r1; r++ {
			for c := c0; c < c1; c++ {
				if seen[r*C+c] != id || r > r0 && h[r][c] || c > c0 && v[c][r] {
					return r80Err(al.Invalid)
				}
			}
		}
		out = append(out, al.Inputs{"row_start": int64(r0), "row_end": int64(r1), "col_start": int64(c0), "col_end": int64(c1), "box": l89Wire(l89Box{xs[c0], ys[r0], xs[c1], ys[r1]})})
	}
	return al.Inputs{"cells": out}, nil
}
func l89Assign(ctx context.Context, in al.Inputs) (any, error) {
	boxes, e := l89Boxes(ctx, in["boxes"], 256)
	if e != nil {
		return nil, e
	}
	cells, e := l89Boxes(ctx, in["cells"], 256)
	if e != nil {
		return nil, e
	}
	minimum, e := l89Fraction(in, "minimum_numerator", "minimum_denominator")
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, b := range boxes {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		best := int64(0)
		ties := []int{}
		for j, c := range cells {
			v := b.intersect(c)
			if v > best {
				best = v
				ties = []int{j}
			} else if v == best && v > 0 {
				ties = append(ties, j)
			}
		}
		frac := new(big.Rat).SetFrac64(best, b.area())
		status := "unassigned"
		var cell any
		if best > 0 && frac.Cmp(minimum) >= 0 {
			if len(ties) == 1 {
				status = "assigned"
				cell = int64(ties[0])
			} else {
				status = "ambiguous"
			}
		}
		if status == "unassigned" {
			ties = []int{}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "status": status, "cell": cell, "best_overlap_fraction": frac.RatString(), "eligible_best_cells": r80Ord(ties)})
	}
	return al.Inputs{"assignments": out}, nil
}
func l89Margins(ctx context.Context, in al.Inputs) (any, error) {
	heights, e := r80Ints(ctx, in["page_heights"], 1, 64)
	if e != nil {
		return nil, e
	}
	for _, v := range heights {
		if v <= 0 || v > l89CoordCap {
			return r80Err(al.Invalid)
		}
	}
	band, e := l89Fraction(in, "band_numerator", "band_denominator")
	if e != nil {
		return nil, e
	}
	if band.Cmp(new(big.Rat).SetFrac64(1, 2)) > 0 {
		return r80Err(al.Invalid)
	}
	minimum, M := s82Int(in, "minimum_pages")
	if !M || minimum < 1 || minimum > int64(len(heights)) {
		return r80Err(al.Invalid)
	}
	raw, e := l89Rows(in["tokens"], 512)
	if e != nil {
		return nil, e
	}
	type key struct{ side, sig string }
	type group struct {
		pages   map[int]bool
		members []int
	}
	g := map[key]*group{}
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 6 {
			return r80Err(al.Invalid)
		}
		a := []int64{}
		for _, k := range []string{"x0", "y0", "x1", "y1", "page"} {
			x, ok := r[k].(int64)
			if !ok {
				return r80Err(al.Invalid)
			}
			a = append(a, x)
		}
		b, e := l89From(a[:4])
		if e != nil {
			return nil, e
		}
		sig, S := r["signature"].(string)
		if !S || len(sig) == 0 || len(sig) > 128 || !utf8.ValidString(sig) || a[4] < 0 || a[4] >= int64(len(heights)) {
			return r80Err(al.Invalid)
		}
		height := heights[a[4]]
		if b.y0 < 0 || b.y1 > height {
			return r80Err(al.Invalid)
		}
		side := ""
		if new(big.Rat).SetFrac64(b.y1, height).Cmp(band) <= 0 {
			side = "top"
		} else if new(big.Rat).SetFrac64(height-b.y0, height).Cmp(band) <= 0 {
			side = "bottom"
		}
		if side == "" {
			continue
		}
		k := key{side, sig}
		if g[k] == nil {
			g[k] = &group{pages: map[int]bool{}, members: []int{}}
		}
		g[k].pages[int(a[4])] = true
		g[k].members = append(g[k].members, i)
	}
	keys := []key{}
	for k, x := range g {
		if int64(len(x.pages)) >= minimum {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].side != keys[j].side {
			return keys[i].side < keys[j].side
		}
		return keys[i].sig < keys[j].sig
	})
	out := []any{}
	for _, k := range keys {
		p := []int{}
		for i := range g[k].pages {
			p = append(p, i)
		}
		sort.Ints(p)
		out = append(out, al.Inputs{"side": k.side, "signature": k.sig, "pages": r80Ord(p), "members": r80Ord(g[k].members)})
	}
	return al.Inputs{"groups": out}, nil
}
func l89Precedence(ctx context.Context, in al.Inputs) (any, error) {
	b, e := l89Boxes(ctx, in["boxes"], 128)
	if e != nil {
		return nil, e
	}
	n := len(b)
	adj := make([][]int, n)
	indeg := make([]int, n)
	edges := []any{}
	for i, a := range b {
		for j, c := range b {
			if i == j {
				continue
			}
			if a.y1 <= c.y0 && l89Overlap(a.x0, a.x1, c.x0, c.x1) > 0 || a.x1 <= c.x0 && l89Overlap(a.y0, a.y1, c.y0, c.y1) > 0 {
				adj[i] = append(adj[i], j)
				indeg[j]++
				edges = append(edges, []any{int64(i), int64(j)})
			}
		}
	}
	done := make([]bool, n)
	order := []int{}
	amb := []any{}
	for len(order) < n {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		ready := []int{}
		for i := 0; i < n; i++ {
			if !done[i] && indeg[i] == 0 {
				ready = append(ready, i)
			}
		}
		if len(ready) == 0 {
			break
		}
		if len(ready) > 1 {
			amb = append(amb, r80Ord(ready))
		}
		i := ready[0]
		done[i] = true
		order = append(order, i)
		for _, j := range adj[i] {
			indeg[j]--
		}
	}
	remain := []int{}
	for i, x := range done {
		if !x {
			remain = append(remain, i)
		}
	}
	return al.Inputs{"edges": edges, "order": r80Ord(order), "ambiguous_frontiers": amb, "unresolved": r80Ord(remain), "acyclic": len(remain) == 0}, nil
}
func l89Captions(ctx context.Context, in al.Inputs) (any, error) {
	figures, e := l89Boxes(ctx, in["figures"], 128)
	if e != nil {
		return nil, e
	}
	caps, e := l89Boxes(ctx, in["captions"], 128)
	if e != nil {
		return nil, e
	}
	dir, D := in["direction"].(string)
	gap, G := s82Int(in, "maximum_gap")
	if !D || (dir != "above" && dir != "below") || !G || gap < 0 || gap > 2*l89CoordCap {
		return r80Err(al.Invalid)
	}
	minimum, e := l89Fraction(in, "minimum_numerator", "minimum_denominator")
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, c := range caps {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		best := gap + 1
		ties := []int{}
		for j, f := range figures {
			d := c.y0 - f.y1
			if dir == "above" {
				d = f.y0 - c.y1
			}
			if d < 0 || d > gap {
				continue
			}
			x := l89Overlap(c.x0, c.x1, f.x0, f.x1)
			if x == 0 || new(big.Rat).SetFrac64(x, c.x1-c.x0).Cmp(minimum) < 0 {
				continue
			}
			if d < best {
				best = d
				ties = []int{j}
			} else if d == best {
				ties = append(ties, j)
			}
		}
		st := "unassigned"
		var fig, dist any
		if len(ties) > 0 {
			dist = best
			st = "ambiguous"
			if len(ties) == 1 {
				st = "assigned"
				fig = int64(ties[0])
			}
		}
		out = append(out, al.Inputs{"caption": int64(i), "status": st, "figure": fig, "gap": dist, "best_figures": r80Ord(ties)})
	}
	return al.Inputs{"matches": out}, nil
}
func l89Breaks(ctx context.Context, in al.Inputs) (any, error) {
	widths, e := r80Ints(ctx, in["widths"], 0, 128)
	if e != nil {
		return nil, e
	}
	line, L := s82Int(in, "line_width")
	gap, G := s82Int(in, "gap")
	if !L || !G || line <= 0 || line > 1000000000000 || gap < 0 || gap > 1000000000000 {
		return r80Err(al.Invalid)
	}
	n := len(widths)
	for _, w := range widths {
		if w <= 0 || w > line {
			return r80Err(al.Invalid)
		}
	}
	cost := make([]*big.Int, n+1)
	next := make([]int, n)
	cost[n] = big.NewInt(0)
	for i := n - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		total := int64(0)
		for j := i; j < n; j++ {
			total += widths[j]
			if j > i {
				total += gap
			}
			if total > line {
				break
			}
			c := new(big.Int).Set(cost[j+1])
			if j+1 < n {
				unused := big.NewInt(line - total)
				c.Add(c, new(big.Int).Mul(unused, unused))
			}
			if cost[i] == nil || c.Cmp(cost[i]) < 0 {
				cost[i] = c
				next[i] = j + 1
			}
		}
	}
	out := []any{}
	for i := 0; i < n; {
		j := next[i]
		w := int64(j-i-1) * gap
		for _, v := range widths[i:j] {
			w += v
		}
		out = append(out, al.Inputs{"start": int64(i), "end": int64(j), "width": w})
		i = j
	}
	return al.Inputs{"lines": out, "penalty": cost[0].String()}, nil
}

type l89Pair struct{ i, j int }
type l89State struct {
	pairs []l89Pair
	score *big.Rat
}

func l89Better(a, b l89State) bool {
	if len(a.pairs) != len(b.pairs) {
		return len(a.pairs) > len(b.pairs)
	}
	if c := a.score.Cmp(b.score); c != 0 {
		return c > 0
	}
	for i, p := range a.pairs {
		q := b.pairs[i]
		if p.i != q.i {
			return p.i < q.i
		}
		if p.j != q.j {
			return p.j < q.j
		}
	}
	return false
}
func l89Align(ctx context.Context, in al.Inputs) (any, error) {
	a, e := l89Boxes(ctx, in["left"], 64)
	if e != nil {
		return nil, e
	}
	b, e := l89Boxes(ctx, in["right"], 64)
	if e != nil {
		return nil, e
	}
	minimum, e := l89Fraction(in, "minimum_numerator", "minimum_denominator")
	if e != nil {
		return nil, e
	}
	n, m := len(a), len(b)
	dp := make([][]l89State, n+1)
	for i := range dp {
		dp[i] = make([]l89State, m+1)
		for j := range dp[i] {
			dp[i][j] = l89State{[]l89Pair{}, r80R(0)}
		}
	}
	for i := n - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		for j := m - 1; j >= 0; j-- {
			best := dp[i+1][j]
			if l89Better(dp[i][j+1], best) {
				best = dp[i][j+1]
			}
			inter := a[i].intersect(b[j])
			if inter > 0 {
				q := new(big.Rat).SetFrac64(inter, a[i].area()+b[j].area()-inter)
				if q.Cmp(minimum) >= 0 {
					tail := dp[i+1][j+1]
					v := l89State{append([]l89Pair{{i, j}}, tail.pairs...), r80Add(q, tail.score)}
					if l89Better(v, best) {
						best = v
					}
				}
			}
			dp[i][j] = best
		}
	}
	out := []any{}
	for _, p := range dp[0][0].pairs {
		inter := a[p.i].intersect(b[p.j])
		q := new(big.Rat).SetFrac64(inter, a[p.i].area()+b[p.j].area()-inter)
		out = append(out, al.Inputs{"left": int64(p.i), "right": int64(p.j), "iou": q.RatString()})
	}
	return al.Inputs{"pairs": out, "matched_count": int64(len(out)), "sum_iou": dp[0][0].score.RatString()}, nil
}
func l89Selection(ctx context.Context, in al.Inputs) (any, error) {
	start, S := s82Int(in, "start")
	end, E := s82Int(in, "end")
	if !S || !E || start < 0 || end <= start || end > 1000000000000 {
		return r80Err(al.Invalid)
	}
	raw, e := l89Rows(in["runs"], 512)
	if e != nil {
		return nil, e
	}
	type group struct {
		line    int64
		box     l89Box
		covered int64
		members []int
	}
	g := []group{}
	index := map[int64]int{}
	prev := int64(0)
	covered := int64(0)
	for i, r := range raw {
		a, e := inferenceRow(ctx, r, "x0", "y0", "x1", "y1", "start", "end", "line")
		if e != nil {
			return nil, e
		}
		b, e := l89From(a[:4])
		if e != nil {
			return nil, e
		}
		if a[4] < prev || a[5] <= a[4] || a[5] > 1000000000000 || a[6] < 0 {
			return r80Err(al.Invalid)
		}
		prev = a[5]
		overlap := l89Overlap(start, end, a[4], a[5])
		if overlap == 0 {
			continue
		}
		covered += overlap
		j, ok := index[a[6]]
		if !ok {
			j = len(g)
			index[a[6]] = j
			g = append(g, group{a[6], b, 0, []int{}})
		}
		g[j].box = g[j].box.join(b)
		g[j].covered += overlap
		g[j].members = append(g[j].members, i)
	}
	out := []any{}
	for _, x := range g {
		out = append(out, al.Inputs{"line": x.line, "box": l89Wire(x.box), "covered_length": x.covered, "members": r80Ord(x.members)})
	}
	return al.Inputs{"groups": out, "covered_length": covered, "uncovered_length": end - start - covered}, nil
}
func l89Empty(ctx context.Context, in al.Inputs) (any, error) {
	page, e := l89Read(ctx, in["page"])
	if e != nil {
		return nil, e
	}
	b, e := l89Boxes(ctx, in["obstacles"], 16)
	if e != nil {
		return nil, e
	}
	for _, r := range b {
		if r.x0 < page.x0 || r.y0 < page.y0 || r.x1 > page.x1 || r.y1 > page.y1 {
			return r80Err(al.Invalid)
		}
	}
	xs := []int64{page.x0, page.x1}
	for _, r := range b {
		xs = append(xs, r.x0, r.x1)
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
	best := int64(0)
	var witness l89Box
	for i, x0 := range xs {
		for _, x1 := range xs[i+1:] {
			if ctx.Err() != nil {
				return r80Err(al.Canceled)
			}
			if x1 == x0 {
				continue
			}
			y := []l89Box{}
			for _, r := range b {
				if r.x0 < x1 && r.x1 > x0 {
					y = append(y, r)
				}
			}
			sort.Slice(y, func(i, j int) bool { return y[i].y0 < y[j].y0 })
			end := page.y0
			add := func(top int64) {
				if top <= end {
					return
				}
				r := l89Box{x0, end, x1, top}
				area := r.area()
				if area > best || area == best && r.less(witness) {
					best = area
					witness = r
				}
			}
			for _, r := range y {
				add(r.y0)
				end = max(end, r.y1)
			}
			add(page.y1)
		}
	}
	var w any
	if best > 0 {
		w = l89Wire(witness)
	}
	return al.Inputs{"area": best, "rectangle": w}, nil
}
