package std

import (
	"context"
	"math/big"
	"math/bits"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactOperationalRuntimeModels(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_resource_budgeted_dag_path_int", al.Ports{"node_count": al.Int, "arcs": al.Records, "source": al.Int, "target": al.Int, "budget": al.Int}, al.Object, ormPath},
		{"records.model_retained_block_copy_on_write", al.Ports{"slot_count": al.Int, "versions": al.Records}, al.Object, ormBlocks},
		{"optimization.minimum_parallel_dag_makespan_int", al.Ports{"durations": al.Array, "arcs": al.Records, "workers": al.Int}, al.Object, ormMakespan},
		{"optimization.finite_horizon_controlled_reward_int", al.Ports{"state_count": al.Int, "actions": al.Records, "horizon": al.Int}, al.Records, ormControlled},
		{"metrics.replay_count_or_timeout_batches_int", al.Ports{"arrivals": al.Array, "batch_size": al.Int, "timeout": al.Int, "horizon": al.Int}, al.Object, ormBatch},
		{"metrics.audit_barrier_arrival_waits_int", al.Ports{"participants": al.Int, "arrivals": al.Records}, al.Records, ormBarrier},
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
func ormInts(raw []any, cap int) ([]int64, error) {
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
func ormAcyclic(pred []int) bool {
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
	return done == (1<<len(pred))-1
}

func ormPath(ctx context.Context, in al.Inputs) (any, error) {
	n64 := in["node_count"].(int64)
	raw := in["arcs"].([]any)
	if n64 > 12 || len(raw) > 66 {
		return nil, al.Reject(al.Limit)
	}
	a, b, budget := in["source"].(int64), in["target"].(int64), in["budget"].(int64)
	if n64 < 1 || a < 0 || a >= n64 || b < 0 || b >= n64 || budget < 0 {
		return bad()
	}
	n := int(n64)
	type edge struct {
		to          int
		units, cost int64
	}
	adj := make([][]edge, n)
	pred := make([]int, n)
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 4 {
			return bad()
		}
		a, x := r["from"].(int64)
		b, y := r["to"].(int64)
		u, z := r["units"].(int64)
		c, w := r["cost"].(int64)
		if !x || !y || !z || !w || a < 0 || a >= n64 || b < 0 || b >= n64 || a == b || u < 0 || pred[b]&(1<<a) != 0 {
			return bad()
		}
		pred[b] |= 1 << a
		adj[a] = append(adj[a], edge{int(b), u, c})
	}
	if !ormAcyclic(pred) {
		return bad()
	}
	path := []int{int(a)}
	var best big.Int
	var winner []int
	bestUnits := int64(0)
	var visit func(int, int64, *big.Int)
	visit = func(i int, u int64, cost *big.Int) {
		if ctx.Err() != nil {
			return
		}
		if i == int(b) {
			if winner == nil || cost.Cmp(&best) < 0 || cost.Cmp(&best) == 0 && (u < bestUnits || u == bestUnits && (len(path) < len(winner) || len(path) == len(winner) && slices.Compare(path, winner) < 0)) {
				best.Set(cost)
				winner = slices.Clone(path)
				bestUnits = u
			}
			return
		}
		for _, e := range adj[i] {
			if e.units > budget-u {
				continue
			}
			var c big.Int
			c.Add(cost, big.NewInt(e.cost))
			path = append(path, e.to)
			visit(e.to, u+e.units, &c)
			path = path[:len(path)-1]
		}
	}
	visit(int(a), 0, new(big.Int))
	if winner == nil {
		return al.Inputs{"feasible": false, "cost_decimal": nil, "units": nil, "nodes": nil}, nil
	}
	out := []any{}
	for _, i := range winner {
		out = append(out, int64(i))
	}
	return al.Inputs{"feasible": true, "cost_decimal": best.String(), "units": bestUnits, "nodes": out}, nil
}

func ormBlocks(ctx context.Context, in al.Inputs) (any, error) {
	n := in["slot_count"].(int64)
	raw := in["versions"].([]any)
	if n > 64 || len(raw) > 32 {
		return nil, al.Reject(al.Limit)
	}
	if n < 0 {
		return bad()
	}
	type change struct {
		parent int
		slots  []int64
	}
	changes := []change{}
	for i, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		p, x := r["parent"].(int64)
		a, y := r["slots"].([]any)
		if !x || !y || p < 0 || p > int64(i) {
			return bad()
		}
		slots, e := ormInts(a, 64)
		if e != nil {
			return nil, e
		}
		seen := map[int64]bool{}
		for _, s := range slots {
			if s < 0 || s >= n || seen[s] {
				return bad()
			}
			seen[s] = true
		}
		slices.Sort(slots)
		changes = append(changes, change{int(p), slots})
	}
	root := []int64{}
	for i := int64(0); i < n; i++ {
		root = append(root, i)
	}
	versions := [][]int64{root}
	next := n
	out := []any{}
	row := func(i, parent int, v []int64, created int64) al.Inputs {
		blocks := []any{}
		for _, b := range v {
			blocks = append(blocks, b)
		}
		var p any
		if parent >= 0 {
			p = int64(parent)
		}
		return al.Inputs{"version": int64(i), "parent": p, "blocks": blocks, "new_blocks": created}
	}
	out = append(out, row(0, -1, root, n))
	for i, v := range changes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		child := slices.Clone(versions[v.parent])
		for _, s := range v.slots {
			child[s] = next
			next++
		}
		versions = append(versions, child)
		out = append(out, row(i+1, v.parent, child, int64(len(v.slots))))
	}
	counts := make([]int64, next)
	for _, v := range versions {
		for _, id := range v {
			counts[id]++
		}
	}
	shared := int64(0)
	for _, c := range counts {
		if c > 1 {
			shared++
		}
	}
	return al.Inputs{"versions": out, "unique_blocks": next, "shared_blocks": shared, "logical_block_references": int64(len(versions)) * n}, nil
}

func ormMakespan(ctx context.Context, in al.Inputs) (any, error) {
	dur, e := ormInts(in["durations"].([]any), 8)
	if e != nil {
		return nil, e
	}
	for _, d := range dur {
		if d <= 0 || d > 1_000_000 {
			return bad()
		}
	}
	workers := in["workers"].(int64)
	if workers < 1 || workers > 4 {
		return bad()
	}
	n := len(dur)
	pred := make([]int, n)
	raw := in["arcs"].([]any)
	if len(raw) > 28 {
		return nil, al.Reject(al.Limit)
	}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return bad()
		}
		a, x := r["from"].(int64)
		b, y := r["to"].(int64)
		if !x || !y || a < 0 || b < 0 || a >= int64(n) || b >= int64(n) || a == b || pred[b]&(1<<a) != 0 {
			return bad()
		}
		pred[b] |= 1 << a
	}
	if !ormAcyclic(pred) {
		return bad()
	}
	full := (1 << n) - 1
	type task struct{ start, end int64 }
	plan := make([]task, n)
	bestPlan := []task{}
	best := int64(-1)
	visits := 0
	limited := false
	var visit func(int64, int, int)
	visit = func(t int64, started, done int) {
		visits++
		if visits > 250_000 {
			limited = true
			return
		}
		if ctx.Err() != nil {
			return
		}
		for i, p := range plan {
			if started&(1<<i) != 0 && p.end <= t {
				done |= 1 << i
			}
		}
		if done == full {
			earlier := false
			if best >= 0 && t == best {
				for i, p := range plan {
					if p.start != bestPlan[i].start {
						earlier = p.start < bestPlan[i].start
						break
					}
				}
			}
			if best < 0 || t < best || earlier {
				best = t
				bestPlan = slices.Clone(plan)
			}
			return
		}
		if best >= 0 && t >= best {
			return
		}
		running := started &^ done
		free := int(workers) - bits.OnesCount(uint(running))
		ready := 0
		for i, p := range pred {
			if started&(1<<i) == 0 && p&^done == 0 {
				ready |= 1 << i
			}
		}
		for sub := ready; ; sub = (sub - 1) & ready {
			if bits.OnesCount(uint(sub)) <= free && (sub != 0 || running != 0) {
				future := int64(1 << 62)
				for i, d := range dur {
					if sub&(1<<i) != 0 {
						plan[i] = task{t, t + d}
					}
					if (sub|running)&(1<<i) != 0 {
						future = min(future, plan[i].end)
					}
				}
				visit(future, started|sub, done)
			}
			if sub == 0 || limited || ctx.Err() != nil {
				break
			}
		}
	}
	visit(0, 0, 0)
	if limited {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	out := []any{}
	for i, p := range bestPlan {
		out = append(out, al.Inputs{"job": int64(i), "start": p.start, "end": p.end})
	}
	return al.Inputs{"makespan": best, "jobs": out}, nil
}

func ormControlled(ctx context.Context, in al.Inputs) (any, error) {
	n64, h := in["state_count"].(int64), in["horizon"].(int64)
	raw := in["actions"].([]any)
	if n64 > 8 || h > 16 || len(raw) > 32 {
		return nil, al.Reject(al.Limit)
	}
	if n64 < 1 || h < 0 {
		return bad()
	}
	n := int(n64)
	type action struct {
		state  int
		reward int64
		p      []*big.Rat
	}
	actions := []action{}
	has := make([]bool, n)
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		s, x := r["state"].(int64)
		reward, y := r["reward"].(int64)
		a, z := r["weights"].([]any)
		if !x || !y || !z || s < 0 || s >= n64 || len(a) != n {
			return bad()
		}
		w, e := ormInts(a, 8)
		if e != nil {
			return nil, e
		}
		total := new(big.Int)
		for _, v := range w {
			if v < 0 {
				return bad()
			}
			total.Add(total, big.NewInt(v))
		}
		if total.Sign() == 0 {
			return bad()
		}
		p := []*big.Rat{}
		for _, v := range w {
			p = append(p, new(big.Rat).SetFrac(big.NewInt(v), total))
		}
		has[s] = true
		actions = append(actions, action{int(s), reward, p})
	}
	for _, ok := range has {
		if !ok {
			return bad()
		}
	}
	previous := make([]big.Rat, n)
	out := []any{}
	for step := int64(1); step <= h; step++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]big.Rat, n)
		chosen := make([]int, n)
		for i := range chosen {
			chosen[i] = -1
		}
		for i, a := range actions {
			v := new(big.Rat).SetInt64(a.reward)
			for j, p := range a.p {
				var piece big.Rat
				piece.Mul(p, &previous[j])
				v.Add(v, &piece)
			}
			if chosen[a.state] < 0 || v.Cmp(&next[a.state]) > 0 {
				chosen[a.state] = i
				next[a.state].Set(v)
			}
		}
		for i, v := range next {
			out = append(out, al.Inputs{"remaining": step, "state": int64(i), "action_ordinal": int64(chosen[i]), "value_rational": v.RatString()})
		}
		previous = next
	}
	return out, nil
}

func ormBatch(ctx context.Context, in al.Inputs) (any, error) {
	arr, e := ormInts(in["arrivals"].([]any), 1024)
	if e != nil {
		return nil, e
	}
	size, timeout, h := in["batch_size"].(int64), in["timeout"].(int64), in["horizon"].(int64)
	if size < 1 || size > 128 || timeout < 1 {
		return bad()
	}
	for i, v := range arr {
		if v >= h || i > 0 && v < arr[i-1] {
			return bad()
		}
	}
	out := []any{}
	first := 0
	var due big.Int
	flush := func(end int, tick int64, reason string) {
		var sum big.Int
		for _, a := range arr[first:end] {
			var wait big.Int
			wait.Sub(big.NewInt(tick), big.NewInt(a))
			sum.Add(&sum, &wait)
		}
		out = append(out, al.Inputs{"first_ordinal": int64(first), "count": int64(end - first), "dispatch_tick": tick, "reason": reason, "wait_decimal": sum.String()})
		first = end
	}
	for i, v := range arr {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if first < i && due.Cmp(big.NewInt(v)) <= 0 {
			flush(i, due.Int64(), "timeout")
		}
		if first == i {
			due.Add(big.NewInt(v), big.NewInt(timeout))
		}
		if int64(i-first+1) == size {
			flush(i+1, v, "count")
		}
	}
	if first < len(arr) && due.Cmp(big.NewInt(h)) < 0 {
		flush(len(arr), due.Int64(), "timeout")
	}
	return al.Inputs{"batches": out, "pending_count": int64(len(arr) - first)}, nil
}

func ormBarrier(ctx context.Context, in al.Inputs) (any, error) {
	n := in["participants"].(int64)
	raw := in["arrivals"].([]any)
	if n > 64 || len(raw) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	if n < 1 {
		return bad()
	}
	order := []int64{}
	groups := map[int64]map[int64]int64{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return bad()
		}
		b, x := r["barrier"].(int64)
		i, y := r["participant"].(int64)
		t, z := r["tick"].(int64)
		if !x || !y || !z || i < 0 || i >= n {
			return bad()
		}
		g := groups[b]
		if g == nil {
			g = map[int64]int64{}
			groups[b] = g
			order = append(order, b)
		}
		if _, exists := g[i]; exists {
			return bad()
		}
		g[i] = t
	}
	out := []any{}
	for _, b := range order {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := groups[b]
		missing := []any{}
		var release int64
		for i := int64(0); i < n; i++ {
			t, ok := g[i]
			if !ok {
				missing = append(missing, i)
			} else if i == 0 || t > release {
				release = t
			}
		}
		r := al.Inputs{"barrier": b, "observed": int64(len(g)), "missing": missing, "release": nil, "waits": nil}
		if len(missing) == 0 {
			waits := []any{}
			for i := int64(0); i < n; i++ {
				var d big.Int
				d.Sub(big.NewInt(release), big.NewInt(g[i]))
				waits = append(waits, al.Inputs{"participant": i, "wait_decimal": d.String()})
			}
			r["release"] = release
			r["waits"] = waits
		}
		out = append(out, r)
	}
	return out, nil
}
