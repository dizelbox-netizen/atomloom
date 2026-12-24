package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerDataTransformWave43(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.group_trace_service_occupancy_int", Version: "1.0.0", Inputs: al.Ports{"spans": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupTraceServiceOccupancy},
		{Descriptor: al.Spec{Name: "records.group_trace_service_edge_profiles_int", Version: "1.0.0", Inputs: al.Ports{"spans": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupTraceServiceEdgeProfiles},
		{Descriptor: al.Spec{Name: "records.find_trace_sibling_overlaps_int", Version: "1.0.0", Inputs: al.Ports{"spans": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: findTraceSiblingOverlaps},
		{Descriptor: al.Spec{Name: "records.materialize_trace_leaf_paths_int", Version: "1.0.0", Inputs: al.Ports{"spans": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: materializeTraceLeafPaths},
		{Descriptor: al.Spec{Name: "records.group_trace_operation_profiles_int", Version: "1.0.0", Inputs: al.Ports{"spans": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupTraceOperationProfiles},
		{Descriptor: al.Spec{Name: "records.compare_trace_service_overlap_int", Version: "1.0.0", Inputs: al.Ports{"spans": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: compareTraceServiceOverlap},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

type wave43Interval struct{ start, end int64 }
type wave43Span struct {
	trace, id, service, op string
	parentID               string
	parent                 int
	iv                     wave43Interval
}
type wave43Key struct{ a, b string }

func wave43Read(ctx context.Context, in al.Inputs) ([]wave43Span, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if e := wave12Cap(in); e != nil {
		return nil, e
	}
	raw, e := wave12Rows(in["spans"])
	if e != nil {
		return nil, e
	}
	if len(raw) > 512 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]wave43Span, 0, len(raw))
	index := map[wave43Key]int{}
	for i, x := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := x.(al.Inputs)
		trace, e := wave12Text(r["trace_id"])
		if e != nil {
			return nil, e
		}
		id, e := wave12Text(r["span_id"])
		if e != nil {
			return nil, e
		}
		service, e := wave12Text(r["service"])
		if e != nil {
			return nil, e
		}
		op, e := wave12Text(r["operation"])
		if e != nil {
			return nil, e
		}
		p, ok := r["parent_id"]
		a, ok2 := r["start"].(int64)
		b, ok3 := r["end"].(int64)
		if len(r) != 7 || !ok || !ok2 || !ok3 || a >= b {
			return nil, al.Reject(al.Invalid)
		}
		pid := ""
		if p != nil {
			pid, e = wave12Text(p)
			if e != nil {
				return nil, e
			}
		}
		k := wave43Key{trace, id}
		if _, ok := index[k]; ok {
			return nil, al.Reject(al.Conflict)
		}
		index[k] = i
		out = append(out, wave43Span{trace, id, service, op, pid, -1, wave43Interval{a, b}})
	}
	for i, r := range out {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if r.parentID == "" {
			continue
		}
		j, ok := index[wave43Key{r.trace, r.parentID}]
		if !ok || j == i || out[j].iv.start > r.iv.start || out[j].iv.end < r.iv.end {
			return nil, al.Reject(al.Invalid)
		}
		out[i].parent = j
	}
	marks := make([]uint8, len(out))
	for i := range out {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := i
		for j >= 0 && marks[j] == 0 {
			marks[j] = 1
			j = out[j].parent
		}
		if j >= 0 && marks[j] == 1 {
			return nil, al.Reject(al.Invalid)
		}
		for j = i; j >= 0 && marks[j] == 1; j = out[j].parent {
			marks[j] = 2
		}
	}
	return out, nil
}
func wave43Duration(iv wave43Interval) *big.Int {
	return new(big.Int).Sub(big.NewInt(iv.end), big.NewInt(iv.start))
}
func wave43Union(xs []wave43Interval) []wave43Interval {
	a := append([]wave43Interval{}, xs...)
	sort.Slice(a, func(i, j int) bool { return a[i].start < a[j].start || a[i].start == a[j].start && a[i].end < a[j].end })
	out := make([]wave43Interval, 0, len(a))
	for _, x := range a {
		if len(out) == 0 || x.start > out[len(out)-1].end {
			out = append(out, x)
		} else {
			out[len(out)-1].end = max(out[len(out)-1].end, x.end)
		}
	}
	return out
}
func wave43Sum(xs []wave43Interval) *big.Int {
	sum := new(big.Int)
	for _, iv := range xs {
		sum.Add(sum, wave43Duration(iv))
	}
	return sum
}
func wave43Peak(xs []wave43Interval) int64 {
	delta := map[int64]int64{}
	for _, x := range xs {
		delta[x.start]++
		delta[x.end]--
	}
	ticks := make([]int64, 0, len(delta))
	for t := range delta {
		ticks = append(ticks, t)
	}
	sort.Slice(ticks, func(i, j int) bool { return ticks[i] < ticks[j] })
	var active, peak int64
	for _, t := range ticks {
		active += delta[t]
		peak = max(peak, active)
	}
	return peak
}
func wave43ServiceGroups(rows []wave43Span) (map[wave43Key][]wave43Interval, []wave43Key) {
	groups := map[wave43Key][]wave43Interval{}
	order := make([]wave43Key, 0)
	for _, r := range rows {
		k := wave43Key{r.trace, r.service}
		if len(groups[k]) == 0 {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r.iv)
	}
	return groups, order
}
func groupTraceServiceOccupancy(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := wave43Read(ctx, in)
	if e != nil {
		return nil, e
	}
	groups, order := wave43ServiceGroups(rows)
	out := make([]any, 0, len(order))
	for _, k := range order {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		xs := groups[k]
		out = append(out, al.Inputs{"trace_id": k.a, "service": k.b, "span_count": int64(len(xs)), "busy_ticks": wave43Sum(wave43Union(xs)).String(), "span_ticks": wave43Sum(xs).String(), "peak_concurrent": wave43Peak(xs)})
	}
	return wave12Finish(ctx, out)
}

type wave43Profile struct {
	count       int64
	sum, lo, hi *big.Int
	traces      map[string]bool
}

func wave43Add(g *wave43Profile, r wave43Span) {
	v := wave43Duration(r.iv)
	g.count++
	g.sum.Add(g.sum, v)
	g.traces[r.trace] = true
	if g.lo == nil || v.Cmp(g.lo) < 0 {
		g.lo = v
	}
	if g.hi == nil || v.Cmp(g.hi) > 0 {
		g.hi = v
	}
}
func wave43Profiles(ctx context.Context, in al.Inputs, edges bool) (any, error) {
	rows, e := wave43Read(ctx, in)
	if e != nil {
		return nil, e
	}
	groups := map[wave43Key]*wave43Profile{}
	order := make([]wave43Key, 0)
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := wave43Key{r.service, r.op}
		if edges {
			if r.parent < 0 || rows[r.parent].service == r.service {
				continue
			}
			k = wave43Key{rows[r.parent].service, r.service}
		}
		g := groups[k]
		if g == nil {
			g = &wave43Profile{sum: new(big.Int), traces: map[string]bool{}}
			groups[k] = g
			order = append(order, k)
		}
		wave43Add(g, r)
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		g := groups[k]
		v := al.Inputs{"count": g.count, "trace_count": int64(len(g.traces)), "sum_ticks": g.sum.String(), "min_ticks": g.lo.String(), "max_ticks": g.hi.String()}
		if edges {
			v["parent_service"], v["child_service"] = k.a, k.b
		} else {
			v["service"], v["operation"] = k.a, k.b
		}
		out = append(out, v)
	}
	return wave12Finish(ctx, out)
}
func groupTraceServiceEdgeProfiles(ctx context.Context, in al.Inputs) (any, error) {
	return wave43Profiles(ctx, in, true)
}
func groupTraceOperationProfiles(ctx context.Context, in al.Inputs) (any, error) {
	return wave43Profiles(ctx, in, false)
}
func findTraceSiblingOverlaps(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := wave43Read(ctx, in)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	for i, a := range rows {
		if a.parent < 0 {
			continue
		}
		for j := i + 1; j < len(rows); j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			b := rows[j]
			if a.parent != b.parent {
				continue
			}
			lo, hi := max(a.iv.start, b.iv.start), min(a.iv.end, b.iv.end)
			if lo >= hi {
				continue
			}
			if len(out) >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"trace_id": a.trace, "parent_id": a.parentID, "left_ordinal": int64(i), "right_ordinal": int64(j), "start": lo, "end": hi, "overlap_ticks": wave43Duration(wave43Interval{lo, hi}).String()})
		}
	}
	return wave12Finish(ctx, out)
}
func materializeTraceLeafPaths(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := wave43Read(ctx, in)
	if e != nil {
		return nil, e
	}
	child := make([]bool, len(rows))
	for _, r := range rows {
		if r.parent >= 0 {
			child[r.parent] = true
		}
	}
	out := make([]any, 0)
	work := 0
	for i, r := range rows {
		if child[i] {
			continue
		}
		path := make([]int, 0)
		for j := i; j >= 0; j = rows[j].parent {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			work++
			if work > 32768 {
				return nil, al.Reject(al.Limit)
			}
			path = append(path, j)
		}
		ids, services, ops := make([]any, 0, len(path)), make([]any, 0, len(path)), make([]any, 0, len(path))
		for j := len(path) - 1; j >= 0; j-- {
			s := rows[path[j]]
			ids = append(ids, s.id)
			services = append(services, s.service)
			ops = append(ops, s.op)
		}
		out = append(out, al.Inputs{"trace_id": r.trace, "leaf_ordinal": int64(i), "span_ids": ids, "services": services, "operations": ops})
	}
	return wave12Finish(ctx, out)
}
func compareTraceServiceOverlap(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := wave43Read(ctx, in)
	if e != nil {
		return nil, e
	}
	groups, order := wave43ServiceGroups(rows)
	unions := map[wave43Key][]wave43Interval{}
	totals := map[wave43Key]*big.Int{}
	for _, k := range order {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		u := wave43Union(groups[k])
		unions[k] = u
		totals[k] = wave43Sum(u)
	}
	out := make([]any, 0)
	work := 0
	for i, a := range order {
		for j := i + 1; j < len(order); j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			b := order[j]
			if a.a != b.a {
				continue
			}
			if len(out) >= 4096 {
				return nil, al.Reject(al.Limit)
			}
			x, y := unions[a], unions[b]
			common := new(big.Int)
			u, v := 0, 0
			for u < len(x) && v < len(y) {
				work++
				if work > 1048576 {
					return nil, al.Reject(al.Limit)
				}
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				lo, hi := max(x[u].start, y[v].start), min(x[u].end, y[v].end)
				if lo < hi {
					common.Add(common, wave43Duration(wave43Interval{lo, hi}))
				}
				if x[u].end < y[v].end {
					u++
				} else {
					v++
				}
			}
			out = append(out, al.Inputs{"trace_id": a.a, "left_service": a.b, "right_service": b.b, "both_ticks": common.String(), "left_only_ticks": new(big.Int).Sub(totals[a], common).String(), "right_only_ticks": new(big.Int).Sub(totals[b], common).String()})
		}
	}
	return wave12Finish(ctx, out)
}
