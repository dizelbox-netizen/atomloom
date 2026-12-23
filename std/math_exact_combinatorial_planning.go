package std

import (
	"context"
	"math/big"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactCombinatorialPlanning(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "math.integer_partition_count_int", Version: "1.0.0", Inputs: al.Ports{"n": al.Int, "max_part": al.Int, "distinct": al.Bool}, Output: al.String, Effect: al.Pure}, Apply: comb23Partition},
		{Descriptor: al.Spec{Name: "math.multiset_permutation_rank_int", Version: "1.0.0", Inputs: al.Ports{"sequence": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: comb23Rank},
		{Descriptor: al.Spec{Name: "math.multiset_permutation_unrank_int", Version: "1.0.0", Inputs: al.Ports{"multiset": al.Array, "rank": al.String}, Output: al.Array, Effect: al.Pure}, Apply: comb23Unrank},
		{Descriptor: al.Spec{Name: "math.linear_congruence_int", Version: "1.0.0", Inputs: al.Ports{"a": al.Int, "b": al.Int, "modulus": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: comb23Congruence},
		{Descriptor: al.Spec{Name: "optimization.minimum_weight_vertex_cover_tree_int", Version: "1.0.0", Inputs: al.Ports{"weights": al.Array, "edges": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: comb23VertexCover},
		{Descriptor: al.Spec{Name: "optimization.multiple_choice_budget_int", Version: "1.0.0", Inputs: al.Ports{"groups": al.Records, "budget": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: comb23Budget},
	} {
		if err := r.Register(spec); err != nil {
			return err
		}
	}
	return nil
}
func comb23Partition(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	n, nok := in["n"].(int64)
	m, mok := in["max_part"].(int64)
	distinct, dok := in["distinct"].(bool)
	if len(in) != 3 || !nok || !mok || !dok || n < 0 || m < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if n > 512 || m > 512 {
		return nil, al.Reject(al.Limit)
	}
	dp := make([]*big.Int, n+1)
	for i := range dp {
		dp[i] = new(big.Int)
	}
	dp[0].SetInt64(1)
	for p := int64(1); p <= min(n, m); p++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if distinct {
			for v := n; v >= p; v-- {
				dp[v].Add(dp[v], dp[v-p])
			}
		} else {
			for v := p; v <= n; v++ {
				dp[v].Add(dp[v], dp[v-p])
			}
		}
	}
	return inferenceFinish(ctx, dp[n].String())
}
func comb23Counts(a []int64) ([]int64, map[int64]int64, *big.Int) {
	counts := map[int64]int64{}
	keys := []int64{}
	ways := big.NewInt(1)
	var n int64
	for _, v := range a {
		if counts[v] == 0 {
			keys = append(keys, v)
		}
		counts[v]++
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, v := range keys {
		c := counts[v]
		n += c
		ways.Mul(ways, new(big.Int).Binomial(n, c))
	}
	return keys, counts, ways
}
func comb23Block(ways *big.Int, c, n int64) *big.Int {
	return new(big.Int).Quo(new(big.Int).Mul(ways, big.NewInt(c)), big.NewInt(n))
}
func comb23Rank(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["sequence"], 32)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	keys, counts, ways := comb23Counts(a)
	total := ways.String()
	rank := new(big.Int)
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := int64(len(a) - i)
		for _, v := range keys {
			if v >= x {
				break
			}
			if counts[v] > 0 {
				rank.Add(rank, comb23Block(ways, counts[v], n))
			}
		}
		ways = comb23Block(ways, counts[x], n)
		counts[x]--
	}
	return inferenceFinish(ctx, al.Inputs{"rank": rank.String(), "permutation_count": total})
}
func comb23Unrank(ctx context.Context, in al.Inputs) (any, error) {
	a, e := algebraInts(ctx, in["multiset"], 32)
	if e != nil {
		return nil, e
	}
	raw, ok := in["rank"].(string)
	if len(in) != 2 || !ok || len(raw) == 0 || len(raw) > 36 || len(raw) > 1 && raw[0] == '0' {
		return nil, al.Reject(al.Invalid)
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return nil, al.Reject(al.Invalid)
		}
	}
	rank, ok := new(big.Int).SetString(raw, 10)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	keys, counts, ways := comb23Counts(a)
	if rank.Cmp(ways) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, len(a))
	for i := range out {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := int64(len(a) - i)
		found := false
		for _, v := range keys {
			if counts[v] == 0 {
				continue
			}
			block := comb23Block(ways, counts[v], n)
			if rank.Cmp(block) < 0 {
				out[i] = v
				ways = block
				counts[v]--
				found = true
				break
			}
			rank.Sub(rank, block)
		}
		if !found {
			return nil, al.Reject(al.Failed)
		}
	}
	return inferenceFinish(ctx, out)
}
func comb23Congruence(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, aok := in["a"].(int64)
	b, bok := in["b"].(int64)
	m, mok := in["modulus"].(int64)
	if len(in) != 3 || !aok || !bok || !mok || m <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	aa, bb, mm := big.NewInt(a), big.NewInt(b), big.NewInt(m)
	g := new(big.Int).GCD(nil, nil, aa, mm)
	if new(big.Int).Mod(bb, g).Sign() != 0 {
		return inferenceFinish(ctx, al.Inputs{"solvable": false, "first": nil, "step": nil, "count": int64(0)})
	}
	step := new(big.Int).Quo(mm, g)
	first := new(big.Int)
	if step.Cmp(big.NewInt(1)) > 0 {
		ar := new(big.Int).Quo(aa, g)
		br := new(big.Int).Quo(bb, g)
		inv := new(big.Int).ModInverse(ar, step)
		if inv == nil {
			return nil, al.Reject(al.Failed)
		}
		first.Mod(new(big.Int).Mul(inv, br), step)
	}
	return inferenceFinish(ctx, al.Inputs{"solvable": true, "first": first.Int64(), "step": step.Int64(), "count": g.Int64()})
}

type comb23Cover struct{ cost, mask *big.Int }

func comb23Better(a, b comb23Cover) comb23Cover {
	z := a.cost.Cmp(b.cost)
	if z < 0 || z == 0 && a.mask.Cmp(b.mask) < 0 {
		return a
	}
	return b
}
func comb23Add(a, b comb23Cover) comb23Cover {
	return comb23Cover{new(big.Int).Add(a.cost, b.cost), new(big.Int).Or(a.mask, b.mask)}
}
func comb23VertexCover(ctx context.Context, in al.Inputs) (any, error) {
	w, e := algebraInts(ctx, in["weights"], 256)
	if e != nil {
		return nil, e
	}
	n := len(w)
	edges, ok := in["edges"].([]any)
	if len(in) != 2 || !ok || len(edges) != n-1 {
		return nil, al.Reject(al.Invalid)
	}
	for _, x := range w {
		if x < 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	adj := make([][]int, n)
	seen := map[[2]int]bool{}
	for _, row := range edges {
		v, e := inferenceRow(ctx, row, "a", "b")
		if e != nil {
			return nil, e
		}
		a, b := int(v[0]), int(v[1])
		if v[0] < 0 || v[0] >= int64(n) || v[1] < 0 || v[1] >= int64(n) || a == b {
			return nil, al.Reject(al.Invalid)
		}
		key := [2]int{min(a, b), max(a, b)}
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		seen[key] = true
		adj[a] = append(adj[a], b)
		adj[b] = append(adj[b], a)
	}
	visited := make([]bool, n)
	var walk func(int, int) (comb23Cover, comb23Cover, error)
	walk = func(u, parent int) (comb23Cover, comb23Cover, error) {
		if ctx.Err() != nil {
			return comb23Cover{}, comb23Cover{}, al.Reject(al.Canceled)
		}
		if visited[u] {
			return comb23Cover{}, comb23Cover{}, al.Reject(al.Invalid)
		}
		visited[u] = true
		skip := comb23Cover{new(big.Int), new(big.Int)}
		take := comb23Cover{big.NewInt(w[u]), new(big.Int).SetBit(new(big.Int), n-1-u, 1)}
		for _, v := range adj[u] {
			if v == parent {
				continue
			}
			a, b, e := walk(v, u)
			if e != nil {
				return comb23Cover{}, comb23Cover{}, e
			}
			skip = comb23Add(skip, b)
			take = comb23Add(take, comb23Better(a, b))
		}
		return skip, take, nil
	}
	a, b, e := walk(0, -1)
	if e != nil {
		return nil, e
	}
	for _, v := range visited {
		if !v {
			return nil, al.Reject(al.Invalid)
		}
	}
	best := comb23Better(a, b)
	ordinals := []any{}
	for i := 0; i < n; i++ {
		if best.mask.Bit(n-1-i) == 1 {
			ordinals = append(ordinals, int64(i))
		}
	}
	return inferenceFinish(ctx, al.Inputs{"weight": best.cost.String(), "ordinals": ordinals})
}

type comb23Option struct{ cost, value int64 }

func comb23Budget(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := inferenceArray(ctx, in["groups"], 64)
	if e != nil {
		return nil, e
	}
	budget, ok := in["budget"].(int64)
	if len(in) != 2 || !ok || budget < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if budget > 512 {
		return nil, al.Reject(al.Limit)
	}
	groups := make([][]comb23Option, len(rows))
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		options, e := inferenceArray(ctx, row["options"], 16)
		if e != nil {
			return nil, e
		}
		groups[i] = make([]comb23Option, len(options))
		for j, o := range options {
			x, e := inferenceRow(ctx, o, "cost", "value")
			if e != nil {
				return nil, e
			}
			if x[0] < 0 {
				return nil, al.Reject(al.Invalid)
			}
			groups[i][j] = comb23Option{x[0], x[1]}
		}
	}
	dp := make([]*big.Int, budget+1)
	for i := range dp {
		dp[i] = new(big.Int)
	}
	choice := make([][]int, len(groups))
	for g := len(groups) - 1; g >= 0; g-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]*big.Int, budget+1)
		choice[g] = make([]int, budget+1)
		for remaining := int64(0); remaining <= budget; remaining++ {
			for j, o := range groups[g] {
				if o.cost > remaining || dp[remaining-o.cost] == nil {
					continue
				}
				v := new(big.Int).Add(big.NewInt(o.value), dp[remaining-o.cost])
				if next[remaining] == nil || v.Cmp(next[remaining]) > 0 {
					next[remaining] = v
					choice[g][remaining] = j
				}
			}
		}
		dp = next
	}
	if dp[budget] == nil {
		return inferenceFinish(ctx, al.Inputs{"feasible": false, "value": nil, "cost": nil, "choices": []any{}})
	}
	remaining := budget
	out := make([]any, len(groups))
	for g := range groups {
		j := choice[g][remaining]
		out[g] = int64(j)
		remaining -= groups[g][j].cost
	}
	return inferenceFinish(ctx, al.Inputs{"feasible": true, "value": dp[budget].String(), "cost": budget - remaining, "choices": out})
}
