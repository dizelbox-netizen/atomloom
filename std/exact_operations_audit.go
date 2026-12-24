package std

import (
	"context"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactOperationsAudit(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_terminal_vertex_separator_int", al.Ports{"weights": al.Array, "edges": al.Records, "left": al.Array, "right": al.Array}, al.Object, oaSeparator},
		{"optimization.minimum_fixed_lifetime_storage_layout_int", al.Ports{"items": al.Records}, al.Object, oaLayout},
		{"metrics.audit_polling_outage_detection_int", al.Ports{"transitions": al.Records, "polls": al.Array, "horizon": al.Int}, al.Records, oaPoll},
		{"optimization.maximum_release_deadline_reward_int", al.Ports{"jobs": al.Records, "start_tick": al.Int}, al.Object, oaReward},
		{"optimization.fixed_cycle_initial_stock_bounds_int", al.Ports{"actions": al.Records, "capacity": al.Int}, al.Object, oaCycle},
		{"records.audit_dag_completion_frontier", al.Ports{"node_count": al.Int, "arcs": al.Records, "events": al.Array}, al.Object, oaFrontier},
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

func oaInts(raw []any, cap int) ([]int64, error) {
	if len(raw) > cap {
		return nil, al.Reject(al.Limit)
	}
	out := []int64{}
	for _, v := range raw {
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, n)
	}
	return out, nil
}
func oaMask(raw []int64, n int) (int, error) {
	mask := 0
	for _, i := range raw {
		if i < 0 || i >= int64(n) || mask&(1<<i) != 0 {
			return 0, al.Reject(al.Invalid)
		}
		mask |= 1 << i
	}
	return mask, nil
}
func oaOrdinals(mask, n int) []any {
	out := []any{}
	for i := 0; i < n; i++ {
		if mask&(1<<i) != 0 {
			out = append(out, int64(i))
		}
	}
	return out
}

func oaSeparator(ctx context.Context, in al.Inputs) (any, error) {
	w, e := oaInts(in["weights"].([]any), 16)
	if e != nil {
		return nil, e
	}
	n := len(w)
	for _, v := range w {
		if v < 0 {
			return bad()
		}
	}
	a, e := oaInts(in["left"].([]any), 16)
	if e != nil {
		return nil, e
	}
	b, e := oaInts(in["right"].([]any), 16)
	if e != nil {
		return nil, e
	}
	left, e := oaMask(a, n)
	if e != nil {
		return nil, e
	}
	right, e := oaMask(b, n)
	if e != nil {
		return nil, e
	}
	if left == 0 || right == 0 || left&right != 0 {
		return bad()
	}
	edges := in["edges"].([]any)
	if len(edges) > 120 {
		return nil, al.Reject(al.Limit)
	}
	adj := make([]int, n)
	for _, v := range edges {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		i, x := r["left"].(int64)
		j, y := r["right"].(int64)
		if !x || !y || i < 0 || j < 0 || i >= int64(n) || j >= int64(n) || i == j || adj[i]&(1<<j) != 0 {
			return bad()
		}
		adj[i] |= 1 << j
		adj[j] |= 1 << i
	}
	var best big.Int
	winner := -1
	for mask := 0; mask < 1<<n; mask++ {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if mask&(left|right) != 0 {
			continue
		}
		var cost big.Int
		for i, v := range w {
			if mask&(1<<i) != 0 {
				cost.Add(&cost, big.NewInt(v))
			}
		}
		if winner >= 0 && cost.Cmp(&best) >= 0 {
			continue
		}
		seen := left
		for changed := true; changed; {
			changed = false
			for i, v := range adj {
				if seen&(1<<i) != 0 {
					newSeen := seen | (v &^ mask)
					if newSeen != seen {
						seen = newSeen
						changed = true
					}
				}
			}
		}
		if seen&right == 0 {
			winner = mask
			best.Set(&cost)
		}
	}
	if winner < 0 {
		return al.Inputs{"feasible": false, "weight_decimal": nil, "removed": nil}, nil
	}
	return al.Inputs{"feasible": true, "weight_decimal": best.String(), "removed": oaOrdinals(winner, n)}, nil
}

func oaLayout(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["items"].([]any)
	if len(raw) > 8 {
		return nil, al.Reject(al.Limit)
	}
	type item struct {
		start, end int64
		size       int
	}
	items := []item{}
	total, largest := 0, 0
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		a, x := r["start"].(int64)
		b, y := r["end"].(int64)
		s, z := r["units"].(int64)
		if !x || !y || !z || a >= b || s < 1 || s > 8 {
			return bad()
		}
		total += int(s)
		largest = max(largest, int(s))
		items = append(items, item{a, b, int(s)})
	}
	if total > 32 {
		return nil, al.Reject(al.Limit)
	}
	conflict := func(a, b item) bool { return a.start < b.end && b.start < a.end }
	for _, a := range items {
		load := 0
		for _, b := range items {
			if b.start <= a.start && a.start < b.end {
				load += b.size
			}
		}
		largest = max(largest, load)
	}
	offset := make([]int, len(items))
	visits := 0
	limited := false
	var search func(int, int) bool
	search = func(i, width int) bool {
		visits++
		if visits > 200_000 {
			limited = true
			return false
		}
		if ctx.Err() != nil {
			return false
		}
		if i == len(items) {
			return true
		}
		a := items[i]
		for x := 0; x+a.size <= width; x++ {
			valid := true
			for j, b := range items[:i] {
				if conflict(a, b) && x < offset[j]+b.size && offset[j] < x+a.size {
					valid = false
					break
				}
			}
			if valid {
				offset[i] = x
				if search(i+1, width) {
					return true
				}
				if limited || ctx.Err() != nil {
					return false
				}
			}
		}
		return false
	}
	for width := largest; width <= total; width++ {
		if search(0, width) {
			out := []any{}
			for i, v := range offset {
				out = append(out, al.Inputs{"ordinal": int64(i), "offset": int64(v)})
			}
			return al.Inputs{"width": int64(width), "placements": out}, nil
		}
		if limited {
			return nil, al.Reject(al.Limit)
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
	}
	return bad()
}

func oaPoll(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["transitions"].([]any)
	if len(raw) > 512 {
		return nil, al.Reject(al.Limit)
	}
	polls, e := oaInts(in["polls"].([]any), 1024)
	if e != nil {
		return nil, e
	}
	h := in["horizon"].(int64)
	type transition struct {
		at  int64
		bad bool
	}
	states := []transition{}
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		t, x := r["tick"].(int64)
		b, y := r["bad"].(bool)
		if !x || !y || t >= h || i > 0 && (t <= states[i-1].at || b == states[i-1].bad) {
			return bad()
		}
		states = append(states, transition{t, b})
	}
	if len(states) == 0 {
		return bad()
	}
	for i, t := range polls {
		if t < states[0].at || t >= h || i > 0 && t <= polls[i-1] {
			return bad()
		}
	}
	out := []any{}
	for i, s := range states {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !s.bad {
			continue
		}
		end := h
		if i+1 < len(states) {
			end = states[i+1].at
		}
		j, _ := slices.BinarySearch(polls, s.at)
		var detection, delay, good any
		if j < len(polls) && polls[j] < end {
			detection = polls[j]
			var dt big.Int
			dt.Sub(big.NewInt(polls[j]), big.NewInt(s.at))
			delay = dt.String()
			if i+1 < len(states) {
				k, _ := slices.BinarySearch(polls, end)
				stop := h
				if i+2 < len(states) {
					stop = states[i+2].at
				}
				if k < len(polls) && polls[k] < stop {
					good = polls[k]
				}
			}
		}
		out = append(out, al.Inputs{"onset": s.at, "observed_end": end, "left_boundary": i == 0, "right_censored": i+1 == len(states), "sampled_bad_tick": detection, "detection_delay_decimal": delay, "sampled_recovery_tick": good})
	}
	return out, nil
}

func oaReward(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["jobs"].([]any)
	if len(raw) > 8 {
		return nil, al.Reject(al.Limit)
	}
	type job struct{ release, deadline, duration, reward int64 }
	jobs := []job{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 4 {
			return bad()
		}
		a, w := r["release"].(int64)
		b, x := r["deadline"].(int64)
		d, y := r["duration"].(int64)
		reward, z := r["reward"].(int64)
		if !w || !x || !y || !z || a >= b || d <= 0 || reward < 0 {
			return bad()
		}
		jobs = append(jobs, job{a, b, d, reward})
	}
	start := in["start_tick"].(int64)
	type chosen struct {
		i          int
		start, end int64
	}
	path := []chosen{}
	best := []chosen{}
	var score big.Int
	finish := start
	var search func(int, int64, *big.Int)
	search = func(mask int, t int64, total *big.Int) {
		if ctx.Err() != nil {
			return
		}
		order := func(p []chosen) []int {
			r := []int{}
			for _, v := range p {
				r = append(r, v.i)
			}
			return r
		}
		c := total.Cmp(&score)
		if c > 0 || c == 0 && (t < finish || t == finish && slices.Compare(order(path), order(best)) < 0) {
			score.Set(total)
			best = slices.Clone(path)
			finish = t
		}
		for i, j := range jobs {
			if mask&(1<<i) != 0 {
				continue
			}
			a := max(t, j.release)
			if a >= j.deadline {
				continue
			}
			var room big.Int
			room.Sub(big.NewInt(j.deadline), big.NewInt(a))
			if room.Cmp(big.NewInt(j.duration)) < 0 {
				continue
			}
			b := a + j.duration
			path = append(path, chosen{i, a, b})
			var v big.Int
			v.Add(total, big.NewInt(j.reward))
			search(mask|(1<<i), b, &v)
			path = path[:len(path)-1]
		}
	}
	search(0, start, new(big.Int))
	out := []any{}
	for _, v := range best {
		out = append(out, al.Inputs{"job": int64(v.i), "start": v.start, "end": v.end})
	}
	return al.Inputs{"reward_decimal": score.String(), "finish": finish, "schedule": out}, nil
}

func oaCycle(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["actions"].([]any)
	if len(raw) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	capacity := in["capacity"].(int64)
	if capacity < 0 {
		return bad()
	}
	type action struct{ consume, produce int64 }
	actions := []action{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["consume"].(int64)
		b, y := r["produce"].(int64)
		if !x || !y || a < 0 || b < 0 {
			return bad()
		}
		actions = append(actions, action{a, b})
	}
	var delta, lower, gap big.Int
	upper := big.NewInt(capacity)
	for _, v := range actions {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		gap.Sub(big.NewInt(v.consume), &delta)
		if gap.Cmp(&lower) > 0 {
			lower.Set(&gap)
		}
		delta.Sub(&delta, big.NewInt(v.consume))
		delta.Add(&delta, big.NewInt(v.produce))
		gap.Sub(big.NewInt(capacity), &delta)
		if gap.Cmp(upper) < 0 {
			upper.Set(&gap)
		}
	}
	result := al.Inputs{"net_decimal": delta.String(), "repeated_feasible": false, "minimum_initial": nil, "maximum_initial": nil}
	if delta.Sign() == 0 && lower.Cmp(upper) <= 0 {
		result["repeated_feasible"] = true
		result["minimum_initial"] = lower.Int64()
		result["maximum_initial"] = upper.Int64()
	}
	return result, nil
}

func oaFrontier(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	if n64 > 16 {
		return nil, al.Reject(al.Limit)
	}
	if n64 < 0 {
		return bad()
	}
	n := int(n64)
	arcs := in["arcs"].([]any)
	if len(arcs) > 120 {
		return nil, al.Reject(al.Limit)
	}
	pred := make([]int, n)
	for _, v := range arcs {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["from"].(int64)
		b, y := r["to"].(int64)
		if !x || !y || a < 0 || b < 0 || a >= n64 || b >= n64 || a == b || pred[b]&(1<<a) != 0 {
			return bad()
		}
		pred[b] |= 1 << a
	}
	done := 0
	for changed := true; changed; {
		changed = false
		for i, p := range pred {
			if done&(1<<i) == 0 && p&^done == 0 {
				done |= 1 << i
				changed = true
			}
		}
	}
	if done != (1<<n)-1 {
		return bad()
	}
	events, e := oaInts(in["events"].([]any), 256)
	if e != nil {
		return nil, e
	}
	for _, v := range events {
		if v < 0 || v >= n64 {
			return bad()
		}
	}
	done = 0
	out := []any{}
	for i, v := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		missing := pred[v] &^ done
		status := "accepted"
		if done&(1<<v) != 0 {
			status = "duplicate"
		} else if missing != 0 {
			status = "blocked"
		} else {
			done |= 1 << v
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "node": v, "status": status, "missing_predecessors": oaOrdinals(missing, n)})
	}
	ready := 0
	for i, p := range pred {
		if done&(1<<i) == 0 && p&^done == 0 {
			ready |= 1 << i
		}
	}
	return al.Inputs{"events": out, "accepted": oaOrdinals(done, n), "ready": oaOrdinals(ready, n)}, nil
}
