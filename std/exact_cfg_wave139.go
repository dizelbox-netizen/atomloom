package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
)

// Declared finite graph only; nodes are ordinals and no executable IR is run.
type c139Graph struct {
	n, entry   int
	succ, pred [][]int
	reach      uint64
}

func c139Bit(i int) uint64 { return uint64(1) << uint(i) }
func c139All(n int) uint64 { return c139Bit(n) - 1 }
func c139List(s uint64, n int) []any {
	out := []any{}
	for i := 0; i < n; i++ {
		if s&c139Bit(i) != 0 {
			out = append(out, int64(i))
		}
	}
	return out
}
func c139N(v any, lo, hi int64) (int, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return int(x), nil
}
func c139Array(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func c139GraphRead(v any) (c139Graph, error) {
	var g c139Graph
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 3 {
		return g, al.Reject(al.Invalid)
	}
	n, e := c139N(m["nodes"], 1, 32)
	if e != nil {
		return g, e
	}
	entry, e := c139N(m["entry"], 0, int64(n-1))
	if e != nil {
		return g, e
	}
	edges, e := c139Array(m["edges"], 1024)
	if e != nil {
		return g, e
	}
	g = c139Graph{n, entry, make([][]int, n), make([][]int, n), 0}
	seen := map[[2]int]bool{}
	for _, raw := range edges {
		a, e := c139Array(raw, 2)
		if e != nil {
			return g, e
		}
		if len(a) != 2 {
			return g, al.Reject(al.Invalid)
		}
		u, e := c139N(a[0], 0, int64(n-1))
		if e != nil {
			return g, e
		}
		w, e := c139N(a[1], 0, int64(n-1))
		if e != nil {
			return g, e
		}
		k := [2]int{u, w}
		if seen[k] {
			return g, al.Reject(al.Invalid)
		}
		seen[k] = true
		g.succ[u] = append(g.succ[u], w)
		g.pred[w] = append(g.pred[w], u)
	}
	for i := 0; i < n; i++ {
		sort.Ints(g.succ[i])
		sort.Ints(g.pred[i])
	}
	g.reach = c139Reach(g.succ, entry, 0)
	return g, nil
}
func c139Reach(adj [][]int, start int, blocked uint64) uint64 {
	if blocked&c139Bit(start) != 0 {
		return 0
	}
	s := c139Bit(start)
	q := []int{start}
	for len(q) > 0 {
		u := q[0]
		q = q[1:]
		for _, v := range adj[u] {
			b := c139Bit(v)
			if (s|blocked)&b == 0 {
				s |= b
				q = append(q, v)
			}
		}
	}
	return s
}
func c139Dom(pred [][]int, root int, reachable uint64) []uint64 {
	n := len(pred)
	d := make([]uint64, n)
	for i := range d {
		if reachable&c139Bit(i) != 0 {
			d[i] = reachable
		}
	}
	d[root] = c139Bit(root)
	for {
		changed := false
		for i := range d {
			if i == root || reachable&c139Bit(i) == 0 {
				continue
			}
			v := reachable
			for _, p := range pred[i] {
				if reachable&c139Bit(p) != 0 {
					v &= d[p]
				}
			}
			v |= c139Bit(i)
			if v != d[i] {
				d[i] = v
				changed = true
			}
		}
		if !changed {
			return d
		}
	}
}
func c139Check(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func c139Set(v any, n int) (uint64, error) {
	a, e := c139Array(v, n)
	if e != nil {
		return 0, e
	}
	var s uint64
	for _, raw := range a {
		i, e := c139N(raw, 0, int64(n-1))
		if e != nil {
			return 0, e
		}
		b := c139Bit(i)
		if s&b != 0 {
			return 0, al.Reject(al.Invalid)
		}
		s |= b
	}
	return s, nil
}
func c139Frontier(c context.Context, in al.Inputs) (any, error) {
	if e := c139Check(c, in, 2); e != nil {
		return nil, e
	}
	g, e := c139GraphRead(in["graph"])
	if e != nil {
		return nil, e
	}
	defs, e := c139Array(in["definitions"], 32)
	if e != nil {
		return nil, e
	}
	d := c139Dom(g.pred, g.entry, g.reach)
	f := make([]uint64, g.n)
	for x := 0; x < g.n; x++ {
		for y := 0; y < g.n; y++ {
			if d[y] == 0 || (x != y && d[y]&c139Bit(x) != 0) {
				continue
			}
			for _, p := range g.pred[y] {
				if d[p]&c139Bit(x) != 0 {
					f[x] |= c139Bit(y)
					break
				}
			}
		}
	}
	out := []any{}
	for _, raw := range defs {
		s, e := c139Set(raw, g.n)
		if e != nil {
			return nil, e
		}
		if s&^g.reach != 0 {
			return nil, al.Reject(al.Invalid)
		}
		var phi uint64
		for {
			next := phi
			for i := 0; i < g.n; i++ {
				if (s|phi)&c139Bit(i) != 0 {
					next |= f[i]
				}
			}
			if next == phi {
				break
			}
			phi = next
		}
		out = append(out, c139List(phi, g.n))
	}
	fs := []any{}
	for _, s := range f {
		fs = append(fs, c139List(s, g.n))
	}
	return al.Inputs{"frontiers": fs, "phi_sites": out, "reachable": c139List(g.reach, g.n)}, nil
}
func c139Loops(c context.Context, in al.Inputs) (any, error) {
	if e := c139Check(c, in, 1); e != nil {
		return nil, e
	}
	g, e := c139GraphRead(in["graph"])
	if e != nil {
		return nil, e
	}
	d := c139Dom(g.pred, g.entry, g.reach)
	loops := []any{}
	sets := []uint64{}
	for u := 0; u < g.n; u++ {
		for _, h := range g.succ[u] {
			if d[u]&c139Bit(h) == 0 {
				continue
			}
			s := c139Bit(h) | c139Bit(u)
			q := []int{}
			if u != h {
				q = append(q, u)
			}
			for len(q) > 0 {
				x := q[0]
				q = q[1:]
				for _, p := range g.pred[x] {
					b := c139Bit(p)
					if g.reach&b != 0 && s&b == 0 {
						s |= b
						q = append(q, p)
					}
				}
			}
			if len(sets) == 128 {
				return nil, al.Reject(al.Limit)
			}
			sets = append(sets, s)
			loops = append(loops, al.Inputs{"tail": int64(u), "header": int64(h), "members": c139List(s, g.n)})
		}
	}
	relations := []any{}
	for i, a := range sets {
		for j, b := range sets {
			if i >= j || a&b == 0 {
				continue
			}
			kind := "overlap"
			if a == b {
				kind = "equal"
			} else if a&^b == 0 {
				kind = "first_inside"
			} else if b&^a == 0 {
				kind = "second_inside"
			}
			relations = append(relations, al.Inputs{"first": int64(i), "second": int64(j), "relation": kind})
		}
	}
	var done uint64
	multi := []any{}
	for i := 0; i < g.n; i++ {
		b := c139Bit(i)
		if g.reach&b == 0 || done&b != 0 {
			continue
		}
		s := c139Reach(g.succ, i, 0) & c139Reach(g.pred, i, 0) & g.reach
		done |= s
		var entries uint64
		if s&c139Bit(g.entry) != 0 {
			entries |= c139Bit(g.entry)
		}
		for v := 0; v < g.n; v++ {
			if s&c139Bit(v) == 0 {
				continue
			}
			for _, p := range g.pred[v] {
				if (g.reach&^s)&c139Bit(p) != 0 {
					entries |= c139Bit(v)
				}
			}
		}
		if entries&(entries-1) != 0 {
			multi = append(multi, al.Inputs{"members": c139List(s, g.n), "entries": c139List(entries, g.n)})
		}
	}
	return al.Inputs{"loops": loops, "relations": relations, "multi_entry_sccs": multi}, nil
}
func c139Control(c context.Context, in al.Inputs) (any, error) {
	if e := c139Check(c, in, 2); e != nil {
		return nil, e
	}
	g, e := c139GraphRead(in["graph"])
	if e != nil {
		return nil, e
	}
	exit, e := c139N(in["exit"], 0, int64(g.n-1))
	if e != nil {
		return nil, e
	}
	if g.reach&c139Bit(exit) == 0 || len(g.succ[exit]) != 0 || g.reach&^c139Reach(g.pred, exit, 0) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	d := c139Dom(g.succ, exit, g.reach)
	rows := []any{}
	pd := []any{}
	for u := 0; u < g.n; u++ {
		pd = append(pd, c139List(d[u], g.n))
		if d[u] == 0 {
			continue
		}
		for _, v := range g.succ[u] {
			s := d[v] &^ d[u]
			if d[v]&c139Bit(u) != 0 {
				s |= c139Bit(u)
			}
			if s == 0 {
				continue
			}
			rows = append(rows, al.Inputs{"branch": int64(u), "successor": int64(v), "dependent": c139List(s, g.n)})
		}
	}
	return al.Inputs{"postdominators": pd, "edge_dependents": rows}, nil
}

// Must facts: entry includes the empty external predecessor even when backedges exist.
func c139Available(c context.Context, in al.Inputs) (any, error) {
	if e := c139Check(c, in, 4); e != nil {
		return nil, e
	}
	g, e := c139GraphRead(in["graph"])
	if e != nil {
		return nil, e
	}
	n, e := c139N(in["expressions"], 1, 32)
	if e != nil {
		return nil, e
	}
	genRaw, e := c139Array(in["gen"], g.n)
	if e != nil {
		return nil, e
	}
	killRaw, e := c139Array(in["kill"], g.n)
	if e != nil {
		return nil, e
	}
	if len(genRaw) != g.n || len(killRaw) != g.n {
		return nil, al.Reject(al.Invalid)
	}
	gen, kill := make([]uint64, g.n), make([]uint64, g.n)
	for i := range gen {
		gen[i], e = c139Set(genRaw[i], n)
		if e != nil {
			return nil, e
		}
		kill[i], e = c139Set(killRaw[i], n)
		if e != nil {
			return nil, e
		}
	}
	ins, outs := make([]uint64, g.n), make([]uint64, g.n)
	all := c139All(n)
	for i := range ins {
		if g.reach&c139Bit(i) != 0 {
			ins[i] = all
			outs[i] = all
		}
	}
	for {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		for i := range ins {
			if g.reach&c139Bit(i) == 0 {
				continue
			}
			v := all
			if i == g.entry {
				v = 0
			} else {
				for _, p := range g.pred[i] {
					if g.reach&c139Bit(p) != 0 {
						v &= outs[p]
					}
				}
			}
			w := gen[i] | (v &^ kill[i])
			if v != ins[i] || w != outs[i] {
				ins[i], outs[i] = v, w
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	a, b := []any{}, []any{}
	for i := range ins {
		if g.reach&c139Bit(i) == 0 {
			a = append(a, nil)
			b = append(b, nil)
		} else {
			a = append(a, c139List(ins[i], n))
			b = append(b, c139List(outs[i], n))
		}
	}
	return al.Inputs{"in": a, "out": b}, nil
}

type c139Copy struct{ dst, src int }

func c139Transfer(r []uint64, ops []c139Copy) []uint64 {
	out := append([]uint64(nil), r...)
	for _, op := range ops {
		if op.dst == op.src {
			continue
		}
		b := c139Bit(op.dst)
		for i := range out {
			out[i] &^= b
		}
		out[op.dst] = b
		if op.src >= 0 {
			s := out[op.src]
			out[op.dst] |= s
			for i := range out {
				if s&c139Bit(i) != 0 {
					out[i] |= b
				}
			}
		}
	}
	return out
}
func c139CopyMust(c context.Context, in al.Inputs) (any, error) {
	if e := c139Check(c, in, 3); e != nil {
		return nil, e
	}
	g, e := c139GraphRead(in["graph"])
	if e != nil {
		return nil, e
	}
	n, e := c139N(in["variables"], 1, 32)
	if e != nil {
		return nil, e
	}
	blocks, e := c139Array(in["assignments"], g.n)
	if e != nil {
		return nil, e
	}
	if len(blocks) != g.n {
		return nil, al.Reject(al.Invalid)
	}
	ops := make([][]c139Copy, g.n)
	for i, raw := range blocks {
		a, e := c139Array(raw, 128)
		if e != nil {
			return nil, e
		}
		for _, rr := range a {
			p, e := c139Array(rr, 2)
			if e != nil {
				return nil, e
			}
			if len(p) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			dst, e := c139N(p[0], 0, int64(n-1))
			if e != nil {
				return nil, e
			}
			src := -1
			if p[1] != nil {
				src, e = c139N(p[1], 0, int64(n-1))
				if e != nil {
					return nil, e
				}
			}
			ops[i] = append(ops[i], c139Copy{dst, src})
		}
	}
	ins, outs := make([][]uint64, g.n), make([][]uint64, g.n)
	all := c139All(n)
	for i := range ins {
		if g.reach&c139Bit(i) == 0 {
			continue
		}
		ins[i] = make([]uint64, n)
		outs[i] = make([]uint64, n)
		for j := range ins[i] {
			ins[i][j], outs[i][j] = all, all
		}
	}
	for {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		for i := range ins {
			if ins[i] == nil {
				continue
			}
			v := make([]uint64, n)
			for j := range v {
				if i == g.entry {
					v[j] = c139Bit(j)
				} else {
					v[j] = all
					for _, p := range g.pred[i] {
						if outs[p] != nil {
							v[j] &= outs[p][j]
						}
					}
				}
			}
			w := c139Transfer(v, ops[i])
			for j := range v {
				if ins[i][j] != v[j] || outs[i][j] != w[j] {
					changed = true
				}
			}
			ins[i], outs[i] = v, w
		}
		if !changed {
			break
		}
	}
	wire := func(rows [][]uint64) []any {
		out := []any{}
		for _, r := range rows {
			if r == nil {
				out = append(out, nil)
				continue
			}
			classes := []any{}
			var seen uint64
			for j, s := range r {
				if seen&c139Bit(j) == 0 {
					classes = append(classes, c139List(s, n))
					seen |= s
				}
			}
			out = append(out, classes)
		}
		return out
	}
	return al.Inputs{"in": wire(ins), "out": wire(outs)}, nil
}

type c139Constraint struct {
	kind string
	a, b int
}

func c139Andersen(c context.Context, in al.Inputs) (any, error) {
	if e := c139Check(c, in, 3); e != nil {
		return nil, e
	}
	nv, e := c139N(in["variables"], 1, 32)
	if e != nil {
		return nil, e
	}
	no, e := c139N(in["objects"], 1, 32)
	if e != nil {
		return nil, e
	}
	rows, e := c139Array(in["constraints"], 256)
	if e != nil {
		return nil, e
	}
	cs := []c139Constraint{}
	for _, raw := range rows {
		a, e := c139Array(raw, 3)
		if e != nil {
			return nil, e
		}
		if len(a) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		kind, ok := a[0].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		x, e := c139N(a[1], 0, int64(nv-1))
		if e != nil {
			return nil, e
		}
		hi := nv - 1
		switch kind {
		case "address":
			hi = no - 1
		case "copy", "load", "store":
		default:
			return nil, al.Reject(al.Invalid)
		}
		y, e := c139N(a[2], 0, int64(hi))
		if e != nil {
			return nil, e
		}
		cs = append(cs, c139Constraint{kind, x, y})
	}
	pt, mem := make([]uint64, nv), make([]uint64, no)
	for {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		add := func(target *uint64, s uint64) {
			v := *target | s
			if v != *target {
				*target = v
				changed = true
			}
		}
		for _, q := range cs {
			switch q.kind {
			case "address":
				add(&pt[q.a], c139Bit(q.b))
			case "copy":
				add(&pt[q.a], pt[q.b])
			case "load":
				for k := range mem {
					if pt[q.b]&c139Bit(k) != 0 {
						add(&pt[q.a], mem[k])
					}
				}
			case "store":
				for k := range mem {
					if pt[q.a]&c139Bit(k) != 0 {
						add(&mem[k], pt[q.b])
					}
				}
			}
		}
		if !changed {
			break
		}
	}
	a, b := []any{}, []any{}
	for _, s := range pt {
		a = append(a, c139List(s, no))
	}
	for _, s := range mem {
		b = append(b, c139List(s, no))
	}
	return al.Inputs{"points_to": a, "memory": b}, nil
}

// Definition/use records share one declared variable ordinal space; phi edge uses
// occur after all operations at the end of the declared predecessor.
func c139SSA(c context.Context, in al.Inputs) (any, error) {
	if e := c139Check(c, in, 4); e != nil {
		return nil, e
	}
	g, e := c139GraphRead(in["graph"])
	if e != nil {
		return nil, e
	}
	n, e := c139N(in["variables"], 1, 32)
	if e != nil {
		return nil, e
	}
	defs, e := c139Array(in["definitions"], n)
	if e != nil {
		return nil, e
	}
	uses, e := c139Array(in["uses"], 512)
	if e != nil {
		return nil, e
	}
	type pos struct{ block, order int }
	ds := make([]pos, n)
	for i := range ds {
		ds[i] = pos{-1, -1}
	}
	for _, raw := range defs {
		a, e := c139Array(raw, 3)
		if e != nil {
			return nil, e
		}
		if len(a) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		v, e := c139N(a[0], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		b, e := c139N(a[1], 0, int64(g.n-1))
		if e != nil {
			return nil, e
		}
		o, e := c139N(a[2], 0, 1024)
		if e != nil {
			return nil, e
		}
		if ds[v].block >= 0 || g.reach&c139Bit(b) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		ds[v] = pos{b, o}
	}
	d := c139Dom(g.pred, g.entry, g.reach)
	bad := []any{}
	for i, raw := range uses {
		a, e := c139Array(raw, 4)
		if e != nil {
			return nil, e
		}
		if len(a) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		v, e := c139N(a[0], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		b, e := c139N(a[1], 0, int64(g.n-1))
		if e != nil {
			return nil, e
		}
		o, e := c139N(a[2], 0, 1024)
		if e != nil {
			return nil, e
		}
		if d[b] == 0 {
			return nil, al.Reject(al.Invalid)
		}
		at := b
		if a[3] != nil {
			at, e = c139N(a[3], 0, int64(g.n-1))
			if e != nil {
				return nil, e
			}
			ok := false
			for _, p := range g.pred[b] {
				if p == at {
					ok = true
				}
			}
			if !ok || d[at] == 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
		q := ds[v]
		reason := ""
		if q.block < 0 {
			reason = "undefined"
		} else if d[at]&c139Bit(q.block) == 0 {
			reason = "not_dominating"
		} else if a[3] == nil && q.block == at && q.order >= o {
			reason = "not_before_use"
		}
		if reason != "" {
			bad = append(bad, al.Inputs{"use": int64(i), "reason": reason})
		}
	}
	return al.Inputs{"valid": len(bad) == 0, "violations": bad}, nil
}

type c139Edge struct{ to, kind, tag, id int }

func c139Matched(c context.Context, in al.Inputs) (any, error) {
	if e := c139Check(c, in, 5); e != nil {
		return nil, e
	}
	n, e := c139N(in["nodes"], 1, 32)
	if e != nil {
		return nil, e
	}
	start, e := c139N(in["start"], 0, int64(n-1))
	if e != nil {
		return nil, e
	}
	goal, e := c139N(in["goal"], 0, int64(n-1))
	if e != nil {
		return nil, e
	}
	depth, e := c139N(in["max_stack"], 0, 8)
	if e != nil {
		return nil, e
	}
	raws, e := c139Array(in["edges"], 256)
	if e != nil {
		return nil, e
	}
	adj := make([][]c139Edge, n)
	for id, raw := range raws {
		a, e := c139Array(raw, 4)
		if e != nil {
			return nil, e
		}
		if len(a) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		u, e := c139N(a[0], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		v, e := c139N(a[1], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		kind, e := c139N(a[2], 0, 2)
		if e != nil {
			return nil, e
		}
		tag, e := c139N(a[3], 0, 15)
		if e != nil {
			return nil, e
		}
		if kind == 0 && tag != 0 {
			return nil, al.Reject(al.Invalid)
		}
		adj[u] = append(adj[u], c139Edge{v, kind, tag, id})
	}
	type state struct {
		node  int
		stack string
	}
	type item struct {
		s            state
		parent, edge int
	}
	q := []item{{state{start, ""}, -1, -1}}
	seen := map[state]bool{q[0].s: true}
	escape := false
	for i := 0; i < len(q); i++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := q[i].s
		if s.node == goal && s.stack == "" {
			path := []any{}
			for j := i; q[j].parent >= 0; j = q[j].parent {
				path = append(path, int64(q[j].edge))
			}
			for a, b := 0, len(path)-1; a < b; a, b = a+1, b-1 {
				path[a], path[b] = path[b], path[a]
			}
			return al.Inputs{"status": "bounded_witness", "edges": path}, nil
		}
		for _, x := range adj[s.node] {
			t := state{x.to, s.stack}
			switch x.kind {
			case 1:
				if len(t.stack) == depth {
					escape = true
					continue
				}
				t.stack += string(byte(x.tag))
			case 2:
				if len(t.stack) == 0 || t.stack[len(t.stack)-1] != byte(x.tag) {
					continue
				}
				t.stack = t.stack[:len(t.stack)-1]
			}
			if seen[t] {
				continue
			}
			if len(q) == 20000 {
				return nil, al.Reject(al.Limit)
			}
			seen[t] = true
			q = append(q, item{t, i, x.id})
		}
	}
	status := "no_balanced_path"
	if escape {
		status = "unknown_stack_escape"
	}
	return al.Inputs{"status": status, "edges": nil}, nil
}

// Finite bounded optimum, spill is -1, permitted registers are explicit.
func c139RegisterCost(c context.Context, in al.Inputs) (any, error) {
	if e := c139Check(c, in, 4); e != nil {
		return nil, e
	}
	regs, e := c139N(in["registers"], 1, 8)
	if e != nil {
		return nil, e
	}
	vars, e := c139Array(in["variables"], 12)
	if e != nil {
		return nil, e
	}
	n := len(vars)
	if n == 0 {
		return nil, al.Reject(al.Invalid)
	}
	allowed := make([]uint64, n)
	spill := make([]int, n)
	product := 1
	for i, raw := range vars {
		a, e := c139Array(raw, 2)
		if e != nil {
			return nil, e
		}
		if len(a) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		allowed[i], e = c139Set(a[0], regs)
		if e != nil {
			return nil, e
		}
		spill[i], e = c139N(a[1], 0, 1000000)
		if e != nil {
			return nil, e
		}
		k := 1
		for r := 0; r < regs; r++ {
			if allowed[i]&c139Bit(r) != 0 {
				k++
			}
		}
		if product > 200000/k {
			return nil, al.Reject(al.Limit)
		}
		product *= k
	}
	inter, e := c139Array(in["interference"], 66)
	if e != nil {
		return nil, e
	}
	copies, e := c139Array(in["copies"], 66)
	if e != nil {
		return nil, e
	}
	adj := make([]uint64, n)
	type pair struct{ a, b, cost int }
	cp := []pair{}
	for _, raw := range inter {
		a, e := c139Array(raw, 2)
		if e != nil {
			return nil, e
		}
		if len(a) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		u, e := c139N(a[0], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		v, e := c139N(a[1], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		if u == v || adj[u]&c139Bit(v) != 0 {
			return nil, al.Reject(al.Invalid)
		}
		adj[u] |= c139Bit(v)
		adj[v] |= c139Bit(u)
	}
	for _, raw := range copies {
		a, e := c139Array(raw, 3)
		if e != nil {
			return nil, e
		}
		if len(a) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		u, e := c139N(a[0], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		v, e := c139N(a[1], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		w, e := c139N(a[2], 0, 1000000)
		if e != nil {
			return nil, e
		}
		if u == v {
			return nil, al.Reject(al.Invalid)
		}
		cp = append(cp, pair{u, v, w})
	}
	x := make([]int, n)
	var best []int
	bestCost := int64(1 << 62)
	var visit func(int, int64) error
	visit = func(i int, cost int64) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if cost > bestCost {
			return nil
		}
		if i == n {
			for _, q := range cp {
				if x[q.a] < 0 || x[q.a] != x[q.b] {
					cost += int64(q.cost)
				}
			}
			if cost < bestCost {
				bestCost = cost
				best = append([]int(nil), x...)
			}
			return nil
		}
		for r := -1; r < regs; r++ {
			if r >= 0 && allowed[i]&c139Bit(r) == 0 {
				continue
			}
			ok := true
			if r >= 0 {
				for j := 0; j < i; j++ {
					if adj[i]&c139Bit(j) != 0 && x[j] == r {
						ok = false
						break
					}
				}
			}
			if !ok {
				continue
			}
			x[i] = r
			w := cost
			if r < 0 {
				w += int64(spill[i])
			}
			if e := visit(i+1, w); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(0, 0); e != nil {
		return nil, e
	}
	res := []any{}
	for _, v := range best {
		res = append(res, int64(v))
	}
	return al.Inputs{"cost": bestCost, "assignment": res}, nil
}

// Finite table language: each definition has an owner block; values −1 bottom,
// −2 top, otherwise domain ordinal. A branch selects a declared successor by
// table of targets; top activates all targets. Phi inputs are edge-specific.
func c139SCCP(c context.Context, in al.Inputs) (any, error) {
	if e := c139Check(c, in, 4); e != nil {
		return nil, e
	}
	g, e := c139GraphRead(in["graph"])
	if e != nil {
		return nil, e
	}
	domain, e := c139N(in["domain"], 1, 8)
	if e != nil {
		return nil, e
	}
	raws, e := c139Array(in["definitions"], 32)
	if e != nil {
		return nil, e
	}
	n := len(raws)
	if n == 0 {
		return nil, al.Reject(al.Invalid)
	}
	type def struct {
		block              int
		kind               string
		args, table, preds []int
	}
	ds := make([]def, n)
	for i, raw := range raws {
		m, ok := raw.(al.Inputs)
		if !ok || len(m) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		b, e := c139N(m["block"], 0, int64(g.n-1))
		if e != nil {
			return nil, e
		}
		kind, ok := m["kind"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		parse := func(v any, cap, upper int) ([]int, error) {
			a, e := c139Array(v, cap)
			if e != nil {
				return nil, e
			}
			r := make([]int, len(a))
			for i, x := range a {
				r[i], e = c139N(x, 0, int64(upper))
				if e != nil {
					return nil, e
				}
			}
			return r, nil
		}
		args, e := parse(m["args"], 32, n-1)
		if e != nil {
			return nil, e
		}
		tab, e := parse(m["table"], 64, domain-1)
		if e != nil {
			return nil, e
		}
		pred, e := parse(m["preds"], 32, g.n-1)
		if e != nil {
			return nil, e
		}
		switch kind {
		case "unknown":
			if len(args)+len(tab)+len(pred) != 0 {
				return nil, al.Reject(al.Invalid)
			}
		case "table":
			if len(args) > 2 || len(pred) > 0 {
				return nil, al.Reject(al.Invalid)
			}
			want := 1
			for range args {
				want *= domain
			}
			if len(tab) != want {
				return nil, al.Reject(al.Invalid)
			}
		case "phi":
			if len(tab) > 0 || len(args) != len(pred) || len(pred) != len(g.pred[b]) || b == g.entry {
				return nil, al.Reject(al.Invalid)
			}
			for j, p := range pred {
				if p != g.pred[b][j] {
					return nil, al.Reject(al.Invalid)
				}
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		ds[i] = def{b, kind, args, tab, pred}
	}
	branches, e := c139Array(in["branches"], g.n)
	if e != nil {
		return nil, e
	}
	if len(branches) != g.n {
		return nil, al.Reject(al.Invalid)
	}
	type branch struct {
		v       int
		targets []int
	}
	bs := make([]branch, g.n)
	for b, raw := range branches {
		bs[b].v = -1
		if raw == nil {
			continue
		}
		a, e := c139Array(raw, 2)
		if e != nil {
			return nil, e
		}
		if len(a) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		v, e := c139N(a[0], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		ts, e := c139Array(a[1], domain)
		if e != nil {
			return nil, e
		}
		if len(ts) != domain {
			return nil, al.Reject(al.Invalid)
		}
		var s uint64
		for _, raw := range ts {
			t, e := c139N(raw, 0, int64(g.n-1))
			if e != nil {
				return nil, e
			}
			bs[b].targets = append(bs[b].targets, t)
			s |= c139Bit(t)
		}
		var expected uint64
		for _, t := range g.succ[b] {
			expected |= c139Bit(t)
		}
		if s != expected {
			return nil, al.Reject(al.Invalid)
		}
		bs[b].v = v
	}
	dom := c139Dom(g.pred, g.entry, g.reach)
	for _, q := range ds {
		if dom[q.block] == 0 {
			return nil, al.Reject(al.Invalid)
		}
		for j, a := range q.args {
			b := q.block
			if q.kind == "phi" {
				b = q.preds[j]
			}
			if dom[b]&c139Bit(ds[a].block) == 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	for b, q := range bs {
		if q.v >= 0 && dom[b]&c139Bit(ds[q.v].block) == 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	values := make([]int, n)
	for i := range values {
		values[i] = -1
	}
	reach := c139Bit(g.entry)
	edges := make([]uint64, g.n)
	join := func(a, b int) int {
		if a == -1 {
			return b
		}
		if b == -1 || a == b {
			return a
		}
		return -2
	}
	for {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		for i, q := range ds {
			if reach&c139Bit(q.block) == 0 {
				continue
			}
			v := -1
			switch q.kind {
			case "unknown":
				v = -2
			case "phi":
				for j, p := range q.preds {
					if edges[p]&c139Bit(q.block) != 0 {
						v = join(v, values[q.args[j]])
					}
				}
			case "table":
				index := 0
				top, bottom := false, false
				for _, a := range q.args {
					w := values[a]
					if w == -1 {
						bottom = true
					} else if w == -2 {
						top = true
					} else {
						index = index*domain + w
					}
				}
				if !bottom {
					if top {
						v = -2
					} else {
						v = q.table[index]
					}
				}
			}
			v = join(v, values[i])
			if v != values[i] {
				values[i] = v
				changed = true
			}
		}
		for b, q := range bs {
			if reach&c139Bit(b) == 0 {
				continue
			}
			targets := g.succ[b]
			if q.v >= 0 {
				v := values[q.v]
				if v == -1 {
					continue
				}
				if v >= 0 {
					targets = []int{q.targets[v]}
				}
			}
			for _, t := range targets {
				if edges[b]&c139Bit(t) == 0 {
					edges[b] |= c139Bit(t)
					reach |= c139Bit(t)
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	vs, es := []any{}, []any{}
	for _, v := range values {
		switch v {
		case -1:
			vs = append(vs, "bottom")
		case -2:
			vs = append(vs, "top")
		default:
			vs = append(vs, int64(v))
		}
	}
	for _, s := range edges {
		es = append(es, c139List(s, g.n))
	}
	return al.Inputs{"values": vs, "reachable": c139List(reach, g.n), "executable_successors": es}, nil
}

type c139Interval struct {
	lo, hi int64
	set    bool
}

func c139Hull(a, b c139Interval) c139Interval {
	if !a.set {
		return b
	}
	if !b.set {
		return a
	}
	if b.lo < a.lo {
		a.lo = b.lo
	}
	if b.hi > a.hi {
		a.hi = b.hi
	}
	return a
}

// Single integer variable abstract interpretation with affine per-node transfer
// and edge interval guards. Explicit finite saturation; checked mode declines if
// an abstract endpoint falls outside the declared domain.
func c139IntervalFlow(c context.Context, in al.Inputs) (any, error) {
	if e := c139Check(c, in, 6); e != nil {
		return nil, e
	}
	g, e := c139GraphRead(in["graph"])
	if e != nil {
		return nil, e
	}
	parse := func(v any) ([2]int64, error) {
		var z [2]int64
		a, e := c139Array(v, 2)
		if e != nil {
			return z, e
		}
		if len(a) != 2 {
			return z, al.Reject(al.Invalid)
		}
		for i, x := range a {
			n, ok := x.(int64)
			if !ok || n < -1000000 || n > 1000000 {
				return z, al.Reject(al.Invalid)
			}
			z[i] = n
		}
		return z, nil
	}
	domain, e := parse(in["domain"])
	if e != nil {
		return nil, e
	}
	initial, e := parse(in["initial"])
	if e != nil {
		return nil, e
	}
	if domain[0] > domain[1] || domain[1]-domain[0] > 2048 || initial[0] > initial[1] || initial[0] < domain[0] || initial[1] > domain[1] {
		return nil, al.Reject(al.Invalid)
	}
	sat, ok := in["saturate"].(bool)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	raws, e := c139Array(in["transfers"], g.n)
	if e != nil {
		return nil, e
	}
	if len(raws) != g.n {
		return nil, al.Reject(al.Invalid)
	}
	tr := make([][2]int64, g.n)
	for i, raw := range raws {
		tr[i], e = parse(raw)
		if e != nil {
			return nil, e
		}
	}
	guards, e := c139Array(in["guards"], 1024)
	if e != nil {
		return nil, e
	}
	gs := map[[2]int][2]int64{}
	for _, raw := range guards {
		a, e := c139Array(raw, 3)
		if e != nil {
			return nil, e
		}
		if len(a) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		u, e := c139N(a[0], 0, int64(g.n-1))
		if e != nil {
			return nil, e
		}
		v, e := c139N(a[1], 0, int64(g.n-1))
		if e != nil {
			return nil, e
		}
		p, e := parse(a[2])
		if e != nil {
			return nil, e
		}
		key := [2]int{u, v}
		if _, ok := gs[key]; ok || p[0] > p[1] {
			return nil, al.Reject(al.Invalid)
		}
		edge := false
		for _, w := range g.succ[u] {
			if w == v {
				edge = true
			}
		}
		if !edge {
			return nil, al.Reject(al.Invalid)
		}
		gs[key] = p
	}
	ins, outs := make([]c139Interval, g.n), make([]c139Interval, g.n)
	ins[g.entry] = c139Interval{initial[0], initial[1], true}
	clip := func(x int64) int64 {
		if x < domain[0] {
			return domain[0]
		}
		if x > domain[1] {
			return domain[1]
		}
		return x
	}
	for {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		for i, s := range ins {
			if !s.set {
				continue
			}
			a, b := tr[i][0]*s.lo+tr[i][1], tr[i][0]*s.hi+tr[i][1]
			if a > b {
				a, b = b, a
			}
			if !sat && (a < domain[0] || b > domain[1]) {
				return al.Inputs{"status": "unknown_domain_escape", "escape_block": int64(i), "in": nil, "out": nil}, nil
			}
			q := c139Interval{clip(a), clip(b), true}
			if q != outs[i] {
				outs[i] = q
				changed = true
			}
			for _, j := range g.succ[i] {
				v := q
				if p, ok := gs[[2]int{i, j}]; ok {
					if p[0] > v.lo {
						v.lo = p[0]
					}
					if p[1] < v.hi {
						v.hi = p[1]
					}
					if v.lo > v.hi {
						continue
					}
				}
				w := c139Hull(ins[j], v)
				if w != ins[j] {
					ins[j] = w
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	wire := func(xs []c139Interval) []any {
		a := []any{}
		for _, v := range xs {
			if v.set {
				a = append(a, []any{v.lo, v.hi})
			} else {
				a = append(a, nil)
			}
		}
		return a
	}
	return al.Inputs{"status": "fixed_point", "escape_block": nil, "in": wire(ins), "out": wire(outs)}, nil
}

func registerCFGWave139(r *al.Registry) error {
	for _, v := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"logic.compute_cfg_iterated_dominance_frontier_phi_sites_int", al.Ports{"graph": al.Object, "definitions": al.Array}, c139Frontier},
		{"logic.audit_cfg_natural_loop_backedge_regions_int", al.Ports{"graph": al.Object}, c139Loops},
		{"logic.compute_cfg_exit_control_dependence_int", al.Ports{"graph": al.Object, "exit": al.Int}, c139Control},
		{"logic.audit_declared_ssa_definition_use_dominance_int", al.Ports{"graph": al.Object, "variables": al.Int, "definitions": al.Array, "uses": al.Array}, c139SSA},
		{"logic.finite_ssa_sparse_conditional_constant_propagation_int", al.Ports{"graph": al.Object, "domain": al.Int, "definitions": al.Array, "branches": al.Array}, c139SCCP},
		{"logic.analyze_cfg_available_expression_must_int", al.Ports{"graph": al.Object, "expressions": al.Int, "gen": al.Array, "kill": al.Array}, c139Available},
		{"logic.analyze_cfg_copy_equivalence_must_int", al.Ports{"graph": al.Object, "variables": al.Int, "assignments": al.Array}, c139CopyMust},
		{"logic.shortest_bounded_matched_call_return_path_int", al.Ports{"nodes": al.Int, "start": al.Int, "goal": al.Int, "max_stack": al.Int, "edges": al.Array}, c139Matched},
		{"logic.solve_declared_andersen_points_to_fixedpoint_int", al.Ports{"variables": al.Int, "objects": al.Int, "constraints": al.Array}, c139Andersen},
		{"optimization.minimum_cost_register_assignment_copy_coalescing_int", al.Ports{"registers": al.Int, "variables": al.Array, "interference": al.Array, "copies": al.Array}, c139RegisterCost},
		{"logic.finite_bounded_cfg_interval_fixpoint_int", al.Ports{"graph": al.Object, "domain": al.Array, "initial": al.Array, "saturate": al.Bool, "transfers": al.Array, "guards": al.Array}, c139IntervalFlow},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: v.name, Version: "1.0.0", Inputs: v.ports, Output: al.Object, Effect: al.Pure}, Apply: v.fn}); e != nil {
			return e
		}
	}
	return nil
}
