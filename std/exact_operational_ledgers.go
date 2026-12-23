package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
)

func registerExactOperationalLedgers(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		kind  al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_late_jobs_int", al.Ports{"jobs": al.Records}, al.Object, ledgerLateJobs},
		{"optimization.weighted_completion_order_int", al.Ports{"jobs": al.Records}, al.Object, ledgerWeightedCompletion},
		{"metrics.audit_directed_flow_balance_int", al.Ports{"expected_net_out": al.Array, "edges": al.Records}, al.Records, ledgerFlowBalance},
		{"metrics.audit_directed_latency_triangles_int", al.Ports{"latencies": al.Array}, al.Object, ledgerTriangles},
		{"metrics.audit_binary_rule_coverage_int", al.Ports{"feature_count": al.Int, "rules": al.Records}, al.Object, ledgerRuleCoverage},
		{"metrics.audit_assignment_pair_swaps_int", al.Ports{"costs": al.Array, "assignment": al.Array}, al.Object, ledgerSwaps},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: op.kind, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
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
func ledgerI(n int64) *big.Int { return big.NewInt(n) }

type ledgerJob struct {
	ordinal       int64
	duration, key int64
}

func ledgerJobs(rows []any, key string) ([]ledgerJob, bool) {
	jobs := []ledgerJob{}
	for i, v := range rows {
		r := v.(al.Inputs)
		d, a := r["duration"].(int64)
		k, b := r[key].(int64)
		if len(r) != 2 || !a || !b || d <= 0 || k < 0 {
			return nil, false
		}
		jobs = append(jobs, ledgerJob{int64(i), d, k})
	}
	return jobs, true
}
func ledgerLateJobs(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["jobs"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	jobs, ok := ledgerJobs(rows, "due")
	if !ok {
		return bad()
	}
	slices.SortStableFunc(jobs, func(a, b ledgerJob) int {
		if a.key < b.key {
			return -1
		}
		if a.key > b.key {
			return 1
		}
		return 0
	})
	kept := []ledgerJob{}
	discarded := []int64{}
	time := new(big.Int)
	for _, j := range jobs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		kept = append(kept, j)
		time.Add(time, ledgerI(j.duration))
		if time.Cmp(ledgerI(j.key)) > 0 {
			index := 0
			for i, v := range kept {
				best := kept[index]
				if v.duration > best.duration || v.duration == best.duration && v.ordinal > best.ordinal {
					index = i
				}
			}
			drop := kept[index]
			kept = slices.Delete(kept, index, index+1)
			time.Sub(time, ledgerI(drop.duration))
			discarded = append(discarded, drop.ordinal)
		}
	}
	slices.Sort(discarded)
	late := []any{}
	for _, i := range discarded {
		late = append(late, i)
	}
	time.SetInt64(0)
	plan := []any{}
	for _, j := range kept {
		time.Add(time, ledgerI(j.duration))
		plan = append(plan, al.Inputs{"ordinal": j.ordinal, "completion_decimal": time.String()})
	}
	return al.Inputs{"on_time_order": plan, "late_ordinals": late, "minimum_late_count": int64(len(late))}, nil
}
func ledgerWeightedCompletion(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["jobs"].([]any)
	if len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	jobs, ok := ledgerJobs(rows, "weight")
	if !ok {
		return bad()
	}
	slices.SortStableFunc(jobs, func(a, b ledgerJob) int {
		if a.key == 0 || b.key == 0 {
			if a.key == b.key {
				return 0
			}
			if a.key == 0 {
				return 1
			}
			return -1
		}
		return new(big.Int).Mul(ledgerI(a.duration), ledgerI(b.key)).Cmp(new(big.Int).Mul(ledgerI(b.duration), ledgerI(a.key)))
	})
	when, objective := new(big.Int), new(big.Int)
	out := []any{}
	for _, j := range jobs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		when.Add(when, ledgerI(j.duration))
		objective.Add(objective, new(big.Int).Mul(when, ledgerI(j.key)))
		out = append(out, al.Inputs{"ordinal": j.ordinal, "completion_decimal": when.String()})
	}
	return al.Inputs{"order": out, "weighted_completion_sum_decimal": objective.String()}, nil
}
func ledgerFlowBalance(ctx context.Context, in al.Inputs) (any, error) {
	want, edges := in["expected_net_out"].([]any), in["edges"].([]any)
	if len(want) > 128 || len(edges) > 512 {
		return nil, al.Reject(al.Limit)
	}
	incoming, outgoing := make([]*big.Int, len(want)), make([]*big.Int, len(want))
	for i, v := range want {
		if _, ok := v.(int64); !ok {
			return bad()
		}
		incoming[i] = new(big.Int)
		outgoing[i] = new(big.Int)
	}
	seen := map[[2]int64]bool{}
	for _, v := range edges {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		src, a := r["from"].(int64)
		dst, b := r["to"].(int64)
		flow, c := r["flow"].(int64)
		id := [2]int64{src, dst}
		if len(r) != 3 || !a || !b || !c || src < 0 || dst < 0 || src >= int64(len(want)) || dst >= int64(len(want)) || src == dst || flow < 0 || seen[id] {
			return bad()
		}
		seen[id] = true
		incoming[dst].Add(incoming[dst], ledgerI(flow))
		outgoing[src].Add(outgoing[src], ledgerI(flow))
	}
	out := []any{}
	for i, v := range want {
		net := new(big.Int).Sub(outgoing[i], incoming[i])
		d := new(big.Int).Sub(net, ledgerI(v.(int64)))
		out = append(out, al.Inputs{"node": int64(i), "incoming_decimal": incoming[i].String(), "outgoing_decimal": outgoing[i].String(), "observed_net_out_decimal": net.String(), "observed_minus_expected_decimal": d.String(), "matches": d.Sign() == 0})
	}
	return out, nil
}
func ledgerSquare(rows []any, positive bool) ([][]int64, bool) {
	n := len(rows)
	out := make([][]int64, n)
	for i, v := range rows {
		row, ok := v.([]any)
		if !ok || len(row) != n {
			return nil, false
		}
		out[i] = make([]int64, n)
		for j, raw := range row {
			n, ok := raw.(int64)
			if !ok || positive && (n < 0 || i == j && n != 0) {
				return nil, false
			}
			out[i][j] = n
		}
	}
	return out, true
}
func ledgerTriangles(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["latencies"].([]any)
	if len(raw) > 64 {
		return nil, al.Reject(al.Limit)
	}
	a, ok := ledgerSquare(raw, true)
	if !ok {
		return bad()
	}
	var first, worst any
	var count, maxDelta int64
	for i := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := range a {
			if j == i {
				continue
			}
			for k := range a {
				if k == i || k == j {
					continue
				}
				direct, one, two := a[i][j], a[i][k], a[k][j]
				if direct <= one || direct-one <= two {
					continue
				}
				delta := direct - one - two
				count++
				witness := al.Inputs{"from": int64(i), "to": int64(j), "via": int64(k), "excess": delta}
				if first == nil {
					first = witness
				}
				if delta > maxDelta {
					maxDelta = delta
					worst = witness
				}
			}
		}
	}
	return al.Inputs{"violations": count, "first": first, "largest": worst}, nil
}
func ledgerRuleCoverage(ctx context.Context, in al.Inputs) (any, error) {
	rows := in["rules"].([]any)
	n := in["feature_count"].(int64)
	if len(rows) > 64 {
		return nil, al.Reject(al.Limit)
	}
	if n < 0 || n > 10 {
		return bad()
	}
	type rule struct{ mask, value int64 }
	rules := []rule{}
	total := int64(1) << n
	for _, v := range rows {
		r := v.(al.Inputs)
		m, a := r["mask"].(int64)
		val, b := r["value"].(int64)
		if len(r) != 2 || !a || !b || m < 0 || m >= total || val < 0 || val&^m != 0 {
			return bad()
		}
		rules = append(rules, rule{m, val})
	}
	counts, wins := make([]int64, len(rows)), make([]int64, len(rows))
	var holes, overlap int64
	var firstHole, firstOverlap any
	for x := int64(0); x < total; x++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		num := 0
		for i, r := range rules {
			if x&r.mask == r.value {
				counts[i]++
				if num == 0 {
					wins[i]++
				}
				num++
			}
		}
		if num == 0 {
			holes++
			if firstHole == nil {
				firstHole = x
			}
		}
		if num > 1 {
			overlap++
			if firstOverlap == nil {
				firstOverlap = x
			}
		}
	}
	out := []any{}
	for i, k := range counts {
		out = append(out, al.Inputs{"ordinal": int64(i), "matched": k, "first_match": wins[i]})
	}
	return al.Inputs{"configurations": total, "holes": holes, "overlaps": overlap, "first_hole": firstHole, "first_overlap": firstOverlap, "rules": out}, nil
}
func ledgerSwaps(ctx context.Context, in al.Inputs) (any, error) {
	raw, r := in["costs"].([]any), in["assignment"].([]any)
	if len(raw) > 64 || len(r) > 64 {
		return nil, al.Reject(al.Limit)
	}
	costs, ok := ledgerSquare(raw, false)
	if !ok || len(raw) != len(r) {
		return bad()
	}
	chosen := []int64{}
	seen := map[int64]bool{}
	total := new(big.Int)
	for i, v := range r {
		k, ok := v.(int64)
		if !ok || k < 0 || k >= int64(len(r)) || seen[k] {
			return bad()
		}
		seen[k] = true
		chosen = append(chosen, k)
		total.Add(total, ledgerI(costs[i][k]))
	}
	best := new(big.Int)
	var witness any
	var improvements int64
	for i, p := range chosen {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := i + 1; j < len(chosen); j++ {
			q := chosen[j]
			old := new(big.Int).Add(ledgerI(costs[i][p]), ledgerI(costs[j][q]))
			after := new(big.Int).Add(ledgerI(costs[i][q]), ledgerI(costs[j][p]))
			gain := new(big.Int).Sub(old, after)
			if gain.Sign() > 0 {
				improvements++
			}
			if gain.Cmp(best) > 0 {
				best.Set(gain)
				witness = al.Inputs{"left_row": int64(i), "right_row": int64(j), "cost_decrease_decimal": gain.String()}
			}
		}
	}
	return al.Inputs{"assigned_cost_decimal": total.String(), "improving_swap_count": improvements, "best_swap": witness}, nil
}
