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

func registerCombinatorialWave96(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "math.standard_young_tableau_count_int", Version: "1.0.0", Inputs: al.Ports{"shape": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: c96Standard},
		{Descriptor: al.Spec{Name: "math.semistandard_young_tableau_count_int", Version: "1.0.0", Inputs: al.Ports{"shape": al.Array, "alphabet": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: c96Semi},
		{Descriptor: al.Spec{Name: "math.robinson_schensted_permutation_tableaux_int", Version: "1.0.0", Inputs: al.Ports{"permutation": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: c96RSK},
		{Descriptor: al.Spec{Name: "math.multiset_inversion_distribution_int", Version: "1.0.0", Inputs: al.Ports{"multiset": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: c96Inversions},
		{Descriptor: al.Spec{Name: "math.forbidden_board_rook_polynomial_int", Version: "1.0.0", Inputs: al.Ports{"board": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: c96Rooks},
		{Descriptor: al.Spec{Name: "math.generated_permutation_group_orbits_int", Version: "1.0.0", Inputs: al.Ports{"degree": al.Int, "generators": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: c96GroupOrbits},
		{Descriptor: al.Spec{Name: "math.generated_permutation_group_cycle_index_int", Version: "1.0.0", Inputs: al.Ports{"degree": al.Int, "generators": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: c96CycleIndex},
		{Descriptor: al.Spec{Name: "math.fixed_content_coloring_orbits_int", Version: "1.0.0", Inputs: al.Ports{"degree": al.Int, "generators": al.Array, "counts": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: c96Color},
		{Descriptor: al.Spec{Name: "math.matroid_base_family_axiom_rank_int", Version: "1.0.0", Inputs: al.Ports{"ground_size": al.Int, "bases": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: c96MatroidReport},
		{Descriptor: al.Spec{Name: "optimization.matroid_maximum_weight_basis_int", Version: "1.0.0", Inputs: al.Ports{"ground_size": al.Int, "bases": al.Array, "weights": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: c96Greedy},
		{Descriptor: al.Spec{Name: "optimization.matroid_maximum_common_independent_set_int", Version: "1.0.0", Inputs: al.Ports{"ground_size": al.Int, "left_bases": al.Array, "right_bases": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: c96Intersection},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func c96Bound(v any, lo, hi int64) (int, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return int(x), nil
}
func c96List(v any, lo, hi int) ([]any, error) {
	x, ok := v.([]any)
	if !ok || len(x) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(x) > hi {
		return nil, al.Reject(al.Limit)
	}
	return x, nil
}
func c96Shape(ctx context.Context, v any) ([]int64, int, error) {
	a, e := r80Ints(ctx, v, 0, 32)
	if e != nil {
		return nil, 0, e
	}
	n := 0
	for i, x := range a {
		if x <= 0 || i > 0 && x > a[i-1] {
			return nil, 0, al.Reject(al.Invalid)
		}
		if x > 64-int64(n) {
			return nil, 0, al.Reject(al.Limit)
		}
		n += int(x)
	}
	return a, n, nil
}
func c96Hooks(a []int64) *big.Int {
	d := big.NewInt(1)
	for i, w := range a {
		for j := int64(0); j < w; j++ {
			h := w - j
			for k := i + 1; k < len(a); k++ {
				if a[k] > j {
					h++
				}
			}
			d.Mul(d, big.NewInt(h))
		}
	}
	return d
}
func c96Standard(ctx context.Context, in al.Inputs) (any, error) {
	a, n, e := c96Shape(ctx, in["shape"])
	if e != nil {
		return nil, e
	}
	d := c96Hooks(a)
	num := big.NewInt(1)
	for i := 2; i <= n; i++ {
		num.Mul(num, big.NewInt(int64(i)))
	}
	return wave12Finish(ctx, al.Inputs{"cells": int64(n), "count": new(big.Int).Quo(num, d).String(), "hook_product": d.String()})
}
func c96Semi(ctx context.Context, in al.Inputs) (any, error) {
	a, n, e := c96Shape(ctx, in["shape"])
	if e != nil {
		return nil, e
	}
	q, e := c96Bound(in["alphabet"], 0, 64)
	if e != nil {
		return nil, e
	}
	num := big.NewInt(1)
	if q < len(a) {
		num.SetInt64(0)
	} else {
		for i, w := range a {
			for j := int64(0); j < w; j++ {
				num.Mul(num, big.NewInt(int64(q-i)+j))
			}
		}
	}
	d := c96Hooks(a)
	return wave12Finish(ctx, al.Inputs{"cells": int64(n), "count": new(big.Int).Quo(num, d).String(), "hook_product": d.String()})
}
func c96Perm(ctx context.Context, v any, n int) ([]int64, error) {
	a, e := r80Ints(ctx, v, n, n)
	if e != nil {
		return nil, e
	}
	seen := make([]bool, n)
	for _, x := range a {
		if x < 0 || x >= int64(n) || seen[x] {
			return nil, al.Reject(al.Invalid)
		}
		seen[x] = true
	}
	return a, nil
}
func c96RSK(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := c96List(in["permutation"], 0, 128)
	if e != nil {
		return nil, e
	}
	p, e := c96Perm(ctx, raw, len(raw))
	if e != nil {
		return nil, e
	}
	P, Q := [][]int64{}, [][]int64{}
	for t, x := range p {
		for r := 0; ; r++ {
			if r == len(P) {
				P = append(P, []int64{})
				Q = append(Q, []int64{})
			}
			j := sort.Search(len(P[r]), func(j int) bool { return P[r][j] > x })
			if j == len(P[r]) {
				P[r] = append(P[r], x)
				Q[r] = append(Q[r], int64(t))
				break
			}
			P[r][j], x = x, P[r][j]
		}
	}
	shape := []int64{}
	for _, r := range P {
		shape = append(shape, int64(len(r)))
	}
	return wave12Finish(ctx, al.Inputs{"insertion": P, "recording": Q, "shape": shape})
}
func c96Inversions(ctx context.Context, in al.Inputs) (any, error) {
	a, e := r80Ints(ctx, in["multiset"], 0, 12)
	if e != nil {
		return nil, e
	}
	sort.Slice(a, func(i, j int) bool { return a[i] < a[j] })
	counts := []byte{}
	for i, x := range a {
		if i == 0 || x != a[i-1] {
			counts = append(counts, 1)
		} else {
			counts[len(counts)-1]++
		}
	}
	memo := map[string][]int64{}
	var visit func([]byte) ([]int64, error)
	visit = func(c []byte) ([]int64, error) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := string(c)
		if m, ok := memo[k]; ok {
			return m, nil
		}
		out := []int64{}
		smaller := 0
		for j, n := range c {
			if n != 0 {
				c[j]--
				v, e := visit(c)
				c[j]++
				if e != nil {
					return nil, e
				}
				for len(out) < smaller+len(v) {
					out = append(out, 0)
				}
				for i, z := range v {
					out[smaller+i] += z
				}
			}
			smaller += int(n)
		}
		if len(out) == 0 {
			out = []int64{1}
		}
		memo[k] = out
		return out, nil
	}
	z, e := visit(counts)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"coefficients": z})
}
func c96Rooks(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := c96List(in["board"], 1, 12)
	if e != nil {
		return nil, e
	}
	board := []int{}
	n := -1
	for _, row := range rows {
		x, e := r80Ints(ctx, row, 1, 12)
		if e != nil {
			return nil, e
		}
		if n < 0 {
			n = len(x)
		}
		if len(x) != n {
			return nil, al.Reject(al.Invalid)
		}
		m := 0
		for j, v := range x {
			if v != 0 && v != 1 {
				return nil, al.Reject(al.Invalid)
			}
			if v == 1 {
				m |= 1 << j
			}
		}
		board = append(board, m)
	}
	dp := make([]int64, 1<<n)
	dp[0] = 1
	for _, row := range board {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := append([]int64(nil), dp...)
		for m, c := range dp {
			for avail := row &^ m; avail != 0; avail &= avail - 1 {
				b := avail & -avail
				next[m|b] += c
			}
		}
		dp = next
	}
	degree := len(board)
	if n < degree {
		degree = n
	}
	out := make([]int64, degree+1)
	for m, c := range dp {
		k := bits.OnesCount(uint(m))
		if k <= degree {
			out[k] += c
		}
	}
	return wave12Finish(ctx, al.Inputs{"coefficients": out})
}

type c96Group struct {
	n     int
	perms [][]byte
}

func c96GroupBuild(ctx context.Context, in al.Inputs) (c96Group, error) {
	n, e := c96Bound(in["degree"], 1, 8)
	if e != nil {
		return c96Group{}, e
	}
	rows, e := c96List(in["generators"], 0, 8)
	if e != nil {
		return c96Group{}, e
	}
	gens := [][]byte{}
	seenGen := map[string]bool{}
	for _, row := range rows {
		p, e := c96Perm(ctx, row, n)
		if e != nil {
			return c96Group{}, e
		}
		b := make([]byte, n)
		for i, x := range p {
			b[i] = byte(x)
		}
		if seenGen[string(b)] {
			return c96Group{}, al.Reject(al.Invalid)
		}
		seenGen[string(b)] = true
		gens = append(gens, b)
	}
	id := make([]byte, n)
	for i := range id {
		id[i] = byte(i)
	}
	g := c96Group{n, [][]byte{id}}
	seen := map[string]bool{string(id): true}
	for i := 0; i < len(g.perms); i++ {
		if ctx.Err() != nil {
			return c96Group{}, al.Reject(al.Canceled)
		}
		for _, q := range gens {
			p := g.perms[i]
			r := make([]byte, n)
			for j := range r {
				r[j] = q[p[j]]
			}
			k := string(r)
			if !seen[k] {
				if len(g.perms) >= 2048 {
					return c96Group{}, al.Reject(al.Limit)
				}
				seen[k] = true
				g.perms = append(g.perms, r)
			}
		}
	}
	sort.Slice(g.perms, func(i, j int) bool { return string(g.perms[i]) < string(g.perms[j]) })
	return g, nil
}
func c96GroupOrbits(ctx context.Context, in al.Inputs) (any, error) {
	g, e := c96GroupBuild(ctx, in)
	if e != nil {
		return nil, e
	}
	orbits := [][]int64{}
	seen := make([]bool, g.n)
	for i := 0; i < g.n; i++ {
		if seen[i] {
			continue
		}
		mask := 0
		for _, p := range g.perms {
			mask |= 1 << p[i]
		}
		row := []int64{}
		for j := 0; j < g.n; j++ {
			if mask&(1<<j) != 0 {
				seen[j] = true
				row = append(row, int64(j))
			}
		}
		orbits = append(orbits, row)
	}
	return wave12Finish(ctx, al.Inputs{"order": int64(len(g.perms)), "orbits": orbits})
}
func c96Cycles(p []byte) []int64 {
	seen := make([]bool, len(p))
	out := []int64{}
	for i := range p {
		if seen[i] {
			continue
		}
		n := int64(0)
		for j := i; !seen[j]; j = int(p[j]) {
			seen[j] = true
			n++
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
func c96CycleIndex(ctx context.Context, in al.Inputs) (any, error) {
	g, e := c96GroupBuild(ctx, in)
	if e != nil {
		return nil, e
	}
	type entry struct {
		lengths []int64
		count   int64
	}
	m := map[string]entry{}
	keys := []string{}
	for _, p := range g.perms {
		v := c96Cycles(p)
		var b strings.Builder
		for _, x := range v {
			b.WriteString(strconv.FormatInt(x, 10))
			b.WriteByte(',')
		}
		k := b.String()
		z, ok := m[k]
		if !ok {
			keys = append(keys, k)
			z.lengths = v
		}
		z.count++
		m[k] = z
	}
	sort.Strings(keys)
	rows := []al.Inputs{}
	for _, k := range keys {
		z := m[k]
		rows = append(rows, al.Inputs{"cycle_lengths": z.lengths, "elements": z.count})
	}
	return wave12Finish(ctx, al.Inputs{"order": int64(len(g.perms)), "terms": rows})
}
func c96Color(ctx context.Context, in al.Inputs) (any, error) {
	g, e := c96GroupBuild(ctx, in)
	if e != nil {
		return nil, e
	}
	c, e := r80Ints(ctx, in["counts"], 1, 8)
	if e != nil {
		return nil, e
	}
	sum := int64(0)
	for _, x := range c {
		if x < 0 || x > int64(g.n) {
			return nil, al.Reject(al.Invalid)
		}
		sum += x
	}
	if sum != int64(g.n) {
		return nil, al.Reject(al.Invalid)
	}
	total := int64(0)
	cache := map[string]int64{}
	for _, p := range g.perms {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := c96Cycles(p)
		key := make([]byte, len(v))
		for i, x := range v {
			key[i] = byte(x)
		}
		k := string(key)
		n, ok := cache[k]
		if !ok {
			var rec func(int) int64
			rec = func(i int) int64 {
				if i == len(v) {
					return 1
				}
				z := int64(0)
				for j, x := range c {
					if x >= v[i] {
						c[j] -= v[i]
						z += rec(i + 1)
						c[j] += v[i]
					}
				}
				return z
			}
			n = rec(0)
			cache[k] = n
		}
		total += n
	}
	return wave12Finish(ctx, al.Inputs{"group_order": int64(len(g.perms)), "fixed_sum": total, "orbits": total / int64(len(g.perms))})
}

type c96Matroid struct {
	n, k  int
	bases []int
	set   map[int]bool
}

func c96SetWire(m, n int) []int64 {
	z := []int64{}
	for i := 0; i < n; i++ {
		if m&(1<<i) != 0 {
			z = append(z, int64(i))
		}
	}
	return z
}
func c96MatroidRead(ctx context.Context, n int, v any) (c96Matroid, error) {
	rows, e := c96List(v, 1, 252)
	if e != nil {
		return c96Matroid{}, e
	}
	m := c96Matroid{n, -1, []int{}, map[int]bool{}}
	for _, row := range rows {
		a, e := r80Ints(ctx, row, 0, n)
		if e != nil {
			return c96Matroid{}, e
		}
		if m.k < 0 {
			m.k = len(a)
		}
		if len(a) != m.k {
			return c96Matroid{}, al.Reject(al.Invalid)
		}
		x := 0
		prev := int64(-1)
		for _, i := range a {
			if i <= prev || i >= int64(n) {
				return c96Matroid{}, al.Reject(al.Invalid)
			}
			prev = i
			x |= 1 << i
		}
		if m.set[x] {
			return c96Matroid{}, al.Reject(al.Invalid)
		}
		m.set[x] = true
		m.bases = append(m.bases, x)
	}
	sort.Ints(m.bases)
	return m, nil
}
func c96Exchange(ctx context.Context, m c96Matroid) (al.Inputs, error) {
	for _, a := range m.bases {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, b := range m.bases {
			for d := a &^ b; d != 0; d &= d - 1 {
				x := d & -d
				ok := false
				for o := b &^ a; o != 0; o &= o - 1 {
					if m.set[(a&^x)|(o&-o)] {
						ok = true
						break
					}
				}
				if !ok {
					return al.Inputs{"left": c96SetWire(a, m.n), "right": c96SetWire(b, m.n), "removed": int64(bits.TrailingZeros(uint(x)))}, nil
				}
			}
		}
	}
	return nil, nil
}
func c96Rank(m c96Matroid, x int) int {
	r := 0
	for _, b := range m.bases {
		v := bits.OnesCount(uint(b & x))
		if v > r {
			r = v
		}
	}
	return r
}
func c96MatroidReport(ctx context.Context, in al.Inputs) (any, error) {
	n, e := c96Bound(in["ground_size"], 0, 10)
	if e != nil {
		return nil, e
	}
	m, e := c96MatroidRead(ctx, n, in["bases"])
	if e != nil {
		return nil, e
	}
	w, e := c96Exchange(ctx, m)
	if e != nil {
		return nil, e
	}
	if w != nil {
		return wave12Finish(ctx, al.Inputs{"valid": false, "witness": w})
	}
	r := make([]int64, 1<<n)
	for i := range r {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r[i] = int64(c96Rank(m, i))
	}
	return wave12Finish(ctx, al.Inputs{"valid": true, "rank": int64(m.k), "rank_by_mask": r})
}
func c96Greedy(ctx context.Context, in al.Inputs) (any, error) {
	n, e := c96Bound(in["ground_size"], 0, 10)
	if e != nil {
		return nil, e
	}
	m, e := c96MatroidRead(ctx, n, in["bases"])
	if e != nil {
		return nil, e
	}
	w, e := c96Exchange(ctx, m)
	if e != nil {
		return nil, e
	}
	if w != nil {
		return nil, al.Reject(al.Invalid)
	}
	a, e := r80Ints(ctx, in["weights"], n, n)
	if e != nil {
		return nil, e
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		u, v := order[i], order[j]
		if a[u] != a[v] {
			return a[u] > a[v]
		}
		return u < v
	})
	x := 0
	sum := new(big.Int)
	for _, i := range order {
		z := x | 1<<i
		if c96Rank(m, z) == bits.OnesCount(uint(z)) {
			x = z
			sum.Add(sum, big.NewInt(a[i]))
		}
	}
	return wave12Finish(ctx, al.Inputs{"basis": c96SetWire(x, n), "weight": sum.String()})
}
func c96Lex(a, b, n int) bool {
	for i := 0; i < n; i++ {
		u, v := a&(1<<i) != 0, b&(1<<i) != 0
		if u != v {
			return u
		}
	}
	return false
}
func c96Intersection(ctx context.Context, in al.Inputs) (any, error) {
	n, e := c96Bound(in["ground_size"], 0, 10)
	if e != nil {
		return nil, e
	}
	a, e := c96MatroidRead(ctx, n, in["left_bases"])
	if e != nil {
		return nil, e
	}
	b, e := c96MatroidRead(ctx, n, in["right_bases"])
	if e != nil {
		return nil, e
	}
	for _, m := range []c96Matroid{a, b} {
		w, e := c96Exchange(ctx, m)
		if e != nil {
			return nil, e
		}
		if w != nil {
			return nil, al.Reject(al.Invalid)
		}
	}
	best, k := 0, 0
	for x := 0; x < (1 << n); x++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := bits.OnesCount(uint(x))
		if r >= k && c96Rank(a, x) == r && c96Rank(b, x) == r && (r > k || c96Lex(x, best, n)) {
			best, k = x, r
		}
	}
	return wave12Finish(ctx, al.Inputs{"elements": c96SetWire(best, n), "cardinality": int64(k)})
}
