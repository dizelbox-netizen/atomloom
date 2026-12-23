package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
)

func registerExactOperationalTraces(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.replay_blocked_tandem_int", al.Ports{"durations": al.Array}, al.Records, opsBlockedTandem},
		{"optimization.true_grid_regions", al.Ports{"grid": al.Array}, al.Records, opsGridRegions},
		{"metrics.audit_weighted_service_prefix_int", al.Ports{"weights": al.Array, "work": al.Records}, al.Records, opsWeightedPrefix},
		{"optimization.layout_aligned_power_of_two_blocks_int", al.Ports{"sizes": al.Array, "base": al.Int}, al.Object, opsAlignedLayout},
		{"optimization.minimize_cyclic_aggregate_peak_int", al.Ports{"base": al.Array, "shifted": al.Array}, al.Object, opsCyclicPeak},
		{"optimization.maximum_disjoint_pairs_under_sum_int", al.Ports{"values": al.Array, "limit": al.Int}, al.Records, opsDisjointPairs},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: op.out, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := op.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return v, e
		}}); e != nil {
			return e
		}
	}
	return nil
}

func opsTraceInts(raw []any, maxItems int, positive bool) ([]int64, error) {
	if len(raw) > maxItems {
		return nil, al.Reject(al.Limit)
	}
	out := make([]int64, len(raw))
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok || positive && n <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = n
	}
	return out, nil
}

func opsBlockedTandem(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["durations"].([]any)
	if len(raw) > 64 {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) == 0 {
		return []any{}, nil
	}
	rows := [][]int64{}
	width := 0
	for _, v := range raw {
		row, ok := v.([]any)
		if !ok {
			return bad()
		}
		p, e := opsTraceInts(row, 8, true)
		if e != nil {
			return nil, e
		}
		if len(p) == 0 || width > 0 && len(p) != width {
			return bad()
		}
		width = len(p)
		rows = append(rows, p)
	}
	previous := make([]big.Int, width)
	out := []any{}
	for i, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		current := make([]big.Int, width)
		for j, p := range row {
			start := &previous[j]
			if j > 0 && current[j-1].Cmp(start) > 0 {
				start = &current[j-1]
			}
			var complete big.Int
			complete.Add(start, big.NewInt(p))
			departure := &current[j]
			departure.Set(&complete)
			if j+1 < width && previous[j+1].Cmp(departure) > 0 {
				departure.Set(&previous[j+1])
			}
			out = append(out, al.Inputs{"job": int64(i), "stage": int64(j), "start_decimal": start.String(), "complete_decimal": complete.String(), "departure_decimal": departure.String()})
		}
		previous = current
	}
	return out, nil
}

func opsGridRegions(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["grid"].([]any)
	if len(raw) > 40 {
		return nil, al.Reject(al.Limit)
	}
	grid := [][]bool{}
	width := -1
	for _, v := range raw {
		row, ok := v.([]any)
		if !ok || width >= 0 && len(row) != width {
			return bad()
		}
		if len(row) > 40 {
			return nil, al.Reject(al.Limit)
		}
		width = len(row)
		b := make([]bool, width)
		for i, x := range row {
			bit, ok := x.(bool)
			if !ok {
				return bad()
			}
			b[i] = bit
		}
		grid = append(grid, b)
	}
	type point struct{ y, x int }
	steps := [4]point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	seen := map[point]bool{}
	out := []any{}
	for y, row := range grid {
		for x, b := range row {
			p := point{y, x}
			if !b || seen[p] {
				continue
			}
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			seen[p] = true
			queue := []point{p}
			top, left, bottom, right := y, x, y+1, x+1
			area, perimeter := int64(0), int64(0)
			for len(queue) > 0 {
				v := queue[0]
				queue = queue[1:]
				area++
				top = min(top, v.y)
				left = min(left, v.x)
				bottom = max(bottom, v.y+1)
				right = max(right, v.x+1)
				for _, d := range steps {
					w := point{v.y + d.y, v.x + d.x}
					if w.y < 0 || w.y >= len(grid) || w.x < 0 || w.x >= width || !grid[w.y][w.x] {
						perimeter++
						continue
					}
					if !seen[w] {
						seen[w] = true
						queue = append(queue, w)
					}
				}
			}
			out = append(out, al.Inputs{"top": int64(top), "left": int64(left), "bottom": int64(bottom), "right": int64(right), "cells": area, "perimeter": perimeter})
		}
	}
	return out, nil
}

func opsWeightedPrefix(ctx context.Context, in al.Inputs) (any, error) {
	w, e := opsTraceInts(in["weights"].([]any), 64, true)
	if e != nil {
		return nil, e
	}
	raw := in["work"].([]any)
	if len(raw) > 512 {
		return nil, al.Reject(al.Limit)
	}
	type item struct {
		owner int
		units int64
	}
	work := []item{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		owner, a := r["owner"].(int64)
		units, b := r["units"].(int64)
		if !a || !b || owner < 0 || owner >= int64(len(w)) || units <= 0 {
			return bad()
		}
		work = append(work, item{int(owner), units})
	}
	var sw, total big.Int
	for _, v := range w {
		sw.Add(&sw, big.NewInt(v))
	}
	serviced := make([]big.Int, len(w))
	minimum := make([]big.Int, len(w))
	maximum := make([]big.Int, len(w))
	atMin := make([]int, len(w))
	atMax := make([]int, len(w))
	for i, item := range work {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := big.NewInt(item.units)
		total.Add(&total, v)
		q := &serviced[item.owner]
		q.Add(q, v)
		for j, weight := range w {
			var delta, want big.Int
			delta.Mul(&serviced[j], &sw)
			want.Mul(&total, big.NewInt(weight))
			delta.Sub(&delta, &want)
			if delta.Cmp(&minimum[j]) < 0 {
				minimum[j].Set(&delta)
				atMin[j] = i + 1
			}
			if delta.Cmp(&maximum[j]) > 0 {
				maximum[j].Set(&delta)
				atMax[j] = i + 1
			}
		}
	}
	out := []any{}
	for i := range w {
		var lo, hi big.Rat
		lo.SetFrac(&minimum[i], &sw)
		hi.SetFrac(&maximum[i], &sw)
		out = append(out, al.Inputs{"owner": int64(i), "min_rational": lo.RatString(), "min_prefix": int64(atMin[i]), "max_rational": hi.RatString(), "max_prefix": int64(atMax[i])})
	}
	return out, nil
}

func opsAlignedLayout(ctx context.Context, in al.Inputs) (any, error) {
	a, e := opsTraceInts(in["sizes"].([]any), 128, true)
	if e != nil {
		return nil, e
	}
	base := in["base"].(int64)
	if base < 0 {
		return bad()
	}
	ord := []int{}
	for i, n := range a {
		if n&(n-1) != 0 {
			return bad()
		}
		ord = append(ord, i)
	}
	slices.SortFunc(ord, func(i, j int) int {
		if a[i] > a[j] {
			return -1
		}
		if a[i] < a[j] {
			return 1
		}
		return i - j
	})
	at := big.NewInt(base)
	out := []any{}
	for _, i := range ord {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		size := big.NewInt(a[i])
		var rem big.Int
		rem.Mod(at, size)
		if rem.Sign() != 0 {
			rem.Sub(size, &rem)
			at.Add(at, &rem)
		}
		start := at.String()
		at.Add(at, size)
		out = append(out, al.Inputs{"ordinal": int64(i), "size": a[i], "offset_decimal": start})
	}
	return al.Inputs{"end_decimal": at.String(), "blocks": out}, nil
}

func opsCyclicPeak(ctx context.Context, in al.Inputs) (any, error) {
	a, e := opsTraceInts(in["base"].([]any), 256, false)
	if e != nil {
		return nil, e
	}
	b, e := opsTraceInts(in["shifted"].([]any), 256, false)
	if e != nil {
		return nil, e
	}
	if len(a) != len(b) || len(a) == 0 {
		return bad()
	}
	var optimum big.Int
	best, peakAt := 0, 0
	for k := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var peak big.Int
		highest := 0
		for i, v := range a {
			var hit big.Int
			hit.Add(big.NewInt(v), big.NewInt(b[(i+k)%len(b)]))
			if i == 0 || hit.Cmp(&peak) > 0 {
				peak.Set(&hit)
				highest = i
			}
		}
		if k == 0 || peak.Cmp(&optimum) < 0 {
			optimum.Set(&peak)
			best = k
			peakAt = highest
		}
	}
	return al.Inputs{"shift": int64(best), "peak_at": int64(peakAt), "peak_decimal": optimum.String()}, nil
}

func opsDisjointPairs(ctx context.Context, in al.Inputs) (any, error) {
	a, e := opsTraceInts(in["values"].([]any), 1024, false)
	if e != nil {
		return nil, e
	}
	limit := big.NewInt(in["limit"].(int64))
	ord := []int{}
	for i := range a {
		ord = append(ord, i)
	}
	slices.SortFunc(ord, func(i, j int) int {
		if a[i] < a[j] {
			return -1
		}
		if a[i] > a[j] {
			return 1
		}
		return i - j
	})
	out := []any{}
	for i, j := 0, len(ord)-1; i < j; j-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p, q := ord[i], ord[j]
		var total big.Int
		total.Add(big.NewInt(a[p]), big.NewInt(a[q]))
		if total.Cmp(limit) <= 0 {
			out = append(out, al.Inputs{"left": int64(min(p, q)), "right": int64(max(p, q))})
			i++
		}
	}
	return out, nil
}
