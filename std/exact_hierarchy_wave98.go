package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"sort"
	"strconv"
	"strings"
)

func registerHierarchyWave98(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "math.upgma_average_linkage_dendrogram_int", Version: "1.0.0", Inputs: al.Ports{"distances": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: h98UPGMA},
		{Descriptor: al.Spec{Name: "math.neighbor_joining_distance_tree_int", Version: "1.0.0", Inputs: al.Ports{"distances": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: h98NJ},
		{Descriptor: al.Spec{Name: "math.additive_tree_metric_four_point_audit_int", Version: "1.0.0", Inputs: al.Ports{"distances": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: h98FourPoint},
		{Descriptor: al.Spec{Name: "metrics.dendrogram_cophenetic_distortion_int", Version: "1.0.0", Inputs: al.Ports{"tree": al.Object, "heights": al.Array, "distances": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: h98Cophenetic},
		{Descriptor: al.Spec{Name: "metrics.rooted_tree_cluster_distance_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Object, "right": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: h98RF},
		{Descriptor: al.Spec{Name: "metrics.unrooted_tree_quartet_agreement_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Object, "right": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: h98Quartet},
		{Descriptor: al.Spec{Name: "math.rooted_tree_majority_consensus_clusters_int", Version: "1.0.0", Inputs: al.Ports{"trees": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: h98Consensus},
		{Descriptor: al.Spec{Name: "math.rooted_tree_optimal_state_support_int", Version: "1.0.0", Inputs: al.Ports{"tree": al.Object, "leaf_states": al.Array, "transition_costs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: h98Support},
		{Descriptor: al.Spec{Name: "text.ordered_labeled_tree_edit_distance_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Object, "right": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: h98Edit},
		{Descriptor: al.Spec{Name: "math.rooted_tree_maximum_agreement_leaf_subset_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Object, "right": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: h98MAST},
		{Descriptor: al.Spec{Name: "math.rooted_binary_tree_reconciliation_int", Version: "1.0.0", Inputs: al.Ports{"lineage": al.Object, "reference": al.Object, "leaf_mapping": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: h98Reconcile},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func h98Array(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func h98Matrix(ctx context.Context, v any, lo, hi int, metric bool) ([][]int64, error) {
	a, e := h98Array(v, lo, hi)
	if e != nil {
		return nil, e
	}
	n := len(a)
	d := make([][]int64, n)
	for i, row := range a {
		d[i], e = r80Ints(ctx, row, n, n)
		if e != nil {
			return nil, e
		}
		for _, x := range d[i] {
			if x < 0 {
				return nil, al.Reject(al.Invalid)
			}
			if x > 1000000000 {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	if metric {
		for i := range d {
			for j := range d {
				if i == j && d[i][j] != 0 || i != j && (d[i][j] == 0 || d[i][j] != d[j][i]) {
					return nil, al.Reject(al.Invalid)
				}
			}
		}
	}
	return d, nil
}
func h98Triangle(d [][]int64) []int64 {
	for i := range d {
		for j := i + 1; j < len(d); j++ {
			for k := range d {
				if k != i && k != j && d[i][j] > d[i][k]+d[k][j] {
					return []int64{int64(i), int64(j), int64(k)}
				}
			}
		}
	}
	return nil
}
func h98Rat(x int64) *big.Rat { return new(big.Rat).SetInt64(x) }
func h98UPGMA(ctx context.Context, in al.Inputs) (any, error) {
	d, e := h98Matrix(ctx, in["distances"], 1, 16, true)
	if e != nil {
		return nil, e
	}
	n := len(d)
	active := []int{}
	members := map[int][]int{}
	for i := range d {
		active = append(active, i)
		members[i] = []int{i}
	}
	merges := []al.Inputs{}
	for len(active) > 1 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best := new(big.Rat)
		u, v := 0, 0
		set := false
		for i, a := range active {
			for _, b := range active[i+1:] {
				sum := int64(0)
				for _, x := range members[a] {
					for _, y := range members[b] {
						sum += d[x][y]
					}
				}
				q := new(big.Rat).SetFrac64(sum, int64(len(members[a])*len(members[b])))
				if !set || q.Cmp(best) < 0 {
					best = q
					u, v = a, b
					set = true
				}
			}
		}
		id := n + len(merges)
		m := append(append([]int{}, members[u]...), members[v]...)
		members[id] = m
		merges = append(merges, al.Inputs{"node": int64(id), "left": int64(u), "right": int64(v), "height": new(big.Rat).Quo(best, h98Rat(2)).RatString(), "size": int64(len(m))})
		next := []int{}
		for _, x := range active {
			if x != u && x != v {
				next = append(next, x)
			}
		}
		active = append(next, id)
	}
	return wave12Finish(ctx, al.Inputs{"root": int64(active[0]), "merges": merges})
}
func h98NJ(ctx context.Context, in al.Inputs) (any, error) {
	d, e := h98Matrix(ctx, in["distances"], 2, 8, true)
	if e != nil {
		return nil, e
	}
	if h98Triangle(d) != nil {
		return nil, al.Reject(al.Invalid)
	}
	n := len(d)
	D := make([][]*big.Rat, 2*n)
	for i := range D {
		D[i] = make([]*big.Rat, 2*n)
		for j := range D[i] {
			D[i][j] = new(big.Rat)
		}
	}
	active := []int{}
	for i := range d {
		active = append(active, i)
		for j, x := range d[i] {
			D[i][j].SetInt64(x)
		}
	}
	edges := []al.Inputs{}
	add := func(u, v int, x *big.Rat) error {
		if x.Sign() < 0 {
			return al.Reject(al.Invalid)
		}
		if u > v {
			u, v = v, u
		}
		edges = append(edges, al.Inputs{"u": int64(u), "v": int64(v), "length": x.RatString()})
		return nil
	}
	id := n
	for len(active) > 2 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := len(active)
		s := map[int]*big.Rat{}
		for _, i := range active {
			s[i] = new(big.Rat)
			for _, j := range active {
				s[i].Add(s[i], D[i][j])
			}
		}
		var best *big.Rat
		u, v := 0, 0
		for i, a := range active {
			for _, b := range active[i+1:] {
				q := new(big.Rat).Mul(h98Rat(int64(m-2)), D[a][b])
				q.Sub(q, s[a])
				q.Sub(q, s[b])
				if best == nil || q.Cmp(best) < 0 {
					best = q
					u, v = a, b
				}
			}
		}
		delta := new(big.Rat).Sub(s[u], s[v])
		delta.Quo(delta, h98Rat(int64(m-2)))
		limb := new(big.Rat).Add(D[u][v], delta)
		limb.Quo(limb, h98Rat(2))
		if e := add(u, id, limb); e != nil {
			return nil, e
		}
		if e := add(v, id, new(big.Rat).Sub(D[u][v], limb)); e != nil {
			return nil, e
		}
		next := []int{}
		for _, k := range active {
			if k == u || k == v {
				continue
			}
			q := new(big.Rat).Add(D[u][k], D[v][k])
			q.Sub(q, D[u][v])
			q.Quo(q, h98Rat(2))
			if q.Sign() < 0 {
				return nil, al.Reject(al.Invalid)
			}
			D[k][id].Set(q)
			D[id][k].Set(q)
			next = append(next, k)
		}
		active = append(next, id)
		id++
	}
	if e := add(active[0], active[1], D[active[0]][active[1]]); e != nil {
		return nil, e
	}
	sort.Slice(edges, func(i, j int) bool {
		a, b := edges[i], edges[j]
		if a["u"] != b["u"] {
			return a["u"].(int64) < b["u"].(int64)
		}
		return a["v"].(int64) < b["v"].(int64)
	})
	return wave12Finish(ctx, al.Inputs{"node_count": int64(id), "edges": edges})
}
func h98FourPoint(ctx context.Context, in al.Inputs) (any, error) {
	d, e := h98Matrix(ctx, in["distances"], 1, 16, true)
	if e != nil {
		return nil, e
	}
	if w := h98Triangle(d); w != nil {
		return wave12Finish(ctx, al.Inputs{"additive": false, "reason": "triangle", "witness": w})
	}
	n := len(d)
	for a := 0; a < n; a++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for b := a + 1; b < n; b++ {
			for c := b + 1; c < n; c++ {
				for z := c + 1; z < n; z++ {
					s := []int64{d[a][b] + d[c][z], d[a][c] + d[b][z], d[a][z] + d[b][c]}
					sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
					if s[1] != s[2] {
						return wave12Finish(ctx, al.Inputs{"additive": false, "reason": "four_point", "witness": []int64{int64(a), int64(b), int64(c), int64(z)}, "sorted_sums": s})
					}
				}
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"additive": true})
}

type h98Tree struct {
	parent, labels []int64
	children       [][]int
	leaf           []int
	masks          []uint64
	depth          []int
}

func h98ReadTree(ctx context.Context, v any, maxNodes, maxLeaves int, topology bool) (h98Tree, error) {
	var t h98Tree
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 2 {
		return t, al.Reject(al.Invalid)
	}
	p, e := r80Ints(ctx, m["parents"], 1, maxNodes)
	if e != nil {
		return t, e
	}
	n := len(p)
	l, e := r80Ints(ctx, m["labels"], n, n)
	if e != nil {
		return t, e
	}
	if p[0] != -1 {
		return t, al.Reject(al.Invalid)
	}
	t = h98Tree{parent: p, labels: l, children: make([][]int, n), masks: make([]uint64, n), depth: make([]int, n)}
	for i := 1; i < n; i++ {
		if p[i] < 0 || p[i] >= int64(i) {
			return t, al.Reject(al.Invalid)
		}
		q := int(p[i])
		t.children[q] = append(t.children[q], i)
		t.depth[i] = t.depth[q] + 1
	}
	if !topology {
		return t, nil
	}
	leaves := 0
	for i, c := range t.children {
		if len(c) == 0 {
			leaves++
		} else if len(c) == 1 || l[i] != -1 {
			return t, al.Reject(al.Invalid)
		}
	}
	if leaves > maxLeaves {
		return t, al.Reject(al.Limit)
	}
	t.leaf = make([]int, leaves)
	seen := make([]bool, leaves)
	for i, c := range t.children {
		if len(c) == 0 {
			x := l[i]
			if x < 0 || x >= int64(leaves) || seen[x] {
				return t, al.Reject(al.Invalid)
			}
			seen[x] = true
			t.leaf[x] = i
			t.masks[i] = 1 << x
		}
	}
	for i := n - 1; i > 0; i-- {
		t.masks[p[i]] |= t.masks[i]
	}
	return t, nil
}
func h98Topo(ctx context.Context, v any) (h98Tree, error) { return h98ReadTree(ctx, v, 31, 16, true) }
func h98LCA(t h98Tree, a, b int) int {
	for t.depth[a] > t.depth[b] {
		a = int(t.parent[a])
	}
	for t.depth[b] > t.depth[a] {
		b = int(t.parent[b])
	}
	for a != b {
		a = int(t.parent[a])
		b = int(t.parent[b])
	}
	return a
}
func h98Dist(t h98Tree, a, b int) int { return t.depth[a] + t.depth[b] - 2*t.depth[h98LCA(t, a, b)] }
func h98Wire(m uint64, n int) []int64 {
	a := []int64{}
	for i := 0; i < n; i++ {
		if m&(1<<i) != 0 {
			a = append(a, int64(i))
		}
	}
	return a
}
func h98Clusters(t h98Tree) map[uint64]bool {
	m := map[uint64]bool{}
	for i, x := range t.masks {
		if i != 0 && bits.OnesCount64(x) > 1 {
			m[x] = true
		}
	}
	return m
}
func h98ClusterWire(m map[uint64]bool, n int) [][]int64 {
	k := []uint64{}
	for x := range m {
		k = append(k, x)
	}
	sort.Slice(k, func(i, j int) bool { return k[i] < k[j] })
	out := [][]int64{}
	for _, x := range k {
		out = append(out, h98Wire(x, n))
	}
	return out
}
func h98Pair(ctx context.Context, in al.Inputs, maxLeaves int) (h98Tree, h98Tree, error) {
	a, e := h98ReadTree(ctx, in["left"], 31, maxLeaves, true)
	if e != nil {
		return a, h98Tree{}, e
	}
	b, e := h98ReadTree(ctx, in["right"], 31, maxLeaves, true)
	if e != nil {
		return a, b, e
	}
	if len(a.leaf) != len(b.leaf) {
		return a, b, al.Reject(al.Invalid)
	}
	return a, b, nil
}
func h98Cophenetic(ctx context.Context, in al.Inputs) (any, error) {
	t, e := h98Topo(ctx, in["tree"])
	if e != nil {
		return nil, e
	}
	d, e := h98Matrix(ctx, in["distances"], 1, 16, true)
	if e != nil {
		return nil, e
	}
	n := len(t.leaf)
	if len(d) != n {
		return nil, al.Reject(al.Invalid)
	}
	h, e := r80Ints(ctx, in["heights"], len(t.parent), len(t.parent))
	if e != nil {
		return nil, e
	}
	for i, x := range h {
		if x < 0 || i > 0 && x > h[t.parent[i]] || len(t.children[i]) == 0 && x != 0 {
			return nil, al.Reject(al.Invalid)
		}
		if x > 1000000000 {
			return nil, al.Reject(al.Limit)
		}
	}
	pred := make([][]int64, n)
	for i := range pred {
		pred[i] = make([]int64, n)
	}
	s := new(big.Int)
	mx := int64(0)
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			v := 2 * h[h98LCA(t, t.leaf[i], t.leaf[j])]
			pred[i][j], pred[j][i] = v, v
			z := v - d[i][j]
			if z < 0 {
				z = -z
			}
			if z > mx {
				mx = z
			}
			s.Add(s, new(big.Int).Mul(big.NewInt(z), big.NewInt(z)))
		}
	}
	return wave12Finish(ctx, al.Inputs{"cophenetic": pred, "squared_error": s.String(), "max_absolute_error": mx})
}
func h98RF(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := h98Pair(ctx, in, 16)
	if e != nil {
		return nil, e
	}
	x, y := h98Clusters(a), h98Clusters(b)
	left, right := map[uint64]bool{}, map[uint64]bool{}
	for k := range x {
		if !y[k] {
			left[k] = true
		}
	}
	for k := range y {
		if !x[k] {
			right[k] = true
		}
	}
	n := len(a.leaf)
	return wave12Finish(ctx, al.Inputs{"distance": int64(len(left) + len(right)), "left_only": h98ClusterWire(left, n), "right_only": h98ClusterWire(right, n)})
}
func h98QuartetShape(t h98Tree, a, b, c, d int) int {
	a, b, c, d = t.leaf[a], t.leaf[b], t.leaf[c], t.leaf[d]
	x := []int{h98Dist(t, a, b) + h98Dist(t, c, d), h98Dist(t, a, c) + h98Dist(t, b, d), h98Dist(t, a, d) + h98Dist(t, b, c)}
	best := 0
	for i := 1; i < 3; i++ {
		if x[i] < x[best] {
			best = i
		}
	}
	for i := range x {
		if i != best && x[i] == x[best] {
			return -1
		}
	}
	return best
}
func h98Quartet(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := h98Pair(ctx, in, 16)
	if e != nil {
		return nil, e
	}
	n := len(a.leaf)
	same, diff, both, one := int64(0), int64(0), int64(0), int64(0)
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := i + 1; j < n; j++ {
			for k := j + 1; k < n; k++ {
				for l := k + 1; l < n; l++ {
					x, y := h98QuartetShape(a, i, j, k, l), h98QuartetShape(b, i, j, k, l)
					switch {
					case x < 0 && y < 0:
						both++
					case x < 0 || y < 0:
						one++
					case x == y:
						same++
					default:
						diff++
					}
				}
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"same_resolved": same, "different_resolved": diff, "both_unresolved": both, "one_unresolved": one, "quartets": same + diff + both + one})
}
func h98Consensus(ctx context.Context, in al.Inputs) (any, error) {
	a, e := h98Array(in["trees"], 1, 16)
	if e != nil {
		return nil, e
	}
	n := -1
	counts := map[uint64]int{}
	for _, x := range a {
		t, e := h98Topo(ctx, x)
		if e != nil {
			return nil, e
		}
		if n < 0 {
			n = len(t.leaf)
		}
		if n != len(t.leaf) {
			return nil, al.Reject(al.Invalid)
		}
		for k := range h98Clusters(t) {
			counts[k]++
		}
	}
	keys := []uint64{}
	for k, v := range counts {
		if 2*v > len(a) {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := []al.Inputs{}
	for _, k := range keys {
		out = append(out, al.Inputs{"leaves": h98Wire(k, n), "support": int64(counts[k])})
	}
	return wave12Finish(ctx, al.Inputs{"tree_count": int64(len(a)), "clusters": out})
}
func h98Support(ctx context.Context, in al.Inputs) (any, error) {
	t, e := h98Topo(ctx, in["tree"])
	if e != nil {
		return nil, e
	}
	d, e := h98Matrix(ctx, in["transition_costs"], 1, 8, false)
	if e != nil {
		return nil, e
	}
	k, n := len(d), len(t.parent)
	states, e := r80Ints(ctx, in["leaf_states"], len(t.leaf), len(t.leaf))
	if e != nil {
		return nil, e
	}
	for _, x := range states {
		if x < 0 || x >= int64(k) {
			return nil, al.Reject(al.Invalid)
		}
	}
	const inf int64 = 1 << 60
	dp := make([][]int64, n)
	cnt := make([][]*big.Int, n)
	for i := n - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		dp[i] = make([]int64, k)
		cnt[i] = make([]*big.Int, k)
		for s := 0; s < k; s++ {
			cnt[i][s] = big.NewInt(1)
			if len(t.children[i]) == 0 {
				if int64(s) != states[t.labels[i]] {
					dp[i][s] = inf
					cnt[i][s].SetInt64(0)
				}
				continue
			}
			for _, c := range t.children[i] {
				min := inf
				ways := new(big.Int)
				for q := 0; q < k; q++ {
					if dp[c][q] == inf {
						continue
					}
					v := dp[c][q] + d[s][q]
					if v < min {
						min = v
						ways.Set(cnt[c][q])
					} else if v == min {
						ways.Add(ways, cnt[c][q])
					}
				}
				dp[i][s] += min
				cnt[i][s].Mul(cnt[i][s], ways)
			}
		}
	}
	best := inf
	ways := new(big.Int)
	support := make([]uint64, n)
	for s, v := range dp[0] {
		if v < best {
			best = v
			ways.Set(cnt[0][s])
			support[0] = 1 << s
		} else if v == best {
			ways.Add(ways, cnt[0][s])
			support[0] |= 1 << s
		}
	}
	for i := 0; i < n; i++ {
		for _, c := range t.children[i] {
			for s := 0; s < k; s++ {
				if support[i]&(1<<s) == 0 {
					continue
				}
				min := inf
				mask := uint64(0)
				for q := 0; q < k; q++ {
					if dp[c][q] == inf {
						continue
					}
					v := dp[c][q] + d[s][q]
					if v < min {
						min = v
						mask = 1 << q
					} else if v == min {
						mask |= 1 << q
					}
				}
				support[c] |= mask
			}
		}
	}
	out := [][]int64{}
	for _, m := range support {
		out = append(out, h98Wire(m, k))
	}
	return wave12Finish(ctx, al.Inputs{"minimum_cost": best, "optimal_assignments": ways.String(), "state_support": out})
}
func h98Edit(ctx context.Context, in al.Inputs) (any, error) {
	a, e := h98ReadTree(ctx, in["left"], 12, 0, false)
	if e != nil {
		return nil, e
	}
	b, e := h98ReadTree(ctx, in["right"], 12, 0, false)
	if e != nil {
		return nil, e
	}
	memo := map[string]int{}
	encode := func(x []int) string {
		z := make([]byte, len(x))
		for i, v := range x {
			z[i] = byte(v + 1)
		}
		return string(z)
	}
	size := func(t h98Tree, x []int) int {
		var visit func(int) int
		visit = func(v int) int {
			n := 1
			for _, c := range t.children[v] {
				n += visit(c)
			}
			return n
		}
		n := 0
		for _, v := range x {
			n += visit(v)
		}
		return n
	}
	var rec func([]int, []int) (int, error)
	rec = func(x, y []int) (int, error) {
		if ctx.Err() != nil {
			return 0, al.Reject(al.Canceled)
		}
		if len(x) == 0 {
			return size(b, y), nil
		}
		if len(y) == 0 {
			return size(a, x), nil
		}
		key := encode(x) + "\x00" + encode(y)
		if v, ok := memo[key]; ok {
			return v, nil
		}
		if len(memo) >= 65536 {
			return 0, al.Reject(al.Limit)
		}
		u, v := x[0], y[0]
		xx := append(append([]int{}, a.children[u]...), x[1:]...)
		yy := append(append([]int{}, b.children[v]...), y[1:]...)
		del, e := rec(xx, y)
		if e != nil {
			return 0, e
		}
		ins, e := rec(x, yy)
		if e != nil {
			return 0, e
		}
		child, e := rec(a.children[u], b.children[v])
		if e != nil {
			return 0, e
		}
		sib, e := rec(x[1:], y[1:])
		if e != nil {
			return 0, e
		}
		best := min(del+1, ins+1)
		cost := 0
		if a.labels[u] != b.labels[v] {
			cost = 1
		}
		best = min(best, child+sib+cost)
		memo[key] = best
		return best, nil
	}
	v, e := rec([]int{0}, []int{0})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"distance": int64(v)})
}
func h98Restriction(t h98Tree, mask uint64) string {
	var rec func(int) string
	rec = func(i int) string {
		if t.masks[i]&mask == 0 {
			return ""
		}
		if len(t.children[i]) == 0 {
			return strconv.FormatInt(t.labels[i], 10)
		}
		parts := []string{}
		for _, c := range t.children[i] {
			if x := rec(c); x != "" {
				parts = append(parts, x)
			}
		}
		if len(parts) == 1 {
			return parts[0]
		}
		sort.Strings(parts)
		return "(" + strings.Join(parts, ",") + ")"
	}
	return rec(0)
}
func h98MaskLex(a, b uint64, n int) bool {
	for i := 0; i < n; i++ {
		x, y := a&(1<<i) != 0, b&(1<<i) != 0
		if x != y {
			return x
		}
	}
	return false
}
func h98MAST(ctx context.Context, in al.Inputs) (any, error) {
	a, b, e := h98Pair(ctx, in, 12)
	if e != nil {
		return nil, e
	}
	n := len(a.leaf)
	best := uint64(0)
	k := 0
	for m := uint64(1); m < 1<<n; m++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := bits.OnesCount64(m)
		if s < k || s == k && !h98MaskLex(m, best, n) {
			continue
		}
		if h98Restriction(a, m) == h98Restriction(b, m) {
			best, k = m, s
		}
	}
	return wave12Finish(ctx, al.Inputs{"leaves": h98Wire(best, n), "cardinality": int64(k)})
}
func h98Reconcile(ctx context.Context, in al.Inputs) (any, error) {
	a, e := h98Topo(ctx, in["lineage"])
	if e != nil {
		return nil, e
	}
	b, e := h98Topo(ctx, in["reference"])
	if e != nil {
		return nil, e
	}
	for _, t := range []h98Tree{a, b} {
		for _, ch := range t.children {
			if len(ch) != 0 && len(ch) != 2 {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	m, e := r80Ints(ctx, in["leaf_mapping"], len(a.leaf), len(a.leaf))
	if e != nil {
		return nil, e
	}
	for _, x := range m {
		if x < 0 || x >= int64(len(b.leaf)) {
			return nil, al.Reject(al.Invalid)
		}
	}
	mapped := make([]int64, len(a.parent))
	dup := []int64{}
	loss := int64(0)
	for i := len(a.parent) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		ch := a.children[i]
		if len(ch) == 0 {
			mapped[i] = int64(b.leaf[m[a.labels[i]]])
			continue
		}
		x, y := int(mapped[ch[0]]), int(mapped[ch[1]])
		z := h98LCA(b, x, y)
		mapped[i] = int64(z)
		d := b.depth[x] + b.depth[y] - 2*b.depth[z]
		if x == z || y == z {
			dup = append(dup, int64(i))
			loss += int64(d)
		} else {
			loss += int64(d - 2)
		}
	}
	sort.Slice(dup, func(i, j int) bool { return dup[i] < dup[j] })
	return wave12Finish(ctx, al.Inputs{"mapped_reference_nodes": mapped, "duplication_nodes": dup, "duplications": int64(len(dup)), "losses": loss})
}
