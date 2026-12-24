package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerTerrainWave133(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"geo.strict_d8_downhill_receivers_int", al.Ports{"grid": al.Array}, t133D8},
		{"geo.fractional_drainage_source_accumulation_int", al.Ports{"nodes": al.Records, "source_mass": al.Array}, t133Accumulate},
		{"geo.single_receiver_stream_orders_int", al.Ports{"receivers": al.Array}, t133Orders},
		{"geo.contract_single_receiver_stream_segments_int", al.Ports{"receivers": al.Array}, t133Segments},
		{"geo.exact_triangular_surface_contour_int", al.Ports{"vertices": al.Array, "faces": al.Array, "level": al.Int}, t133Contour},
		{"geo.piecewise_affine_terrain_stage_storage_int", al.Ports{"vertices": al.Array, "faces": al.Array, "levels": al.Array}, t133Stage},
		{"geo.finite_fractional_drainage_arrival_distribution_int", al.Ports{"nodes": al.Records, "events": al.Records, "horizon": al.Int}, t133Arrival},
		{"geo.declared_cumulative_curve_runoff_trace_int", al.Ports{"rainfall": al.Array, "retention": al.Int, "initial_abstraction": al.Int}, t133Runoff},
		{"geo.sampled_profile_line_of_sight_envelope_int", al.Ports{"profile": al.Records, "observer_height": al.Int}, t133Horizon},
		{"geo.pareto_simple_grid_distance_ascent_routes_int", al.Ports{"grid": al.Array, "source": al.Int, "target": al.Int}, t133Routes},
		{"geo.interval_d8_receiver_possibility_witnesses_int", al.Ports{"grid": al.Array}, t133Interval},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func t133Start(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func t133N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func t133A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func t133Ints(v any, lo, hi int, min, max int64) ([]int64, error) {
	a, e := t133A(v, lo, hi)
	if e != nil {
		return nil, e
	}
	o := make([]int64, len(a))
	for i, x := range a {
		o[i], e = t133N(x, min, max)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func t133Row(v any, keys ...string) (al.Inputs, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return m, nil
}
func t133R(x int64) *big.Rat         { return new(big.Rat).SetInt64(x) }
func t133Q(a, b int64) *big.Rat      { return new(big.Rat).SetFrac64(a, b) }
func t133Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func t133Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func t133Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func t133Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func t133Wire(a []int) []any {
	o := make([]any, len(a))
	for i, x := range a {
		if x >= 0 {
			o[i] = int64(x)
		}
	}
	return o
}
func t133ID(x int) any {
	if x < 0 {
		return nil
	}
	return int64(x)
}

type t133Grid struct {
	h, w  int
	z     []int64
	valid []bool
}

func t133ParseGrid(v any, max int) (t133Grid, error) {
	var g t133Grid
	a, e := t133A(v, 1, max)
	if e != nil {
		return g, e
	}
	g.h = len(a)
	for _, x := range a {
		l, h := 1, max
		if g.w != 0 {
			l, h = g.w, g.w
		}
		row, e := t133A(x, l, h)
		if e != nil {
			return g, e
		}
		if g.w == 0 {
			g.w = len(row)
		}
		for _, x := range row {
			if x == nil {
				g.z = append(g.z, 0)
				g.valid = append(g.valid, false)
				continue
			}
			z, e := t133N(x, -1000000, 1000000)
			if e != nil {
				return g, e
			}
			g.z = append(g.z, z)
			g.valid = append(g.valid, true)
		}
	}
	return g, nil
}
func t133Neighbors(i, h, w int, diag bool) []int {
	r, c := i/w, i%w
	out := []int{}
	for dr := -1; dr <= 1; dr++ {
		for dc := -1; dc <= 1; dc++ {
			if dr == 0 && dc == 0 || !diag && dr != 0 && dc != 0 {
				continue
			}
			x, y := r+dr, c+dc
			if x >= 0 && x < h && y >= 0 && y < w {
				out = append(out, x*w+y)
			}
		}
	}
	return out
}
func t133Choose(g t133Grid, i int) (int, *big.Rat) {
	j := -1
	best := t133R(0)
	for _, k := range t133Neighbors(i, g.h, g.w, true) {
		if !g.valid[k] || g.z[k] >= g.z[i] {
			continue
		}
		d := g.z[i] - g.z[k]
		den := int64(1)
		if k/g.w != i/g.w && k%g.w != i%g.w {
			den = 2
		}
		v := t133Q(d*d, den)
		if v.Cmp(best) > 0 {
			best = v
			j = k
		}
	}
	return j, best
}
func t133D8(c context.Context, in al.Inputs) (any, error) {
	if e := t133Start(c, in, 1); e != nil {
		return nil, e
	}
	g, e := t133ParseGrid(in["grid"], 32)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for i := range g.z {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !g.valid[i] {
			rows = append(rows, map[string]any{"cell": int64(i), "status": "missing", "receiver": nil, "slope_squared": nil})
			continue
		}
		j, v := t133Choose(g, i)
		s := "downhill"
		if j < 0 {
			s = "sink_or_flat"
		}
		rows = append(rows, map[string]any{"cell": int64(i), "status": s, "receiver": t133ID(j), "slope_squared": v.RatString()})
	}
	return map[string]any{"height": int64(g.h), "width": int64(g.w), "cells": rows}, nil
}

type t133Edge struct {
	to             int
	weight, travel int64
}

func t133Net(c context.Context, v any, timed bool) ([][]t133Edge, []int, error) {
	a, e := t133A(v, 1, 32)
	if e != nil {
		return nil, nil, e
	}
	ns := make([][]t133Edge, len(a))
	indeg := make([]int, len(a))
	for i, x := range a {
		r, e := t133Row(x, "edges")
		if e != nil {
			return nil, nil, e
		}
		es, e := t133A(r["edges"], 0, 8)
		if e != nil {
			return nil, nil, e
		}
		seen := map[int]bool{}
		for _, z := range es {
			keys := []string{"to", "weight"}
			if timed {
				keys = append(keys, "travel")
			}
			m, e := t133Row(z, keys...)
			if e != nil {
				return nil, nil, e
			}
			j, e := t133N(m["to"], 0, int64(len(a)-1))
			if e != nil {
				return nil, nil, e
			}
			w, e := t133N(m["weight"], 1, 1000000)
			if e != nil {
				return nil, nil, e
			}
			if seen[int(j)] {
				return nil, nil, al.Reject(al.Invalid)
			}
			seen[int(j)] = true
			var t int64
			if timed {
				t, e = t133N(m["travel"], 0, 1000000)
				if e != nil {
					return nil, nil, e
				}
			}
			ns[i] = append(ns[i], t133Edge{int(j), w, t})
			indeg[j]++
		}
	}
	order := []int{}
	for len(order) < len(a) {
		if c.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		j := -1
		for i, n := range indeg {
			if n == 0 {
				j = i
				break
			}
		}
		if j < 0 {
			return nil, nil, al.Reject(al.Invalid)
		}
		indeg[j] = -1
		order = append(order, j)
		for _, x := range ns[j] {
			indeg[x.to]--
		}
	}
	return ns, order, nil
}
func t133Accumulate(c context.Context, in al.Inputs) (any, error) {
	if e := t133Start(c, in, 2); e != nil {
		return nil, e
	}
	ns, o, e := t133Net(c, in["nodes"], false)
	if e != nil {
		return nil, e
	}
	m, e := t133Ints(in["source_mass"], len(ns), len(ns), 0, 1000000)
	if e != nil {
		return nil, e
	}
	v := make([][]*big.Rat, len(ns))
	for i := range v {
		v[i] = make([]*big.Rat, len(ns))
		for j := range v[i] {
			v[i][j] = t133R(0)
		}
		v[i][i] = t133R(m[i])
	}
	for _, i := range o {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sum := int64(0)
		for _, x := range ns[i] {
			sum += x.weight
		}
		for _, x := range ns[i] {
			q := t133Q(x.weight, sum)
			for j, z := range v[i] {
				v[x.to][j].Add(v[x.to][j], t133Mul(z, q))
			}
		}
	}
	a, sinks := []any{}, []any{}
	for i, vs := range v {
		total := t133R(0)
		xs := []any{}
		for _, z := range vs {
			total.Add(total, z)
			xs = append(xs, z.RatString())
		}
		a = append(a, total.RatString())
		if len(ns[i]) == 0 {
			sinks = append(sinks, map[string]any{"node": int64(i), "mass": total.RatString(), "source_contributions": xs})
		}
	}
	return map[string]any{"accumulation": a, "sinks": sinks}, nil
}
func t133Forest(c context.Context, v any) ([]int, [][]int, []int, error) {
	a, e := t133A(v, 1, 128)
	if e != nil {
		return nil, nil, nil, e
	}
	r := make([]int, len(a))
	up := make([][]int, len(a))
	d := make([]int, len(a))
	for i, x := range a {
		r[i] = -1
		if x != nil {
			j, e := t133N(x, 0, int64(len(a)-1))
			if e != nil {
				return nil, nil, nil, e
			}
			r[i] = int(j)
			up[j] = append(up[j], i)
			d[j]++
		}
	}
	o := []int{}
	for len(o) < len(a) {
		if c.Err() != nil {
			return nil, nil, nil, al.Reject(al.Canceled)
		}
		j := -1
		for i, x := range d {
			if x == 0 {
				j = i
				break
			}
		}
		if j < 0 {
			return nil, nil, nil, al.Reject(al.Invalid)
		}
		d[j] = -1
		o = append(o, j)
		if r[j] >= 0 {
			d[r[j]]--
		}
	}
	return r, up, o, nil
}
func t133Orders(c context.Context, in al.Inputs) (any, error) {
	if e := t133Start(c, in, 1); e != nil {
		return nil, e
	}
	_, up, o, e := t133Forest(c, in["receivers"])
	if e != nil {
		return nil, e
	}
	st, sh := make([]int, len(o)), make([]int, len(o))
	for _, i := range o {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(up[i]) == 0 {
			st[i], sh[i] = 1, 1
			continue
		}
		mx, n := 0, 0
		for _, j := range up[i] {
			sh[i] += sh[j]
			if st[j] > mx {
				mx, n = st[j], 1
			} else if st[j] == mx {
				n++
			}
		}
		st[i] = mx
		if n > 1 {
			st[i]++
		}
	}
	return map[string]any{"strahler": t133Wire(st), "shreve": t133Wire(sh)}, nil
}
func t133Segments(c context.Context, in al.Inputs) (any, error) {
	if e := t133Start(c, in, 1); e != nil {
		return nil, e
	}
	r, up, _, e := t133Forest(c, in["receivers"])
	if e != nil {
		return nil, e
	}
	nodes, isolated := []int{}, []int{}
	rows := []any{}
	for i, j := range r {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(up[i]) != 1 || j < 0 {
			nodes = append(nodes, i)
		} else {
			continue
		}
		if j < 0 {
			if len(up[i]) == 0 {
				isolated = append(isolated, i)
			}
			continue
		}
		path := []int{i}
		k := j
		for {
			path = append(path, k)
			if len(up[k]) != 1 || r[k] < 0 {
				break
			}
			k = r[k]
		}
		rows = append(rows, map[string]any{"from": int64(i), "to": int64(k), "path": t133Wire(path), "edges": int64(len(path) - 1)})
	}
	return map[string]any{"junctions": t133Wire(nodes), "isolated": t133Wire(isolated), "segments": rows}, nil
}

type t133V struct{ x, y, z *big.Rat }

func t133Vertex(a []int64) t133V { return t133V{t133R(a[0]), t133R(a[1]), t133R(a[2])} }
func t133Cross(a, b, c t133V) *big.Rat {
	return t133Sub(t133Mul(t133Sub(b.x, a.x), t133Sub(c.y, a.y)), t133Mul(t133Sub(b.y, a.y), t133Sub(c.x, a.x)))
}
func t133Mesh(in al.Inputs) ([]t133V, [][]int, error) {
	a, e := t133A(in["vertices"], 3, 128)
	if e != nil {
		return nil, nil, e
	}
	v := []t133V{}
	for _, x := range a {
		r, e := t133Ints(x, 3, 3, -1000000, 1000000)
		if e != nil {
			return nil, nil, e
		}
		v = append(v, t133Vertex(r))
	}
	a, e = t133A(in["faces"], 1, 128)
	if e != nil {
		return nil, nil, e
	}
	fs := [][]int{}
	seen := map[[3]int64]bool{}
	for _, x := range a {
		r, e := t133Ints(x, 3, 3, 0, int64(len(v)-1))
		if e != nil {
			return nil, nil, e
		}
		if r[0] == r[1] || r[1] == r[2] || r[0] == r[2] || t133Cross(v[r[0]], v[r[1]], v[r[2]]).Sign() == 0 {
			return nil, nil, al.Reject(al.Invalid)
		}
		k := append([]int64{}, r...)
		sort.Slice(k, func(i, j int) bool { return k[i] < k[j] })
		key := [3]int64{k[0], k[1], k[2]}
		if seen[key] {
			return nil, nil, al.Reject(al.Invalid)
		}
		seen[key] = true
		fs = append(fs, []int{int(r[0]), int(r[1]), int(r[2])})
	}
	return v, fs, nil
}
func t133Intersect(a, b t133V, l *big.Rat) t133V {
	t := t133Div(t133Sub(l, a.z), t133Sub(b.z, a.z))
	return t133V{t133Add(a.x, t133Mul(t, t133Sub(b.x, a.x))), t133Add(a.y, t133Mul(t, t133Sub(b.y, a.y))), new(big.Rat).Set(l)}
}
func t133Point(a t133V) []any { return []any{a.x.RatString(), a.y.RatString()} }
func t133Contour(c context.Context, in al.Inputs) (any, error) {
	if e := t133Start(c, in, 3); e != nil {
		return nil, e
	}
	v, fs, e := t133Mesh(in)
	if e != nil {
		return nil, e
	}
	lv, e := t133N(in["level"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	l := t133R(lv)
	out := []any{}
	for i, f := range fs {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		vs := []t133V{v[f[0]], v[f[1]], v[f[2]]}
		p := []t133V{}
		eq := 0
		for j, a := range vs {
			b := vs[(j+1)%3]
			x, y := a.z.Cmp(l), b.z.Cmp(l)
			if x == 0 {
				eq++
				p = append(p, a)
			}
			if x*y < 0 {
				p = append(p, t133Intersect(a, b, l))
			}
		}
		sort.Slice(p, func(i, j int) bool {
			q := p[i].x.Cmp(p[j].x)
			if q != 0 {
				return q < 0
			}
			return p[i].y.Cmp(p[j].y) < 0
		})
		s := "none"
		if eq == 3 {
			s = "plateau"
		} else if eq == 2 {
			s = "level_edge"
		} else if len(p) == 2 {
			s = "segment"
		} else if len(p) == 1 {
			s = "point"
		}
		pts := []any{}
		for _, x := range p {
			pts = append(pts, t133Point(x))
		}
		out = append(out, map[string]any{"face": int64(i), "status": s, "points": pts})
	}
	return map[string]any{"faces": out}, nil
}
func t133Stage(c context.Context, in al.Inputs) (any, error) {
	if e := t133Start(c, in, 3); e != nil {
		return nil, e
	}
	v, fs, e := t133Mesh(in)
	if e != nil {
		return nil, e
	}
	ls, e := t133Ints(in["levels"], 1, 128, -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for _, h := range ls {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l := t133R(h)
		area, vol := t133R(0), t133R(0)
		for _, f := range fs {
			vs := []t133V{v[f[0]], v[f[1]], v[f[2]]}
			p := []t133V{}
			for j, a := range vs {
				b := vs[(j+1)%3]
				x, y := a.z.Cmp(l), b.z.Cmp(l)
				if x <= 0 {
					p = append(p, a)
				}
				if x*y < 0 {
					p = append(p, t133Intersect(a, b, l))
				}
			}
			for j := 1; j+1 < len(p); j++ {
				a := t133Div(new(big.Rat).Abs(t133Cross(p[0], p[j], p[j+1])), t133R(2))
				d := t133Sub(t133Mul(t133R(3), l), t133Add(p[0].z, t133Add(p[j].z, p[j+1].z)))
				area.Add(area, a)
				vol.Add(vol, t133Div(t133Mul(a, d), t133R(3)))
			}
		}
		rows = append(rows, map[string]any{"level": h, "sublevel_area": area.RatString(), "depth_integral": vol.RatString()})
	}
	return map[string]any{"rows": rows}, nil
}
func t133Arrival(c context.Context, in al.Inputs) (any, error) {
	if e := t133Start(c, in, 3); e != nil {
		return nil, e
	}
	ns, o, e := t133Net(c, in["nodes"], true)
	if e != nil {
		return nil, e
	}
	h, e := t133N(in["horizon"], -1000000000, 1000000000)
	if e != nil {
		return nil, e
	}
	a, e := t133A(in["events"], 1, 128)
	if e != nil {
		return nil, e
	}
	vs := make([]map[int64]*big.Rat, len(ns))
	for i := range vs {
		vs[i] = map[int64]*big.Rat{}
	}
	keys, work := 0, 0
	add := func(i int, t int64, v *big.Rat) error {
		if t > h {
			return al.Reject(al.Limit)
		}
		if _, ok := vs[i][t]; !ok {
			keys++
			if keys > 8192 {
				return al.Reject(al.Limit)
			}
			vs[i][t] = t133R(0)
		}
		vs[i][t].Add(vs[i][t], v)
		return nil
	}
	total := t133R(0)
	for _, x := range a {
		r, e := t133Row(x, "node", "time", "amount")
		if e != nil {
			return nil, e
		}
		n, e := t133N(r["node"], 0, int64(len(ns)-1))
		if e != nil {
			return nil, e
		}
		t, e := t133N(r["time"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		v, e := t133N(r["amount"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		if e := add(int(n), t, t133R(v)); e != nil {
			return nil, e
		}
		total.Add(total, t133R(v))
	}
	for _, i := range o {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sum := int64(0)
		for _, x := range ns[i] {
			sum += x.weight
		}
		ts := []int64{}
		for t := range vs[i] {
			ts = append(ts, t)
		}
		sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
		for _, t := range ts {
			v := vs[i][t]
			for _, x := range ns[i] {
				work++
				if work > 200000 {
					return nil, al.Reject(al.Limit)
				}
				if e := add(x.to, t+x.travel, t133Mul(v, t133Q(x.weight, sum))); e != nil {
					return nil, e
				}
			}
		}
	}
	rows := []any{}
	arrived := t133R(0)
	for i, a := range vs {
		if len(ns[i]) != 0 {
			continue
		}
		ts := []int64{}
		for t := range a {
			ts = append(ts, t)
		}
		sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
		for _, t := range ts {
			v := a[t]
			arrived.Add(arrived, v)
			rows = append(rows, map[string]any{"sink": int64(i), "time": t, "mass": v.RatString()})
		}
	}
	return map[string]any{"input_mass": total.RatString(), "outlet_mass": arrived.RatString(), "arrivals": rows}, nil
}
func t133Runoff(c context.Context, in al.Inputs) (any, error) {
	if e := t133Start(c, in, 3); e != nil {
		return nil, e
	}
	rain, e := t133Ints(in["rainfall"], 1, 256, 0, 1000000)
	if e != nil {
		return nil, e
	}
	s, e := t133N(in["retention"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	ab, e := t133N(in["initial_abstraction"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	p := int64(0)
	last := t133R(0)
	rows := []any{}
	var crossing any
	for i, x := range rain {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p += x
		q := t133R(0)
		if p > ab {
			if crossing == nil {
				crossing = int64(i)
			}
			z := t133R(p - ab)
			q = t133Div(t133Mul(z, z), t133Add(z, t133R(s)))
		}
		inc := t133Sub(q, last)
		rows = append(rows, map[string]any{"rain_increment": x, "cumulative_rain": p, "runoff_increment": inc.RatString(), "cumulative_runoff": q.RatString(), "cumulative_nonrunoff": t133Sub(t133R(p), q).RatString()})
		last = q
	}
	return map[string]any{"threshold_crossing": crossing, "rows": rows, "total_rain": p, "total_runoff": last.RatString(), "total_nonrunoff": t133Sub(t133R(p), last).RatString()}, nil
}
func t133Horizon(c context.Context, in al.Inputs) (any, error) {
	if e := t133Start(c, in, 2); e != nil {
		return nil, e
	}
	a, e := t133A(in["profile"], 2, 256)
	if e != nil {
		return nil, e
	}
	offset, e := t133N(in["observer_height"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	var z0, last int64
	var mx *big.Rat
	witness := -1
	out := []any{}
	for i, x := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := t133Row(x, "distance", "elevation")
		if e != nil {
			return nil, e
		}
		d, e := t133N(r["distance"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		z, e := t133N(r["elevation"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		if i == 0 {
			if d != 0 {
				return nil, al.Reject(al.Invalid)
			}
			z0 = z + offset
			continue
		}
		if d <= last {
			return nil, al.Reject(al.Invalid)
		}
		last = d
		v := t133Q(z-z0, d)
		see := mx == nil || v.Cmp(mx) > 0
		var block any
		if see {
			mx = v
			witness = i
		} else {
			block = int64(witness)
		}
		out = append(out, map[string]any{"sample": int64(i), "slope": v.RatString(), "visible": see, "blocking_sample": block, "horizon_slope": mx.RatString(), "horizon_sample": int64(witness)})
	}
	return map[string]any{"observer_elevation": z0, "rows": out}, nil
}
func t133Routes(c context.Context, in al.Inputs) (any, error) {
	if e := t133Start(c, in, 3); e != nil {
		return nil, e
	}
	g, e := t133ParseGrid(in["grid"], 16)
	if e != nil {
		return nil, e
	}
	if len(g.z) > 16 {
		return nil, al.Reject(al.Limit)
	}
	src, e := t133N(in["source"], 0, int64(len(g.z)-1))
	if e != nil {
		return nil, e
	}
	dst, e := t133N(in["target"], 0, int64(len(g.z)-1))
	if e != nil {
		return nil, e
	}
	if !g.valid[src] || !g.valid[dst] {
		return nil, al.Reject(al.Invalid)
	}
	type cost struct {
		d      int
		ascent int64
	}
	opts := map[cost][]int{}
	work := 0
	var walk func(int, int, []int, int64) error
	walk = func(i, mask int, p []int, ascent int64) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		work++
		if work > 200000 {
			return al.Reject(al.Limit)
		}
		if i == int(dst) {
			k := cost{len(p) - 1, ascent}
			if _, ok := opts[k]; !ok {
				opts[k] = append([]int{}, p...)
			}
			return nil
		}
		for _, j := range t133Neighbors(i, g.h, g.w, false) {
			if !g.valid[j] || mask&(1<<uint(j)) != 0 {
				continue
			}
			a := g.z[j] - g.z[i]
			if a < 0 {
				a = 0
			}
			if e := walk(j, mask|(1<<uint(j)), append(p, j), ascent+a); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(int(src), 1<<uint(src), []int{int(src)}, 0); e != nil {
		return nil, e
	}
	ks := []cost{}
	for k := range opts {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		if ks[i].d != ks[j].d {
			return ks[i].d < ks[j].d
		}
		return ks[i].ascent < ks[j].ascent
	})
	rows := []any{}
	var best int64 = -1
	for _, k := range ks {
		if best < 0 || k.ascent < best {
			best = k.ascent
			rows = append(rows, map[string]any{"distance": int64(k.d), "ascent": k.ascent, "path": t133Wire(opts[k])})
		}
	}
	return map[string]any{"found": len(rows) > 0, "frontier": rows}, nil
}
func t133Interval(c context.Context, in al.Inputs) (any, error) {
	if e := t133Start(c, in, 1); e != nil {
		return nil, e
	}
	a, e := t133A(in["grid"], 1, 8)
	if e != nil {
		return nil, e
	}
	g := t133Grid{h: len(a)}
	bounds := [][2]int64{}
	for _, x := range a {
		l, h := 1, 8
		if g.w != 0 {
			l, h = g.w, g.w
		}
		row, e := t133A(x, l, h)
		if e != nil {
			return nil, e
		}
		if g.w == 0 {
			g.w = len(row)
		}
		for _, x := range row {
			if x == nil {
				g.z = append(g.z, 0)
				g.valid = append(g.valid, false)
				bounds = append(bounds, [2]int64{})
				continue
			}
			v, e := t133Ints(x, 2, 2, -1000000, 1000000)
			if e != nil {
				return nil, e
			}
			if v[0] > v[1] {
				return nil, al.Reject(al.Invalid)
			}
			if v[1]-v[0] > 4 {
				return nil, al.Reject(al.Limit)
			}
			g.z = append(g.z, v[0])
			g.valid = append(g.valid, true)
			bounds = append(bounds, [2]int64{v[0], v[1]})
		}
	}
	out := []any{}
	work := 0
	for i := range g.z {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !g.valid[i] {
			out = append(out, map[string]any{"cell": int64(i), "missing": true, "necessary": false, "possibilities": []any{}})
			continue
		}
		ids := []int{i}
		for _, j := range t133Neighbors(i, g.h, g.w, true) {
			if g.valid[j] {
				ids = append(ids, j)
			}
		}
		sort.Ints(ids)
		seen := map[int][]int64{}
		var walk func(int) error
		walk = func(k int) error {
			if c.Err() != nil {
				return al.Reject(al.Canceled)
			}
			work++
			if work > 200000 {
				return al.Reject(al.Limit)
			}
			if k == len(ids) {
				j, _ := t133Choose(g, i)
				if _, ok := seen[j]; !ok {
					v := make([]int64, len(ids))
					for z, x := range ids {
						v[z] = g.z[x]
					}
					seen[j] = v
				}
				return nil
			}
			j := ids[k]
			for v := bounds[j][0]; v <= bounds[j][1]; v++ {
				g.z[j] = v
				if e := walk(k + 1); e != nil {
					return e
				}
			}
			return nil
		}
		if e := walk(0); e != nil {
			return nil, e
		}
		ks := []int{}
		for k := range seen {
			ks = append(ks, k)
		}
		sort.Ints(ks)
		rows := []any{}
		for _, k := range ks {
			v := []any{}
			for z, j := range ids {
				v = append(v, map[string]any{"cell": int64(j), "elevation": seen[k][z]})
			}
			rows = append(rows, map[string]any{"receiver": t133ID(k), "local_assignment": v})
		}
		out = append(out, map[string]any{"cell": int64(i), "missing": false, "necessary": len(rows) == 1, "possibilities": rows})
	}
	return map[string]any{"height": int64(g.h), "width": int64(g.w), "cells": out}, nil
}
