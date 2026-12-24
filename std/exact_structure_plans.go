package std

import (
	"context"
	"math/big"
	"math/bits"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerExactStructurePlans(r *al.Registry) error {
	for _, op := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"sequence.local_affine_gap_alignment_int", al.Ports{"first": al.Array, "second": al.Array, "match": al.Int, "mismatch_penalty": al.Int, "gap_open": al.Int, "gap_extend": al.Int}, al.Object, spAlignment},
		{"optimization.maximum_weight_general_matching_int", al.Ports{"node_count": al.Int, "edges": al.Records}, al.Object, spMatching},
		{"optimization.minimum_undirected_global_cut_int", al.Ports{"node_count": al.Int, "edges": al.Records}, al.Object, spGlobalCut},
		{"optimization.symbolic_minimum_degree_fill", al.Ports{"node_count": al.Int, "edges": al.Records}, al.Object, spFill},
		{"optimization.minimum_turn_grid_route", al.Ports{"grid": al.Array, "start": al.Array, "goal": al.Array}, al.Object, spGrid},
		{"optimization.minimum_circular_interval_stabbing_int", al.Ports{"period": al.Int, "arcs": al.Records}, al.Object, spStab},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: op.name, Version: "1.0.0", Inputs: op.ports, Output: op.out, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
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

func spTokens(raw []any) ([]int64, error) {
	if len(raw) > 64 {
		return nil, al.Reject(al.Limit)
	}
	out := []int64{}
	for _, v := range raw {
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, n)
	}
	return out, nil
}

func spAlignment(ctx context.Context, in al.Inputs) (any, error) {
	a, e := spTokens(in["first"].([]any))
	if e != nil {
		return nil, e
	}
	b, e := spTokens(in["second"].([]any))
	if e != nil {
		return nil, e
	}
	match, miss, open, extend := in["match"].(int64), in["mismatch_penalty"].(int64), in["gap_open"].(int64), in["gap_extend"].(int64)
	if match <= 0 || match > 1_000_000 || miss <= 0 || miss > 1_000_000 || extend <= 0 || open < extend || open > 1_000_000 {
		return bad()
	}
	type state struct {
		score int64
		i, j  int
	}
	better := func(a, b state) state {
		if a.score > b.score || a.score == b.score && (a.i < b.i || a.i == b.i && a.j < b.j) {
			return a
		}
		return b
	}
	penalty := func(s state, c int64) state { s.score -= c; return s }
	size := len(b) + 1
	h, v, g := make([][]state, len(a)+1), make([][]state, len(a)+1), make([][]state, len(a)+1)
	for i := range h {
		h[i] = make([]state, size)
		v[i] = make([]state, size)
		g[i] = make([]state, size)
		for j := 0; j < size; j++ {
			h[i][j] = state{0, i, j}
		}
	}
	var best int64
	var span [4]int
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, y := range b {
			p, q := i+1, j+1
			v[p][q] = better(penalty(h[i][q], open), penalty(v[i][q], extend))
			g[p][q] = better(penalty(h[p][j], open), penalty(g[p][j], extend))
			s := h[i][j]
			if x == y {
				s.score += match
			} else {
				s.score -= miss
			}
			s = better(s, better(v[p][q], g[p][q]))
			if s.score <= 0 {
				continue
			}
			h[p][q] = s
			z := [4]int{s.i, s.j, p, q}
			if s.score > best || s.score == best && slices.Compare(z[:], span[:]) < 0 {
				best = s.score
				span = z
			}
		}
	}
	var ranges any
	if best > 0 {
		ranges = al.Inputs{"first_start": int64(span[0]), "second_start": int64(span[1]), "first_end": int64(span[2]), "second_end": int64(span[3])}
	}
	return al.Inputs{"score": best, "ranges": ranges}, nil
}

type spEdge struct {
	a, b int
	w    int64
}

func spParseEdges(in al.Inputs, countCap, edgeCap int, weighted bool) (int, []spEdge, error) {
	n := in["node_count"].(int64)
	raw := in["edges"].([]any)
	if n > int64(countCap) || len(raw) > edgeCap {
		return 0, nil, al.Reject(al.Limit)
	}
	if n < 0 {
		return 0, nil, al.Reject(al.Invalid)
	}
	want := 2
	if weighted {
		want = 3
	}
	out := []spEdge{}
	seen := map[[2]int64]bool{}
	for _, v := range raw {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != want {
			return 0, nil, al.Reject(al.Invalid)
		}
		a, x := r["left"].(int64)
		b, y := r["right"].(int64)
		if !x || !y || a < 0 || a >= n || b < 0 || b >= n || a == b {
			return 0, nil, al.Reject(al.Invalid)
		}
		k := [2]int64{min(a, b), max(a, b)}
		if seen[k] {
			return 0, nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		w := int64(0)
		if weighted {
			var good bool
			w, good = r["weight"].(int64)
			if !good {
				return 0, nil, al.Reject(al.Invalid)
			}
		}
		out = append(out, spEdge{int(k[0]), int(k[1]), w})
	}
	return int(n), out, nil
}

func spMatching(ctx context.Context, in al.Inputs) (any, error) {
	n, edges, e := spParseEdges(in, 16, 120, true)
	if e != nil {
		return nil, e
	}
	w := make([][]*big.Int, n)
	for i := range w {
		w[i] = make([]*big.Int, n)
	}
	for _, e := range edges {
		w[e.a][e.b] = big.NewInt(e.w)
	}
	end := (1 << n) - 1
	best := make([]big.Int, end+1)
	partner := make([]int, end+1)
	for mask := end - 1; mask >= 0; mask-- {
		if mask%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i := bits.TrailingZeros(uint(end ^ mask))
		child := mask | (1 << i)
		best[mask].Set(&best[child])
		partner[mask] = -1
		for j := i + 1; j < n; j++ {
			if mask&(1<<j) != 0 || w[i][j] == nil {
				continue
			}
			var cost big.Int
			cost.Add(w[i][j], &best[child|(1<<j)])
			if cost.Cmp(&best[mask]) > 0 {
				best[mask].Set(&cost)
				partner[mask] = j
			}
		}
	}
	out := []any{}
	for mask := 0; mask != end; {
		i := bits.TrailingZeros(uint(end ^ mask))
		j := partner[mask]
		mask |= 1 << i
		if j >= 0 {
			mask |= 1 << j
			out = append(out, al.Inputs{"left": int64(i), "right": int64(j)})
		}
	}
	return al.Inputs{"weight_decimal": best[0].String(), "pairs": out}, nil
}

func spGlobalCut(ctx context.Context, in al.Inputs) (any, error) {
	n, edges, e := spParseEdges(in, 15, 105, true)
	if e != nil {
		return nil, e
	}
	if n < 2 {
		return bad()
	}
	for _, e := range edges {
		if e.w < 0 {
			return bad()
		}
	}
	var best big.Int
	winner := -1
	for mask := 1; mask < (1<<n)-1; mask += 2 {
		if mask%128 == 1 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var cost big.Int
		for _, e := range edges {
			if (mask>>e.a)&1 != (mask>>e.b)&1 {
				cost.Add(&cost, big.NewInt(e.w))
			}
		}
		if winner < 0 || cost.Cmp(&best) < 0 {
			winner = mask
			best.Set(&cost)
		}
	}
	a, b := []any{}, []any{}
	for i := 0; i < n; i++ {
		if winner&(1<<i) != 0 {
			a = append(a, int64(i))
		} else {
			b = append(b, int64(i))
		}
	}
	return al.Inputs{"weight_decimal": best.String(), "left": a, "right": b}, nil
}

func spFill(ctx context.Context, in al.Inputs) (any, error) {
	n, edges, e := spParseEdges(in, 64, 256, false)
	if e != nil {
		return nil, e
	}
	adj := make([]uint64, n)
	for _, e := range edges {
		adj[e.a] |= uint64(1) << e.b
		adj[e.b] |= uint64(1) << e.a
	}
	alive := (uint64(1) << n) - 1
	order, fill := []any{}, []any{}
	for alive > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, deg := -1, 65
		for i, a := range adj {
			if alive&(uint64(1)<<i) != 0 {
				d := bits.OnesCount64(a & alive)
				if d < deg {
					v, deg = i, d
				}
			}
		}
		order = append(order, int64(v))
		neighbors := adj[v] & alive
		for a := neighbors; a != 0; a &= a - 1 {
			i := bits.TrailingZeros64(a)
			for b := a & (a - 1); b != 0; b &= b - 1 {
				j := bits.TrailingZeros64(b)
				if adj[i]&(uint64(1)<<j) == 0 {
					adj[i] |= uint64(1) << j
					adj[j] |= uint64(1) << i
					fill = append(fill, al.Inputs{"removed": int64(v), "left": int64(i), "right": int64(j)})
				}
			}
		}
		alive &^= uint64(1) << v
	}
	return al.Inputs{"order": order, "fill_edges": fill}, nil
}

func spGrid(ctx context.Context, in al.Inputs) (any, error) {
	raw := in["grid"].([]any)
	if len(raw) > 16 {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) == 0 {
		return bad()
	}
	grid := [][]bool{}
	width := -1
	for _, a := range raw {
		r, ok := a.([]any)
		if !ok || len(r) == 0 || width >= 0 && len(r) != width {
			return bad()
		}
		if len(r) > 16 {
			return nil, al.Reject(al.Limit)
		}
		width = len(r)
		out := []bool{}
		for _, v := range r {
			b, ok := v.(bool)
			if !ok {
				return bad()
			}
			out = append(out, b)
		}
		grid = append(grid, out)
	}
	coord := func(key string) (int, bool) {
		raw := in[key].([]any)
		if len(raw) != 2 {
			return 0, false
		}
		y, a := raw[0].(int64)
		x, b := raw[1].(int64)
		if !a || !b || y < 0 || y >= int64(len(grid)) || x < 0 || x >= int64(width) || !grid[y][x] {
			return 0, false
		}
		return int(y)*width + int(x), true
	}
	s, a := coord("start")
	t, b := coord("goal")
	if !a || !b {
		return bad()
	}
	moves := [4][2]int{{-1, 0}, {0, -1}, {0, 1}, {1, 0}}
	type state struct {
		found, done  bool
		turns, steps int
		path         string
	}
	less := func(a, b state) bool {
		return a.turns < b.turns || a.turns == b.turns && (a.steps < b.steps || a.steps == b.steps && a.path < b.path)
	}
	first := len(grid) * width * 4
	table := make([]state, first+1)
	table[first] = state{found: true}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := -1
		for i, v := range table {
			if v.found && !v.done && (p < 0 || less(v, table[p])) {
				p = i
			}
		}
		if p < 0 {
			break
		}
		cur := table[p]
		table[p].done = true
		cell, dir := p/4, p%4
		if p == first {
			cell = s
			dir = -1
		}
		y, x := cell/width, cell%width
		if cell == t {
			sy, sx := s/width, s%width
			coords := []any{al.Inputs{"row": int64(sy), "column": int64(sx)}}
			for _, c := range []byte(cur.path) {
				d := moves[c-'0']
				sy += d[0]
				sx += d[1]
				coords = append(coords, al.Inputs{"row": int64(sy), "column": int64(sx)})
			}
			return al.Inputs{"reachable": true, "turns": int64(cur.turns), "steps": int64(cur.steps), "path": coords}, nil
		}
		for i, d := range moves {
			cy, cx := y+d[0], x+d[1]
			if cy < 0 || cy >= len(grid) || cx < 0 || cx >= width || !grid[cy][cx] {
				continue
			}
			j := (cy*width+cx)*4 + i
			q := state{found: true, turns: cur.turns, steps: cur.steps + 1, path: cur.path + string(byte('0'+i))}
			if dir >= 0 && dir != i {
				q.turns++
			}
			if !table[j].found || less(q, table[j]) {
				table[j] = q
			}
		}
	}
	return al.Inputs{"reachable": false, "turns": nil, "steps": nil, "path": nil}, nil
}

func spStab(ctx context.Context, in al.Inputs) (any, error) {
	period := in["period"].(int64)
	raw := in["arcs"].([]any)
	if len(raw) > 96 || period > 4096 {
		return nil, al.Reject(al.Limit)
	}
	if period <= 0 {
		return bad()
	}
	type arc struct{ lo, hi int64 }
	arcs := []arc{}
	for _, v := range raw {
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 2 {
			return bad()
		}
		a, x := row["start"].(int64)
		b, y := row["end"].(int64)
		if !x || !y || a < 0 || a >= period || b < 0 || b >= period {
			return bad()
		}
		arcs = append(arcs, arc{a, b})
	}
	if len(arcs) == 0 {
		return al.Inputs{"count": int64(0), "points": []any{}}, nil
	}
	var best []int64
	for _, anchor := range arcs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := anchor.hi
		left := []arc{}
		for _, a := range arcs {
			l, h := (a.lo-p+period)%period, (a.hi-p+period)%period
			if l > h || l == 0 || h == 0 {
				continue
			}
			left = append(left, arc{l, h})
		}
		slices.SortFunc(left, func(a, b arc) int { return int(a.hi - b.hi) })
		points := []int64{p}
		prev := int64(0)
		for _, a := range left {
			if prev < a.lo {
				prev = a.hi
				points = append(points, (p+prev)%period)
			}
		}
		slices.Sort(points)
		if best == nil || len(points) < len(best) || len(points) == len(best) && slices.Compare(points, best) < 0 {
			best = points
		}
	}
	out := []any{}
	for _, p := range best {
		out = append(out, p)
	}
	return al.Inputs{"count": int64(len(best)), "points": out}, nil
}
