package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"
)

func registerTextWave71(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"text.build_unicode_suffix_array", al.Ports{"text": al.String}, w71Suffix},
		{"text.find_overlapping_multi_literal_spans", al.Ports{"text": al.String, "patterns": al.Array}, w71Multi},
		{"text.shortest_unique_starting_spans", al.Ports{"text": al.String}, w71Unique},
		{"text.minimum_palindromic_partition", al.Ports{"text": al.String}, w71Palindrome},
		{"text.find_bounded_levenshtein_spans", al.Ports{"text": al.String, "pattern": al.String, "max_distance": al.Int}, w71Approx},
		{"text.cyclic_burrows_wheeler_transform", al.Ports{"text": al.String}, w71BWT},
		{"text.inverse_cyclic_burrows_wheeler_transform", al.Ports{"last": al.String, "primary": al.Int}, w71Inverse},
		{"text.analyze_ll1_grammar", al.Ports{"terminals": al.Array, "nonterminals": al.Array, "start": al.String, "productions": al.Records}, w71LL},
		{"text.count_cnf_grammar_parses", al.Ports{"terminals": al.Array, "nonterminals": al.Array, "start": al.String, "productions": al.Records, "tokens": al.Array}, w71CYK},
		{"text.merge_base_relative_rune_edits", al.Ports{"base": al.String, "left": al.Records, "right": al.Records}, w71Merge},
		{"text.find_pairwise_maximal_exact_spans", al.Ports{"left": al.String, "right": al.String, "minimum_length": al.Int}, w71MEM},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.fn(ctx, in)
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
func w71Runes(v any, cap int) ([]rune, error) {
	s, ok := v.(string)
	if !ok || !utf8.ValidString(s) {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > 4*cap {
		return nil, al.Reject(al.Limit)
	}
	a := []rune(s)
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w71Array(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w71Ints(a []int) []any {
	o := make([]any, len(a))
	for i, v := range a {
		o[i] = int64(v)
	}
	return o
}
func w71SuffixOrder(ctx context.Context, p []rune, cyclic bool) ([]int, error) {
	n := len(p)
	ids := make([]int, n)
	rank := make([]int, n)
	for i, v := range p {
		ids[i] = i
		rank[i] = int(v) + 1
	}
	for k := 1; k < n; k *= 2 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		second := func(i int) int {
			if cyclic {
				return rank[(i+k)%n]
			}
			if i+k >= n {
				return 0
			}
			return rank[i+k]
		}
		less := func(i, j int) bool {
			if rank[i] != rank[j] {
				return rank[i] < rank[j]
			}
			if second(i) != second(j) {
				return second(i) < second(j)
			}
			return i < j
		}
		sort.Slice(ids, func(i, j int) bool { return less(ids[i], ids[j]) })
		next := make([]int, n)
		classes := 1
		for j, i := range ids {
			if j > 0 {
				a := ids[j-1]
				if rank[a] != rank[i] || second(a) != second(i) {
					classes++
				}
			}
			next[i] = classes
		}
		rank = next
		if classes == n {
			break
		}
	}
	if n == 1 {
		ids[0] = 0
	}
	return ids, nil
}
func w71LCP(p []rune, ids []int) []int {
	n := len(p)
	lcp := make([]int, n)
	rank := make([]int, n)
	for j, i := range ids {
		rank[i] = j
	}
	h := 0
	for i := 0; i < n; i++ {
		j := rank[i]
		if j == 0 {
			h = 0
			continue
		}
		k := ids[j-1]
		for i+h < n && k+h < n && p[i+h] == p[k+h] {
			h++
		}
		lcp[j] = h
		if h > 0 {
			h--
		}
	}
	return lcp
}
func w71Suffix(ctx context.Context, in al.Inputs) (any, error) {
	p, e := w71Runes(in["text"], 4096)
	if e != nil {
		return nil, e
	}
	ids, e := w71SuffixOrder(ctx, p, false)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"suffix_array": w71Ints(ids), "lcp": w71Ints(w71LCP(p, ids))}, nil
}
func w71Unique(ctx context.Context, in al.Inputs) (any, error) {
	p, e := w71Runes(in["text"], 4096)
	if e != nil {
		return nil, e
	}
	ids, e := w71SuffixOrder(ctx, p, false)
	if e != nil {
		return nil, e
	}
	lcp := w71LCP(p, ids)
	out := make([]any, len(p))
	for j, i := range ids {
		k := lcp[j]
		if j+1 < len(ids) {
			k = max(k, lcp[j+1])
		}
		if k < len(p)-i {
			out[i] = int64(k + 1)
		}
	}
	return al.Inputs{"lengths": out}, nil
}

type w71ACNode struct {
	next map[rune]int
	fail int
	out  []int
}

func w71Multi(ctx context.Context, in al.Inputs) (any, error) {
	p, e := w71Runes(in["text"], 32768)
	if e != nil {
		return nil, e
	}
	a, e := w71Array(in["patterns"], 128)
	if e != nil {
		return nil, e
	}
	nodes := []w71ACNode{{next: map[rune]int{}}}
	lens := make([]int, len(a))
	sum := 0
	for i, v := range a {
		q, e := w71Runes(v, 256)
		if e != nil {
			return nil, e
		}
		if len(q) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		sum += len(q)
		if sum > 4096 {
			return nil, al.Reject(al.Limit)
		}
		lens[i] = len(q)
		s := 0
		for _, c := range q {
			j, ok := nodes[s].next[c]
			if !ok {
				j = len(nodes)
				nodes[s].next[c] = j
				nodes = append(nodes, w71ACNode{next: map[rune]int{}})
			}
			s = j
		}
		nodes[s].out = append(nodes[s].out, i)
	}
	q := []int{}
	for _, j := range nodes[0].next {
		q = append(q, j)
	}
	for h := 0; h < len(q); h++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := q[h]
		for c, j := range nodes[s].next {
			f := nodes[s].fail
			for f != 0 {
				if _, ok := nodes[f].next[c]; ok {
					break
				}
				f = nodes[f].fail
			}
			if x, ok := nodes[f].next[c]; ok {
				nodes[j].fail = x
			}
			nodes[j].out = append(nodes[j].out, nodes[nodes[j].fail].out...)
			q = append(q, j)
		}
	}
	type hit struct{ start, end, id int }
	hits := []hit{}
	s := 0
	for i, c := range p {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for s != 0 {
			if _, ok := nodes[s].next[c]; ok {
				break
			}
			s = nodes[s].fail
		}
		if j, ok := nodes[s].next[c]; ok {
			s = j
		}
		for _, id := range nodes[s].out {
			if len(hits) >= 8192 {
				return nil, al.Reject(al.Limit)
			}
			hits = append(hits, hit{i + 1 - lens[id], i + 1, id})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.start != b.start {
			return a.start < b.start
		}
		if a.end != b.end {
			return a.end < b.end
		}
		return a.id < b.id
	})
	out := []any{}
	for _, h := range hits {
		out = append(out, al.Inputs{"start": int64(h.start), "end": int64(h.end), "pattern": int64(h.id)})
	}
	return al.Inputs{"matches": out}, nil
}
func w71Palindrome(ctx context.Context, in al.Inputs) (any, error) {
	p, e := w71Runes(in["text"], 1024)
	if e != nil {
		return nil, e
	}
	n := len(p)
	pal := make([][]bool, n)
	dp := make([]int, n+1)
	next := make([]int, n)
	for i := n - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		pal[i] = make([]bool, n)
		dp[i] = n + 1
		for j := i; j < n; j++ {
			if p[i] == p[j] && (j-i < 2 || pal[i+1][j-1]) {
				pal[i][j] = true
				if 1+dp[j+1] < dp[i] {
					dp[i] = 1 + dp[j+1]
					next[i] = j + 1
				}
			}
		}
	}
	ends := []int{}
	for i := 0; i < n; {
		i = next[i]
		ends = append(ends, i)
	}
	return al.Inputs{"part_count": int64(dp[0]), "end_offsets": w71Ints(ends)}, nil
}
func w71Approx(ctx context.Context, in al.Inputs) (any, error) {
	p, e := w71Runes(in["text"], 512)
	if e != nil {
		return nil, e
	}
	q, e := w71Runes(in["pattern"], 64)
	if e != nil {
		return nil, e
	}
	k, ok := in["max_distance"].(int64)
	if !ok || k < 0 || k > 8 || k >= int64(len(q)) {
		return nil, al.Reject(al.Invalid)
	}
	K := int(k)
	out := []any{}
	for i := range p {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		prev := make([]int, len(q)+1)
		cur := make([]int, len(q)+1)
		for j := range prev {
			prev[j] = j
		}
		for l := 1; l <= len(q)+K && i+l <= len(p); l++ {
			cur[0] = l
			for j := 1; j <= len(q); j++ {
				cost := 1
				if p[i+l-1] == q[j-1] {
					cost = 0
				}
				cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			}
			if l >= len(q)-K && cur[len(q)] <= K {
				if len(out) >= 8192 {
					return nil, al.Reject(al.Limit)
				}
				out = append(out, al.Inputs{"start": int64(i), "end": int64(i + l), "distance": int64(cur[len(q)])})
			}
			prev, cur = cur, prev
		}
	}
	return al.Inputs{"matches": out}, nil
}
func w71Transform(ctx context.Context, p []rune) (string, int, error) {
	ids, e := w71SuffixOrder(ctx, p, true)
	if e != nil {
		return "", 0, e
	}
	if len(p) == 0 {
		return "", 0, nil
	}
	last := make([]rune, len(p))
	primary := 0
	for j, i := range ids {
		last[j] = p[(i+len(p)-1)%len(p)]
		if i == 0 {
			primary = j
		}
	}
	return string(last), primary, nil
}
func w71BWT(ctx context.Context, in al.Inputs) (any, error) {
	p, e := w71Runes(in["text"], 4096)
	if e != nil {
		return nil, e
	}
	last, primary, e := w71Transform(ctx, p)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"last": last, "primary": int64(primary)}, nil
}
func w71Inverse(ctx context.Context, in al.Inputs) (any, error) {
	p, e := w71Runes(in["last"], 4096)
	if e != nil {
		return nil, e
	}
	primary, ok := in["primary"].(int64)
	if !ok || primary < 0 || len(p) == 0 && primary != 0 || len(p) > 0 && primary >= int64(len(p)) {
		return nil, al.Reject(al.Invalid)
	}
	if len(p) == 0 {
		return al.Inputs{"text": ""}, nil
	}
	counts := map[rune]int{}
	occ := make([]int, len(p))
	for i, c := range p {
		occ[i] = counts[c]
		counts[c]++
	}
	keys := []rune{}
	for c := range counts {
		keys = append(keys, c)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	offset := map[rune]int{}
	s := 0
	for _, c := range keys {
		offset[c] = s
		s += counts[c]
	}
	out := make([]rune, len(p))
	j := int(primary)
	for i := len(out) - 1; i >= 0; i-- {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := p[j]
		out[i] = c
		j = offset[c] + occ[j]
	}
	last, k, e := w71Transform(ctx, out)
	if e != nil {
		return nil, e
	}
	if last != string(p) || k != int(primary) {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"text": string(out)}, nil
}

type w71Prod struct {
	lhs string
	rhs []string
	id  int
}
type w71Grammar struct {
	term, non map[string]bool
	nts       []string
	start     string
	prods     []w71Prod
}

func w71Symbol(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && len(s) > 0 && len(s) <= 64 && utf8.ValidString(s) && s != "$"
}
func w71Symbols(v any, cap int) ([]string, map[string]bool, error) {
	a, e := w71Array(v, cap)
	if e != nil {
		return nil, nil, e
	}
	ss := []string{}
	m := map[string]bool{}
	for _, v := range a {
		s, ok := w71Symbol(v)
		if !ok || m[s] {
			return nil, nil, al.Reject(al.Invalid)
		}
		m[s] = true
		ss = append(ss, s)
	}
	sort.Strings(ss)
	return ss, m, nil
}
func w71Load(in al.Inputs) (w71Grammar, error) {
	g := w71Grammar{}
	_, t, e := w71Symbols(in["terminals"], 64)
	if e != nil {
		return g, e
	}
	ns, n, e := w71Symbols(in["nonterminals"], 32)
	if e != nil {
		return g, e
	}
	g.term, g.non, g.nts = t, n, ns
	for s := range t {
		if n[s] {
			return g, al.Reject(al.Invalid)
		}
	}
	start, ok := w71Symbol(in["start"])
	if !ok || !n[start] {
		return g, al.Reject(al.Invalid)
	}
	g.start = start
	ps, e := w71Array(in["productions"], 128)
	if e != nil {
		return g, e
	}
	seen := map[string]bool{}
	for i, x := range ps {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return g, al.Reject(al.Invalid)
		}
		lhs, L := w71Symbol(r["lhs"])
		if !L || !n[lhs] {
			return g, al.Reject(al.Invalid)
		}
		a, e := w71Array(r["rhs"], 16)
		if e != nil {
			return g, e
		}
		rhs := []string{}
		for _, v := range a {
			s, ok := w71Symbol(v)
			if !ok || !n[s] && !t[s] {
				return g, al.Reject(al.Invalid)
			}
			rhs = append(rhs, s)
		}
		key := string(rune(len(lhs))) + lhs
		for _, s := range rhs {
			key += string(rune(len(s))) + s
		}

		if seen[key] {
			return g, al.Reject(al.Invalid)
		}
		seen[key] = true
		g.prods = append(g.prods, w71Prod{lhs, rhs, i})
	}
	return g, nil
}
func w71Set(m map[string]bool) []any {
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	o := []any{}
	for _, k := range keys {
		o = append(o, k)
	}
	return o
}
func w71Union(dst, src map[string]bool) bool {
	ch := false
	for s := range src {
		if !dst[s] {
			dst[s] = true
			ch = true
		}
	}
	return ch
}
func w71LL(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w71Load(in)
	if e != nil {
		return nil, e
	}
	nul := map[string]bool{}
	first, follow := map[string]map[string]bool{}, map[string]map[string]bool{}
	for _, n := range g.nts {
		first[n] = map[string]bool{}
		follow[n] = map[string]bool{}
	}
	follow[g.start]["$"] = true
	seq := func(rhs []string) (map[string]bool, bool) {
		m := map[string]bool{}
		for _, s := range rhs {
			if g.term[s] {
				m[s] = true
				return m, false
			}
			w71Union(m, first[s])
			if !nul[s] {
				return m, false
			}
		}
		return m, true
	}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		ch := false
		for _, p := range g.prods {
			f, n := seq(p.rhs)
			if w71Union(first[p.lhs], f) {
				ch = true
			}
			if n && !nul[p.lhs] {
				nul[p.lhs] = true
				ch = true
			}
		}
		if !ch {
			break
		}
	}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		ch := false
		for _, p := range g.prods {
			for j, s := range p.rhs {
				if g.non[s] {
					f, n := seq(p.rhs[j+1:])
					if w71Union(follow[s], f) {
						ch = true
					}
					if n && w71Union(follow[s], follow[p.lhs]) {
						ch = true
					}
				}
			}
		}
		if !ch {
			break
		}
	}
	table := map[string]map[string][]int{}
	for _, n := range g.nts {
		table[n] = map[string][]int{}
	}
	for _, p := range g.prods {
		f, n := seq(p.rhs)
		if n {
			w71Union(f, follow[p.lhs])
		}
		for s := range f {
			table[p.lhs][s] = append(table[p.lhs][s], p.id)
		}
	}
	rows, conflicts := []any{}, []any{}
	for _, n := range g.nts {
		rows = append(rows, al.Inputs{"nonterminal": n, "nullable": nul[n], "first": w71Set(first[n]), "follow": w71Set(follow[n])})
		keys := []string{}
		for k := range table[n] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if len(table[n][k]) > 1 {
				conflicts = append(conflicts, al.Inputs{"nonterminal": n, "lookahead": k, "production_indices": w71Ints(table[n][k])})
			}
		}
	}
	return al.Inputs{"conflict_free": len(conflicts) == 0, "nonterminals": rows, "conflicts": conflicts}, nil
}

type w71Tree struct {
	pid, start, end int
	left, right     *w71Tree
}
type w71Cell struct {
	count *big.Int
	tree  *w71Tree
}

func w71CYK(ctx context.Context, in al.Inputs) (any, error) {
	g, e := w71Load(in)
	if e != nil {
		return nil, e
	}
	epsilon := -1
	for _, p := range g.prods {
		switch len(p.rhs) {
		case 0:
			if p.lhs != g.start {
				return nil, al.Reject(al.Invalid)
			}
			epsilon = p.id
		case 1:
			if !g.term[p.rhs[0]] {
				return nil, al.Reject(al.Invalid)
			}
		case 2:
			if !g.non[p.rhs[0]] || !g.non[p.rhs[1]] {
				return nil, al.Reject(al.Invalid)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	if epsilon >= 0 {
		for _, p := range g.prods {
			for _, s := range p.rhs {
				if s == g.start {
					return nil, al.Reject(al.Invalid)
				}
			}
		}
	}
	a, e := w71Array(in["tokens"], 64)
	if e != nil {
		return nil, e
	}
	tokens := []string{}
	for _, x := range a {
		s, ok := w71Symbol(x)
		if !ok || !g.term[s] {
			return nil, al.Reject(al.Invalid)
		}
		tokens = append(tokens, s)
	}
	n := len(tokens)
	if n == 0 {
		if epsilon >= 0 {
			return al.Inputs{"parse_count": "1", "witness": []any{al.Inputs{"production": int64(epsilon), "start": int64(0), "end": int64(0)}}}, nil
		}
		return al.Inputs{"parse_count": "0", "witness": []any{}}, nil
	}
	dp := make([][]map[string]*w71Cell, n)
	for i := 0; i < n; i++ {
		dp[i] = make([]map[string]*w71Cell, n+1)
		for j := i + 1; j <= n; j++ {
			dp[i][j] = map[string]*w71Cell{}
		}
	}
	add := func(i, j int, p w71Prod, count *big.Int, l, r *w71Tree) {
		cell := dp[i][j][p.lhs]
		if cell == nil {
			cell = &w71Cell{new(big.Int), &w71Tree{p.id, i, j, l, r}}
			dp[i][j][p.lhs] = cell
		}
		cell.count.Add(cell.count, count)
	}
	for i, s := range tokens {
		for _, p := range g.prods {
			if len(p.rhs) == 1 && p.rhs[0] == s {
				add(i, i+1, p, big.NewInt(1), nil, nil)
			}
		}
	}
	for width := 2; width <= n; width++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for i := 0; i+width <= n; i++ {
			j := i + width
			for _, p := range g.prods {
				if len(p.rhs) != 2 {
					continue
				}
				for k := i + 1; k < j; k++ {
					l, r := dp[i][k][p.rhs[0]], dp[k][j][p.rhs[1]]
					if l != nil && r != nil {
						add(i, j, p, new(big.Int).Mul(l.count, r.count), l.tree, r.tree)
					}
				}
			}
		}
	}
	root := dp[0][n][g.start]
	if root == nil {
		return al.Inputs{"parse_count": "0", "witness": []any{}}, nil
	}
	out := []any{}
	var walk func(*w71Tree)
	walk = func(t *w71Tree) {
		if t == nil {
			return
		}
		out = append(out, al.Inputs{"production": int64(t.pid), "start": int64(t.start), "end": int64(t.end)})
		walk(t.left)
		walk(t.right)
	}
	walk(root.tree)
	return al.Inputs{"parse_count": root.count.String(), "witness": out}, nil
}

type w71Edit struct {
	start, end, id int
	text           string
}

func w71Conflict(a, b w71Edit) bool {
	if a.start == a.end {
		return b.start <= a.start && a.start <= b.end
	}
	if b.start == b.end {
		return a.start <= b.start && b.start <= a.end
	}
	return a.start < b.end && b.start < a.end
}
func w71Same(a, b w71Edit) bool { return a.start == b.start && a.end == b.end && a.text == b.text }
func w71Edits(v any, n int) ([]w71Edit, error) {
	a, e := w71Array(v, 128)
	if e != nil {
		return nil, e
	}
	out := []w71Edit{}
	sum := 0
	for i, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		s, S := r["start"].(int64)
		t, T := r["end"].(int64)
		q, e := w71Runes(r["text"], 8192)
		if e != nil {
			return nil, e
		}
		if !S || !T || s < 0 || s > t || t > int64(n) {
			return nil, al.Reject(al.Invalid)
		}
		sum += len(q)
		if sum > 32768 {
			return nil, al.Reject(al.Limit)
		}
		ed := w71Edit{int(s), int(t), i, string(q)}
		for _, p := range out {
			if w71Conflict(ed, p) {
				return nil, al.Reject(al.Invalid)
			}
		}
		out = append(out, ed)
	}
	return out, nil
}
func w71Merge(ctx context.Context, in al.Inputs) (any, error) {
	p, e := w71Runes(in["base"], 32768)
	if e != nil {
		return nil, e
	}
	a, e := w71Edits(in["left"], len(p))
	if e != nil {
		return nil, e
	}
	b, e := w71Edits(in["right"], len(p))
	if e != nil {
		return nil, e
	}
	conflicts := []any{}
	joined := append([]w71Edit{}, a...)
	for _, r := range b {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		same := false
		for _, l := range a {
			if w71Same(l, r) {
				same = true
				continue
			}
			if w71Conflict(l, r) {
				conflicts = append(conflicts, al.Inputs{"left": int64(l.id), "right": int64(r.id)})
			}
		}
		if !same {
			joined = append(joined, r)
		}
	}
	if len(conflicts) > 0 {
		if len(conflicts) > 8192 {
			return nil, al.Reject(al.Limit)
		}
		return al.Inputs{"merged": false, "text": nil, "conflicts": conflicts}, nil
	}
	sort.Slice(joined, func(i, j int) bool { return joined[i].start < joined[j].start })
	var s strings.Builder
	pos := 0
	for _, ed := range joined {
		s.WriteString(string(p[pos:ed.start]))
		s.WriteString(ed.text)
		pos = ed.end
	}
	s.WriteString(string(p[pos:]))
	return al.Inputs{"merged": true, "text": s.String(), "conflicts": conflicts}, nil
}
func w71MEM(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w71Runes(in["left"], 512)
	if e != nil {
		return nil, e
	}
	b, e := w71Runes(in["right"], 512)
	if e != nil {
		return nil, e
	}
	m, ok := in["minimum_length"].(int64)
	if !ok || m < 1 || m > 512 {
		return nil, al.Reject(al.Invalid)
	}
	out := []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, y := range b {
			if x != y || i > 0 && j > 0 && a[i-1] == b[j-1] {
				continue
			}
			k := 1
			for i+k < len(a) && j+k < len(b) && a[i+k] == b[j+k] {
				k++
			}
			if int64(k) >= m {
				if len(out) >= 8192 {
					return nil, al.Reject(al.Limit)
				}
				out = append(out, al.Inputs{"left_start": int64(i), "right_start": int64(j), "length": int64(k)})
			}
		}
	}
	return al.Inputs{"matches": out}, nil
}
