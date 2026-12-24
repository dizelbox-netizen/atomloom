package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"sort"
)

func registerTopologyWave92(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "math.simplicial_betti_mod2_int", Version: "1.0.0", Inputs: al.Ports{"simplices": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: t92Betti},
		{Descriptor: al.Spec{Name: "math.simplicial_homology_cycle_basis_mod2_int", Version: "1.0.0", Inputs: al.Ports{"simplices": al.Array, "dimension": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: t92Basis},
		{Descriptor: al.Spec{Name: "math.simplicial_persistence_intervals_mod2_int", Version: "1.0.0", Inputs: al.Ports{"filtration": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: t92Persistence},
		{Descriptor: al.Spec{Name: "math.simplicial_relative_betti_mod2_int", Version: "1.0.0", Inputs: al.Ports{"simplices": al.Array, "subcomplex": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: t92Relative},
		{Descriptor: al.Spec{Name: "math.simplicial_inclusion_homology_rank_mod2_int", Version: "1.0.0", Inputs: al.Ports{"simplices": al.Array, "subcomplex": al.Array, "dimension": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: t92Inclusion},
		{Descriptor: al.Spec{Name: "math.vietoris_rips_metric_filtration_int", Version: "1.0.0", Inputs: al.Ports{"distances": al.Array, "threshold": al.Int, "max_dimension": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: t92Rips},
		{Descriptor: al.Spec{Name: "math.finite_cover_nerve_simplices_int", Version: "1.0.0", Inputs: al.Ports{"sets": al.Array, "max_dimension": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: t92Nerve},
		{Descriptor: al.Spec{Name: "math.simplicial_elementary_collapse_trace_int", Version: "1.0.0", Inputs: al.Ports{"simplices": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: t92Collapse},
		{Descriptor: al.Spec{Name: "math.simplicial_hodge_harmonic_basis_int", Version: "1.0.0", Inputs: al.Ports{"simplices": al.Array, "dimension": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: t92Hodge},
		{Descriptor: al.Spec{Name: "metrics.persistence_diagram_bottleneck_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: t92Bottleneck},
		{Descriptor: al.Spec{Name: "metrics.persistence_landscape_rank_integrals_int", Version: "1.0.0", Inputs: al.Ports{"diagram": al.Records, "ranks": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: t92Landscape},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

type t92Complex struct {
	masks []uint64
	index map[uint64]int
}

func t92Dim(m uint64) int { return bits.OnesCount64(m) - 1 }
func t92Wire(m uint64) []any {
	z := []any{}
	for i := 0; i < 32; i++ {
		if m&(1<<i) != 0 {
			z = append(z, int64(i))
		}
	}
	return z
}
func t92Order(m []uint64) {
	sort.Slice(m, func(i, j int) bool {
		a, b := t92Dim(m[i]), t92Dim(m[j])
		if a != b {
			return a < b
		}
		return m[i] < m[j]
	})
}
func t92Mask(ctx context.Context, v any) (uint64, error) {
	x, e := r80Ints(ctx, v, 1, 4)
	if e != nil {
		return 0, e
	}
	mask := uint64(0)
	prev := int64(-1)
	for _, i := range x {
		if i < 0 || i >= 32 || i <= prev {
			return 0, al.Reject(al.Invalid)
		}
		prev = i
		mask |= 1 << i
	}
	return mask, nil
}
func t92Faces(m uint64) []uint64 {
	out := []uint64{}
	if t92Dim(m) == 0 {
		return out
	}
	for i := 0; i < 32; i++ {
		if m&(1<<i) != 0 {
			out = append(out, m&^(1<<i))
		}
	}
	return out
}
func t92Make(ctx context.Context, masks []uint64) (t92Complex, error) {
	c := t92Complex{masks: masks, index: map[uint64]int{}}
	for i, m := range masks {
		if ctx.Err() != nil {
			return c, al.Reject(al.Canceled)
		}
		if _, ok := c.index[m]; ok {
			return c, al.Reject(al.Invalid)
		}
		c.index[m] = i
	}
	for _, m := range masks {
		for _, f := range t92Faces(m) {
			if _, ok := c.index[f]; !ok {
				return c, al.Reject(al.Invalid)
			}
		}
	}
	return c, nil
}
func t92Read(ctx context.Context, v any) (t92Complex, error) {
	if ctx.Err() != nil {
		return t92Complex{}, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok {
		return t92Complex{}, al.Reject(al.Invalid)
	}
	if len(a) > 128 {
		return t92Complex{}, al.Reject(al.Limit)
	}
	m := []uint64{}
	for _, r := range a {
		x, e := t92Mask(ctx, r)
		if e != nil {
			return t92Complex{}, e
		}
		m = append(m, x)
	}
	t92Order(m)
	return t92Make(ctx, m)
}
func t92Subset(big, small t92Complex) bool {
	for _, m := range small.masks {
		if _, ok := big.index[m]; !ok {
			return false
		}
	}
	return true
}
func t92Boundary(c t92Complex, m uint64, exclude map[uint64]int) *big.Int {
	z := new(big.Int)
	for _, f := range t92Faces(m) {
		if _, ok := exclude[f]; ok {
			continue
		}
		z.SetBit(z, c.index[f], 1)
	}
	return z
}

type t92Pivot map[int]*big.Int

func t92Reduce(v *big.Int, p t92Pivot) *big.Int {
	z := new(big.Int).Set(v)
	for z.Sign() != 0 {
		x, ok := p[z.BitLen()-1]
		if !ok {
			break
		}
		z.Xor(z, x)
	}
	return z
}
func t92Insert(v *big.Int, p t92Pivot) bool {
	z := t92Reduce(v, p)
	if z.Sign() == 0 {
		return false
	}
	p[z.BitLen()-1] = z
	return true
}
func t92Counts(ctx context.Context, c t92Complex, exclude map[uint64]int) ([]any, []any, []any, error) {
	counts := [4]int{}
	ranks := [5]int{}
	basis := [4]t92Pivot{}
	for i := range basis {
		basis[i] = t92Pivot{}
	}
	for _, m := range c.masks {
		if ctx.Err() != nil {
			return nil, nil, nil, al.Reject(al.Canceled)
		}
		if _, found := exclude[m]; found {
			continue
		}
		k := t92Dim(m)
		counts[k]++
		if t92Insert(t92Boundary(c, m, exclude), basis[k]) {
			ranks[k]++
		}
	}
	out, rank, betti := []any{}, []any{}, []any{}
	for i := 0; i < 4; i++ {
		out = append(out, int64(counts[i]))
		rank = append(rank, int64(ranks[i]))
		betti = append(betti, int64(counts[i]-ranks[i]-ranks[i+1]))
	}
	return out, rank, betti, nil
}
func t92Betti(ctx context.Context, in al.Inputs) (any, error) {
	c, e := t92Read(ctx, in["simplices"])
	if e != nil {
		return nil, e
	}
	n, r, b, e := t92Counts(ctx, c, nil)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"simplex_counts": n, "boundary_ranks": r, "betti": b})
}
func t92Pair(ctx context.Context, in al.Inputs) (t92Complex, t92Complex, error) {
	c, e := t92Read(ctx, in["simplices"])
	if e != nil {
		return c, t92Complex{}, e
	}
	l, e := t92Read(ctx, in["subcomplex"])
	if e != nil {
		return c, l, e
	}
	if !t92Subset(c, l) {
		return c, l, al.Reject(al.Invalid)
	}
	return c, l, nil
}
func t92Relative(ctx context.Context, in al.Inputs) (any, error) {
	c, l, e := t92Pair(ctx, in)
	if e != nil {
		return nil, e
	}
	n, r, b, e := t92Counts(ctx, c, l.index)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, map[string]any{"relative_simplex_counts": n, "relative_boundary_ranks": r, "relative_betti": b})
}
func t92Dimension(in al.Inputs, key string) (int, error) {
	k, ok := s82Int(in, key)
	if !ok || k < 0 || k > 3 {
		return 0, al.Reject(al.Invalid)
	}
	return int(k), nil
}
func t92Cycles(ctx context.Context, c t92Complex, k int) ([]*big.Int, error) {
	piv, comb := t92Pivot{}, t92Pivot{}
	out := []*big.Int{}
	for j, m := range c.masks {
		if t92Dim(m) != k {
			continue
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		z := t92Boundary(c, m, nil)
		w := new(big.Int).SetBit(new(big.Int), j, 1)
		for z.Sign() != 0 {
			p := z.BitLen() - 1
			v, ok := piv[p]
			if !ok {
				break
			}
			z.Xor(z, v)
			w.Xor(w, comb[p])
		}
		if z.Sign() == 0 {
			out = append(out, w)
		} else {
			p := z.BitLen() - 1
			piv[p], comb[p] = z, w
		}
	}
	return out, nil
}
func t92Boundaries(c t92Complex, k int) t92Pivot {
	p := t92Pivot{}
	for _, m := range c.masks {
		if t92Dim(m) == k+1 {
			t92Insert(t92Boundary(c, m, nil), p)
		}
	}
	return p
}
func t92Chain(c t92Complex, v *big.Int) []any {
	z := []any{}
	for i, m := range c.masks {
		if v.Bit(i) == 1 {
			z = append(z, t92Wire(m))
		}
	}
	return z
}
func t92Basis(ctx context.Context, in al.Inputs) (any, error) {
	c, e := t92Read(ctx, in["simplices"])
	if e != nil {
		return nil, e
	}
	k, e := t92Dimension(in, "dimension")
	if e != nil {
		return nil, e
	}
	cycles, e := t92Cycles(ctx, c, k)
	if e != nil {
		return nil, e
	}
	basis := t92Boundaries(c, k)
	out := []any{}
	for _, z := range cycles {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		if t92Insert(z, basis) {
			out = append(out, t92Chain(c, z))
		}
	}
	return wave12Finish(ctx, map[string]any{"dimension": int64(k), "betti": int64(len(out)), "cycles": out})
}
func t92Inclusion(ctx context.Context, in al.Inputs) (any, error) {
	c, l, e := t92Pair(ctx, in)
	if e != nil {
		return nil, e
	}
	k, e := t92Dimension(in, "dimension")
	if e != nil {
		return nil, e
	}
	cycles, e := t92Cycles(ctx, l, k)
	if e != nil {
		return nil, e
	}
	p := t92Boundaries(c, k)
	rank := len(p)
	for _, v := range cycles {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		z := new(big.Int)
		for i, m := range l.masks {
			if v.Bit(i) == 1 {
				z.SetBit(z, c.index[m], 1)
			}
		}
		t92Insert(z, p)
	}
	return wave12Finish(ctx, map[string]any{"dimension": int64(k), "image_rank": int64(len(p) - rank)})
}
func t92Persistence(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return r80Err(al.Canceled)
	}
	raw, ok := in["filtration"].([]any)
	if !ok {
		return r80Err(al.Invalid)
	}
	if len(raw) > 128 {
		return r80Err(al.Limit)
	}
	masks := []uint64{}
	times := map[uint64]int64{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return r80Err(al.Invalid)
		}
		m, e := t92Mask(ctx, r["simplex"])
		if e != nil {
			return nil, e
		}
		t, ok := r["time"].(int64)
		if !ok {
			return r80Err(al.Invalid)
		}
		if _, ok := times[m]; ok {
			return r80Err(al.Invalid)
		}
		times[m] = t
		masks = append(masks, m)
	}
	sort.Slice(masks, func(i, j int) bool {
		a, b := masks[i], masks[j]
		if times[a] != times[b] {
			return times[a] < times[b]
		}
		if t92Dim(a) != t92Dim(b) {
			return t92Dim(a) < t92Dim(b)
		}
		return a < b
	})
	c, e := t92Make(ctx, masks)
	if e != nil {
		return nil, e
	}
	piv := t92Pivot{}
	birth := map[int]bool{}
	death := map[int]int{}
	for j, m := range masks {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		for _, f := range t92Faces(m) {
			if times[f] > times[m] {
				return r80Err(al.Invalid)
			}
		}
		z := t92Reduce(t92Boundary(c, m, nil), piv)
		if z.Sign() == 0 {
			birth[j] = true
		} else {
			low := z.BitLen() - 1
			if !birth[low] {
				return r80Err(al.Invalid)
			}
			piv[low] = z
			death[low] = j
		}
	}
	out := []any{}
	for i, m := range masks {
		if !birth[i] {
			continue
		}
		var end, face any
		if j, ok := death[i]; ok {
			end = times[masks[j]]
			face = t92Wire(masks[j])
		}
		out = append(out, map[string]any{"dimension": int64(t92Dim(m)), "birth": times[m], "death": end, "birth_simplex": t92Wire(m), "death_simplex": face})
	}
	return wave12Finish(ctx, map[string]any{"intervals": out})
}
func t92Rips(ctx context.Context, in al.Inputs) (any, error) {
	d, e := s82Rows(ctx, in["distances"], 1, 12, 1, 12, true)
	if e != nil {
		return nil, e
	}
	n := len(d)
	if len(d[0]) != n {
		return r80Err(al.Invalid)
	}
	threshold, ok := s82Int(in, "threshold")
	if !ok || threshold < 0 {
		return r80Err(al.Invalid)
	}
	dim, e := t92Dimension(in, "max_dimension")
	if e != nil {
		return nil, e
	}
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if d[i][j] < 0 || d[i][j] != d[j][i] || (i == j) != (d[i][j] == 0) {
				return r80Err(al.Invalid)
			}
		}
	}
	// Validate every distance as nonnegative before safe subtractive
	// triangle checks; no signed overflow from a not-yet-checked entry.
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			for k := 0; k < n; k++ {
				if d[i][j] > d[i][k] && d[i][j]-d[i][k] > d[k][j] {
					return r80Err(al.Invalid)
				}
			}
		}
	}
	type entry struct {
		m uint64
		t int64
	}
	rows := []entry{}
	for k := 1; k <= dim+1 && k <= n; k++ {
		e := r80Combinations(ctx, n, k, func(ids []int) error {
			diam := int64(0)
			m := uint64(0)
			for i, u := range ids {
				m |= 1 << u
				for _, v := range ids[i+1:] {
					if d[u][v] > diam {
						diam = d[u][v]
					}
				}
			}
			if diam <= threshold {
				if len(rows) >= 128 {
					return al.Reject(al.Limit)
				}
				rows = append(rows, entry{m, diam})
			}
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.t != b.t {
			return a.t < b.t
		}
		if t92Dim(a.m) != t92Dim(b.m) {
			return t92Dim(a.m) < t92Dim(b.m)
		}
		return a.m < b.m
	})
	out := []any{}
	for _, r := range rows {
		out = append(out, map[string]any{"simplex": t92Wire(r.m), "time": r.t})
	}
	return wave12Finish(ctx, map[string]any{"filtration": out})
}
func t92Nerve(ctx context.Context, in al.Inputs) (any, error) {
	rows, e := s82Rows(ctx, in["sets"], 1, 12, 1, 64, false)
	if e != nil {
		return nil, e
	}
	dim, e := t92Dimension(in, "max_dimension")
	if e != nil {
		return nil, e
	}
	sets := []map[int64]bool{}
	for _, r := range rows {
		s := map[int64]bool{}
		for _, v := range r {
			if s[v] {
				return r80Err(al.Invalid)
			}
			s[v] = true
		}
		sets = append(sets, s)
	}
	out := []uint64{}
	for k := 1; k <= dim+1 && k <= len(sets); k++ {
		e := r80Combinations(ctx, len(sets), k, func(ids []int) error {
			common := false
			for v := range sets[ids[0]] {
				yes := true
				for _, i := range ids[1:] {
					if !sets[i][v] {
						yes = false
						break
					}
				}
				if yes {
					common = true
					break
				}
			}
			if common {
				if len(out) >= 128 {
					return al.Reject(al.Limit)
				}
				m := uint64(0)
				for _, i := range ids {
					m |= 1 << i
				}
				out = append(out, m)
			}
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	t92Order(out)
	z := []any{}
	for _, m := range out {
		z = append(z, t92Wire(m))
	}
	return wave12Finish(ctx, map[string]any{"simplices": z})
}
func t92Collapse(ctx context.Context, in al.Inputs) (any, error) {
	c, e := t92Read(ctx, in["simplices"])
	if e != nil {
		return nil, e
	}
	alive := map[uint64]bool{}
	for _, m := range c.masks {
		alive[m] = true
	}
	trace := []any{}
	for {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		var free, co uint64
		for _, m := range c.masks {
			if !alive[m] {
				continue
			}
			count := 0
			for _, n := range c.masks {
				if n != m && alive[n] && m&n == m {
					count++
					co = n
					if count > 1 {
						break
					}
				}
			}
			if count == 1 && t92Dim(co) == t92Dim(m)+1 {
				free = m
				break
			}
		}
		if free == 0 {
			break
		}
		delete(alive, free)
		delete(alive, co)
		trace = append(trace, map[string]any{"free_face": t92Wire(free), "coface": t92Wire(co)})
	}
	out := []any{}
	for _, m := range c.masks {
		if alive[m] {
			out = append(out, t92Wire(m))
		}
	}
	return wave12Finish(ctx, map[string]any{"collapses": trace, "residual": out})
}
func t92Hodge(ctx context.Context, in al.Inputs) (any, error) {
	c, e := t92Read(ctx, in["simplices"])
	if e != nil {
		return nil, e
	}
	k, e := t92Dimension(in, "dimension")
	if e != nil {
		return nil, e
	}
	middle := []uint64{}
	low, high := []uint64{}, []uint64{}
	for _, m := range c.masks {
		d := t92Dim(m)
		if d == k {
			middle = append(middle, m)
		} else if d == k-1 {
			low = append(low, m)
		} else if d == k+1 {
			high = append(high, m)
		}
	}
	n := len(middle)
	if n > 24 {
		return r80Err(al.Limit)
	}
	simp := []any{}
	for _, m := range middle {
		simp = append(simp, t92Wire(m))
	}
	basis := []any{}
	if n == 0 {
		return wave12Finish(ctx, map[string]any{"dimension": int64(k), "simplices": simp, "basis": basis})
	}
	// Stack oriented lower boundary and upper coboundary constraints.
	rows := len(low) + len(high)
	var rr m84Mat
	var piv []int
	signed := func(co, face uint64) *big.Rat {
		for i, f := range t92Faces(co) {
			if f == face {
				if i%2 == 0 {
					return r80R(1)
				}
				return r80R(-1)
			}
		}
		return r80R(0)
	}
	if rows > 0 {
		a := m84New(rows, n)
		for i, l := range low {
			for j, m := range middle {
				a[i][j].Set(signed(m, l))
			}
		}
		for i, h := range high {
			for j, m := range middle {
				a[len(low)+i][j].Set(signed(h, m))
			}
		}
		rr, piv, e = m84Rref(ctx, a, n)
		if e != nil {
			return nil, e
		}
	}
	isPivot := map[int]bool{}
	for _, i := range piv {
		isPivot[i] = true
	}
	for j := 0; j < n; j++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		if isPivot[j] {
			continue
		}
		v := f86Zeros(n)
		v[j].SetInt64(1)
		for i, p := range piv {
			v[p].Neg(rr[i][j])
		}
		basis = append(basis, r80Wire(v))
	}
	return wave12Finish(ctx, map[string]any{"dimension": int64(k), "simplices": simp, "basis": basis})
}
func t92Diagram(ctx context.Context, v any, max int) ([][]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > max {
		return nil, al.Reject(al.Limit)
	}
	z := [][]int64{}
	for _, r := range raw {
		x, e := inferenceRow(ctx, r, "birth", "death")
		if e != nil {
			return nil, e
		}
		if x[0] > x[1] {
			return nil, al.Reject(al.Invalid)
		}
		z = append(z, x)
	}
	return z, nil
}
func t92Max(a, b *big.Int) *big.Int {
	if a.Cmp(b) >= 0 {
		return a
	}
	return b
}
func t92Bottleneck(ctx context.Context, in al.Inputs) (any, error) {
	a, e := t92Diagram(ctx, in["left"], 8)
	if e != nil {
		return nil, e
	}
	b, e := t92Diagram(ctx, in["right"], 8)
	if e != nil {
		return nil, e
	}
	type key struct{ i, mask int }
	type value struct {
		cost   *big.Int
		choice int
	}
	memo := map[key]value{}
	diag := func(r []int64) *big.Int { return r80Diff(r[1], r[0]) }
	pair := func(a, b []int64) *big.Int {
		x := new(big.Int).Abs(r80Diff(a[0], b[0]))
		y := new(big.Int).Abs(r80Diff(a[1], b[1]))
		return new(big.Int).Lsh(t92Max(x, y), 1)
	}
	var solve func(int, int) (value, error)
	solve = func(i, mask int) (value, error) {
		if ctx.Err() != nil {
			return value{}, al.Reject(al.Canceled)
		}
		k := key{i, mask}
		if z, ok := memo[k]; ok {
			return z, nil
		}
		if i == len(a) {
			cost := new(big.Int)
			for j, r := range b {
				if mask&(1<<j) == 0 {
					cost = t92Max(cost, diag(r))
				}
			}
			z := value{cost, -1}
			memo[k] = z
			return z, nil
		}
		var best *big.Int
		choice := -1
		for j, r := range b {
			if mask&(1<<j) != 0 {
				continue
			}
			next, e := solve(i+1, mask|(1<<j))
			if e != nil {
				return value{}, e
			}
			cost := t92Max(pair(a[i], r), next.cost)
			if best == nil || cost.Cmp(best) < 0 {
				best, choice = cost, j
			}
		}
		next, e := solve(i+1, mask)
		if e != nil {
			return value{}, e
		}
		cost := t92Max(diag(a[i]), next.cost)
		if best == nil || cost.Cmp(best) < 0 {
			best, choice = cost, -1
		}
		z := value{best, choice}
		memo[k] = z
		return z, nil
	}
	z, e := solve(0, 0)
	if e != nil {
		return nil, e
	}
	out := []any{}
	mask := 0
	// At the global optimum threshold, choose the first feasible next
	// match in ascending right ordinal, then diagonal. This gives global
	// lexicographic witness ties even when a prefix dominates suffix cost.
	for i := range a {
		j := -1
		for k, r := range b {
			if mask&(1<<k) != 0 {
				continue
			}
			next, e := solve(i+1, mask|(1<<k))
			if e != nil {
				return nil, e
			}
			if t92Max(pair(a[i], r), next.cost).Cmp(z.cost) <= 0 {
				j = k
				break
			}
		}
		var right any
		if j >= 0 {
			right = int64(j)
			mask |= 1 << j
		} else {
			next, e := solve(i+1, mask)
			if e != nil {
				return nil, e
			}
			if t92Max(diag(a[i]), next.cost).Cmp(z.cost) > 0 {
				return r80Err(al.Invalid)
			}
		}
		out = append(out, map[string]any{"left": int64(i), "right": right})
	}
	unmatched := []any{}
	for j := range b {
		if mask&(1<<j) == 0 {
			unmatched = append(unmatched, int64(j))
		}
	}
	return wave12Finish(ctx, map[string]any{"distance": new(big.Rat).SetFrac(z.cost, r80I(2)).RatString(), "left_matches": out, "unmatched_right": unmatched})
}
func t92Landscape(ctx context.Context, in al.Inputs) (any, error) {
	d, e := t92Diagram(ctx, in["diagram"], 32)
	if e != nil {
		return nil, e
	}
	k, ok := s82Int(in, "ranks")
	if !ok || k < 1 || k > int64(len(d)) {
		return r80Err(al.Invalid)
	}
	breaks := []*big.Rat{}
	for _, r := range d {
		breaks = append(breaks, r80R(r[0]), r80R(r[1]))
		for _, s := range d {
			breaks = append(breaks, r80Div(r80Add(r80R(r[0]), r80R(s[1])), r80R(2)))
		}
	}
	sort.Slice(breaks, func(i, j int) bool { return breaks[i].Cmp(breaks[j]) < 0 })
	unique := []*big.Rat{}
	for _, v := range breaks {
		if len(unique) == 0 || v.Cmp(unique[len(unique)-1]) != 0 {
			unique = append(unique, v)
		}
	}
	heights := func(t *big.Rat) []*big.Rat {
		z := []*big.Rat{}
		for _, r := range d {
			a, b := r80Sub(t, r80R(r[0])), r80Sub(r80R(r[1]), t)
			if a.Cmp(b) > 0 {
				a = b
			}
			if a.Sign() < 0 {
				a = r80R(0)
			}
			z = append(z, a)
		}
		sort.Slice(z, func(i, j int) bool { return z[i].Cmp(z[j]) > 0 })
		return z
	}
	integrals := f86Zeros(int(k))
	prev := heights(unique[0])
	for i := 1; i < len(unique); i++ {
		if ctx.Err() != nil {
			return r80Err(al.Canceled)
		}
		next := heights(unique[i])
		width := r80Sub(unique[i], unique[i-1])
		for j := range integrals {
			integrals[j].Add(integrals[j], r80Mul(width, r80Div(r80Add(prev[j], next[j]), r80R(2))))
		}
		prev = next
	}
	return wave12Finish(ctx, map[string]any{"rank_integrals": r80Wire(integrals), "total": f86Sum(integrals).RatString()})
}
