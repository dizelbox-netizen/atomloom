package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
)

func registerDataTransformWave38(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.match_keyed_rectangle_points_int", Version: "1.0.0", Inputs: al.Ports{"rectangles": al.Records, "points": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: matchKeyedRectanglePoints},
		{Descriptor: al.Spec{Name: "records.intersect_keyed_rectangles_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: intersectKeyedRectangles},
		{Descriptor: al.Spec{Name: "records.subtract_keyed_rectangles_int", Version: "1.0.0", Inputs: al.Ports{"subjects": al.Records, "cutters": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: subtractKeyedRectangles},
		{Descriptor: al.Spec{Name: "records.materialize_keyed_rectangle_cells_int", Version: "1.0.0", Inputs: al.Ports{"rectangles": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: materializeKeyedRectangleCells},
		{Descriptor: al.Spec{Name: "records.group_rectangle_depth_area_int", Version: "1.0.0", Inputs: al.Ports{"rectangles": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupRectangleDepthArea},
		{Descriptor: al.Spec{Name: "records.compare_keyed_rectangle_coverage_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: compareKeyedRectangleCoverage},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave38Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}

type wave38Rect struct {
	key                     string
	x0, x1, y0, y1, ordinal int64
	side                    bool
}

func wave38Read(ctx context.Context, v any, side bool) ([]wave38Rect, error) {
	rows, e := wave12Rows(v)
	if e != nil {
		return nil, e
	}
	if len(rows) > 128 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]wave38Rect, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		a, ok := r["x0"].(int64)
		b, ok2 := r["x1"].(int64)
		c, ok3 := r["y0"].(int64)
		d, ok4 := r["y1"].(int64)
		if len(r) != 5 || !ok || !ok2 || !ok3 || !ok4 || a >= b || c >= d {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, wave38Rect{k, a, b, c, d, int64(i), side})
	}
	return out, nil
}
func wave38Contains(r wave38Rect, x, y int64) bool {
	return r.x0 <= x && x < r.x1 && r.y0 <= y && y < r.y1
}
func wave38Intersect(a, b wave38Rect) (wave38Rect, bool) {
	r := wave38Rect{key: a.key, x0: max(a.x0, b.x0), x1: min(a.x1, b.x1), y0: max(a.y0, b.y0), y1: min(a.y1, b.y1), ordinal: a.ordinal, side: a.side}
	return r, a.key == b.key && r.x0 < r.x1 && r.y0 < r.y1
}
func wave38Wire(r wave38Rect) al.Inputs {
	return al.Inputs{"key": r.key, "x0": r.x0, "x1": r.x1, "y0": r.y0, "y1": r.y1}
}
func wave38Area(r wave38Rect) *big.Int {
	x := new(big.Int).Sub(big.NewInt(r.x1), big.NewInt(r.x0))
	y := new(big.Int).Sub(big.NewInt(r.y1), big.NewInt(r.y0))
	return x.Mul(x, y)
}
func matchKeyedRectanglePoints(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave38Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rects, e := wave38Read(ctx, in["rectangles"], false)
	if e != nil {
		return nil, e
	}
	points, e := wave12Rows(in["points"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(points))
	hits := 0
	for i, raw := range points {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := raw.(al.Inputs)
		k, e := wave12Text(p["key"])
		if e != nil {
			return nil, e
		}
		x, ok := p["x"].(int64)
		y, ok2 := p["y"].(int64)
		if len(p) != 3 || !ok || !ok2 {
			return nil, al.Reject(al.Invalid)
		}
		matches := make([]any, 0)
		known := false
		for _, r := range rects {
			if r.key == k {
				known = true
				if wave38Contains(r, x, y) {
					matches = append(matches, r.ordinal)
					hits++
					if hits > 32768 {
						return nil, al.Reject(al.Limit)
					}
				}
			}
		}
		status := "unknown_key"
		if known {
			status = "gap"
		}
		if len(matches) > 0 {
			status = "matched"
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "key": k, "matches": matches, "status": status})
	}
	return wave12Finish(ctx, out)
}
func intersectKeyedRectangles(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave38Start(ctx, in, 2); e != nil {
		return nil, e
	}
	left, e := wave38Read(ctx, in["left"], false)
	if e != nil {
		return nil, e
	}
	right, e := wave38Read(ctx, in["right"], true)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	for _, a := range left {
		for _, b := range right {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r, ok := wave38Intersect(a, b)
			if !ok {
				continue
			}
			if len(out) >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			v := wave38Wire(r)
			v["left_ordinal"], v["right_ordinal"] = a.ordinal, b.ordinal
			out = append(out, v)
		}
	}
	return wave12Finish(ctx, out)
}
func wave38Grid(ctx context.Context, rs []wave38Rect, work *int, visit func(wave38Rect, []wave38Rect) error) error {
	if len(rs) == 0 {
		return nil
	}
	xs, ys := make([]int64, 0, 2*len(rs)), make([]int64, 0, 2*len(rs))
	for _, r := range rs {
		xs = append(xs, r.x0, r.x1)
		ys = append(ys, r.y0, r.y1)
	}
	slices.Sort(xs)
	xs = slices.Compact(xs)
	slices.Sort(ys)
	ys = slices.Compact(ys)
	cells := (len(xs) - 1) * (len(ys) - 1)
	if cells*len(rs) > 1048576-*work {
		return al.Reject(al.Limit)
	}
	*work += cells * len(rs)
	for i := 1; i < len(xs); i++ {
		for j := 1; j < len(ys); j++ {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			r := wave38Rect{key: rs[0].key, x0: xs[i-1], x1: xs[i], y0: ys[j-1], y1: ys[j]}
			matching := make([]wave38Rect, 0)
			for _, s := range rs {
				if wave38Contains(s, r.x0, r.y0) {
					matching = append(matching, s)
				}
			}
			if len(matching) > 0 {
				if e := visit(r, matching); e != nil {
					return e
				}
			}
		}
	}
	return nil
}
func subtractKeyedRectangles(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave38Start(ctx, in, 2); e != nil {
		return nil, e
	}
	subjects, e := wave38Read(ctx, in["subjects"], false)
	if e != nil {
		return nil, e
	}
	cutters, e := wave38Read(ctx, in["cutters"], true)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	work := 0
	for _, s := range subjects {
		rs := []wave38Rect{s}
		for _, c := range cutters {
			if r, ok := wave38Intersect(c, s); ok {
				rs = append(rs, r)
			}
		}
		e := wave38Grid(ctx, rs, &work, func(cell wave38Rect, matching []wave38Rect) error {
			if len(matching) != 1 || matching[0].side {
				return nil
			}
			if len(out) >= 4096 {
				return al.Reject(al.Limit)
			}
			v := wave38Wire(cell)
			v["subject_ordinal"] = s.ordinal
			out = append(out, v)
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out)
}
func wave38Group(rs []wave38Rect) (map[string][]wave38Rect, []string) {
	groups := map[string][]wave38Rect{}
	keys := make([]string, 0)
	for _, r := range rs {
		if len(groups[r.key]) == 0 {
			keys = append(keys, r.key)
		}
		groups[r.key] = append(groups[r.key], r)
	}
	return groups, keys
}
func wave38Aggregate(ctx context.Context, in al.Inputs, mode string) (any, error) {
	n := 1
	field := "rectangles"
	if mode == "compare" {
		n = 2
		field = "left"
	}
	if e := wave38Start(ctx, in, n); e != nil {
		return nil, e
	}
	rs, e := wave38Read(ctx, in[field], false)
	if e != nil {
		return nil, e
	}
	if mode == "compare" {
		right, e := wave38Read(ctx, in["right"], true)
		if e != nil {
			return nil, e
		}
		rs = append(rs, right...)
	}
	groups, keys := wave38Group(rs)
	out := make([]any, 0)
	work := 0
	hits := 0
	for _, k := range keys {
		depths := map[int]*big.Int{}
		leftOnly, rightOnly, both := new(big.Int), new(big.Int), new(big.Int)
		e := wave38Grid(ctx, groups[k], &work, func(cell wave38Rect, matching []wave38Rect) error {
			switch mode {
			case "cells":
				if len(out) >= 4096 {
					return al.Reject(al.Limit)
				}
				hits += len(matching)
				if hits > 32768 {
					return al.Reject(al.Limit)
				}
				ords := make([]any, 0, len(matching))
				for _, r := range matching {
					ords = append(ords, r.ordinal)
				}
				v := wave38Wire(cell)
				v["members"] = ords
				out = append(out, v)
			case "depth":
				d := len(matching)
				if depths[d] == nil {
					depths[d] = new(big.Int)
				}
				depths[d].Add(depths[d], wave38Area(cell))
			case "compare":
				l, r := false, false
				for _, m := range matching {
					if m.side {
						r = true
					} else {
						l = true
					}
				}
				a := wave38Area(cell)
				if l && r {
					both.Add(both, a)
				} else if l {
					leftOnly.Add(leftOnly, a)
				} else {
					rightOnly.Add(rightOnly, a)
				}
			}
			return nil
		})
		if e != nil {
			return nil, e
		}
		if mode == "depth" {
			bins := make([]any, 0, len(depths))
			for d := 1; d <= len(groups[k]); d++ {
				if a := depths[d]; a != nil {
					bins = append(bins, al.Inputs{"depth": int64(d), "area": a.String()})
				}
			}
			out = append(out, al.Inputs{"key": k, "depths": bins})
		}
		if mode == "compare" {
			out = append(out, al.Inputs{"key": k, "left_only": leftOnly.String(), "right_only": rightOnly.String(), "both": both.String()})
		}
	}
	return wave12Finish(ctx, out)
}
func materializeKeyedRectangleCells(ctx context.Context, in al.Inputs) (any, error) {
	return wave38Aggregate(ctx, in, "cells")
}
func groupRectangleDepthArea(ctx context.Context, in al.Inputs) (any, error) {
	return wave38Aggregate(ctx, in, "depth")
}
func compareKeyedRectangleCoverage(ctx context.Context, in al.Inputs) (any, error) {
	return wave38Aggregate(ctx, in, "compare")
}
