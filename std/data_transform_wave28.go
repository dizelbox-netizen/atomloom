package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerDataTransformWave28(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.sweep_keyed_interval_memberships_int", Version: "1.0.0", Inputs: al.Ports{"intervals": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: sweepKeyedIntervalMemberships},
		{Descriptor: al.Spec{Name: "records.overlay_keyed_interval_priorities_int", Version: "1.0.0", Inputs: al.Ports{"intervals": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: overlayKeyedIntervalPriorities},
		{Descriptor: al.Spec{Name: "records.full_join_keyed_interval_timelines_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: fullJoinKeyedIntervalTimelines},
		{Descriptor: al.Spec{Name: "records.match_keyed_timed_event_patterns_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "pattern": al.Array, "max_gap": al.Int, "max_span": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: matchKeyedTimedEventPatterns},
		{Descriptor: al.Spec{Name: "records.group_time_weighted_categories_int", Version: "1.0.0", Inputs: al.Ports{"intervals": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupTimeWeightedCategories},
		{Descriptor: al.Spec{Name: "records.fold_grouped_state_machine", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "transitions": al.Records, "initial": al.String}, Output: al.Records, Effect: al.Pure}, Apply: foldGroupedStateMachine},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave28Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave28Scalar(v any) (string, error) {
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

type wave28Interval struct {
	k              string
	s, e, priority int64
	i              int
	v              any
	wire           string
}

func wave28Intervals(ctx context.Context, raw any, extra string) ([]wave28Interval, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, e
	}
	out := make([]wave28Interval, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		n := 3
		if extra != "" {
			n++
		}
		if len(r) != n {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		s, p := r["start"].(int64)
		z, q := r["end"].(int64)
		if !p || !q || s >= z {
			return nil, al.Reject(al.Invalid)
		}
		x := wave28Interval{k: k, s: s, e: z, i: i}
		if extra == "priority" {
			v, p := r["priority"].(int64)
			if !p {
				return nil, al.Reject(al.Invalid)
			}
			x.priority = v
		} else if extra == "value" {
			v, p := r["value"]
			if !p {
				return nil, al.Reject(al.Invalid)
			}
			w, e := wave28Scalar(v)
			if e != nil {
				return nil, e
			}
			x.v = v
			x.wire = w
		}
		out = append(out, x)
	}
	return out, nil
}

type wave28Segment struct {
	k      string
	s, e   int64
	active []int
}

func wave28Sweep(ctx context.Context, rows []wave28Interval) ([]wave28Segment, error) {
	type event struct {
		k     string
		t     int64
		i     int
		start bool
	}
	events := make([]event, 0, len(rows)*2)
	for _, r := range rows {
		events = append(events, event{r.k, r.s, r.i, true}, event{r.k, r.e, r.i, false})
	}
	sort.Slice(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if a.k != b.k {
			return a.k < b.k
		}
		return a.t < b.t
	})
	active := map[int]bool{}
	out := make([]wave28Segment, 0)
	refs := 0
	for i := 0; i < len(events); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := events[i]
		j := i
		for j < len(events) && events[j].k == x.k && events[j].t == x.t {
			ev := events[j]
			if ev.start {
				active[ev.i] = true
			} else {
				delete(active, ev.i)
			}
			j++
		}
		if j < len(events) && events[j].k == x.k && len(active) > 0 {
			refs += len(active)
			if refs > 32768 || len(out) == 4096 {
				return nil, al.Reject(al.Limit)
			}
			ids := make([]int, 0, len(active))
			for id := range active {
				ids = append(ids, id)
			}
			sort.Ints(ids)
			out = append(out, wave28Segment{x.k, x.t, events[j].t, ids})
		}
		i = j
	}
	return out, nil
}
func sweepKeyedIntervalMemberships(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave28Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave28Intervals(ctx, in["intervals"], "")
	if e != nil {
		return nil, e
	}
	segments, e := wave28Sweep(ctx, rows)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(segments))
	for _, s := range segments {
		ids := make([]any, len(s.active))
		for i, id := range s.active {
			ids[i] = int64(id)
		}
		out = append(out, al.Inputs{"key": s.k, "start": s.s, "end": s.e, "ordinals": ids})
	}
	return wave12Finish(ctx, out)
}
func overlayKeyedIntervalPriorities(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave28Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave28Intervals(ctx, in["intervals"], "priority")
	if e != nil {
		return nil, e
	}
	segments, e := wave28Sweep(ctx, rows)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(segments))
	for _, s := range segments {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best := s.active[0]
		count := 0
		for _, i := range s.active {
			if rows[i].priority > rows[best].priority {
				best = i
				count = 1
			} else if rows[i].priority == rows[best].priority {
				count++
			}
		}
		var winner any
		if count == 1 {
			winner = int64(best)
		}
		out = append(out, al.Inputs{"key": s.k, "start": s.s, "end": s.e, "winner_ordinal": winner, "priority": rows[best].priority, "top_count": int64(count)})
	}
	return wave12Finish(ctx, out)
}
func wave28Disjoint(rows []wave28Interval) bool {
	copyRows := append([]wave28Interval{}, rows...)
	sort.Slice(copyRows, func(i, j int) bool {
		a, b := copyRows[i], copyRows[j]
		if a.k != b.k {
			return a.k < b.k
		}
		return a.s < b.s
	})
	for i := 1; i < len(copyRows); i++ {
		a, b := copyRows[i-1], copyRows[i]
		if a.k == b.k && b.s < a.e {
			return false
		}
	}
	return true
}
func fullJoinKeyedIntervalTimelines(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave28Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := wave28Intervals(ctx, in["left"], "")
	if e != nil {
		return nil, e
	}
	b, e := wave28Intervals(ctx, in["right"], "")
	if e != nil {
		return nil, e
	}
	if !wave28Disjoint(a) || !wave28Disjoint(b) {
		return nil, al.Reject(al.Conflict)
	}
	rows := append([]wave28Interval{}, a...)
	for _, r := range b {
		r.i += len(a)
		rows = append(rows, r)
	}
	segments, e := wave28Sweep(ctx, rows)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(segments))
	for _, s := range segments {
		var l, r any
		for _, id := range s.active {
			if id < len(a) {
				l = int64(id)
			} else {
				r = int64(id - len(a))
			}
		}
		out = append(out, al.Inputs{"key": s.k, "start": s.s, "end": s.e, "left_ordinal": l, "right_ordinal": r})
	}
	return wave12Finish(ctx, out)
}
func matchKeyedTimedEventPatterns(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave28Start(ctx, in, 4); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	raw, ok := in["pattern"].([]any)
	gap, p := in["max_gap"].(int64)
	span, q := in["max_span"].(int64)
	if !ok || !p || !q || gap < 0 || span < 0 || len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 8 {
		return nil, al.Reject(al.Limit)
	}
	pattern := make([]string, len(raw))
	for i, v := range raw {
		s, e := wave12Text(v)
		if e != nil {
			return nil, e
		}
		pattern[i] = s
	}
	type event struct {
		i     int64
		t     int64
		token string
	}
	groups := map[string][]event{}
	order := make([]string, 0)
	for i, raw := range rows {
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
		token, e := wave12Text(r["token"])
		if e != nil {
			return nil, e
		}
		t, ok := r["at"].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		g := groups[k]
		if len(g) == 0 {
			order = append(order, k)
		} else if t < g[len(g)-1].t {
			return nil, al.Reject(al.Invalid)
		}
		groups[k] = append(g, event{int64(i), t, token})
	}
	out := make([]any, 0)
	work := 0
	for _, k := range order {
		g := groups[k]
		for i, x := range g {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if x.token != pattern[0] {
				continue
			}
			path := []any{x.i}
			var dfs func(int, int) (bool, error)
			dfs = func(previous, depth int) (bool, error) {
				if depth == len(pattern) {
					return true, nil
				}
				for j := previous + 1; j < len(g); j++ {
					if ctx.Err() != nil {
						return false, al.Reject(al.Canceled)
					}
					work++
					if work > 1<<20 {
						return false, al.Reject(al.Limit)
					}
					y := g[j]
					if uint64(y.t)-uint64(g[previous].t) > uint64(gap) || uint64(y.t)-uint64(x.t) > uint64(span) {
						break
					}
					if y.token != pattern[depth] {
						continue
					}
					path = append(path, y.i)
					ok, e := dfs(j, depth+1)
					if e != nil {
						return false, e
					}
					if ok {
						return true, nil
					}
					path = path[:len(path)-1]
				}
				return false, nil
			}
			ok, e := dfs(i, 1)
			if e != nil {
				return nil, e
			}
			if ok {
				out = append(out, al.Inputs{"key": k, "ordinals": path})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].(al.Inputs)["ordinals"].([]any)[0].(int64) < out[j].(al.Inputs)["ordinals"].([]any)[0].(int64)
	})
	return wave12Finish(ctx, out)
}
func groupTimeWeightedCategories(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave28Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave28Intervals(ctx, in["intervals"], "value")
	if e != nil {
		return nil, e
	}
	if !wave28Disjoint(rows) {
		return nil, al.Reject(al.Conflict)
	}
	type key struct{ k, w string }
	type group struct {
		v        any
		duration *big.Int
		count    int64
	}
	groups := map[key]*group{}
	order := make([]key, 0)
	for _, x := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := key{x.k, x.wire}
		g := groups[k]
		if g == nil {
			g = &group{x.v, new(big.Int), 0}
			groups[k] = g
			order = append(order, k)
		}
		g.count++
		g.duration.Add(g.duration, new(big.Int).Sub(big.NewInt(x.e), big.NewInt(x.s)))
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		g := groups[k]
		out = append(out, al.Inputs{"key": k.k, "value": g.v, "duration": g.duration.String(), "interval_count": g.count})
	}
	return wave12Finish(ctx, out)
}
func foldGroupedStateMachine(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave28Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	trans, e := wave12Rows(in["transitions"])
	if e != nil {
		return nil, e
	}
	initial, e := wave12Text(in["initial"])
	if e != nil {
		return nil, e
	}
	type key struct{ s, event string }
	m := map[key]string{}
	for _, raw := range trans {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		s, e := wave12Text(r["state"])
		if e != nil {
			return nil, e
		}
		ev, e := wave12Text(r["event"])
		if e != nil {
			return nil, e
		}
		n, e := wave12Text(r["next"])
		if e != nil {
			return nil, e
		}
		k := key{s, ev}
		if _, p := m[k]; p {
			return nil, al.Reject(al.Conflict)
		}
		m[k] = n
	}
	states := map[string]string{}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		ev, e := wave12Text(r["event"])
		if e != nil {
			return nil, e
		}
		s, p := states[k]
		if !p {
			s = initial
		}
		n, p := m[key{s, ev}]
		if !p {
			return nil, al.Reject(al.Conflict)
		}
		states[k] = n
		out = append(out, al.Inputs{"ordinal": int64(i), "key": k, "before": s, "after": n, "changed": s != n})
	}
	return wave12Finish(ctx, out)
}
