package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerRasterMaskWave54(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"image.binary_mask_morphology", al.Ports{"grid": al.Array, "offsets": al.Records, "operation": al.String}, al.Array, r54Morph},
		{"image.fill_enclosed_mask_holes", al.Ports{"grid": al.Array, "background_connectivity": al.Int, "max_area": al.Int}, al.Object, r54Fill},
		{"image.mask_squared_euclidean_distance_int", al.Ports{"grid": al.Array}, al.Object, r54Distance},
		{"image.otsu_integer_threshold", al.Ports{"grid": al.Array}, al.Object, r54Otsu},
		{"image.summed_area_rectangles_int", al.Ports{"grid": al.Array, "rectangles": al.Records}, al.Records, r54Summed},
		{"image.label_grid_boundary_adjacency_int", al.Ports{"grid": al.Array}, al.Object, r54Adjacency},
		{"image.trace_binary_mask_boundary_loops", al.Ports{"grid": al.Array}, al.Records, r54Loops},
		{"image.convolve_integer_grid", al.Ports{"grid": al.Array, "kernel": al.Array, "anchor_row": al.Int, "anchor_col": al.Int}, al.Array, r54Convolve},
		{"image.thin_binary_mask_zhang_suen", al.Ports{"grid": al.Array}, al.Object, r54Thin},
		{"image.align_binary_masks_iou_int", al.Ports{"reference": al.Array, "moving": al.Array, "shifts": al.Records}, al.Object, r54Align},
	} {
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: a.out, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return v, e
		}}); err != nil {
			return err
		}
	}
	return nil
}

type r54Point struct{ y, x int }
type r54Grid[T any] struct {
	h, w int
	v    []T
}

func r54Parse[T any](ctx context.Context, v any, max int) (r54Grid[T], error) {
	var g r54Grid[T]
	rows, ok := v.([]any)
	if !ok || len(rows) == 0 {
		return g, al.Reject(al.Invalid)
	}
	if len(rows) > max {
		return g, al.Reject(al.Limit)
	}
	g.h = len(rows)
	for y, v := range rows {
		if ctx.Err() != nil {
			return g, al.Reject(al.Canceled)
		}
		row, ok := v.([]any)
		if !ok || len(row) == 0 {
			return g, al.Reject(al.Invalid)
		}
		if len(row) > max {
			return g, al.Reject(al.Limit)
		}
		if y == 0 {
			g.w = len(row)
		} else if len(row) != g.w {
			return g, al.Reject(al.Invalid)
		}
		for _, c := range row {
			a, ok := c.(T)
			if !ok {
				return g, al.Reject(al.Invalid)
			}
			g.v = append(g.v, a)
		}
	}
	return g, nil
}
func (g r54Grid[T]) inside(y, x int) bool { return y >= 0 && y < g.h && x >= 0 && x < g.w }
func (g r54Grid[T]) get(y, x int) T {
	if g.inside(y, x) {
		return g.v[y*g.w+x]
	}
	var zero T
	return zero
}
func (g r54Grid[T]) array() []any {
	rows := make([]any, g.h)
	for y := 0; y < g.h; y++ {
		row := make([]any, g.w)
		for x := range row {
			row[x] = g.v[y*g.w+x]
		}
		rows[y] = row
	}
	return rows
}
func (g r54Grid[T]) clone() r54Grid[T]                           { return r54Grid[T]{g.h, g.w, append([]T{}, g.v...)} }
func r54Bool(ctx context.Context, v any) (r54Grid[bool], error)  { return r54Parse[bool](ctx, v, 64) }
func r54Ints(ctx context.Context, v any) (r54Grid[int64], error) { return r54Parse[int64](ctx, v, 64) }
func r54Offsets(v any, cap, extent int) ([]r54Point, error) {
	rows, ok := v.([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > cap {
		return nil, al.Reject(al.Limit)
	}
	out := []r54Point{}
	seen := map[r54Point]bool{}
	for _, v := range rows {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		y, a := r["dy"].(int64)
		x, b := r["dx"].(int64)
		if !a || !b || y < -int64(extent) || y > int64(extent) || x < -int64(extent) || x > int64(extent) {
			return nil, al.Reject(al.Invalid)
		}
		p := r54Point{int(y), int(x)}
		if seen[p] {
			return nil, al.Reject(al.Invalid)
		}
		seen[p] = true
		out = append(out, p)
	}
	return out, nil
}
func r54Morph(ctx context.Context, in al.Inputs) (any, error) {
	g, e := r54Bool(ctx, in["grid"])
	if e != nil {
		return nil, e
	}
	k, e := r54Offsets(in["offsets"], 81, 16)
	if e != nil {
		return nil, e
	}
	hasOrigin := false
	for _, p := range k {
		if p == (r54Point{}) {
			hasOrigin = true
		}
	}
	if !hasOrigin {
		return nil, al.Reject(al.Invalid)
	}
	op, ok := in["operation"].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	one := func(g r54Grid[bool], dilate bool) (r54Grid[bool], error) {
		out := g.clone()
		for y := 0; y < g.h; y++ {
			if ctx.Err() != nil {
				return out, al.Reject(al.Canceled)
			}
			for x := 0; x < g.w; x++ {
				v := !dilate
				for _, p := range k {
					if dilate {
						v = v || g.get(y-p.y, x-p.x)
					} else {
						v = v && g.get(y+p.y, x+p.x)
					}
				}
				out.v[y*g.w+x] = v
			}
		}
		return out, nil
	}
	switch op {
	case "dilate":
		g, e = one(g, true)
	case "erode":
		g, e = one(g, false)
	case "open":
		g, e = one(g, false)
		if e == nil {
			g, e = one(g, true)
		}
	case "close":
		g, e = one(g, true)
		if e == nil {
			g, e = one(g, false)
		}
	default:
		return nil, al.Reject(al.Invalid)
	}
	if e != nil {
		return nil, e
	}
	return g.array(), nil
}

var r54Four = []r54Point{{-1, 0}, {0, -1}, {0, 1}, {1, 0}}
var r54Eight = []r54Point{{-1, -1}, {-1, 0}, {-1, 1}, {0, -1}, {0, 1}, {1, -1}, {1, 0}, {1, 1}}

func r54Fill(ctx context.Context, in al.Inputs) (any, error) {
	g, e := r54Bool(ctx, in["grid"])
	if e != nil {
		return nil, e
	}
	conn, a := in["background_connectivity"].(int64)
	max, b := in["max_area"].(int64)
	if !a || !b || (conn != 4 && conn != 8) || max < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if max > 4096 {
		return nil, al.Reject(al.Limit)
	}
	dirs := r54Four
	if conn == 8 {
		dirs = r54Eight
	}
	seen := make([]bool, len(g.v))
	out := g.clone()
	holes := []any{}
	filled := int64(0)
	for i, v := range g.v {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if v || seen[i] {
			continue
		}
		queue := []int{i}
		seen[i] = true
		boundary := false
		for j := 0; j < len(queue); j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			y, x := queue[j]/g.w, queue[j]%g.w
			if y == 0 || x == 0 || y == g.h-1 || x == g.w-1 {
				boundary = true
			}
			for _, d := range dirs {
				ny, nx := y+d.y, x+d.x
				if !g.inside(ny, nx) {
					continue
				}
				k := ny*g.w + nx
				if !g.v[k] && !seen[k] {
					seen[k] = true
					queue = append(queue, k)
				}
			}
		}
		if boundary {
			continue
		}
		do := int64(len(queue)) <= max
		holes = append(holes, al.Inputs{"row": int64(i / g.w), "col": int64(i % g.w), "area": int64(len(queue)), "filled": do})
		if do {
			for _, k := range queue {
				out.v[k] = true
			}
			filled += int64(len(queue))
		}
	}
	return al.Inputs{"grid": out.array(), "holes": holes, "filled_cells": filled}, nil
}
func r54Distance(ctx context.Context, in al.Inputs) (any, error) {
	g, e := r54Bool(ctx, in["grid"])
	if e != nil {
		return nil, e
	}
	// Horizontal minimization then vertical minimization of separable squared
	// distance; row/column scan orders establish row-major witness ties.
	nearest := make([]int, len(g.v))
	for i := range nearest {
		nearest[i] = -1
	}
	for y := 0; y < g.h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := 0; x < g.w; x++ {
			best := g.w*g.w + 1
			for k := 0; k < g.w; k++ {
				d := (k - x) * (k - x)
				if g.get(y, k) && d < best {
					best = d
					nearest[y*g.w+x] = k
				}
			}
		}
	}
	dr, nr := []any{}, []any{}
	for y := 0; y < g.h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		drow, nrow := []any{}, []any{}
		for x := 0; x < g.w; x++ {
			best := g.h*g.h + g.w*g.w + 1
			var dv, nv any
			for k := 0; k < g.h; k++ {
				j := nearest[k*g.w+x]
				if j < 0 {
					continue
				}
				d := (k-y)*(k-y) + (j-x)*(j-x)
				if d < best {
					best = d
					dv = int64(d)
					nv = al.Inputs{"row": int64(k), "col": int64(j)}
				}
			}
			drow = append(drow, dv)
			nrow = append(nrow, nv)
		}
		dr = append(dr, drow)
		nr = append(nr, nrow)
	}
	return al.Inputs{"distance_squared": dr, "nearest": nr}, nil
}
func r54Rat(x *big.Rat) al.Inputs {
	return al.Inputs{"numerator": x.Num().String(), "denominator": x.Denom().String()}
}
func r54Otsu(ctx context.Context, in al.Inputs) (any, error) {
	g, e := r54Ints(ctx, in["grid"])
	if e != nil {
		return nil, e
	}
	hist := map[int64]int64{}
	sum := new(big.Int)
	for _, v := range g.v {
		hist[v]++
		sum.Add(sum, big.NewInt(v))
	}
	keys := make([]int64, 0, len(hist))
	for v := range hist {
		keys = append(keys, v)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	if len(keys) < 2 {
		return al.Inputs{"threshold": nil, "maximizers": []any{}, "between_class_score": nil, "mask": nil}, nil
	}
	n := int64(len(g.v))
	left := int64(0)
	ls := new(big.Int)
	best := new(big.Rat)
	max := []any{}
	for _, v := range keys[:len(keys)-1] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		left += hist[v]
		ls.Add(ls, new(big.Int).Mul(big.NewInt(v), big.NewInt(hist[v])))
		// n_left*n_right*(mean_left-mean_right)^2; multiplying by
		// constant 1/n^2 gives conventional normalized between-class variance.
		delta := new(big.Int).Sub(new(big.Int).Mul(big.NewInt(n), ls), new(big.Int).Mul(big.NewInt(left), sum))
		score := new(big.Rat).SetFrac(new(big.Int).Mul(delta, delta), big.NewInt(left*(n-left)))
		cmp := score.Cmp(best)
		if cmp > 0 {
			best.Set(score)
			max = []any{v}
		} else if cmp == 0 {
			max = append(max, v)
		}
	}
	threshold := max[0].(int64)
	mask := r54Grid[bool]{g.h, g.w, make([]bool, len(g.v))}
	for i, v := range g.v {
		mask.v[i] = v > threshold
	}
	return al.Inputs{"threshold": threshold, "maximizers": max, "between_class_score": r54Rat(best), "mask": mask.array()}, nil
}
func r54Summed(ctx context.Context, in al.Inputs) (any, error) {
	g, e := r54Ints(ctx, in["grid"])
	if e != nil {
		return nil, e
	}
	rows, ok := in["rectangles"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	w := g.w + 1
	sum, squares := make([]big.Int, (g.h+1)*w), make([]big.Int, (g.h+1)*w)
	for y := 1; y <= g.h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := 1; x <= g.w; x++ {
			i := y*w + x
			v := big.NewInt(g.get(y-1, x-1))
			sv := new(big.Int).Mul(v, v)
			sum[i].Add(&sum[i-1], &sum[i-w])
			sum[i].Sub(&sum[i], &sum[i-w-1])
			sum[i].Add(&sum[i], v)
			squares[i].Add(&squares[i-1], &squares[i-w])
			squares[i].Sub(&squares[i], &squares[i-w-1])
			squares[i].Add(&squares[i], sv)
		}
	}
	query := func(table []big.Int, t, l, b, r int) string {
		v := new(big.Int).Sub(&table[b*w+r], &table[t*w+r])
		v.Sub(v, &table[b*w+l])
		v.Add(v, &table[t*w+l])
		return v.String()
	}
	out := []any{}
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		top, a := r["top"].(int64)
		left, b := r["left"].(int64)
		bottom, c := r["bottom"].(int64)
		right, d := r["right"].(int64)
		if !a || !b || !c || !d || top < 0 || left < 0 || bottom <= top || right <= left || bottom > int64(g.h) || right > int64(g.w) {
			return nil, al.Reject(al.Invalid)
		}
		t, l, bt, rt := int(top), int(left), int(bottom), int(right)
		out = append(out, al.Inputs{"ordinal": int64(i), "cells": (bottom - top) * (right - left), "sum": query(sum, t, l, bt, rt), "sum_squares": query(squares, t, l, bt, rt)})
	}
	return out, nil
}
func r54Adjacency(ctx context.Context, in al.Inputs) (any, error) {
	g, e := r54Ints(ctx, in["grid"])
	if e != nil {
		return nil, e
	}
	type stats struct{ cells, outer int64 }
	labels := map[int64]stats{}
	edges := map[[2]int64]int64{}
	for y := 0; y < g.h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := 0; x < g.w; x++ {
			v := g.get(y, x)
			s := labels[v]
			s.cells++
			for _, d := range r54Four {
				if !g.inside(y+d.y, x+d.x) {
					s.outer++
				}
			}
			labels[v] = s
			for _, d := range []r54Point{{1, 0}, {0, 1}} {
				ny, nx := y+d.y, x+d.x
				if !g.inside(ny, nx) {
					continue
				}
				u := g.get(ny, nx)
				if u == v {
					continue
				}
				a, b := v, u
				if a > b {
					a, b = b, a
				}
				edges[[2]int64{a, b}]++
			}
		}
	}
	lk := make([]int64, 0, len(labels))
	for v := range labels {
		lk = append(lk, v)
	}
	sort.Slice(lk, func(i, j int) bool { return lk[i] < lk[j] })
	lr := []any{}
	for _, v := range lk {
		s := labels[v]
		lr = append(lr, al.Inputs{"label": v, "cells": s.cells, "outer_edges": s.outer})
	}
	ek := make([][2]int64, 0, len(edges))
	for v := range edges {
		ek = append(ek, v)
	}
	sort.Slice(ek, func(i, j int) bool {
		if ek[i][0] != ek[j][0] {
			return ek[i][0] < ek[j][0]
		}
		return ek[i][1] < ek[j][1]
	})
	er := []any{}
	for _, v := range ek {
		er = append(er, al.Inputs{"left": v[0], "right": v[1], "shared_edges": edges[v]})
	}
	return al.Inputs{"labels": lr, "adjacencies": er}, nil
}

type r54Edge struct {
	p   r54Point
	dir int
}

var r54Dirs = []r54Point{{0, 1}, {1, 0}, {0, -1}, {-1, 0}}

func r54End(e r54Edge) r54Point { d := r54Dirs[e.dir]; return r54Point{e.p.y + d.y, e.p.x + d.x} }
func r54Loops(ctx context.Context, in al.Inputs) (any, error) {
	g, e := r54Bool(ctx, in["grid"])
	if e != nil {
		return nil, e
	}
	edges := map[r54Edge]bool{}
	for y := 0; y < g.h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := 0; x < g.w; x++ {
			if !g.get(y, x) {
				continue
			}
			if !g.get(y-1, x) {
				edges[r54Edge{r54Point{y, x}, 0}] = true
			}
			if !g.get(y, x+1) {
				edges[r54Edge{r54Point{y, x + 1}, 1}] = true
			}
			if !g.get(y+1, x) {
				edges[r54Edge{r54Point{y + 1, x + 1}, 2}] = true
			}
			if !g.get(y, x-1) {
				edges[r54Edge{r54Point{y + 1, x}, 3}] = true
			}
		}
	}
	ordered := make([]r54Edge, 0, len(edges))
	for e := range edges {
		ordered = append(ordered, e)
	}
	sort.Slice(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.p.y != b.p.y {
			return a.p.y < b.p.y
		}
		if a.p.x != b.p.x {
			return a.p.x < b.p.x
		}
		return a.dir < b.dir
	})
	used := map[r54Edge]bool{}
	out := []any{}
	for _, first := range ordered {
		if used[first] {
			continue
		}
		current := first
		points := []any{}
		area := int64(0)
		for {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if used[current] {
				return nil, al.Reject(al.Invalid)
			}
			used[current] = true
			p, q := current.p, r54End(current)
			points = append(points, al.Inputs{"row": int64(p.y), "col": int64(p.x)})
			area += int64(p.x*q.y - q.x*p.y)
			// Foreground right, turn right first at degree-four diagonal contact,
			// then straight, then left. Successor determined on all edges, not
			// remaining edges, so closure is exact and independent of loop order.
			found := false
			for _, turn := range []int{1, 0, 3, 2} {
				next := r54Edge{q, (current.dir + turn) % 4}
				if edges[next] {
					current = next
					found = true
					break
				}
			}
			if !found {
				return nil, al.Reject(al.Invalid)
			}
			if current == first {
				break
			}
		}
		out = append(out, al.Inputs{"vertices": points, "perimeter": int64(len(points)), "signed_area_twice": area})
	}
	return out, nil
}
func r54Convolve(ctx context.Context, in al.Inputs) (any, error) {
	g, e := r54Ints(ctx, in["grid"])
	if e != nil {
		return nil, e
	}
	k, e := r54Parse[int64](ctx, in["kernel"], 9)
	if e != nil {
		return nil, e
	}
	ar, a := in["anchor_row"].(int64)
	ac, b := in["anchor_col"].(int64)
	if !a || !b || ar < 0 || ac < 0 || ar >= int64(k.h) || ac >= int64(k.w) {
		return nil, al.Reject(al.Invalid)
	}
	rows := []any{}
	for y := 0; y < g.h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := []any{}
		for x := 0; x < g.w; x++ {
			sum := new(big.Int)
			for ky := 0; ky < k.h; ky++ {
				for kx := 0; kx < k.w; kx++ {
					v := g.get(y+int(ar)-ky, x+int(ac)-kx)
					sum.Add(sum, new(big.Int).Mul(big.NewInt(v), big.NewInt(k.get(ky, kx))))
				}
			}
			row = append(row, sum.String())
		}
		rows = append(rows, row)
	}
	return rows, nil
}
func r54Thin(ctx context.Context, in al.Inputs) (any, error) {
	g, e := r54Bool(ctx, in["grid"])
	if e != nil {
		return nil, e
	}
	initial := 0
	for _, v := range g.v {
		if v {
			initial++
		}
	}
	deleted, totalPass := 0, 0
	around := []r54Point{{-1, 0}, {-1, 1}, {0, 1}, {1, 1}, {1, 0}, {1, -1}, {0, -1}, {-1, -1}}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		round := 0
		for phase := 0; phase < 2; phase++ {
			remove := []int{}
			for y := 0; y < g.h; y++ {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				for x := 0; x < g.w; x++ {
					if !g.get(y, x) {
						continue
					}
					p := [8]bool{}
					n, trans := 0, 0
					for i, d := range around {
						p[i] = g.get(y+d.y, x+d.x)
						if p[i] {
							n++
						}
					}
					for i, v := range p {
						if !v && p[(i+1)%8] {
							trans++
						}
					}
					if n < 2 || n > 6 || trans != 1 {
						continue
					}
					if phase == 0 {
						if (p[0] && p[2] && p[4]) || (p[2] && p[4] && p[6]) {
							continue
						}
					} else {
						if (p[0] && p[2] && p[6]) || (p[0] && p[4] && p[6]) {
							continue
						}
					}
					remove = append(remove, y*g.w+x)
				}
			}
			for _, i := range remove {
				g.v[i] = false
			}
			round += len(remove)
		}
		totalPass++
		deleted += round
		if round == 0 {
			break
		}
		if totalPass > initial {
			return nil, al.Reject(al.Invalid)
		}
	}
	return al.Inputs{"grid": g.array(), "deleted_cells": int64(deleted), "rounds": int64(totalPass), "converged": true}, nil
}
func r54Align(ctx context.Context, in al.Inputs) (any, error) {
	a, e := r54Bool(ctx, in["reference"])
	if e != nil {
		return nil, e
	}
	b, e := r54Bool(ctx, in["moving"])
	if e != nil {
		return nil, e
	}
	shifts, e := r54Offsets(in["shifts"], 1024, 64)
	if e != nil {
		return nil, e
	}
	ca, cb := int64(0), int64(0)
	for _, v := range a.v {
		if v {
			ca++
		}
	}
	for _, v := range b.v {
		if v {
			cb++
		}
	}
	// Full-plane support: moving cells outside reference still count toward
	// union, so clipping cannot spuriously improve score.
	best := -1
	var maximum int64 = -1
	ties := []any{}
	for i, s := range shifts {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := int64(0)
		for y := 0; y < a.h; y++ {
			for x := 0; x < a.w; x++ {
				if a.get(y, x) && b.get(y-s.y, x-s.x) {
					n++
				}
			}
		}
		if n > maximum {
			best = i
			maximum = n
			ties = []any{int64(i)}
		} else if n == maximum {
			ties = append(ties, int64(i))
		}
	}
	union := ca + cb - maximum
	var score any
	if union > 0 {
		score = r54Rat(new(big.Rat).SetFrac64(maximum, union))
	}
	s := shifts[best]
	return al.Inputs{"ordinal": int64(best), "dy": int64(s.y), "dx": int64(s.x), "intersection": maximum, "union": union, "iou": score, "tied_ordinals": ties}, nil
}
