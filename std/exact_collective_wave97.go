package std

import (
	"context"
	"encoding/json"
	"math/big"
	"math/bits"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerCollectiveWave97(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"decision.ranked_pairs_lock_trace_int", al.Ports{"preferences": al.Array}, v97Pairs},
		{"decision.single_peaked_axis_audit_int", al.Ports{"axis": al.Array, "ballots": al.Array}, v97Peaked},
		{"decision.minimum_conflicting_preference_row_removal_int", al.Ports{"candidate_count": al.Int, "candidate": al.Int, "ballots": al.Records}, v97Delete},
		{"decision.majority_grade_median_sequence_int", al.Ports{"grades": al.Array}, v97Grade},
		{"decision.maximum_proportional_approval_committee_int", al.Ports{"candidate_count": al.Int, "committee_size": al.Int, "ballots": al.Records}, v97PAV},
		{"decision.hamilton_largest_remainder_int", al.Ports{"weights": al.Array, "seats": al.Int}, v97Hamilton},
		{"decision.sainte_lague_divisor_allocation_int", al.Ports{"weights": al.Array, "seats": al.Int}, v97Divisor},
		{"decision.many_to_one_deferred_acceptance_int", al.Ports{"applicant_preferences": al.Array, "recipient_preferences": al.Array, "capacities": al.Array}, v97Match},
		{"decision.audit_many_to_one_blocking_pairs_int", al.Ports{"applicant_preferences": al.Array, "recipient_preferences": al.Array, "capacities": al.Array, "assignment": al.Array}, v97Audit},
		{"decision.audit_additive_envy_ef1_efx_int", al.Ports{"valuations": al.Array, "owners": al.Array}, v97Envy},
		{"decision.maximum_positive_nash_welfare_int", al.Ports{"valuations": al.Array}, v97Nash},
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
func v97Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func v97Int(o al.Inputs, k string, lo, hi int64) (int64, bool) {
	v, ok := o[k].(int64)
	return v, ok && v >= lo && v <= hi
}
func v97Rows(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func v97Ints(v any, min, max int, lo, hi int64) ([]int64, error) {
	a, e := v97Rows(v, min, max)
	if e != nil {
		return nil, e
	}
	out := []int64{}
	for _, v := range a {
		n, ok := v.(int64)
		if !ok || n < lo || n > hi {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, n)
	}
	return out, nil
}
func v97Matrix(v any, minR, maxR, minC, maxC int) ([][]int64, error) {
	a, e := v97Rows(v, minR, maxR)
	if e != nil {
		return nil, e
	}
	out := [][]int64{}
	for _, v := range a {
		x, e := v97Ints(v, minC, maxC, 0, 1<<63-1)
		if e != nil {
			return nil, e
		}
		if len(out) > 0 && len(x) != len(out[0]) {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, x)
	}
	return out, nil
}
func v97Any(a []int64) []any {
	out := []any{}
	for _, v := range a {
		out = append(out, v)
	}
	return out
}
func v97Lex(a, b []int64) bool {
	for i := 0; i < min(len(a), len(b)); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}
func v97Order(v any, n int, complete bool) ([]int64, error) {
	a, e := v97Ints(v, 0, n, 0, int64(n-1))
	if e != nil {
		return nil, e
	}
	if complete && len(a) != n {
		return nil, al.Reject(al.Invalid)
	}
	seen := map[int64]bool{}
	for _, x := range a {
		if seen[x] {
			return nil, al.Reject(al.Invalid)
		}
		seen[x] = true
	}
	return a, nil
}
func v97Pairs(ctx context.Context, in al.Inputs) (any, error) {
	a, e := v97Matrix(in["preferences"], 1, 16, 1, 16)
	if e != nil {
		return nil, e
	}
	n := len(a)
	if len(a[0]) != n {
		return v97Err(al.Invalid)
	}
	type edge struct {
		i, j            int
		margin, support int64
	}
	edges := []edge{}
	for i, r := range a {
		if r[i] != 0 {
			return v97Err(al.Invalid)
		}
		for j, v := range r {
			if v > a[j][i] {
				edges = append(edges, edge{i, j, v - a[j][i], v})
			}
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		x, y := edges[i], edges[j]
		if x.margin != y.margin {
			return x.margin > y.margin
		}
		if x.support != y.support {
			return x.support > y.support
		}
		if x.i != y.i {
			return x.i < y.i
		}
		return x.j < y.j
	})
	reach := make([]uint64, n)
	indeg := make([]int, n)
	out := []any{}
	for _, e := range edges {
		if ctx.Err() != nil {
			return v97Err(al.Canceled)
		}
		b := uint64(1) << uint(e.i)
		locked := reach[e.j]&b == 0
		if locked {
			to := reach[e.j] | 1<<uint(e.j)
			for i := 0; i < n; i++ {
				if i == e.i || reach[i]&b != 0 {
					reach[i] |= to
				}
			}
			indeg[e.j]++
		}
		out = append(out, al.Inputs{"winner": int64(e.i), "loser": int64(e.j), "margin": e.margin, "support": e.support, "locked": locked})
	}
	winners := []any{}
	for i, d := range indeg {
		if d == 0 {
			winners = append(winners, int64(i))
		}
	}
	return al.Inputs{"trace": out, "undominated": winners}, nil
}
func v97Peaked(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := v97Rows(in["axis"], 1, 32)
	if e != nil {
		return nil, e
	}
	n := len(raw)
	axis, e := v97Order(raw, n, true)
	if e != nil {
		return nil, e
	}
	ballots, e := v97Rows(in["ballots"], 0, 128)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, v := range ballots {
		if ctx.Err() != nil {
			return v97Err(al.Canceled)
		}
		b, e := v97Order(v, n, true)
		if e != nil {
			return nil, e
		}
		rank := make([]int, n)
		for j, k := range b {
			rank[k] = j
		}
		peak := 0
		for j, k := range axis {
			if k == b[0] {
				peak = j
				break
			}
		}
		var witness any
		for _, step := range []int{-1, 1} {
			if witness != nil {
				break
			}
			for j := peak + step; j >= 0 && j < n; j += step {
				near, far := axis[j-step], axis[j]
				if rank[far] < rank[near] {
					witness = al.Inputs{"peak": b[0], "closer": near, "farther": far}
					break
				}
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "single_peaked": witness == nil, "witness": witness})
	}
	valid := true
	for _, v := range out {
		if !v.(al.Inputs)["single_peaked"].(bool) {
			valid = false
			break
		}
	}
	return al.Inputs{"all_single_peaked": valid, "rows": out}, nil
}

type v97Ballot struct {
	a []int64
	w int64
}

func v97Ballots(v any, n, max int, complete bool, key string) ([]v97Ballot, error) {
	raw, e := v97Rows(v, 0, max)
	if e != nil {
		return nil, e
	}
	out := []v97Ballot{}
	for _, v := range raw {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := v97Order(o[key], n, complete)
		if e != nil {
			return nil, e
		}
		w, W := v97Int(o, "weight", 1, 1<<63-1)
		if !W {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, v97Ballot{a, w})
	}
	return out, nil
}
func v97Delete(ctx context.Context, in al.Inputs) (any, error) {
	N, A := v97Int(in, "candidate_count", 1, 8)
	c, B := v97Int(in, "candidate", 0, N-1)
	if !A || !B {
		return v97Err(al.Invalid)
	}
	n := int(N)
	a, e := v97Ballots(in["ballots"], n, 16, true, "ranking")
	if e != nil {
		return nil, e
	}
	margins := make([]*big.Int, n)
	for i := range margins {
		margins[i] = new(big.Int)
	}
	contrib := make([][]*big.Int, len(a))
	for i, b := range a {
		rank := make([]int, n)
		for j, v := range b.a {
			rank[v] = j
		}
		contrib[i] = make([]*big.Int, n)
		for j := 0; j < n; j++ {
			x := new(big.Int)
			if int64(j) != c {
				x.SetInt64(b.w)
				if rank[j] < rank[c] {
					x.Neg(x)
				}
			}
			contrib[i][j] = x
			margins[j].Add(margins[j], x)
		}
	}
	var best *big.Int
	var path []int64
	var bestMargins []any
	cost := new(big.Int)
	chosen := []int64{}
	var walk func(int) error
	walk = func(i int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if best != nil && cost.Cmp(best) > 0 {
			return nil
		}
		if i == len(a) {
			for j, v := range margins {
				if int64(j) != c && v.Sign() <= 0 {
					return nil
				}
			}
			if best == nil || cost.Cmp(best) < 0 || cost.Cmp(best) == 0 && (len(chosen) < len(path) || len(chosen) == len(path) && v97Lex(chosen, path)) {
				best = new(big.Int).Set(cost)
				path = append([]int64{}, chosen...)
				bestMargins = []any{}
				for j, m := range margins {
					if int64(j) != c {
						bestMargins = append(bestMargins, al.Inputs{"opponent": int64(j), "margin": m.String()})
					}
				}
			}
			return nil
		}
		if e := walk(i + 1); e != nil {
			return e
		}
		cost.Add(cost, big.NewInt(a[i].w))
		chosen = append(chosen, int64(i))
		for j, v := range contrib[i] {
			margins[j].Sub(margins[j], v)
		}
		e := walk(i + 1)
		for j, v := range contrib[i] {
			margins[j].Add(margins[j], v)
		}
		chosen = chosen[:len(chosen)-1]
		cost.Sub(cost, big.NewInt(a[i].w))
		return e
	}
	if e := walk(0); e != nil {
		return nil, e
	}
	if best == nil {
		return al.Inputs{"feasible": false, "plan": nil}, nil
	}
	return al.Inputs{"feasible": true, "plan": al.Inputs{"removed_weight": best.String(), "removed_ordinals": v97Any(path), "remaining_margins": bestMargins}}, nil
}
func v97Grade(ctx context.Context, in al.Inputs) (any, error) {
	a, e := v97Matrix(in["grades"], 1, 256, 1, 16)
	if e != nil {
		return nil, e
	}
	n := len(a[0])
	type entry struct {
		id  int64
		seq []int64
	}
	out := []entry{}
	for j := 0; j < n; j++ {
		if ctx.Err() != nil {
			return v97Err(al.Canceled)
		}
		col := []int64{}
		for _, r := range a {
			col = append(col, r[j])
		}
		sort.Slice(col, func(i, j int) bool { return col[i] < col[j] })
		seq := []int64{}
		for len(col) > 0 {
			k := len(col) / 2
			seq = append(seq, col[k])
			col = append(col[:k], col[k+1:]...)
		}
		out = append(out, entry{int64(j), seq})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if v97Lex(a.seq, b.seq) {
			return false
		}
		if v97Lex(b.seq, a.seq) {
			return true
		}
		return a.id < b.id
	})
	rows := []any{}
	rank := int64(1)
	for i, x := range out {
		if i > 0 && (v97Lex(out[i-1].seq, x.seq) || v97Lex(x.seq, out[i-1].seq)) {
			rank = int64(i + 1)
		}
		rows = append(rows, al.Inputs{"candidate": x.id, "rank": rank, "median_sequence": v97Any(x.seq)})
	}
	return al.Inputs{"ranking": rows}, nil
}
func v97PAV(ctx context.Context, in al.Inputs) (any, error) {
	n, A := v97Int(in, "candidate_count", 1, 16)
	k, B := v97Int(in, "committee_size", 1, min(8, n))
	if !A || !B {
		return v97Err(al.Invalid)
	}
	a, e := v97Ballots(in["ballots"], int(n), 128, false, "approved")
	if e != nil {
		return nil, e
	}
	masks := make([]uint, len(a))
	for i, b := range a {
		for _, j := range b.a {
			masks[i] |= 1 << uint(j)
		}
	}
	h := []int64{0}
	for i := int64(1); i <= k; i++ {
		h = append(h, h[len(h)-1]+840/i)
	}
	var best *big.Int
	var chosen []int64
	for m := uint(1); m < 1<<uint(n); m++ {
		if m%128 == 0 && ctx.Err() != nil {
			return v97Err(al.Canceled)
		}
		if int64(bits.OnesCount(m)) != k {
			continue
		}
		score := new(big.Int)
		for i, b := range a {
			score.Add(score, new(big.Int).Mul(big.NewInt(b.w), big.NewInt(h[bits.OnesCount(m&masks[i])])))
		}
		p := []int64{}
		for j := int64(0); j < n; j++ {
			if m&(1<<uint(j)) != 0 {
				p = append(p, j)
			}
		}
		if best == nil || score.Cmp(best) > 0 || score.Cmp(best) == 0 && v97Lex(p, chosen) {
			best = score
			chosen = p
		}
	}
	return al.Inputs{"committee": v97Any(chosen), "score": new(big.Rat).SetFrac(best, big.NewInt(840)).RatString()}, nil
}
func v97Weights(in al.Inputs) ([]int64, int64, *big.Int, error) {
	a, e := v97Ints(in["weights"], 1, 32, 0, 1<<63-1)
	if e != nil {
		return nil, 0, nil, e
	}
	n, N := v97Int(in, "seats", 0, 4096)
	if !N {
		return nil, 0, nil, al.Reject(al.Invalid)
	}
	sum := new(big.Int)
	for _, x := range a {
		sum.Add(sum, big.NewInt(x))
	}
	if sum.Sign() == 0 {
		return nil, 0, nil, al.Reject(al.Invalid)
	}
	return a, n, sum, nil
}
func v97Hamilton(ctx context.Context, in al.Inputs) (any, error) {
	a, n, total, e := v97Weights(in)
	if e != nil {
		return nil, e
	}
	alloc := make([]int64, len(a))
	rem := make([]*big.Int, len(a))
	order := []int{}
	left := n
	for i, x := range a {
		num := new(big.Int).Mul(big.NewInt(n), big.NewInt(x))
		q, r := new(big.Int), new(big.Int)
		q.QuoRem(num, total, r)
		alloc[i] = q.Int64()
		left -= alloc[i]
		rem[i] = r
		order = append(order, i)
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := order[i], order[j]
		c := rem[a].Cmp(rem[b])
		if c != 0 {
			return c > 0
		}
		return a < b
	})
	awards := []any{}
	for _, i := range order[:left] {
		alloc[i]++
		awards = append(awards, int64(i))
	}
	return al.Inputs{"allocation": v97Any(alloc), "remainder_awards": awards}, nil
}
func v97Divisor(ctx context.Context, in al.Inputs) (any, error) {
	a, n, _, e := v97Weights(in)
	if e != nil {
		return nil, e
	}
	alloc := make([]int64, len(a))
	out := []any{}
	for j := int64(0); j < n; j++ {
		if ctx.Err() != nil {
			return v97Err(al.Canceled)
		}
		best := 0
		v := new(big.Rat).SetFrac64(a[0], 2*alloc[0]+1)
		for i := 1; i < len(a); i++ {
			r := new(big.Rat).SetFrac64(a[i], 2*alloc[i]+1)
			if r.Cmp(v) > 0 {
				best = i
				v = r
			}
		}
		alloc[best]++
		out = append(out, int64(best))
	}
	return al.Inputs{"allocation": v97Any(alloc), "awards": out}, nil
}

type v97Market struct {
	a, b   [][]int64
	ar, br [][]int
	cap    []int64
}

func v97MarketRead(in al.Inputs) (v97Market, error) {
	a, e := v97Rows(in["applicant_preferences"], 1, 32)
	if e != nil {
		return v97Market{}, e
	}
	b, e := v97Rows(in["recipient_preferences"], 1, 16)
	if e != nil {
		return v97Market{}, e
	}
	cap, e := v97Ints(in["capacities"], len(b), len(b), 0, 32)
	if e != nil {
		return v97Market{}, e
	}
	m := v97Market{cap: cap}
	for _, row := range a {
		p, e := v97Order(row, len(b), false)
		if e != nil {
			return m, e
		}
		m.a = append(m.a, p)
		r := make([]int, len(b))
		for i := range r {
			r[i] = -1
		}
		for i, v := range p {
			r[v] = i
		}
		m.ar = append(m.ar, r)
	}
	for _, row := range b {
		p, e := v97Order(row, len(a), false)
		if e != nil {
			return m, e
		}
		m.b = append(m.b, p)
		r := make([]int, len(a))
		for i := range r {
			r[i] = -1
		}
		for i, v := range p {
			r[v] = i
		}
		m.br = append(m.br, r)
	}
	return m, nil
}
func v97Worst(m v97Market, assign []int64, j int64) (int, int) {
	worst, count := -1, 0
	for i, v := range assign {
		if v == j {
			count++
			if worst < 0 || m.br[j][i] > m.br[j][worst] {
				worst = i
			}
		}
	}
	return worst, count
}
func v97Match(ctx context.Context, in al.Inputs) (any, error) {
	m, e := v97MarketRead(in)
	if e != nil {
		return nil, e
	}
	a := make([]int64, len(m.a))
	next := make([]int, len(a))
	for i := range a {
		a[i] = -1
	}
	trace := []any{}
	for {
		if ctx.Err() != nil {
			return v97Err(al.Canceled)
		}
		i := -1
		for j, p := range a {
			if p < 0 && next[j] < len(m.a[j]) {
				i = j
				break
			}
		}
		if i < 0 {
			break
		}
		j := m.a[i][next[i]]
		next[i]++
		worst, count := v97Worst(m, a, j)
		var dropped any
		accepted := false
		if m.br[j][i] >= 0 && m.cap[j] > 0 {
			if int64(count) < m.cap[j] {
				accepted = true
			} else if worst >= 0 && m.br[j][i] < m.br[j][worst] {
				accepted = true
				a[worst] = -1
				dropped = int64(worst)
			}
		}
		if accepted {
			a[i] = j
		}
		trace = append(trace, al.Inputs{"applicant": int64(i), "recipient": j, "accepted": accepted, "displaced": dropped})
	}
	return al.Inputs{"assignment": v97Any(a), "trace": trace}, nil
}
func v97Audit(ctx context.Context, in al.Inputs) (any, error) {
	m, e := v97MarketRead(in)
	if e != nil {
		return nil, e
	}
	a, e := v97Ints(in["assignment"], len(m.a), len(m.a), -1, int64(len(m.b)-1))
	if e != nil {
		return nil, e
	}
	for i, j := range a {
		if j >= 0 && (m.ar[i][j] < 0 || m.br[j][i] < 0) {
			return v97Err(al.Invalid)
		}
	}
	for j := range m.b {
		_, n := v97Worst(m, a, int64(j))
		if int64(n) > m.cap[j] {
			return v97Err(al.Invalid)
		}
	}
	out := []any{}
	for i, v := range a {
		if ctx.Err() != nil {
			return v97Err(al.Canceled)
		}
		for j := range m.b {
			if int64(j) == v || m.ar[i][j] < 0 || m.br[j][i] < 0 || v >= 0 && m.ar[i][j] >= m.ar[i][v] {
				continue
			}
			w, n := v97Worst(m, a, int64(j))
			if int64(n) < m.cap[j] || w >= 0 && m.br[j][i] < m.br[j][w] {
				out = append(out, al.Inputs{"applicant": int64(i), "recipient": int64(j)})
			}
		}
	}
	return al.Inputs{"stable": len(out) == 0, "blocking_pairs": out}, nil
}
func v97Envy(ctx context.Context, in al.Inputs) (any, error) {
	v, e := v97Matrix(in["valuations"], 1, 16, 0, 128)
	if e != nil {
		return nil, e
	}
	n := len(v)
	a, e := v97Ints(in["owners"], len(v[0]), len(v[0]), 0, int64(n-1))
	if e != nil {
		return nil, e
	}
	out := []any{}
	allEF1, allEFX := true, true
	for i, row := range v {
		if ctx.Err() != nil {
			return v97Err(al.Canceled)
		}
		own := new(big.Int)
		for k, j := range a {
			if j == int64(i) {
				own.Add(own, big.NewInt(row[k]))
			}
		}
		for j := 0; j < n; j++ {
			if i == j {
				continue
			}
			other := new(big.Int)
			best := int64(0)
			var smallest *int64
			for k, h := range a {
				if h != int64(j) {
					continue
				}
				x := row[k]
				other.Add(other, big.NewInt(x))
				if x > best {
					best = x
				}
				if x > 0 && (smallest == nil || x < *smallest) {
					y := x
					smallest = &y
				}
			}
			envy := other.Cmp(own) > 0
			ef1 := !envy || new(big.Int).Sub(other, big.NewInt(best)).Cmp(own) <= 0
			efx := !envy || smallest != nil && new(big.Int).Sub(other, big.NewInt(*smallest)).Cmp(own) <= 0
			allEF1 = allEF1 && ef1
			allEFX = allEFX && efx
			out = append(out, al.Inputs{"agent": int64(i), "other": int64(j), "own_value": own.String(), "other_value": other.String(), "envy": envy, "ef1": ef1, "efx_positive_items": efx})
		}
	}
	return al.Inputs{"pairs": out, "all_ef1": allEF1, "all_efx_positive_items": allEFX}, nil
}
func v97Nash(ctx context.Context, in al.Inputs) (any, error) {
	a, e := v97Matrix(in["valuations"], 1, 4, 0, 8)
	if e != nil {
		return nil, e
	}
	n, m := len(a), len(a[0])
	u := make([]*big.Int, n)
	for i := range u {
		u[i] = new(big.Int)
	}
	path := make([]int64, m)
	var best []int64
	var bestU []any
	bestPositive := -1
	var bestProduct *big.Int
	var walk func(int) error
	walk = func(j int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if j == m {
			p := 0
			prod := big.NewInt(1)
			for _, v := range u {
				if v.Sign() > 0 {
					p++
					prod.Mul(prod, v)
				}
			}
			if p > bestPositive || p == bestPositive && prod.Cmp(bestProduct) > 0 {
				bestPositive = p
				bestProduct = prod
				best = append([]int64{}, path...)
				bestU = []any{}
				for _, v := range u {
					bestU = append(bestU, v.String())
				}
			}
			return nil
		}
		for i := 0; i < n; i++ {
			path[j] = int64(i)
			x := big.NewInt(a[i][j])
			u[i].Add(u[i], x)
			if e := walk(j + 1); e != nil {
				return e
			}
			u[i].Sub(u[i], x)
		}
		return nil
	}
	if e := walk(0); e != nil {
		return nil, e
	}
	return al.Inputs{"owners": v97Any(best), "utilities": bestU, "positive_count": int64(bestPositive), "positive_product": bestProduct.String()}, nil
}
