package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"sort"
)

func registerMiningWave78(r *al.Registry) error {
	contextPorts := al.Ports{"attribute_count": al.Int, "objects": al.Array}
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "mining.formal_concept_lattice_int", Version: "1.0.0", Inputs: contextPorts, Output: al.Object, Effect: al.Pure}, Apply: m78Concept},
		{Descriptor: al.Spec{Name: "mining.canonical_pseudo_intent_basis_int", Version: "1.0.0", Inputs: contextPorts, Output: al.Records, Effect: al.Pure}, Apply: m78Basis},
		{Descriptor: al.Spec{Name: "mining.frequent_gapped_subsequences_int", Version: "1.0.0", Inputs: al.Ports{"alphabet_size": al.Int, "sequences": al.Array, "minimum_support": al.Int, "maximum_length": al.Int, "maximum_gap": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: m78Sequential},
		{Descriptor: al.Spec{Name: "mining.minimal_absent_token_words_int", Version: "1.0.0", Inputs: al.Ports{"alphabet_size": al.Int, "sequences": al.Array, "maximum_length": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: m78Absent},
		{Descriptor: al.Spec{Name: "mining.maximal_equal_support_contiguous_motifs_int", Version: "1.0.0", Inputs: al.Ports{"alphabet_size": al.Int, "sequences": al.Array, "minimum_support": al.Int, "maximum_length": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: m78Motifs},
		{Descriptor: al.Spec{Name: "mining.categorical_subgroup_wracc_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "minimum_support": al.Int, "maximum_terms": al.Int, "limit": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: m78Subgroup},
		{Descriptor: al.Spec{Name: "mining.minimal_empirical_distinguishing_sets_int", Version: "1.0.0", Inputs: al.Ports{"query": al.Array, "contrast": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: m78Distinguish},
		{Descriptor: al.Spec{Name: "mining.dbscan_core_border_components_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Array, "radius_squared": al.Int, "minimum_points": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: m78DBSCAN},
		{Descriptor: al.Spec{Name: "mining.local_outlier_factor_squared_dissimilarity_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Array, "k": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: m78LOF},
		{Descriptor: al.Spec{Name: "mining.induced_undirected_four_graphlet_census_int", Version: "1.0.0", Inputs: al.Ports{"node_count": al.Int, "edges": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: m78Graphlet},
		{Descriptor: al.Spec{Name: "mining.planar_closed_halfspace_depth_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Array, "queries": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: m78Depth},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func m78Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func m78I(n int64) *big.Int         { return big.NewInt(n) }
func m78Diff(a, b int64) *big.Int   { return new(big.Int).Sub(m78I(a), m78I(b)) }
func m78Ints(ctx context.Context, v any, min, max int) ([]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	out := make([]int64, len(a))
	for i, v := range a {
		x, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = x
	}
	return out, nil
}
func m78Matrix(ctx context.Context, v any, min, max, dim int) ([][]int64, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	z := make([][]int64, len(a))
	for i, q := range a {
		x, e := m78Ints(ctx, q, 1, dim)
		if e != nil {
			return nil, e
		}
		if i > 0 && len(x) != len(z[0]) {
			return nil, al.Reject(al.Invalid)
		}
		z[i] = x
	}
	return z, nil
}
func m78Mask(x []int64, n int) (uint, bool) {
	var m uint
	for _, v := range x {
		if v < 0 || v >= int64(n) || m&(uint(1)<<v) != 0 {
			return 0, false
		}
		m |= uint(1) << v
	}
	return m, true
}
func m78List(x uint) []any {
	out := []any{}
	for x != 0 {
		i := bits.TrailingZeros(x)
		out = append(out, int64(i))
		x &= x - 1
	}
	return out
}
func m78All(n int) uint { return (uint(1) << n) - 1 }
func m78Context(ctx context.Context, in al.Inputs) (int, []uint, error) {
	if ctx.Err() != nil {
		return 0, nil, al.Reject(al.Canceled)
	}
	n, ok := in["attribute_count"].(int64)
	a, b := in["objects"].([]any)
	if !ok || !b || n < 1 || n > 10 || len(a) > 64 {
		return 0, nil, al.Reject(al.Invalid)
	}
	out := []uint{}
	for _, v := range a {
		x, e := m78Ints(ctx, v, 0, int(n))
		if e != nil {
			return 0, nil, e
		}
		m, ok := m78Mask(x, int(n))
		if !ok {
			return 0, nil, al.Reject(al.Invalid)
		}
		out = append(out, m)
	}
	return int(n), out, nil
}
func m78Closure(n int, rows []uint, mask uint) (uint, []any) {
	z := m78All(n)
	extent := []any{}
	for i, r := range rows {
		if r&mask == mask {
			z &= r
			extent = append(extent, int64(i))
		}
	}
	return z, extent
}
func m78Masks(n int) []uint {
	out := []uint{}
	for size := 0; size <= n; size++ {
		for m := uint(0); m <= m78All(n); m++ {
			if bits.OnesCount(m) == size {
				out = append(out, m)
			}
		}
	}
	return out
}
func m78Concept(ctx context.Context, in al.Inputs) (any, error) {
	n, rows, e := m78Context(ctx, in)
	if e != nil {
		return nil, e
	}
	closed := []uint{}
	concepts := []any{}
	for _, x := range m78Masks(n) {
		if ctx.Err() != nil {
			return m78Err(al.Canceled)
		}
		z, ext := m78Closure(n, rows, x)
		if z == x {
			concepts = append(concepts, al.Inputs{"ordinal": int64(len(closed)), "intent": m78List(x), "extent": ext})
			closed = append(closed, x)
		}
	}
	// Intent-inclusion cover order; reverse is the usual extent order.
	edges := []any{}
	for i, x := range closed {
		if ctx.Err() != nil {
			return m78Err(al.Canceled)
		}
		mins := []uint{}
		for j := i + 1; j < len(closed); j++ {
			y := closed[j]
			if y&x != x {
				continue
			}
			covered := false
			for _, z := range mins {
				if y&z == z {
					covered = true
					break
				}
			}
			if !covered {
				mins = append(mins, y)
				edges = append(edges, al.Inputs{"smaller_intent": int64(i), "larger_intent": int64(j)})
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"concepts": concepts, "intent_cover_edges": edges})
}
func m78Basis(ctx context.Context, in al.Inputs) (any, error) {
	n, rows, e := m78Context(ctx, in)
	if e != nil {
		return nil, e
	}
	type pair struct{ p, c uint }
	previous := []pair{}
	out := []any{}
	for _, p := range m78Masks(n) {
		if ctx.Err() != nil {
			return m78Err(al.Canceled)
		}
		c, _ := m78Closure(n, rows, p)
		if c == p {
			continue
		}
		valid := true
		for _, q := range previous {
			if q.p&p == q.p && q.c&^p != 0 {
				valid = false
				break
			}
		}
		if valid {
			previous = append(previous, pair{p, c})
			out = append(out, al.Inputs{"premise": m78List(p), "conclusion": m78List(c &^ p)})
		}
	}
	return wave12Finish(ctx, out)
}
func m78Sequences(ctx context.Context, in al.Inputs) (int, [][]byte, int, error) {
	if ctx.Err() != nil {
		return 0, nil, 0, al.Reject(al.Canceled)
	}
	n, ok := in["alphabet_size"].(int64)
	l, lok := in["maximum_length"].(int64)
	raw, b := in["sequences"].([]any)
	if !ok || !lok || !b || n < 1 || n > 6 || l < 1 || l > 4 || len(raw) < 1 || len(raw) > 32 {
		return 0, nil, 0, al.Reject(al.Invalid)
	}
	z := [][]byte{}
	for _, r := range raw {
		x, e := m78Ints(ctx, r, 0, 32)
		if e != nil {
			return 0, nil, 0, e
		}
		a := make([]byte, len(x))
		for i, v := range x {
			if v < 0 || v >= n {
				return 0, nil, 0, al.Reject(al.Invalid)
			}
			a[i] = byte(v)
		}
		z = append(z, a)
	}
	return int(n), z, int(l), nil
}
func m78Word(x string) []any {
	out := []any{}
	for _, v := range []byte(x) {
		out = append(out, int64(v))
	}
	return out
}
func m78HasSubseq(seq []byte, word string, gap int) bool {
	prev := make([]bool, len(seq))
	for i, v := range seq {
		prev[i] = v == word[0]
	}
	for k := 1; k < len(word); k++ {
		next := make([]bool, len(seq))
		for i, v := range seq {
			if v != word[k] {
				continue
			}
			for j := i - 1; j >= 0 && i-j <= gap+1; j-- {
				if prev[j] {
					next[i] = true
					break
				}
			}
		}
		prev = next
	}
	for _, v := range prev {
		if v {
			return true
		}
	}
	return false
}
func m78Words(ctx context.Context, n, l int, visit func(string) error) error {
	var walk func([]byte, int) error
	walk = func(prefix []byte, k int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if k == 0 {
			return visit(string(prefix))
		}
		for i := 0; i < n; i++ {
			if e := walk(append(prefix, byte(i)), k-1); e != nil {
				return e
			}
		}
		return nil
	}
	for k := 1; k <= l; k++ {
		if e := walk(nil, k); e != nil {
			return e
		}
	}
	return nil
}
func m78Sequential(ctx context.Context, in al.Inputs) (any, error) {
	n, z, l, e := m78Sequences(ctx, in)
	if e != nil {
		return nil, e
	}
	min, a := in["minimum_support"].(int64)
	gap, b := in["maximum_gap"].(int64)
	if !a || !b || min < 1 || min > int64(len(z)) || gap < 0 || gap > 31 {
		return m78Err(al.Invalid)
	}
	out := []any{}
	e = m78Words(ctx, n, l, func(w string) error {
		ids := []any{}
		for i, s := range z {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if m78HasSubseq(s, w, int(gap)) {
				ids = append(ids, int64(i))
			}
		}
		if int64(len(ids)) >= min {
			out = append(out, al.Inputs{"pattern": m78Word(w), "support": int64(len(ids)), "sequences": ids})
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, out)
}
func m78Substrings(ctx context.Context, z [][]byte, max int) (map[string]uint, error) {
	m := map[string]uint{"": m78All(len(z))}
	for i, s := range z {
		for a := range s {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for b := a + 1; b <= len(s) && b-a <= max; b++ {
				m[string(s[a:b])] |= uint(1) << i
			}
		}
	}
	return m, nil
}
func m78Absent(ctx context.Context, in al.Inputs) (any, error) {
	n, z, l, e := m78Sequences(ctx, in)
	if e != nil {
		return nil, e
	}
	m, e := m78Substrings(ctx, z, l)
	if e != nil {
		return nil, e
	}
	out := []any{}
	e = m78Words(ctx, n, l, func(w string) error {
		if m[w] == 0 && m[w[:len(w)-1]] != 0 && m[w[1:]] != 0 {
			out = append(out, al.Inputs{"word": m78Word(w)})
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, out)
}
func m78Motifs(ctx context.Context, in al.Inputs) (any, error) {
	n, z, l, e := m78Sequences(ctx, in)
	if e != nil {
		return nil, e
	}
	min, ok := in["minimum_support"].(int64)
	if !ok || min < 2 || min > int64(len(z)) {
		return m78Err(al.Invalid)
	}
	m, e := m78Substrings(ctx, z, l+1)
	if e != nil {
		return nil, e
	}
	out := []any{}
	e = m78Words(ctx, n, l, func(w string) error {
		support := m[w]
		if int64(bits.OnesCount(support)) < min {
			return nil
		}
		for k := 0; k < n; k++ {
			c := string([]byte{byte(k)})
			if m[c+w] == support || m[w+c] == support {
				return nil
			}
		}
		out = append(out, al.Inputs{"motif": m78Word(w), "support": int64(bits.OnesCount(support)), "sequences": m78List(support)})
		return nil
	})
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, out)
}

type m78Term struct {
	feature int
	value   int64
}
type m78Group struct {
	terms                    []m78Term
	support, positive, score int64
}

func m78Subgroup(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return m78Err(al.Canceled)
	}
	raw, ok := in["rows"].([]any)
	min, a := in["minimum_support"].(int64)
	max, b := in["maximum_terms"].(int64)
	limit, c := in["limit"].(int64)
	if !ok || !a || !b || !c || len(raw) < 1 || len(raw) > 128 || min < 1 || min > int64(len(raw)) || max < 1 || max > 3 || limit < 1 || limit > 128 {
		return m78Err(al.Invalid)
	}
	rows := [][]int64{}
	labels := []int64{}
	var pos int64
	for _, r := range raw {
		if ctx.Err() != nil {
			return m78Err(al.Canceled)
		}
		a, ok := r.(al.Inputs)
		if !ok || len(a) != 2 {
			return m78Err(al.Invalid)
		}
		x, e := m78Ints(ctx, a["features"], 1, 8)
		if e != nil {
			return nil, e
		}
		y, ok := a["positive"].(bool)
		if !ok || len(rows) > 0 && len(x) != len(rows[0]) {
			return m78Err(al.Invalid)
		}
		v := int64(0)
		if y {
			v = 1
			pos++
		}
		rows = append(rows, x)
		labels = append(labels, v)
	}
	dim, n := len(rows[0]), int64(len(rows))
	if max > int64(dim) {
		return m78Err(al.Invalid)
	}
	domains := make([][]int64, dim)
	for j := 0; j < dim; j++ {
		seen := map[int64]bool{}
		for _, r := range rows {
			seen[r[j]] = true
		}
		if len(seen) > 8 {
			return m78Err(al.Limit)
		}
		for v := range seen {
			domains[j] = append(domains[j], v)
		}
		sort.Slice(domains[j], func(a, b int) bool { return domains[j][a] < domains[j][b] })
	}
	candidates := []m78Group{}
	terms := []m78Term{}
	ids := make([]int, len(rows))
	for i := range ids {
		ids[i] = i
	}
	var visit func(int, []int) error
	visit = func(start int, subset []int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if len(terms) > 0 {
			support := int64(len(subset))
			if support < min {
				return nil
			}
			var p int64
			for _, i := range subset {
				p += labels[i]
			}
			candidates = append(candidates, m78Group{append([]m78Term(nil), terms...), support, p, p*n - support*pos})
		}
		if int64(len(terms)) == max {
			return nil
		}
		for j := start; j < dim; j++ {
			for _, v := range domains[j] {
				match := []int{}
				for _, i := range subset {
					if rows[i][j] == v {
						match = append(match, i)
					}
				}
				terms = append(terms, m78Term{j, v})
				if e := visit(j+1, match); e != nil {
					return e
				}
				terms = terms[:len(terms)-1]
			}
		}
		return nil
	}
	if e := visit(0, ids); e != nil {
		return nil, e
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if len(a.terms) != len(b.terms) {
			return len(a.terms) < len(b.terms)
		}
		for k, v := range a.terms {
			w := b.terms[k]
			if v.feature != w.feature {
				return v.feature < w.feature
			}
			if v.value != w.value {
				return v.value < w.value
			}
		}
		return false
	})
	out := []any{}
	for i, v := range candidates {
		if int64(i) >= limit {
			break
		}
		t := []any{}
		for _, q := range v.terms {
			t = append(t, al.Inputs{"feature": int64(q.feature), "value": q.value})
		}
		out = append(out, al.Inputs{"terms": t, "support": v.support, "positive_count": v.positive, "wracc": big.NewRat(v.score, n*n).RatString()})
	}
	return wave12Finish(ctx, out)
}
func m78Distinguish(ctx context.Context, in al.Inputs) (any, error) {
	q, e := m78Ints(ctx, in["query"], 1, 12)
	if e != nil {
		return nil, e
	}
	z, e := m78Matrix(ctx, in["contrast"], 0, 128, 12)
	if e != nil {
		return nil, e
	}
	masks := []uint{}
	for _, r := range z {
		if len(r) != len(q) {
			return m78Err(al.Invalid)
		}
		var m uint
		for j, v := range r {
			if v != q[j] {
				m |= uint(1) << j
			}
		}
		masks = append(masks, m)
	}
	out := []any{}
	mins := []uint{}
	for _, m := range m78Masks(len(q)) {
		if ctx.Err() != nil {
			return m78Err(al.Canceled)
		}
		valid := true
		for _, d := range masks {
			if d&m == 0 {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		for _, v := range mins {
			if m&v == v {
				valid = false
				break
			}
		}
		if valid {
			mins = append(mins, m)
			out = append(out, al.Inputs{"features": m78List(m)})
		}
	}
	return wave12Finish(ctx, out)
}
func m78Distances(ctx context.Context, p [][]int64) ([][]*big.Int, error) {
	n := len(p)
	d := make([][]*big.Int, n)
	for i := range d {
		d[i] = make([]*big.Int, n)
		d[i][i] = new(big.Int)
	}
	for i, a := range p {
		for j := i + 1; j < n; j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v := new(big.Int)
			for k, x := range a {
				z := m78Diff(x, p[j][k])
				v.Add(v, new(big.Int).Mul(z, z))
			}
			d[i][j] = v
			d[j][i] = v
		}
	}
	return d, nil
}
func m78DBSCAN(ctx context.Context, in al.Inputs) (any, error) {
	p, e := m78Matrix(ctx, in["points"], 1, 128, 8)
	if e != nil {
		return nil, e
	}
	radius, a := in["radius_squared"].(int64)
	min, b := in["minimum_points"].(int64)
	if !a || !b || radius < 0 || min < 1 || min > int64(len(p)) {
		return m78Err(al.Invalid)
	}
	d, e := m78Distances(ctx, p)
	if e != nil {
		return nil, e
	}
	n := len(p)
	core := make([]bool, n)
	neigh := make([][]int, n)
	for i := range d {
		for j, v := range d[i] {
			if v.Cmp(m78I(radius)) <= 0 {
				neigh[i] = append(neigh[i], j)
			}
		}
		core[i] = int64(len(neigh[i])) >= min
	}
	label := make([]int, n)
	for i := range label {
		label[i] = -1
	}
	components := []any{}
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return m78Err(al.Canceled)
		}
		if !core[i] || label[i] >= 0 {
			continue
		}
		label[i] = i
		queue := []int{i}
		for k := 0; k < len(queue); k++ {
			for _, j := range neigh[queue[k]] {
				if core[j] && label[j] < 0 {
					label[j] = i
					queue = append(queue, j)
				}
			}
		}
		sort.Ints(queue)
		ids := []any{}
		for _, j := range queue {
			ids = append(ids, int64(j))
		}
		components = append(components, al.Inputs{"component": int64(i), "core_ordinals": ids})
	}
	out := []any{}
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return m78Err(al.Canceled)
		}
		ids := []any{}
		kind := "noise"
		if core[i] {
			kind = "core"
			ids = append(ids, int64(label[i]))
		} else {
			seen := map[int]bool{}
			for _, j := range neigh[i] {
				if core[j] {
					seen[label[j]] = true
				}
			}
			keys := []int{}
			for j := range seen {
				keys = append(keys, j)
			}
			sort.Ints(keys)
			for _, j := range keys {
				ids = append(ids, int64(j))
			}
			if len(ids) == 1 {
				kind = "border"
			} else if len(ids) > 1 {
				kind = "ambiguous_border"
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "neighbor_count_including_self": int64(len(neigh[i])), "kind": kind, "components": ids})
	}
	return wave12Finish(ctx, al.Inputs{"core_components": components, "points": out})
}
func m78LOF(ctx context.Context, in al.Inputs) (any, error) {
	p, e := m78Matrix(ctx, in["points"], 2, 128, 8)
	if e != nil {
		return nil, e
	}
	k, ok := in["k"].(int64)
	n := len(p)
	if !ok || k < 1 || k >= int64(n) {
		return m78Err(al.Invalid)
	}
	d, e := m78Distances(ctx, p)
	if e != nil {
		return nil, e
	}
	kd := make([]*big.Int, n)
	neigh := make([][]int, n)
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return m78Err(al.Canceled)
		}
		dist := []*big.Int{}
		for j, v := range d[i] {
			if i == j {
				continue
			}
			if v.Sign() == 0 {
				return m78Err(al.Invalid)
			}
			dist = append(dist, v)
		}
		sort.Slice(dist, func(a, b int) bool { return dist[a].Cmp(dist[b]) < 0 })
		kd[i] = dist[k-1]
		for j, v := range d[i] {
			if j != i && v.Cmp(kd[i]) <= 0 {
				neigh[i] = append(neigh[i], j)
			}
		}
	}
	lrd := make([]*big.Rat, n)
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return m78Err(al.Canceled)
		}
		s := new(big.Int)
		for _, j := range neigh[i] {
			v := d[i][j]
			if kd[j].Cmp(v) > 0 {
				v = kd[j]
			}
			s.Add(s, v)
		}
		if s.Sign() == 0 {
			return m78Err(al.Invalid)
		}
		lrd[i] = new(big.Rat).SetFrac(m78I(int64(len(neigh[i]))), s)
	}
	out := []any{}
	for i, ids := range neigh {
		if ctx.Err() != nil {
			return m78Err(al.Canceled)
		}
		s := new(big.Rat)
		wire := []any{}
		for _, j := range ids {
			s.Add(s, new(big.Rat).Quo(lrd[j], lrd[i]))
			wire = append(wire, int64(j))
		}
		s.Quo(s, new(big.Rat).SetInt64(int64(len(ids))))
		out = append(out, al.Inputs{"ordinal": int64(i), "k_distance_squared": kd[i].String(), "neighbors": wire, "local_reachability_density": lrd[i].RatString(), "lof_squared_dissimilarity": s.RatString()})
	}
	return wave12Finish(ctx, out)
}
func m78Graphlet(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return m78Err(al.Canceled)
	}
	n, ok := in["node_count"].(int64)
	raw, b := in["edges"].([]any)
	if !ok || !b || n < 4 || n > 16 || len(raw) > 120 {
		return m78Err(al.Invalid)
	}
	adj := make([]uint, n)
	for _, r := range raw {
		x, e := inferenceRow(ctx, r, "from", "to")
		if e != nil {
			return nil, e
		}
		i, j := x[0], x[1]
		if i < 0 || j <= i || j >= n || adj[i]&(uint(1)<<j) != 0 {
			return m78Err(al.Invalid)
		}
		adj[i] |= uint(1) << j
		adj[j] |= uint(1) << i
	}
	perms := [][]int{}
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			if j == i {
				continue
			}
			for k := 0; k < 4; k++ {
				if k == i || k == j {
					continue
				}
				perms = append(perms, []int{i, j, k, 6 - i - j - k})
			}
		}
	}
	counts := make([]int64, 64)
	for i := 0; i < int(n); i++ {
		for j := i + 1; j < int(n); j++ {
			for k := j + 1; k < int(n); k++ {
				for l := k + 1; l < int(n); l++ {
					if ctx.Err() != nil {
						return m78Err(al.Canceled)
					}
					v := []int{i, j, k, l}
					best := 64
					for _, p := range perms {
						code, bit := 0, 0
						for a := 0; a < 4; a++ {
							for b := a + 1; b < 4; b++ {
								if adj[v[p[a]]]&(uint(1)<<v[p[b]]) != 0 {
									code |= 1 << bit
								}
								bit++
							}
						}
						if code < best {
							best = code
						}
					}
					counts[best]++
				}
			}
		}
	}
	out := []any{}
	for code, v := range counts {
		if v > 0 {
			out = append(out, al.Inputs{"canonical_code": int64(code), "induced_count": v})
		}
	}
	return wave12Finish(ctx, out)
}
func m78Depth(ctx context.Context, in al.Inputs) (any, error) {
	p, e := m78Matrix(ctx, in["points"], 1, 64, 2)
	if e != nil {
		return nil, e
	}
	q, e := m78Matrix(ctx, in["queries"], 1, 32, 2)
	if e != nil {
		return nil, e
	}
	if len(p[0]) != 2 || len(q[0]) != 2 {
		return m78Err(al.Invalid)
	}
	type vec struct{ x, y *big.Int }
	out := []any{}
	for i, r := range q {
		if ctx.Err() != nil {
			return m78Err(al.Canceled)
		}
		z := []vec{}
		co := 0
		for _, v := range p {
			x, y := m78Diff(v[0], r[0]), m78Diff(v[1], r[1])
			if x.Sign() == 0 && y.Sign() == 0 {
				co++
				continue
			}
			z = append(z, vec{x, y})
		}
		best := len(p)
		// Every generic normal direction lies between perpendicular-to-point
		// boundaries. Symbolic infinitesimal rotations on both sides suffice.
		for _, v := range z {
			for _, sign := range []int{-1, 1} {
				for _, perturb := range []int{-1, 1} {
					if ctx.Err() != nil {
						return m78Err(al.Canceled)
					}
					count := co
					for _, w := range z {
						cross := new(big.Int).Sub(new(big.Int).Mul(v.x, w.y), new(big.Int).Mul(v.y, w.x))
						s := cross.Sign() * sign
						if s == 0 {
							dot := new(big.Int).Add(new(big.Int).Mul(v.x, w.x), new(big.Int).Mul(v.y, w.y))
							s = dot.Sign() * perturb
						}
						if s > 0 {
							count++
						}
					}
					if count < best {
						best = count
					}
				}
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "depth_count": int64(best), "coincident_count": int64(co), "depth_fraction": big.NewRat(int64(best), int64(len(p))).RatString()})
	}
	return wave12Finish(ctx, out)
}
