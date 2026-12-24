package std

import (
	"container/heap"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerRasterScienceWave75(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"image.resample_pixel_area_average_exact_int", al.Ports{"grid": al.Array, "rows": al.Int, "columns": al.Int}, w75Area},
		{"image.integer_cdf53_lifting_grid_int", al.Ports{"grid": al.Array, "inverse": al.Bool}, w75Wave},
		{"image.discrete_radon_line_sums_int", al.Ports{"grid": al.Array, "dx": al.Int, "dy": al.Int}, w75Radon},
		{"image.signed_squared_template_correlation_int", al.Ports{"grid": al.Array, "template": al.Array}, w75NCC},
		{"image.grayscale_geodesic_reconstruction_int", al.Ports{"marker": al.Array, "mask": al.Array, "mode": al.String, "connectivity": al.Int}, w75Reconstruct},
		{"image.seeded_minimax_topographic_flood_int", al.Ports{"grid": al.Array, "seeds": al.Records, "connectivity": al.Int}, w75Flood},
		{"image.gray_level_cooccurrence_texture_int", al.Ports{"grid": al.Array, "levels": al.Int, "dx": al.Int, "dy": al.Int}, w75GLCM},
		{"image.sauvola_dark_threshold_exact_int", al.Ports{"grid": al.Array, "radius": al.Int, "k_numerator": al.Int, "k_denominator": al.Int, "dynamic_range": al.Int}, w75Sauvola},
		{"image.local_structure_tensor_harris_int", al.Ports{"grid": al.Array, "radius": al.Int, "k_numerator": al.Int, "k_denominator": al.Int}, w75Harris},
		{"image.superlevel_component_persistence_int", al.Ports{"grid": al.Array, "connectivity": al.Int}, w75Persistence},
		{"image.label_region_geometric_moments_int", al.Ports{"grid": al.Array, "background": al.Int}, w75Region},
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
			raw, err := json.Marshal(v)
			if err != nil {
				return nil, al.Reject(al.Invalid)
			}
			if len(raw) > 1<<20 {
				return nil, al.Reject(al.Limit)
			}
			return v, nil
		}}); e != nil {
			return e
		}
	}
	return nil
}

type w75Grid struct {
	h, w int
	v    []int64
}

func w75Read(v any, cap int) (w75Grid, error) {
	g := w75Grid{}
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return g, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return g, al.Reject(al.Limit)
	}
	g.h = len(a)
	for i, x := range a {
		r, ok := x.([]any)
		if !ok || len(r) == 0 {
			return g, al.Reject(al.Invalid)
		}
		if len(r) > cap {
			return g, al.Reject(al.Limit)
		}
		if i == 0 {
			g.w = len(r)
		} else if len(r) != g.w {
			return g, al.Reject(al.Invalid)
		}
		for _, v := range r {
			n, ok := v.(int64)
			if !ok {
				return g, al.Reject(al.Invalid)
			}
			g.v = append(g.v, n)
		}
	}
	return g, nil
}
func w75Dim(v any, cap int) (int, error) {
	n, ok := v.(int64)
	if !ok || n < 1 {
		return 0, al.Reject(al.Invalid)
	}
	if n > int64(cap) {
		return 0, al.Reject(al.Limit)
	}
	return int(n), nil
}
func w75Matrix(h, w int, v []any) []any {
	o := make([]any, h)
	for i := 0; i < h; i++ {
		o[i] = v[i*w : (i+1)*w]
	}
	return o
}
func w75IntGrid(g w75Grid) []any {
	o := make([]any, len(g.v))
	for i, x := range g.v {
		o[i] = x
	}
	return w75Matrix(g.h, g.w, o)
}
func w75I(x int64) *big.Int         { return big.NewInt(x) }
func w75B(x int) *big.Int           { return big.NewInt(int64(x)) }
func w75Add(a, b *big.Int) *big.Int { return new(big.Int).Add(a, b) }
func w75Sub(a, b *big.Int) *big.Int { return new(big.Int).Sub(a, b) }
func w75Mul(a, b *big.Int) *big.Int { return new(big.Int).Mul(a, b) }
func w75Sq(a *big.Int) *big.Int     { return w75Mul(a, a) }
func w75Rat(a, b *big.Int) *big.Rat { return new(big.Rat).SetFrac(a, b) }
func w75Area(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w75Read(in["grid"], 64)
	if e != nil {
		return nil, e
	}
	h, e := w75Dim(in["rows"], 64)
	if e != nil {
		return nil, e
	}
	w, e := w75Dim(in["columns"], 64)
	if e != nil {
		return nil, e
	}
	o := []any{}
	den := w75B(g.h * g.w)
	for y := 0; y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := 0; x < w; x++ {
			sum := new(big.Int)
			for i := y * g.h / h; i < g.h && i*h < (y+1)*g.h; i++ {
				dy := min((i+1)*h, (y+1)*g.h) - max(i*h, y*g.h)
				if dy <= 0 {
					continue
				}
				for j := x * g.w / w; j < g.w && j*w < (x+1)*g.w; j++ {
					dx := min((j+1)*w, (x+1)*g.w) - max(j*w, x*g.w)
					if dx > 0 {
						sum.Add(sum, w75Mul(w75I(g.v[i*g.w+j]), w75B(dx*dy)))
					}
				}
			}
			o = append(o, w75Rat(sum, den).RatString())
		}
	}
	return al.Inputs{"samples": w75Matrix(h, w, o)}, nil
}
func w75Floor(a *big.Int, b int64) *big.Int { return new(big.Int).Div(a, w75I(b)) }
func w75Lift(a []*big.Int, inverse bool) []*big.Int {
	n := len(a)
	if n <= 1 {
		return a
	}
	nl, nh := (n+1)/2, n/2
	lo, hi := make([]*big.Int, nl), make([]*big.Int, nh)
	if !inverse {
		for i := range lo {
			lo[i] = a[2*i]
		}
		for i := range hi {
			hi[i] = w75Sub(a[2*i+1], w75Floor(w75Add(lo[i], lo[min(i+1, nl-1)]), 2))
		}
		for i := range lo {
			lo[i] = w75Add(lo[i], w75Floor(w75Add(w75Add(hi[max(0, i-1)], hi[min(i, nh-1)]), w75I(2)), 4))
		}
		return append(lo, hi...)
	}
	copy(lo, a[:nl])
	copy(hi, a[nl:])
	for i := range lo {
		lo[i] = w75Sub(lo[i], w75Floor(w75Add(w75Add(hi[max(0, i-1)], hi[min(i, nh-1)]), w75I(2)), 4))
	}
	for i := range hi {
		hi[i] = w75Add(hi[i], w75Floor(w75Add(lo[i], lo[min(i+1, nl-1)]), 2))
	}
	o := make([]*big.Int, n)
	for i, v := range lo {
		o[2*i] = v
	}
	for i, v := range hi {
		o[2*i+1] = v
	}
	return o
}
func w75Wave(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w75Read(in["grid"], 64)
	if e != nil {
		return nil, e
	}
	inv, ok := in["inverse"].(bool)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	v := make([]*big.Int, len(g.v))
	for i, x := range g.v {
		v[i] = w75I(x)
	}
	rows := func() {
		for i := 0; i < g.h; i++ {
			copy(v[i*g.w:(i+1)*g.w], w75Lift(v[i*g.w:(i+1)*g.w], inv))
		}
	}
	cols := func() {
		for j := 0; j < g.w; j++ {
			a := make([]*big.Int, g.h)
			for i := range a {
				a[i] = v[i*g.w+j]
			}
			a = w75Lift(a, inv)
			for i, x := range a {
				v[i*g.w+j] = x
			}
		}
	}
	if inv {
		cols()
		rows()
	} else {
		rows()
		cols()
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	o := []any{}
	for _, x := range v {
		if !x.IsInt64() {
			return nil, al.Reject(al.Limit)
		}
		o = append(o, x.Int64())
	}
	return al.Inputs{"grid": w75Matrix(g.h, g.w, o), "low_rows": int64((g.h + 1) / 2), "low_columns": int64((g.w + 1) / 2)}, nil
}
func w75Direction(in al.Inputs, lim int64) (int, int, error) {
	dx, X := in["dx"].(int64)
	dy, Y := in["dy"].(int64)
	if !X || !Y || dx < -lim || dx > lim || dy < -lim || dy > lim || dx == 0 && dy == 0 {
		return 0, 0, al.Reject(al.Invalid)
	}
	return int(dx), int(dy), nil
}
func w75GCD(a, b int) int {
	if a < 0 {
		a = -a
	}
	if b < 0 {
		b = -b
	}
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
func w75Radon(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w75Read(in["grid"], 64)
	if e != nil {
		return nil, e
	}
	dx, dy, e := w75Direction(in, 64)
	if e != nil {
		return nil, e
	}
	if w75GCD(dx, dy) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	type bin struct {
		count int64
		sum   *big.Int
	}
	m := map[int]bin{}
	for i, v := range g.v {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := dx*(i/g.w) - dy*(i%g.w)
		b, ok := m[k]
		if !ok {
			b.sum = new(big.Int)
		}
		b.count++
		b.sum.Add(b.sum, w75I(v))
		m[k] = b
	}
	keys := []int{}
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	out := []any{}
	for _, k := range keys {
		b := m[k]
		out = append(out, al.Inputs{"offset": int64(k), "count": b.count, "sum": b.sum.String()})
	}
	return al.Inputs{"bins": out}, nil
}
func w75NCC(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w75Read(in["grid"], 32)
	if e != nil {
		return nil, e
	}
	t, e := w75Read(in["template"], 16)
	if e != nil {
		return nil, e
	}
	if t.h > g.h || t.w > g.w {
		return nil, al.Reject(al.Invalid)
	}
	n := w75B(len(t.v))
	st, st2 := new(big.Int), new(big.Int)
	for _, v := range t.v {
		st.Add(st, w75I(v))
		st2.Add(st2, w75Sq(w75I(v)))
	}
	vt := w75Sub(w75Mul(n, st2), w75Sq(st))
	if vt.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	h, w := g.h-t.h+1, g.w-t.w+1
	o := []any{}
	var best *big.Rat
	var pos any
	for y := 0; y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := 0; x < w; x++ {
			s, s2, c := new(big.Int), new(big.Int), new(big.Int)
			for j, v := range t.v {
				z := w75I(g.v[(y+j/t.w)*g.w+x+j%t.w])
				s.Add(s, z)
				s2.Add(s2, w75Sq(z))
				c.Add(c, w75Mul(z, w75I(v)))
			}
			v := w75Sub(w75Mul(n, s2), w75Sq(s))
			if v.Sign() == 0 {
				o = append(o, nil)
				continue
			}
			cov := w75Sub(w75Mul(n, c), w75Mul(s, st))
			num := w75Sq(cov)
			if cov.Sign() < 0 {
				num.Neg(num)
			}
			q := w75Rat(num, w75Mul(v, vt))
			o = append(o, q.RatString())
			if best == nil || q.Cmp(best) > 0 {
				best = q
				pos = al.Inputs{"row": int64(y), "column": int64(x), "signed_squared": q.RatString()}
			}
		}
	}
	return al.Inputs{"scores": w75Matrix(h, w, o), "best": pos}, nil
}
func w75Conn(v any) (int, error) {
	n, ok := v.(int64)
	if !ok || n != 4 && n != 8 {
		return 0, al.Reject(al.Invalid)
	}
	return int(n), nil
}
func w75Neighbors(g w75Grid, i, c int, fn func(int)) {
	y, x := i/g.w, i%g.w
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 || c == 4 && dx != 0 && dy != 0 {
				continue
			}
			r, s := y+dy, x+dx
			if r >= 0 && r < g.h && s >= 0 && s < g.w {
				fn(r*g.w + s)
			}
		}
	}
}

type w75Item struct {
	i int
	v int64
}
type w75PQ struct {
	a   []w75Item
	max bool
}

func (p w75PQ) Len() int { return len(p.a) }
func (p w75PQ) Less(i, j int) bool {
	a, b := p.a[i], p.a[j]
	if a.v == b.v {
		return a.i < b.i
	}
	if p.max {
		return a.v > b.v
	}
	return a.v < b.v
}
func (p w75PQ) Swap(i, j int) { p.a[i], p.a[j] = p.a[j], p.a[i] }
func (p *w75PQ) Push(v any)   { p.a = append(p.a, v.(w75Item)) }
func (p *w75PQ) Pop() any     { a := p.a; v := a[len(a)-1]; p.a = a[:len(a)-1]; return v }
func w75Reconstruct(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w75Read(in["marker"], 64)
	if e != nil {
		return nil, e
	}
	b, e := w75Read(in["mask"], 64)
	if e != nil {
		return nil, e
	}
	if a.h != b.h || a.w != b.w {
		return nil, al.Reject(al.Invalid)
	}
	c, e := w75Conn(in["connectivity"])
	if e != nil {
		return nil, e
	}
	mode, ok := in["mode"].(string)
	if !ok || mode != "dilation" && mode != "erosion" {
		return nil, al.Reject(al.Invalid)
	}
	dil := mode == "dilation"
	p := &w75PQ{max: dil}
	for i, v := range a.v {
		if dil && v > b.v[i] || !dil && v < b.v[i] {
			return nil, al.Reject(al.Invalid)
		}
		p.a = append(p.a, w75Item{i, v})
	}
	heap.Init(p)
	for p.Len() > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		q := heap.Pop(p).(w75Item)
		if q.v != a.v[q.i] {
			continue
		}
		w75Neighbors(a, q.i, c, func(j int) {
			v := min(q.v, b.v[j])
			if !dil {
				v = max(q.v, b.v[j])
			}
			if dil && v > a.v[j] || !dil && v < a.v[j] {
				a.v[j] = v
				heap.Push(p, w75Item{j, v})
			}
		})
	}
	return al.Inputs{"grid": w75IntGrid(a)}, nil
}
func w75Flood(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w75Read(in["grid"], 64)
	if e != nil {
		return nil, e
	}
	c, e := w75Conn(in["connectivity"])
	if e != nil {
		return nil, e
	}
	a, ok := in["seeds"].([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 64 {
		return nil, al.Reject(al.Limit)
	}
	sources := map[int64][]int{}
	seen := map[int]bool{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		y, Y := r["row"].(int64)
		col, X := r["column"].(int64)
		l, L := r["label"].(int64)
		if !Y || !X || !L || y < 0 || y >= int64(g.h) || col < 0 || col >= int64(g.w) || l < 1 {
			return nil, al.Reject(al.Invalid)
		}
		i := int(y)*g.w + int(col)
		if seen[i] {
			return nil, al.Reject(al.Invalid)
		}
		seen[i] = true
		sources[l] = append(sources[l], i)
	}
	if len(sources) > 16 {
		return nil, al.Reject(al.Limit)
	}
	labels := []int64{}
	for l := range sources {
		labels = append(labels, l)
	}
	sort.Slice(labels, func(i, j int) bool { return labels[i] < labels[j] })
	cost := make([]int64, len(g.v))
	best := make([]int64, len(g.v))
	ties := make([]int64, len(g.v))
	for _, l := range labels {
		dist := make([]int64, len(g.v))
		known := make([]bool, len(g.v))
		p := &w75PQ{}
		heap.Init(p)
		for _, i := range sources[l] {
			known[i] = true
			dist[i] = g.v[i]
			heap.Push(p, w75Item{i, dist[i]})
		}
		for p.Len() > 0 {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			q := heap.Pop(p).(w75Item)
			if q.v != dist[q.i] {
				continue
			}
			w75Neighbors(g, q.i, c, func(j int) {
				v := max(q.v, g.v[j])
				if !known[j] || v < dist[j] {
					known[j] = true
					dist[j] = v
					heap.Push(p, w75Item{j, v})
				}
			})
		}
		for i, v := range dist {
			if ties[i] == 0 || v < cost[i] {
				cost[i] = v
				best[i] = l
				ties[i] = 1
			} else if v == cost[i] {
				ties[i]++
			}
		}
	}
	as := func(v []int64) []any { return w75IntGrid(w75Grid{g.h, g.w, v}) }
	return al.Inputs{"labels": as(best), "costs": as(cost), "tie_counts": as(ties)}, nil
}
func w75GLCM(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w75Read(in["grid"], 64)
	if e != nil {
		return nil, e
	}
	levels, e := w75Dim(in["levels"], 64)
	if e != nil {
		return nil, e
	}
	dx, dy, e := w75Direction(in, 64)
	if e != nil {
		return nil, e
	}
	counts := make([]int64, levels*levels)
	var total int64
	for i, v := range g.v {
		if v < 0 || v >= int64(levels) {
			return nil, al.Reject(al.Invalid)
		}
		if i%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
	}
	for i, v := range g.v {
		y, x := i/g.w+dy, i%g.w+dx
		if y >= 0 && y < g.h && x >= 0 && x < g.w {
			counts[int(v)*levels+int(g.v[y*g.w+x])]++
			total++
		}
	}
	out := []any{}
	contrast, dissim, asm := new(big.Int), new(big.Int), new(big.Int)
	hom := new(big.Rat)
	for i, n := range counts {
		if n == 0 {
			continue
		}
		a, b := i/levels, i%levels
		d := a - b
		if d < 0 {
			d = -d
		}
		out = append(out, al.Inputs{"first": int64(a), "second": int64(b), "count": n})
		contrast.Add(contrast, w75Mul(w75I(n), w75B(d*d)))
		dissim.Add(dissim, w75Mul(w75I(n), w75B(d)))
		asm.Add(asm, w75Sq(w75I(n)))
		hom.Add(hom, w75Rat(w75I(n), w75B(1+d*d)))
	}
	var C, D, A, H any
	if total > 0 {
		den := w75I(total)
		C = w75Rat(contrast, den).RatString()
		D = w75Rat(dissim, den).RatString()
		A = w75Rat(asm, w75Sq(den)).RatString()
		H = new(big.Rat).Quo(hom, new(big.Rat).SetInt(den)).RatString()
	}
	return al.Inputs{"pairs": total, "counts": out, "contrast": C, "dissimilarity": D, "angular_second_moment": A, "homogeneity": H}, nil
}
func w75K(in al.Inputs) (int64, int64, error) {
	a, A := in["k_numerator"].(int64)
	b, B := in["k_denominator"].(int64)
	if !A || !B || a < 0 || b < 1 || a > b {
		return 0, 0, al.Reject(al.Invalid)
	}
	return a, b, nil
}
func w75Radius(in al.Inputs) (int, error) {
	r, ok := in["radius"].(int64)
	if !ok || r < 0 || r > 8 {
		return 0, al.Reject(al.Invalid)
	}
	return int(r), nil
}
func w75Sauvola(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w75Read(in["grid"], 32)
	if e != nil {
		return nil, e
	}
	r, e := w75Radius(in)
	if e != nil {
		return nil, e
	}
	k, d, e := w75K(in)
	if e != nil {
		return nil, e
	}
	R, ok := in["dynamic_range"].(int64)
	if !ok || R < 1 {
		return nil, al.Reject(al.Invalid)
	}
	for _, v := range g.v {
		if v < 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	o := []any{}
	for y := 0; y < g.h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := 0; x < g.w; x++ {
			sum, sq := new(big.Int), new(big.Int)
			n := 0
			for i := max(0, y-r); i <= min(g.h-1, y+r); i++ {
				for j := max(0, x-r); j <= min(g.w-1, x+r); j++ {
					v := w75I(g.v[i*g.w+j])
					sum.Add(sum, v)
					sq.Add(sq, w75Sq(v))
					n++
				}
			}
			// D=I*n*d - sum*(d-k). Threshold condition D<=0 or
			// (D*n*R)^2 <= (sum*k)^2*(n*sumSquares-sum^2).
			N := w75B(n)
			D := w75Sub(w75Mul(w75Mul(w75I(g.v[y*g.w+x]), N), w75I(d)), w75Mul(sum, w75I(d-k)))
			dark := D.Sign() <= 0
			if !dark && k > 0 {
				variance := w75Sub(w75Mul(N, sq), w75Sq(sum))
				left := w75Sq(w75Mul(w75Mul(D, N), w75I(R)))
				right := w75Mul(w75Sq(w75Mul(sum, w75I(k))), variance)
				dark = left.Cmp(right) <= 0
			}
			o = append(o, dark)
		}
	}
	return al.Inputs{"dark": w75Matrix(g.h, g.w, o)}, nil
}
func w75Harris(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w75Read(in["grid"], 32)
	if e != nil {
		return nil, e
	}
	r, e := w75Radius(in)
	if e != nil {
		return nil, e
	}
	k, d, e := w75K(in)
	if e != nil {
		return nil, e
	}
	gx, gy := make([]*big.Int, len(g.v)), make([]*big.Int, len(g.v))
	for y := 0; y < g.h; y++ {
		for x := 0; x < g.w; x++ {
			i := y*g.w + x
			gx[i] = w75Sub(w75I(g.v[y*g.w+min(g.w-1, x+1)]), w75I(g.v[y*g.w+max(0, x-1)]))
			gy[i] = w75Sub(w75I(g.v[min(g.h-1, y+1)*g.w+x]), w75I(g.v[max(0, y-1)*g.w+x]))
		}
	}
	o := []any{}
	for y := 0; y < g.h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := 0; x < g.w; x++ {
			a, b, c := new(big.Int), new(big.Int), new(big.Int)
			for i := max(0, y-r); i <= min(g.h-1, y+r); i++ {
				for j := max(0, x-r); j <= min(g.w-1, x+r); j++ {
					p := i*g.w + j
					a.Add(a, w75Sq(gx[p]))
					b.Add(b, w75Sq(gy[p]))
					c.Add(c, w75Mul(gx[p], gy[p]))
				}
			}
			det := w75Sub(w75Mul(a, b), w75Sq(c))
			num := w75Sub(w75Mul(det, w75I(d)), w75Mul(w75I(k), w75Sq(w75Add(a, b))))
			o = append(o, al.Inputs{"xx": a.String(), "yy": b.String(), "xy": c.String(), "response": w75Rat(num, w75I(d)).RatString()})
		}
	}
	return al.Inputs{"tensor": w75Matrix(g.h, g.w, o)}, nil
}

type w75Interval struct {
	birth int64
	seed  int
	death *int64
}

func w75Persistence(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w75Read(in["grid"], 32)
	if e != nil {
		return nil, e
	}
	c, e := w75Conn(in["connectivity"])
	if e != nil {
		return nil, e
	}
	levels := append([]int64(nil), g.v...)
	sort.Slice(levels, func(i, j int) bool { return levels[i] > levels[j] })
	ls := []int64{}
	for _, v := range levels {
		if len(ls) == 0 || v != ls[len(ls)-1] {
			ls = append(ls, v)
		}
	}
	prev := make([]int, len(g.v))
	for i := range prev {
		prev[i] = -1
	}
	intervals := []w75Interval{}
	for _, level := range ls {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := make([]int, len(g.v))
		for i := range next {
			next[i] = -1
		}
		seen := make([]bool, len(g.v))
		for i, v := range g.v {
			if v < level || seen[i] {
				continue
			}
			seen[i] = true
			q := []int{i}
			old := map[int]bool{}
			for j := 0; j < len(q); j++ {
				p := q[j]
				if prev[p] >= 0 {
					old[prev[p]] = true
				}
				w75Neighbors(g, p, c, func(k int) {
					if !seen[k] && g.v[k] >= level {
						seen[k] = true
						q = append(q, k)
					}
				})
			}
			winner := -1
			for id := range old {
				if winner < 0 || intervals[id].birth > intervals[winner].birth || intervals[id].birth == intervals[winner].birth && intervals[id].seed < intervals[winner].seed {
					winner = id
				}
			}
			if winner < 0 {
				winner = len(intervals)
				intervals = append(intervals, w75Interval{birth: level, seed: i})
			}
			for id := range old {
				if id != winner {
					d := level
					intervals[id].death = &d
				}
			}
			for _, p := range q {
				next[p] = winner
			}
		}
		prev = next
	}
	sort.Slice(intervals, func(i, j int) bool {
		a, b := intervals[i], intervals[j]
		if a.birth != b.birth {
			return a.birth > b.birth
		}
		return a.seed < b.seed
	})
	out := []any{}
	for _, v := range intervals {
		var death, p any
		if v.death != nil {
			death = *v.death
			p = w75Sub(w75I(v.birth), w75I(*v.death)).String()
		}
		out = append(out, al.Inputs{"row": int64(v.seed / g.w), "column": int64(v.seed % g.w), "birth": v.birth, "death": death, "persistence": p})
	}
	return al.Inputs{"intervals": out}, nil
}
func w75Region(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w75Read(in["grid"], 64)
	if e != nil {
		return nil, e
	}
	bg, ok := in["background"].(int64)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	type agg struct {
		n, per, sx, sy, sxx, syy, sxy int64
		minx, miny, maxx, maxy        int
	}
	m := map[int64]*agg{}
	for i, label := range g.v {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if label == bg {
			continue
		}
		y, x := i/g.w, i%g.w
		a := m[label]
		if a == nil {
			a = &agg{minx: x, miny: y, maxx: x, maxy: y}
			m[label] = a
		}
		a.n++
		a.sx += int64(x)
		a.sy += int64(y)
		a.sxx += int64(x * x)
		a.syy += int64(y * y)
		a.sxy += int64(x * y)
		a.minx = min(a.minx, x)
		a.maxx = max(a.maxx, x)
		a.miny = min(a.miny, y)
		a.maxy = max(a.maxy, y)
		for _, d := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
			r, c := y+d[0], x+d[1]
			if r < 0 || r >= g.h || c < 0 || c >= g.w || g.v[r*g.w+c] != label {
				a.per++
			}
		}
	}
	labels := []int64{}
	for k := range m {
		labels = append(labels, k)
	}
	sort.Slice(labels, func(i, j int) bool { return labels[i] < labels[j] })
	out := []any{}
	for _, k := range labels {
		a := m[k]
		N := w75I(a.n)
		den := w75Sq(N)
		cov := func(s, s1, s2 int64) string {
			return w75Rat(w75Sub(w75Mul(N, w75I(s)), w75Mul(w75I(s1), w75I(s2))), den).RatString()
		}
		out = append(out, al.Inputs{"label": k, "area": a.n, "perimeter": a.per, "min_row": int64(a.miny), "min_column": int64(a.minx), "end_row": int64(a.maxy + 1), "end_column": int64(a.maxx + 1), "centroid_row": w75Rat(w75I(a.sy), N).RatString(), "centroid_column": w75Rat(w75I(a.sx), N).RatString(), "variance_row": cov(a.syy, a.sy, a.sy), "variance_column": cov(a.sxx, a.sx, a.sx), "covariance": cov(a.sxy, a.sx, a.sy)})
	}
	return al.Inputs{"regions": out}, nil
}
