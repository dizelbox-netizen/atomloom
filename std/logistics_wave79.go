package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"sort"
	"unicode/utf8"
)

func registerLogisticsWave79(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"optimization.minimum_kerf_cutting_stock_bars_int", al.Ports{"stock_length": al.Int, "kerf": al.Int, "pieces": al.Array}, w79Cut},
		{"optimization.minimum_integral_strip_packing_height_int", al.Ports{"width": al.Int, "height_limit": al.Int, "rectangles": al.Records}, w79Strip},
		{"optimization.minimum_all_units_supplier_order_cost_int", al.Ports{"quantity": al.Int, "suppliers": al.Records}, w79Supplier},
		{"optimization.minimum_fixed_charge_transport_int", al.Ports{"supply": al.Array, "demand": al.Array, "lanes": al.Array}, w79Transport},
		{"optimization.minimum_pickup_delivery_time_window_tour_int", al.Ports{"travel": al.Array, "requests": al.Records, "capacity": al.Int, "start": al.Int, "deadline": al.Int}, w79Tour},
		{"optimization.discrete_candidate_p_center_int", al.Ports{"distances": al.Array, "count": al.Int}, w79Center},
		{"optimization.maximum_fixed_count_service_coverage_int", al.Ports{"distances": al.Array, "weights": al.Array, "radius": al.Int, "count": al.Int}, w79Coverage},
		{"optimization.minimum_empirical_newsvendor_cost_int", al.Ports{"scenarios": al.Records, "underage": al.Int, "overage": al.Int, "maximum_order": al.Int}, w79News},
		{"records.replay_fefo_expiring_stock_int", al.Ports{"lots": al.Records, "demands": al.Records, "horizon": al.Int}, w79FEFO},
		{"optimization.minimum_independent_demand_reorder_point_int", al.Ports{"periods": al.Array, "service_numerator": al.Int, "service_denominator": al.Int}, w79Reorder},
		{"optimization.minimum_two_item_joint_replenishment_int", al.Ports{"capacity": al.Array, "initial": al.Array, "terminal": al.Array, "periods": al.Records}, w79Joint},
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
func w79A(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w79Ints(v any, cap int, maxv int64) ([]int64, error) {
	a, e := w79A(v, cap)
	if e != nil {
		return nil, e
	}
	o := []int64{}
	for _, x := range a {
		n, ok := x.(int64)
		if !ok || n < 0 || n > maxv {
			return nil, al.Reject(al.Invalid)
		}
		o = append(o, n)
	}
	return o, nil
}
func w79I(x int64) *big.Int         { return big.NewInt(x) }
func w79Add(a, b *big.Int) *big.Int { return new(big.Int).Add(a, b) }
func w79Mul(a, b *big.Int) *big.Int { return new(big.Int).Mul(a, b) }
func w79IDs(a []int) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = int64(x)
	}
	return o
}
func w79Values(a []int64) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = x
	}
	return o
}
func w79Cut(ctx context.Context, in al.Inputs) (any, error) {
	stock, S := in["stock_length"].(int64)
	kerf, K := in["kerf"].(int64)
	if !S || !K || stock < 1 || kerf < 0 {
		return nil, al.Reject(al.Invalid)
	}
	pieces, e := w79Ints(in["pieces"], 14, stock)
	if e != nil {
		return nil, e
	}
	for _, p := range pieces {
		if p < 1 {
			return nil, al.Reject(al.Invalid)
		}
	}
	n := len(pieces)
	N := 1 << n
	ok := make([]bool, N)
	used := make([]int64, N)
	ok[0] = true
	for m := 1; m < N; m++ {
		i := bits.TrailingZeros(uint(m))
		rest := m &^ (1 << i)
		if !ok[rest] {
			continue
		}
		left := stock - used[rest]
		if rest != 0 {
			if kerf > left {
				continue
			}
			left -= kerf
		}
		if pieces[i] > left {
			continue
		}
		used[m] = stock - left + pieces[i]
		ok[m] = true
	}
	dp, choice := make([]int, N), make([]int, N)
	for m := 1; m < N; m++ {
		if m%64 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		dp[m] = n + 1
		first := m & -m
		for s := m; s > 0; s = (s - 1) & m {
			if s&first == 0 || !ok[s] {
				continue
			}
			v := 1 + dp[m^s]
			if v < dp[m] || v == dp[m] && s < choice[m] {
				dp[m], choice[m] = v, s
			}
		}
	}
	out := []any{}
	for m := N - 1; m != 0; {
		s := choice[m]
		ids := []int{}
		for i := 0; i < n; i++ {
			if s>>i&1 != 0 {
				ids = append(ids, i)
			}
		}
		out = append(out, al.Inputs{"pieces": w79IDs(ids), "used_length": used[s], "unused_length": stock - used[s]})
		m ^= s
	}
	return al.Inputs{"bar_count": int64(dp[N-1]), "bars": out}, nil
}

type w79Rect struct {
	w, h   int
	rotate bool
}
type w79Place struct {
	x, y, w, h int
	rot        bool
}

func w79Strip(ctx context.Context, in al.Inputs) (any, error) {
	W, O := in["width"].(int64)
	H, P := in["height_limit"].(int64)
	if !O || !P || W < 1 || W > 12 || H < 1 || H > 24 {
		return nil, al.Reject(al.Invalid)
	}
	a, e := w79A(in["rectangles"], 8)
	if e != nil {
		return nil, e
	}
	rs := []w79Rect{}
	area := 0
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		w, A := r["width"].(int64)
		h, B := r["height"].(int64)
		rot, C := r["rotate"].(bool)
		if !A || !B || !C || w < 1 || w > 24 || h < 1 || h > 24 {
			return nil, al.Reject(al.Invalid)
		}
		rs = append(rs, w79Rect{int(w), int(h), rot})
		area += int(w * h)
	}
	if len(rs) == 0 {
		return al.Inputs{"feasible": true, "height": int64(0), "placements": []any{}}, nil
	}
	places := []w79Place{}
	visits := 0
	exhausted := false
	for height := max(1, (area+int(W)-1)/int(W)); height <= int(H); height++ {
		grid := make([]uint16, height)
		var search func(int) bool
		search = func(i int) bool {
			if ctx.Err() != nil || exhausted {
				return false
			}
			visits++
			if visits > 500000 {
				exhausted = true
				return false
			}
			if i == len(rs) {
				return true
			}
			r := rs[i]
			for y := 0; y < height; y++ {
				for x := 0; x < int(W); x++ {
					for rot := 0; rot < 2; rot++ {
						w, h := r.w, r.h
						if rot == 1 {
							if !r.rotate || w == h {
								continue
							}
							w, h = h, w
						}
						if x+w > int(W) || y+h > height {
							continue
						}
						mask := uint16((1<<w)-1) << x
						ok := true
						for j := y; j < y+h; j++ {
							if grid[j]&mask != 0 {
								ok = false
								break
							}
						}
						if !ok {
							continue
						}
						for j := y; j < y+h; j++ {
							grid[j] |= mask
						}
						places = append(places, w79Place{x, y, w, h, rot == 1})
						if search(i + 1) {
							return true
						}
						places = places[:len(places)-1]
						for j := y; j < y+h; j++ {
							grid[j] &^= mask
						}
						if exhausted || ctx.Err() != nil {
							return false
						}
					}
				}
			}
			return false
		}
		if search(0) {
			out := []any{}
			for i, p := range places {
				out = append(out, al.Inputs{"rectangle": int64(i), "x": int64(p.x), "y": int64(p.y), "width": int64(p.w), "height": int64(p.h), "rotated": p.rot})
			}
			return al.Inputs{"feasible": true, "height": int64(height), "placements": out}, nil
		}
		if exhausted {
			return nil, al.Reject(al.Limit)
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
	}
	return al.Inputs{"feasible": false, "height": nil, "placements": []any{}}, nil
}

type w79Tier struct {
	min   int
	price int64
}
type w79SupplierType struct {
	min, max int
	fixed    int64
	tiers    []w79Tier
}

func w79Supplier(ctx context.Context, in al.Inputs) (any, error) {
	target, T := in["quantity"].(int64)
	if !T || target < 0 || target > 128 {
		return nil, al.Reject(al.Invalid)
	}
	a, e := w79A(in["suppliers"], 16)
	if e != nil {
		return nil, e
	}
	ss := []w79SupplierType{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		lo, L := r["minimum"].(int64)
		hi, H := r["maximum"].(int64)
		fixed, F := r["fixed"].(int64)
		if !L || !H || !F || lo < 1 || hi < lo || hi > 128 || fixed < 0 {
			return nil, al.Reject(al.Invalid)
		}
		ts, e := w79A(r["tiers"], 32)
		if e != nil {
			return nil, e
		}
		tiers := []w79Tier{}
		prev := int64(0)
		for i, v := range ts {
			t, ok := v.(al.Inputs)
			if !ok || len(t) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			q, Q := t["minimum"].(int64)
			p, P := t["price"].(int64)
			if !Q || !P || p < 0 || q < lo || q > hi || q <= prev || i == 0 && q != lo {
				return nil, al.Reject(al.Invalid)
			}
			prev = q
			tiers = append(tiers, w79Tier{int(q), p})
		}
		if len(tiers) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		ss = append(ss, w79SupplierType{int(lo), int(hi), fixed, tiers})
	}
	N := int(target)
	dp := make([][]*big.Int, len(ss)+1)
	choices := make([][]int, len(ss))
	dp[len(ss)] = make([]*big.Int, N+1)
	dp[len(ss)][0] = new(big.Int)
	for i := len(ss) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := ss[i]
		dp[i] = make([]*big.Int, N+1)
		choices[i] = make([]int, N+1)
		cost := func(q int) *big.Int {
			if q == 0 {
				return new(big.Int)
			}
			j := sort.Search(len(s.tiers), func(j int) bool { return s.tiers[j].min > q }) - 1
			return w79Add(w79I(s.fixed), w79Mul(w79I(int64(q)), w79I(s.tiers[j].price)))
		}
		for rem := 0; rem <= N; rem++ {
			for q := 0; q <= min(rem, s.max); q++ {
				if q > 0 && q < s.min || dp[i+1][rem-q] == nil {
					continue
				}
				v := w79Add(cost(q), dp[i+1][rem-q])
				if dp[i][rem] == nil || v.Cmp(dp[i][rem]) < 0 {
					dp[i][rem] = v
					choices[i][rem] = q
				}
			}
		}
	}
	if dp[0][N] == nil {
		return al.Inputs{"feasible": false, "cost": nil, "quantities": []any{}}, nil
	}
	out := []int{}
	rem := N
	for i := range ss {
		q := choices[i][rem]
		out = append(out, q)
		rem -= q
	}
	return al.Inputs{"feasible": true, "cost": dp[0][N].String(), "quantities": w79IDs(out)}, nil
}

type w79Lane struct {
	capacity    int
	unit, fixed int64
}
type w79TransportResult struct {
	cost *big.Int
	rows [][]int
}

func w79Transport(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w79Ints(in["supply"], 4, 24)
	if e != nil {
		return nil, e
	}
	b, e := w79Ints(in["demand"], 4, 24)
	if e != nil {
		return nil, e
	}
	if len(a) == 0 || len(b) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	sumA, sumB := int64(0), int64(0)
	for _, v := range a {
		sumA += v
	}
	for _, v := range b {
		sumB += v
	}
	if sumA != sumB || sumA > 24 {
		return nil, al.Reject(al.Invalid)
	}
	ls, e := w79A(in["lanes"], 4)
	if e != nil {
		return nil, e
	}
	if len(ls) != len(a) {
		return nil, al.Reject(al.Invalid)
	}
	lanes := [][]w79Lane{}
	for _, row := range ls {
		r, e := w79A(row, 4)
		if e != nil {
			return nil, e
		}
		if len(r) != len(b) {
			return nil, al.Reject(al.Invalid)
		}
		o := []w79Lane{}
		for _, x := range r {
			p, ok := x.(al.Inputs)
			if !ok || len(p) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			c, C := p["capacity"].(int64)
			u, U := p["unit"].(int64)
			f, F := p["fixed"].(int64)
			if !C || !U || !F || c < 0 || c > 24 || u < 0 || f < 0 {
				return nil, al.Reject(al.Invalid)
			}
			o = append(o, w79Lane{int(c), u, f})
		}
		lanes = append(lanes, o)
	}
	type key struct {
		i int
		d [4]int
	}
	memo := map[key]w79TransportResult{}
	seen := map[key]bool{}
	var solve func(int, [4]int) w79TransportResult
	solve = func(i int, d [4]int) w79TransportResult {
		if ctx.Err() != nil {
			return w79TransportResult{}
		}
		k := key{i, d}
		if seen[k] {
			return memo[k]
		}
		seen[k] = true
		if i == len(a) {
			for _, x := range d {
				if x != 0 {
					return w79TransportResult{}
				}
			}
			r := w79TransportResult{cost: new(big.Int), rows: [][]int{}}
			memo[k] = r
			return r
		}
		best := w79TransportResult{}
		q := make([]int, len(b))
		var assign func(int, int, *big.Int)
		assign = func(j, rem int, cost *big.Int) {
			if ctx.Err() != nil {
				return
			}
			if j == len(b) {
				if rem != 0 {
					return
				}
				next := d
				for k, x := range q {
					next[k] -= x
				}
				r := solve(i+1, next)
				if r.cost == nil {
					return
				}
				v := w79Add(cost, r.cost)
				if best.cost == nil || v.Cmp(best.cost) < 0 {
					best = w79TransportResult{v, append([][]int{append([]int{}, q...)}, r.rows...)}
				}
				return
			}
			l := lanes[i][j]
			for x := 0; x <= min(rem, min(d[j], l.capacity)); x++ {
				q[j] = x
				v := cost
				if x > 0 {
					v = w79Add(cost, w79Add(w79I(l.fixed), w79Mul(w79I(int64(x)), w79I(l.unit))))
				}
				assign(j+1, rem-x, v)
			}
		}
		assign(0, int(a[i]), new(big.Int))
		memo[k] = best
		return best
	}
	var d [4]int
	for i, x := range b {
		d[i] = int(x)
	}
	r := solve(0, d)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if r.cost == nil {
		return al.Inputs{"feasible": false, "cost": nil, "shipments": []any{}}, nil
	}
	out := []any{}
	for _, q := range r.rows {
		out = append(out, w79IDs(q))
	}
	return al.Inputs{"feasible": true, "cost": r.cost.String(), "shipments": out}, nil
}

type w79Window struct{ earliest, latest, service int64 }
type w79Request struct {
	quantity int64
	p, d     w79Window
}

func w79WindowRead(v any) (w79Window, error) {
	r, ok := v.(al.Inputs)
	if !ok || len(r) != 3 {
		return w79Window{}, al.Reject(al.Invalid)
	}
	a, A := r["earliest"].(int64)
	b, B := r["latest"].(int64)
	s, S := r["service"].(int64)
	if !A || !B || !S || a > b || s < 0 {
		return w79Window{}, al.Reject(al.Invalid)
	}
	return w79Window{a, b, s}, nil
}
func w79Matrix(v any, rows, cols int, maxv int64) ([][]int64, error) {
	a, e := w79A(v, rows)
	if e != nil {
		return nil, e
	}
	if len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	o := [][]int64{}
	w := -1
	for _, r := range a {
		x, e := w79Ints(r, cols, maxv)
		if e != nil {
			return nil, e
		}
		if len(x) == 0 || w >= 0 && w != len(x) {
			return nil, al.Reject(al.Invalid)
		}
		w = len(x)
		o = append(o, x)
	}
	return o, nil
}

const w79Max = int64(^uint64(0) >> 1)

func w79Tour(ctx context.Context, in al.Inputs) (any, error) {
	cap, C := in["capacity"].(int64)
	start, S := in["start"].(int64)
	deadline, D := in["deadline"].(int64)
	if !C || !S || !D || cap < 1 || start > deadline {
		return nil, al.Reject(al.Invalid)
	}
	a, e := w79A(in["requests"], 5)
	if e != nil {
		return nil, e
	}
	rs := []w79Request{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		q, Q := r["quantity"].(int64)
		if !Q || q < 1 || q > cap {
			return nil, al.Reject(al.Invalid)
		}
		p, e := w79WindowRead(r["pickup"])
		if e != nil {
			return nil, e
		}
		d, e := w79WindowRead(r["delivery"])
		if e != nil {
			return nil, e
		}
		rs = append(rs, w79Request{q, p, d})
	}
	n := 2*len(rs) + 1
	travel, e := w79Matrix(in["travel"], 11, 11, w79Max)
	if e != nil {
		return nil, e
	}
	if len(travel) != n || len(travel[0]) != n {
		return nil, al.Reject(al.Invalid)
	}
	for i := 0; i < n; i++ {
		if travel[i][i] != 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	route := []int{}
	times := []any{}
	var best, finish *big.Int
	var bestRoute []int
	var bestTimes []any
	var search func(int, int, int64, *big.Int, *big.Int)
	search = func(mask, last int, load int64, now, cost *big.Int) {
		if ctx.Err() != nil || best != nil && cost.Cmp(best) > 0 {
			return
		}
		if mask == (1<<(n-1))-1 {
			end := w79Add(now, w79I(travel[last][0]))
			v := w79Add(cost, w79I(travel[last][0]))
			if end.Cmp(w79I(deadline)) <= 0 && (best == nil || v.Cmp(best) < 0) {
				best = v
				finish = end
				bestRoute = append([]int{}, route...)
				bestTimes = append([]any{}, times...)
			}
			return
		}
		for j := 1; j < n; j++ {
			bit := 1 << (j - 1)
			if mask&bit != 0 {
				continue
			}
			r := rs[(j-1)/2]
			pickup := j%2 == 1
			w := r.d
			next := load
			if pickup {
				if r.quantity > cap-load {
					continue
				}
				next += r.quantity
				w = r.p
			} else {
				if mask&(1<<(j-2)) == 0 {
					continue
				}
				next -= r.quantity
			}
			arrival := w79Add(now, w79I(travel[last][j]))
			begin := arrival
			if begin.Cmp(w79I(w.earliest)) < 0 {
				begin = w79I(w.earliest)
			}
			if begin.Cmp(w79I(w.latest)) > 0 {
				continue
			}
			end := w79Add(begin, w79I(w.service))
			if end.Cmp(w79I(deadline)) > 0 {
				continue
			}
			route = append(route, j)
			times = append(times, al.Inputs{"node": int64(j), "service_start": begin.Int64(), "load_after": next})
			search(mask|bit, j, next, end, w79Add(cost, w79I(travel[last][j])))
			route = route[:len(route)-1]
			times = times[:len(times)-1]
		}
	}
	search(0, 0, 0, w79I(start), new(big.Int))
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if best == nil {
		return al.Inputs{"feasible": false, "travel_cost": nil, "finish": nil, "route": []any{}, "visits": []any{}}, nil
	}
	return al.Inputs{"feasible": true, "travel_cost": best.String(), "finish": finish.Int64(), "route": w79IDs(append(append([]int{0}, bestRoute...), 0)), "visits": bestTimes}, nil
}
func w79Sites(in al.Inputs) ([][]int64, int, error) {
	a, e := w79Matrix(in["distances"], 64, 16, w79Max)
	if e != nil {
		return nil, 0, e
	}
	k, K := in["count"].(int64)
	if !K || k < 1 || k > int64(len(a[0])) {
		return nil, 0, al.Reject(al.Invalid)
	}
	return a, int(k), nil
}
func w79Comb(ctx context.Context, n, k int, fn func([]int)) error {
	ids := []int{}
	var rec func(int)
	rec = func(start int) {
		if ctx.Err() != nil {
			return
		}
		if len(ids) == k {
			fn(ids)
			return
		}
		for i := start; i <= n-(k-len(ids)); i++ {
			ids = append(ids, i)
			rec(i + 1)
			ids = ids[:len(ids)-1]
		}
	}
	rec(0)
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	return nil
}
func w79Nearest(row []int64, ids []int) (int, int64) {
	j := ids[0]
	for _, i := range ids[1:] {
		if row[i] < row[j] {
			j = i
		}
	}
	return j, row[j]
}
func w79Center(ctx context.Context, in al.Inputs) (any, error) {
	d, k, e := w79Sites(in)
	if e != nil {
		return nil, e
	}
	var best int64
	var chosen []int
	e = w79Comb(ctx, len(d[0]), k, func(ids []int) {
		var radius int64
		for _, row := range d {
			_, v := w79Nearest(row, ids)
			radius = max(radius, v)
		}
		if chosen == nil || radius < best {
			best = radius
			chosen = append([]int{}, ids...)
		}
	})
	if e != nil {
		return nil, e
	}
	assign := []int{}
	for _, row := range d {
		j, _ := w79Nearest(row, chosen)
		assign = append(assign, j)
	}
	return al.Inputs{"radius": best, "sites": w79IDs(chosen), "assignment": w79IDs(assign)}, nil
}
func w79Coverage(ctx context.Context, in al.Inputs) (any, error) {
	d, k, e := w79Sites(in)
	if e != nil {
		return nil, e
	}
	w, e := w79Ints(in["weights"], 64, w79Max)
	if e != nil {
		return nil, e
	}
	r, R := in["radius"].(int64)
	if !R || r < 0 || len(w) != len(d) {
		return nil, al.Reject(al.Invalid)
	}
	var best *big.Int
	var chosen []int
	e = w79Comb(ctx, len(d[0]), k, func(ids []int) {
		s := new(big.Int)
		for i, row := range d {
			_, v := w79Nearest(row, ids)
			if v <= r {
				s.Add(s, w79I(w[i]))
			}
		}
		if best == nil || s.Cmp(best) > 0 {
			best = s
			chosen = append([]int{}, ids...)
		}
	})
	if e != nil {
		return nil, e
	}
	assign, covered := []any{}, []any{}
	for i, row := range d {
		j, v := w79Nearest(row, chosen)
		if v <= r {
			assign = append(assign, int64(j))
			covered = append(covered, int64(i))
		} else {
			assign = append(assign, nil)
		}
	}
	return al.Inputs{"covered_weight": best.String(), "sites": w79IDs(chosen), "assignment": assign, "covered_demands": covered}, nil
}
func w79News(ctx context.Context, in al.Inputs) (any, error) {
	u, U := in["underage"].(int64)
	o, O := in["overage"].(int64)
	cap, C := in["maximum_order"].(int64)
	if !U || !O || !C || u < 0 || o < 0 || cap < 0 {
		return nil, al.Reject(al.Invalid)
	}
	a, e := w79A(in["scenarios"], 256)
	if e != nil {
		return nil, e
	}
	if len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	type sc struct{ d, w int64 }
	ss := []sc{}
	total := new(big.Int)
	candidates := []int64{0, cap}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		d, D := r["demand"].(int64)
		w, W := r["weight"].(int64)
		if !D || !W || d < 0 || w < 1 {
			return nil, al.Reject(al.Invalid)
		}
		ss = append(ss, sc{d, w})
		total.Add(total, w79I(w))
		if d <= cap {
			candidates = append(candidates, d)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i] < candidates[j] })
	var best *big.Int
	var q int64
	for _, v := range candidates {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := new(big.Int)
		for _, x := range ss {
			var cost *big.Int
			if x.d >= v {
				cost = w79Mul(w79I(x.d-v), w79I(u))
			} else {
				cost = w79Mul(w79I(v-x.d), w79I(o))
			}
			s.Add(s, w79Mul(cost, w79I(x.w)))
		}
		if best == nil || s.Cmp(best) < 0 {
			best = s
			q = v
		}
	}
	return al.Inputs{"quantity": q, "expected_cost": new(big.Rat).SetFrac(best, total).RatString()}, nil
}

type w79Lot struct {
	id                                                 string
	arrival, expiry, quantity, left, consumed, expired int64
}

func w79Name(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && len(s) > 0 && len(s) <= 64 && utf8.ValidString(s)
}
func w79FEFO(ctx context.Context, in al.Inputs) (any, error) {
	horizon, H := in["horizon"].(int64)
	if !H {
		return nil, al.Reject(al.Invalid)
	}
	a, e := w79A(in["lots"], 256)
	if e != nil {
		return nil, e
	}
	lots := []w79Lot{}
	seen := map[string]bool{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		id, I := w79Name(r["id"])
		t, T := r["arrival"].(int64)
		ex, E := r["expiry"].(int64)
		q, Q := r["quantity"].(int64)
		if !I || !T || !E || !Q || t >= ex || t > horizon || q < 1 || seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		lots = append(lots, w79Lot{id, t, ex, q, q, 0, 0})
	}
	sort.Slice(lots, func(i, j int) bool {
		a, b := lots[i], lots[j]
		if a.expiry != b.expiry {
			return a.expiry < b.expiry
		}
		if a.arrival != b.arrival {
			return a.arrival < b.arrival
		}
		return a.id < b.id
	})
	ds, e := w79A(in["demands"], 256)
	if e != nil {
		return nil, e
	}
	out := []any{}
	var prior int64
	for i, x := range ds {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		t, T := r["time"].(int64)
		q, Q := r["quantity"].(int64)
		if !T || !Q || q < 0 || t > horizon || i > 0 && t < prior {
			return nil, al.Reject(al.Invalid)
		}
		prior = t
		rem := q
		alloc := []any{}
		for j := range lots {
			l := &lots[j]
			if l.expiry <= t {
				l.expired += l.left
				l.left = 0
				continue
			}
			if l.arrival > t || l.left == 0 || rem == 0 {
				continue
			}
			v := min(rem, l.left)
			l.left -= v
			l.consumed += v
			rem -= v
			alloc = append(alloc, al.Inputs{"lot": l.id, "quantity": v})
		}
		out = append(out, al.Inputs{"demand": int64(i), "filled": q - rem, "unfilled": rem, "allocations": alloc})
	}
	sort.Slice(lots, func(i, j int) bool { return lots[i].id < lots[j].id })
	balances := []any{}
	for _, l := range lots {
		if l.expiry <= horizon {
			l.expired += l.left
			l.left = 0
		}
		balances = append(balances, al.Inputs{"lot": l.id, "consumed": l.consumed, "expired": l.expired, "remaining": l.left})
	}
	return al.Inputs{"demands": out, "lots": balances}, nil
}
func w79Reorder(ctx context.Context, in al.Inputs) (any, error) {
	num, N := in["service_numerator"].(int64)
	den, D := in["service_denominator"].(int64)
	if !N || !D || num < 0 || den < 1 || num > den {
		return nil, al.Reject(al.Invalid)
	}
	a, e := w79A(in["periods"], 16)
	if e != nil {
		return nil, e
	}
	dist := map[int]*big.Int{0: big.NewInt(1)}
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := w79A(x, 64)
		if e != nil {
			return nil, e
		}
		if len(r) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		pm := map[int]*big.Int{}
		for _, v := range r {
			s, ok := v.(al.Inputs)
			if !ok || len(s) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			d, D := s["demand"].(int64)
			w, W := s["weight"].(int64)
			if !D || !W || d < 0 || d > 256 || w < 1 {
				return nil, al.Reject(al.Invalid)
			}
			if pm[int(d)] == nil {
				pm[int(d)] = new(big.Int)
			}
			pm[int(d)].Add(pm[int(d)], w79I(w))
		}
		next := map[int]*big.Int{}
		for i, x := range dist {
			for j, y := range pm {
				k := i + j
				if next[k] == nil {
					next[k] = new(big.Int)
				}
				next[k].Add(next[k], w79Mul(x, y))
			}
		}
		dist = next
	}
	keys := []int{}
	total := new(big.Int)
	for k, v := range dist {
		keys = append(keys, k)
		total.Add(total, v)
	}
	sort.Ints(keys)
	cum := new(big.Int)
	target := w79Mul(total, w79I(num))
	point := 0
	var reached *big.Int
	out := []any{}
	if num == 0 {
		if v := dist[0]; v != nil {
			reached = new(big.Int).Set(v)
		} else {
			reached = new(big.Int)
		}
	}
	for _, k := range keys {
		v := dist[k]
		cum.Add(cum, v)
		out = append(out, al.Inputs{"demand": int64(k), "weight": v.String()})
		if reached == nil && w79Mul(cum, w79I(den)).Cmp(target) >= 0 {
			point = k
			reached = new(big.Int).Set(cum)
		}
	}
	return al.Inputs{"reorder_point": int64(point), "service_probability": new(big.Rat).SetFrac(reached, total).RatString(), "total_weight": total.String(), "distribution": out}, nil
}

type w79Period struct {
	d          [2]int
	unit, hold [2]int64
	fixed      int64
}
type w79JointState struct{ a, b int }
type w79JointChoice struct {
	cost  *big.Int
	order [2]int
	end   w79JointState
}

func w79Pair(v any, maxv int64) ([2]int64, error) {
	a, e := w79Ints(v, 2, maxv)
	if e != nil {
		return [2]int64{}, e
	}
	if len(a) != 2 {
		return [2]int64{}, al.Reject(al.Invalid)
	}
	return [2]int64{a[0], a[1]}, nil
}
func w79Joint(ctx context.Context, in al.Inputs) (any, error) {
	c, e := w79Pair(in["capacity"], 16)
	if e != nil {
		return nil, e
	}
	ini, e := w79Pair(in["initial"], 16)
	if e != nil {
		return nil, e
	}
	term, e := w79Pair(in["terminal"], 16)
	if e != nil {
		return nil, e
	}
	for i := 0; i < 2; i++ {
		if ini[i] > c[i] || term[i] > c[i] {
			return nil, al.Reject(al.Invalid)
		}
	}
	a, e := w79A(in["periods"], 16)
	if e != nil {
		return nil, e
	}
	ps := []w79Period{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		d, e := w79Pair(r["demand"], 16)
		if e != nil {
			return nil, e
		}
		u, e := w79Pair(r["unit"], w79Max)
		if e != nil {
			return nil, e
		}
		h, e := w79Pair(r["holding"], w79Max)
		if e != nil {
			return nil, e
		}
		f, F := r["fixed"].(int64)
		if !F || f < 0 {
			return nil, al.Reject(al.Invalid)
		}
		ps = append(ps, w79Period{[2]int{int(d[0]), int(d[1])}, u, h, f})
	}
	dp := make([]map[w79JointState]w79JointChoice, len(ps)+1)
	dp[len(ps)] = map[w79JointState]w79JointChoice{{int(term[0]), int(term[1])}: {cost: new(big.Int)}}
	for t := len(ps) - 1; t >= 0; t-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := ps[t]
		dp[t] = map[w79JointState]w79JointChoice{}
		for a := 0; a <= int(c[0]); a++ {
			for b := 0; b <= int(c[1]); b++ {
				s := w79JointState{a, b}
				best := w79JointChoice{}
				for x := max(0, p.d[0]-a); x <= int(c[0])-a; x++ {
					for y := max(0, p.d[1]-b); y <= int(c[1])-b; y++ {
						end := w79JointState{a + x - p.d[0], b + y - p.d[1]}
						r, ok := dp[t+1][end]
						if !ok {
							continue
						}
						v := new(big.Int).Set(r.cost)
						if x > 0 || y > 0 {
							v.Add(v, w79I(p.fixed))
						}
						v.Add(v, w79Mul(w79I(int64(x)), w79I(p.unit[0])))
						v.Add(v, w79Mul(w79I(int64(y)), w79I(p.unit[1])))
						v.Add(v, w79Mul(w79I(int64(end.a)), w79I(p.hold[0])))
						v.Add(v, w79Mul(w79I(int64(end.b)), w79I(p.hold[1])))
						if best.cost == nil || v.Cmp(best.cost) < 0 {
							best = w79JointChoice{v, [2]int{x, y}, end}
						}
					}
				}
				if best.cost != nil {
					dp[t][s] = best
				}
			}
		}
	}
	s := w79JointState{int(ini[0]), int(ini[1])}
	r, ok := dp[0][s]
	if !ok {
		return al.Inputs{"feasible": false, "cost": nil, "periods": []any{}}, nil
	}
	out := []any{}
	for t := range ps {
		x := dp[t][s]
		out = append(out, al.Inputs{"period": int64(t), "order": w79IDs(x.order[:]), "end_stock": w79IDs([]int{x.end.a, x.end.b})})
		s = x.end
	}
	return al.Inputs{"feasible": true, "cost": r.cost.String(), "periods": out}, nil
}
