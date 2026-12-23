package std

import (
	"container/heap"
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
	"sort"
)

func registerExactOptimizationModels(r *al.Registry) error {
	for _, spec := range []al.Func{
		{Descriptor: al.Spec{Name: "optimization.simplex_projection_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "target": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: exactModelSimplex},
		{Descriptor: al.Spec{Name: "optimization.bounded_quadratic_allocation_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "target": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: exactModelAllocation},
		{Descriptor: al.Spec{Name: "optimization.isotonic_regression_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: exactModelIsotonic},
		{Descriptor: al.Spec{Name: "optimization.cluster_1d_k_median_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Array, "cluster_count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: exactModelKMedian},
		{Descriptor: al.Spec{Name: "optimization.optimal_search_tree_int", Version: "1.0.0", Inputs: al.Ports{"frequencies": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: exactModelSearchTree},
		{Descriptor: al.Spec{Name: "math.matrix_power_int", Version: "1.0.0", Inputs: al.Ports{"matrix": al.Array, "exponent": al.Int}, Output: al.Array, Effect: al.Pure}, Apply: exactModelMatrixPower},
	} {
		if e := r.Register(spec); e != nil {
			return e
		}
	}
	return nil
}
func exactModelArray(ctx context.Context, v any, cap int) ([]any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func exactModelInts(ctx context.Context, v any, cap int) ([]int64, error) {
	a, e := exactModelArray(ctx, v, cap)
	if e != nil {
		return nil, e
	}
	x := make([]int64, len(a))
	for i, v := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		x[i] = n
	}
	return x, nil
}
func exactModelRow(ctx context.Context, v any, k1, k2 string) (int64, int64, error) {
	if ctx.Err() != nil {
		return 0, 0, al.Reject(al.Canceled)
	}
	o, ok := v.(al.Inputs)
	a, aok := o[k1].(int64)
	b, bok := o[k2].(int64)
	if !ok || len(o) != 2 || !aok || !bok {
		return 0, 0, al.Reject(al.Invalid)
	}
	return a, b, nil
}
func exactModelFinish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func exactModelRat(v *big.Rat) al.Inputs {
	return al.Inputs{"numerator": v.Num().String(), "denominator": v.Denom().String()}
}
func exactModelSimplex(ctx context.Context, in al.Inputs) (any, error) {
	x, e := exactModelInts(ctx, in["samples"], 4096)
	if e != nil {
		return nil, e
	}
	target, ok := in["target"].(int64)
	if len(in) != 2 || !ok || target < 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, len(x))
	if target == 0 {
		for i := range out {
			out[i] = exactModelRat(new(big.Rat))
		}
		return exactModelFinish(ctx, al.Inputs{"threshold": nil, "values": out})
	}
	ordered := slices.Clone(x)
	slices.Sort(ordered)
	slices.Reverse(ordered)
	sum := new(big.Int)
	var tau *big.Rat
	for i, v := range ordered {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sum.Add(sum, big.NewInt(v))
		t := new(big.Rat).SetFrac(new(big.Int).Sub(sum, big.NewInt(target)), big.NewInt(int64(i+1)))
		if new(big.Rat).SetInt64(v).Cmp(t) > 0 {
			tau = t
		} else {
			break
		}
	}
	if tau == nil {
		return nil, al.Reject(al.Failed)
	}
	for i, v := range x {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := new(big.Rat).Sub(new(big.Rat).SetInt64(v), tau)
		if p.Sign() < 0 {
			p.SetInt64(0)
		}
		out[i] = exactModelRat(p)
	}
	return exactModelFinish(ctx, al.Inputs{"threshold": exactModelRat(tau), "values": out})
}

type exactModelMarginal struct {
	ordinal int
	value   *big.Int
}
type exactModelHeap []exactModelMarginal

func (h exactModelHeap) Len() int { return len(h) }
func (h exactModelHeap) Less(i, j int) bool {
	c := h[i].value.Cmp(h[j].value)
	return c < 0 || c == 0 && h[i].ordinal < h[j].ordinal
}
func (h exactModelHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *exactModelHeap) Push(v any)   { *h = append(*h, v.(exactModelMarginal)) }
func (h *exactModelHeap) Pop() any     { o := *h; n := len(o); v := o[n-1]; *h = o[:n-1]; return v }
func exactModelAllocation(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := exactModelArray(ctx, in["rows"], 256)
	if e != nil {
		return nil, e
	}
	target, ok := in["target"].(int64)
	if len(in) != 2 || !ok || target < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if target > 65536 {
		return nil, al.Reject(al.Limit)
	}
	desired, cap, allocated := make([]int64, len(raw)), make([]int64, len(raw)), make([]int64, len(raw))
	var available int64
	h := exactModelHeap{}
	for i, v := range raw {
		d, c, e := exactModelRow(ctx, v, "desired", "capacity")
		if e != nil {
			return nil, e
		}
		if c < 0 {
			return nil, al.Reject(al.Invalid)
		}
		desired[i], cap[i] = d, c
		available += min(c, target-available)
		if c > 0 {
			delta := new(big.Int).Neg(big.NewInt(d))
			delta.Lsh(delta, 1)
			delta.Add(delta, big.NewInt(1))
			heap.Push(&h, exactModelMarginal{i, delta})
		}
	}
	if available < target {
		return exactModelFinish(ctx, al.Inputs{"feasible": false, "allocation": nil, "squared_error": nil})
	}
	for t := int64(0); t < target; t++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if h.Len() == 0 {
			return nil, al.Reject(al.Failed)
		}
		v := heap.Pop(&h).(exactModelMarginal)
		allocated[v.ordinal]++
		if allocated[v.ordinal] < cap[v.ordinal] {
			v.value.Add(v.value, big.NewInt(2))
			heap.Push(&h, v)
		}
	}
	out := make([]any, len(raw))
	errsum := new(big.Int)
	for i, v := range allocated {
		out[i] = v
		d := new(big.Int).Sub(big.NewInt(v), big.NewInt(desired[i]))
		errsum.Add(errsum, d.Mul(d, d))
	}
	return exactModelFinish(ctx, al.Inputs{"feasible": true, "allocation": out, "squared_error": errsum.String()})
}

type exactModelBlock struct {
	start, end int
	w, wx, wxx *big.Int
}

func exactModelIsotonic(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := exactModelArray(ctx, in["rows"], 4096)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	blocks := []exactModelBlock{}
	for i, v := range raw {
		a, w, e := exactModelRow(ctx, v, "value", "weight")
		if e != nil {
			return nil, e
		}
		if w <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		x, y := big.NewInt(a), big.NewInt(w)
		wx := new(big.Int).Mul(x, y)
		wxx := new(big.Int).Mul(wx, x)
		blocks = append(blocks, exactModelBlock{i, i + 1, y, wx, wxx})
		for len(blocks) > 1 {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			j := len(blocks) - 1
			p, q := blocks[j-1], blocks[j]
			if new(big.Int).Mul(p.wx, q.w).Cmp(new(big.Int).Mul(q.wx, p.w)) <= 0 {
				break
			}
			p.end = q.end
			p.w.Add(p.w, q.w)
			p.wx.Add(p.wx, q.wx)
			p.wxx.Add(p.wxx, q.wxx)
			blocks[j-1] = p
			blocks = blocks[:j]
		}
	}
	out := make([]any, len(blocks))
	total := new(big.Rat)
	for i, b := range blocks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		mean := new(big.Rat).SetFrac(b.wx, b.w)
		errsum := new(big.Rat).Sub(new(big.Rat).SetInt(b.wxx), new(big.Rat).SetFrac(new(big.Int).Mul(b.wx, b.wx), b.w))
		total.Add(total, errsum)
		out[i] = al.Inputs{"start": int64(b.start), "end": int64(b.end), "mean": exactModelRat(mean), "weight": b.w.String(), "sse": exactModelRat(errsum)}
	}
	return exactModelFinish(ctx, al.Inputs{"total_sse": exactModelRat(total), "blocks": out})
}
func exactModelKMedian(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := exactModelInts(ctx, in["samples"], 128)
	if e != nil {
		return nil, e
	}
	k, ok := in["cluster_count"].(int64)
	if len(in) != 2 || !ok || k < 1 || k > 16 || k > int64(len(raw)) {
		return nil, al.Reject(al.Invalid)
	}
	n := len(raw)
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := raw[order[i]], raw[order[j]]
		if a != b {
			return a < b
		}
		return order[i] < order[j]
	})
	x := make([]int64, n)
	prefix := make([]big.Int, n+1)
	for i, j := range order {
		x[i] = raw[j]
		prefix[i+1].Add(&prefix[i], big.NewInt(x[i]))
	}
	interval := func(a, b int) (int64, *big.Int) {
		mid := (a + b - 1) / 2
		v := x[mid]
		m := big.NewInt(v)
		left := new(big.Int).Sub(new(big.Int).Mul(m, big.NewInt(int64(mid-a))), new(big.Int).Sub(&prefix[mid], &prefix[a]))
		right := new(big.Int).Sub(new(big.Int).Sub(&prefix[b], &prefix[mid+1]), new(big.Int).Mul(m, big.NewInt(int64(b-mid-1))))
		return v, left.Add(left, right)
	}
	dp := make([][]*big.Int, int(k)+1)
	prev := make([][]int, int(k)+1)
	for j := range dp {
		dp[j] = make([]*big.Int, n+1)
		prev[j] = make([]int, n+1)
	}
	dp[0][0] = new(big.Int)
	for j := 1; j <= int(k); j++ {
		for b := j; b <= n; b++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for a := j - 1; a < b; a++ {
				if dp[j-1][a] == nil {
					continue
				}
				_, v := interval(a, b)
				v.Add(v, dp[j-1][a])
				if dp[j][b] == nil || v.Cmp(dp[j][b]) < 0 {
					dp[j][b] = v
					prev[j][b] = a
				}
			}
		}
	}
	out := []any{}
	end := n
	for j := int(k); j > 0; j-- {
		start := prev[j][end]
		median, cost := interval(start, end)
		ids := make([]any, end-start)
		for i := start; i < end; i++ {
			ids[i-start] = int64(order[i])
		}
		out = append(out, al.Inputs{"median": median, "cost": cost.String(), "ordinals": ids})
		end = start
	}
	slices.Reverse(out)
	return exactModelFinish(ctx, al.Inputs{"total_cost": dp[int(k)][n].String(), "clusters": out})
}
func exactModelSearchTree(ctx context.Context, in al.Inputs) (any, error) {
	x, e := exactModelInts(ctx, in["frequencies"], 128)
	if e != nil {
		return nil, e
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	n := len(x)
	prefix := make([]big.Int, n+1)
	for i, v := range x {
		if v < 0 {
			return nil, al.Reject(al.Invalid)
		}
		prefix[i+1].Add(&prefix[i], big.NewInt(v))
	}
	dp := make([][]*big.Int, n+1)
	root := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]*big.Int, n+1)
		root[i] = make([]int, n+1)
		dp[i][i] = new(big.Int)
	}
	for size := 1; size <= n; size++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for a := 0; a+size <= n; a++ {
			b := a + size
			w := new(big.Int).Sub(&prefix[b], &prefix[a])
			for k := a; k < b; k++ {
				cost := new(big.Int).Add(w, new(big.Int).Add(dp[a][k], dp[k+1][b]))
				if dp[a][b] == nil || cost.Cmp(dp[a][b]) < 0 {
					dp[a][b] = cost
					root[a][b] = k
				}
			}
		}
	}
	nodes := make([]any, n)
	var visit func(int, int, any, int64)
	visit = func(a, b int, parent any, depth int64) {
		if a == b {
			return
		}
		k := root[a][b]
		nodes[k] = al.Inputs{"ordinal": int64(k), "parent": parent, "depth": depth}
		visit(a, k, int64(k), depth+1)
		visit(k+1, b, int64(k), depth+1)
	}
	visit(0, n, nil, 1)
	return exactModelFinish(ctx, al.Inputs{"weighted_depth": dp[0][n].String(), "root": int64(root[0][n]), "nodes": nodes})
}
func exactModelMatrixPower(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := exactModelArray(ctx, in["matrix"], 12)
	if e != nil {
		return nil, e
	}
	exponent, ok := in["exponent"].(int64)
	if len(in) != 2 || !ok || exponent < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if exponent > 32 {
		return nil, al.Reject(al.Limit)
	}
	n := len(raw)
	matrix := make([][]*big.Int, n)
	result := make([][]*big.Int, n)
	for i, v := range raw {
		x, e := exactModelInts(ctx, v, 12)
		if e != nil {
			return nil, e
		}
		if len(x) != n {
			return nil, al.Reject(al.Invalid)
		}
		matrix[i] = make([]*big.Int, n)
		result[i] = make([]*big.Int, n)
		for j, a := range x {
			matrix[i][j] = big.NewInt(a)
			result[i][j] = new(big.Int)
			if i == j {
				result[i][j].SetInt64(1)
			}
		}
	}
	mul := func(a, b [][]*big.Int) ([][]*big.Int, error) {
		out := make([][]*big.Int, n)
		for i := 0; i < n; i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			out[i] = make([]*big.Int, n)
			for j := 0; j < n; j++ {
				sum := new(big.Int)
				for k := 0; k < n; k++ {
					sum.Add(sum, new(big.Int).Mul(a[i][k], b[k][j]))
				}
				out[i][j] = sum
			}
		}
		return out, nil
	}
	for k := exponent; k > 0; k >>= 1 {
		if k&1 != 0 {
			result, e = mul(result, matrix)
			if e != nil {
				return nil, e
			}
		}
		if k > 1 {
			matrix, e = mul(matrix, matrix)
			if e != nil {
				return nil, e
			}
		}
	}
	out := make([]any, n)
	for i, row := range result {
		a := make([]any, n)
		for j, v := range row {
			a[j] = v.String()
		}
		out[i] = a
	}
	return exactModelFinish(ctx, out)
}
