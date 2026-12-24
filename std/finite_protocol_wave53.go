package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"math/bits"
	"slices"
)

func registerFiniteProtocolWave53(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"logic.determinize_epsilon_nfa", al.Ports{"state_count": al.Int, "alphabet_size": al.Int, "start": al.Int, "accepting": al.Array, "edges": al.Records}, p53Determinize},
		{"logic.compare_dfa_languages", al.Ports{"left": al.Object, "right": al.Object}, p53Compare},
		{"logic.shortest_dfa_completion", al.Ports{"dfa": al.Object, "prefix": al.Array}, p53Completion},
		{"logic.count_dfa_words_by_length", al.Ports{"dfa": al.Object, "max_length": al.Int}, p53Counts},
		{"logic.analyze_dfa_language_finiteness", al.Ports{"dfa": al.Object}, p53Finite},
		{"logic.rank_dfa_accepted_word", al.Ports{"dfa": al.Object, "word": al.Array}, p53Rank},
		{"logic.unrank_dfa_accepted_word", al.Ports{"dfa": al.Object, "length": al.Int, "rank": al.String}, p53Unrank},
		{"logic.audit_dfa_prefix_free", al.Ports{"dfa": al.Object}, p53PrefixFree},
		{"logic.shortest_dfa_synchronizing_word", al.Ports{"dfa": al.Object, "states": al.Array}, p53Sync},
	} {
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return v, e
		}}); err != nil {
			return err
		}
	}
	return nil
}

type p53DFA struct {
	next     [][]int
	accept   []bool
	start, k int
}

func p53Parse(ctx context.Context, v any) (p53DFA, error) {
	var d p53DFA
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 3 {
		return d, al.Reject(al.Invalid)
	}
	rows, a := m["transitions"].([]any)
	accept, b := m["accepting"].([]any)
	start, c := m["start"].(int64)
	if !a || !b || !c || len(rows) == 0 || len(accept) != len(rows) || start < 0 || start >= int64(len(rows)) {
		return d, al.Reject(al.Invalid)
	}
	if len(rows) > 64 {
		return d, al.Reject(al.Limit)
	}
	d.start = int(start)
	d.next = make([][]int, len(rows))
	d.accept = make([]bool, len(rows))
	for i, v := range rows {
		if ctx.Err() != nil {
			return d, al.Reject(al.Canceled)
		}
		row, ok := v.([]any)
		if !ok {
			return d, al.Reject(al.Invalid)
		}
		if len(row) > 8 {
			return d, al.Reject(al.Limit)
		}
		if i == 0 {
			d.k = len(row)
		} else if len(row) != d.k {
			return d, al.Reject(al.Invalid)
		}
		d.accept[i], ok = accept[i].(bool)
		if !ok {
			return d, al.Reject(al.Invalid)
		}
		d.next[i] = make([]int, d.k)
		for j, x := range row {
			q, ok := x.(int64)
			if !ok || q < 0 || q >= int64(len(rows)) {
				return d, al.Reject(al.Invalid)
			}
			d.next[i][j] = int(q)
		}
	}
	return d, nil
}
func p53Ints(xs []int) []any {
	o := make([]any, len(xs))
	for i, x := range xs {
		o[i] = int64(x)
	}
	return o
}
func p53Word(v any, k int) ([]int, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 256 {
		return nil, al.Reject(al.Limit)
	}
	r := make([]int, len(a))
	for i, x := range a {
		q, ok := x.(int64)
		if !ok || q < 0 || q >= int64(k) {
			return nil, al.Reject(al.Invalid)
		}
		r[i] = int(q)
	}
	return r, nil
}
func p53Step(d p53DFA, q int, w []int) int {
	for _, s := range w {
		q = d.next[q][s]
	}
	return q
}
func p53Length(v any) (int, error) {
	n, ok := v.(int64)
	if !ok || n < 0 {
		return 0, al.Reject(al.Invalid)
	}
	if n > 256 {
		return 0, al.Reject(al.Limit)
	}
	return int(n), nil
}
func p53Decimal(v any) (*big.Int, error) {
	s, ok := v.(string)
	if !ok || len(s) == 0 || len(s) > 256 || (len(s) > 1 && s[0] == '0') {
		return nil, al.Reject(al.Invalid)
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return nil, al.Reject(al.Invalid)
		}
	}
	n, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return n, nil
}

type p53Parent struct{ prev, sym int }

func p53Path(par map[int]p53Parent, q int) []int {
	w := []int{}
	for par[q].prev >= 0 {
		p := par[q]
		w = append(w, p.sym)
		q = p.prev
	}
	slices.Reverse(w)
	return w
}

// Finite graph BFS with explicitly bounded node space. Increasing symbols establish
// shortest then lexicographic witnesses. A false successor is omitted.
func p53BFS(ctx context.Context, start, k, cap int, next func(int, int) (int, bool), goal func(int) bool) ([]int, int, bool, error) {
	par := map[int]p53Parent{start: {-1, -1}}
	queue := []int{start}
	for head := 0; head < len(queue); head++ {
		if ctx.Err() != nil {
			return nil, 0, false, al.Reject(al.Canceled)
		}
		q := queue[head]
		if goal(q) {
			return p53Path(par, q), q, true, nil
		}
		for s := 0; s < k; s++ {
			n, ok := next(q, s)
			if !ok {
				continue
			}
			if _, ok := par[n]; ok {
				continue
			}
			if len(queue) >= cap {
				return nil, 0, false, al.Reject(al.Limit)
			}
			par[n] = p53Parent{q, s}
			queue = append(queue, n)
		}
	}
	return nil, 0, false, nil
}
func p53DNext(d p53DFA) func(int, int) (int, bool) {
	return func(q, s int) (int, bool) { return d.next[q][s], true }
}
func p53ToAccept(ctx context.Context, d p53DFA, start int) ([]int, int, bool, error) {
	return p53BFS(ctx, start, d.k, len(d.next), p53DNext(d), func(q int) bool { return d.accept[q] })
}

func p53Determinize(ctx context.Context, in al.Inputs) (any, error) {
	n64, nok := in["state_count"].(int64)
	k64, kok := in["alphabet_size"].(int64)
	start, sok := in["start"].(int64)
	av, aok := in["accepting"].([]any)
	edges, eok := in["edges"].([]any)
	if !nok || !kok || !sok || !aok || !eok || n64 < 1 || k64 < 0 || start < 0 || start >= n64 {
		return nil, al.Reject(al.Invalid)
	}
	if n64 > 16 || k64 > 8 || len(edges) > 1024 || len(av) > 16 {
		return nil, al.Reject(al.Limit)
	}
	n, k := int(n64), int(k64)
	var accepting uint32
	epsilon := make([]uint32, n)
	moves := make([][]uint32, n)
	for i := range moves {
		moves[i] = make([]uint32, k)
	}
	for _, v := range av {
		q, ok := v.(int64)
		if !ok || q < 0 || q >= n64 || accepting&(1<<q) != 0 {
			return nil, al.Reject(al.Invalid)
		}
		accepting |= 1 << q
	}
	for _, v := range edges {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		f, a := r["from"].(int64)
		t, b := r["to"].(int64)
		s, c := r["symbol"].(int64)
		if !a || !b || !c || f < 0 || f >= n64 || t < 0 || t >= n64 || s < -1 || s >= k64 {
			return nil, al.Reject(al.Invalid)
		}
		var p *uint32
		if s == -1 {
			p = &epsilon[f]
		} else {
			p = &moves[f][s]
		}
		if *p&(1<<t) != 0 {
			return nil, al.Reject(al.Invalid)
		}
		*p |= 1 << t
	}
	closure := func(mask uint32) uint32 {
		pending := mask
		for pending != 0 {
			q := bits.TrailingZeros32(pending)
			pending &= pending - 1
			newBits := epsilon[q] &^ mask
			mask |= newBits
			pending |= newBits
		}
		return mask
	}
	first := closure(1 << start)
	subsets := []uint32{first}
	ids := map[uint32]int{first: 0}
	rows, accept := []any{}, []any{}
	for i := 0; i < len(subsets); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		mask := subsets[i]
		row := []any{}
		for s := 0; s < k; s++ {
			var dest uint32
			for p := mask; p != 0; p &= p - 1 {
				dest |= moves[bits.TrailingZeros32(p)][s]
			}
			dest = closure(dest)
			id, ok := ids[dest]
			if !ok {
				if len(subsets) >= 64 {
					return nil, al.Reject(al.Limit)
				}
				id = len(subsets)
				ids[dest] = id
				subsets = append(subsets, dest)
			}
			row = append(row, int64(id))
		}
		rows = append(rows, row)
		accept = append(accept, mask&accepting != 0)
	}
	return al.Inputs{"start": int64(0), "transitions": rows, "accepting": accept}, nil
}

func p53Compare(ctx context.Context, in al.Inputs) (any, error) {
	l, e := p53Parse(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	r, e := p53Parse(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	if l.k != r.k {
		return nil, al.Reject(al.Invalid)
	}
	n := len(r.next)
	trans := func(q, s int) (int, bool) { return l.next[q/n][s]*n + r.next[q%n][s], true }
	start := l.start*n + r.start
	cap := len(l.next) * n
	a, _, aok, e := p53BFS(ctx, start, l.k, cap, trans, func(q int) bool { return l.accept[q/n] && !r.accept[q%n] })
	if e != nil {
		return nil, e
	}
	b, _, bok, e := p53BFS(ctx, start, l.k, cap, trans, func(q int) bool { return r.accept[q%n] && !l.accept[q/n] })
	if e != nil {
		return nil, e
	}
	var left, right any
	if aok {
		left = p53Ints(a)
	}
	if bok {
		right = p53Ints(b)
	}
	return al.Inputs{"equivalent": !aok && !bok, "left_subset_of_right": !aok, "right_subset_of_left": !bok, "left_only": left, "right_only": right}, nil
}
func p53Completion(ctx context.Context, in al.Inputs) (any, error) {
	d, e := p53Parse(ctx, in["dfa"])
	if e != nil {
		return nil, e
	}
	w, e := p53Word(in["prefix"], d.k)
	if e != nil {
		return nil, e
	}
	q := p53Step(d, d.start, w)
	suffix, end, ok, e := p53ToAccept(ctx, d, q)
	if e != nil {
		return nil, e
	}
	var out, last any
	if ok {
		out = p53Ints(suffix)
		last = int64(end)
	}
	return al.Inputs{"prefix_state": int64(q), "prefix_accepted": d.accept[q], "extendable": ok, "suffix": out, "accepting_state": last}, nil
}
func p53Ways(ctx context.Context, d p53DFA, max int) ([][]big.Int, error) {
	ways := make([][]big.Int, max+1)
	for l := range ways {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		ways[l] = make([]big.Int, len(d.next))
		for q := range d.next {
			if l == 0 {
				if d.accept[q] {
					ways[l][q].SetInt64(1)
				}
			} else {
				for _, t := range d.next[q] {
					ways[l][q].Add(&ways[l][q], &ways[l-1][t])
				}
			}
		}
	}
	return ways, nil
}
func p53Counts(ctx context.Context, in al.Inputs) (any, error) {
	d, e := p53Parse(ctx, in["dfa"])
	if e != nil {
		return nil, e
	}
	n, e := p53Length(in["max_length"])
	if e != nil {
		return nil, e
	}
	ways, e := p53Ways(ctx, d, n)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	sum := new(big.Int)
	for l := range ways {
		sum.Add(sum, &ways[l][d.start])
		rows = append(rows, al.Inputs{"length": int64(l), "count": ways[l][d.start].String()})
	}
	return al.Inputs{"length_counts": rows, "total_count": sum.String()}, nil
}

func p53Finite(ctx context.Context, in al.Inputs) (any, error) {
	d, e := p53Parse(ctx, in["dfa"])
	if e != nil {
		return nil, e
	}
	n := len(d.next)
	reachable, productive := make([]bool, n), make([]bool, n)
	for q := range d.next {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		_, _, reachable[q], e = p53BFS(ctx, d.start, d.k, n, p53DNext(d), func(x int) bool { return q == x })
		if e != nil {
			return nil, e
		}
		_, _, productive[q], e = p53ToAccept(ctx, d, q)
		if e != nil {
			return nil, e
		}
	}
	// A nonempty loop through any state reachable from start and able to reach
	// acceptance supplies a constructive pumping certificate.
	for q := range d.next {
		if !reachable[q] || !productive[q] {
			continue
		}
		for s, t := range d.next[q] {
			loop, _, found, e := p53BFS(ctx, t, d.k, n, p53DNext(d), func(x int) bool { return q == x })
			if e != nil {
				return nil, e
			}
			if !found {
				continue
			}
			p, _, _, e := p53BFS(ctx, d.start, d.k, n, p53DNext(d), func(x int) bool { return q == x })
			if e != nil {
				return nil, e
			}
			z, _, _, e := p53ToAccept(ctx, d, q)
			if e != nil {
				return nil, e
			}
			return al.Inputs{"finite": false, "count": nil, "maximum_length": nil, "pumping": al.Inputs{"state": int64(q), "prefix": p53Ints(p), "loop": p53Ints(append([]int{s}, loop...)), "suffix": p53Ints(z)}}, nil
		}
	}
	// No productive reachable cycle exists. Every accepted word has length <= n-1;
	// distinct symbols are distinct words even if their target states coincide.
	ways, e := p53Ways(ctx, d, n-1)
	if e != nil {
		return nil, e
	}
	sum := new(big.Int)
	var longest any
	for l := range ways {
		v := &ways[l][d.start]
		if v.Sign() > 0 {
			longest = int64(l)
		}
		sum.Add(sum, v)
	}
	return al.Inputs{"finite": true, "count": sum.String(), "maximum_length": longest, "pumping": nil}, nil
}
func p53Rank(ctx context.Context, in al.Inputs) (any, error) {
	d, e := p53Parse(ctx, in["dfa"])
	if e != nil {
		return nil, e
	}
	w, e := p53Word(in["word"], d.k)
	if e != nil {
		return nil, e
	}
	ways, e := p53Ways(ctx, d, len(w))
	if e != nil {
		return nil, e
	}
	q := d.start
	rank := new(big.Int)
	for i, s := range w {
		for a := 0; a < s; a++ {
			rank.Add(rank, &ways[len(w)-i-1][d.next[q][a]])
		}
		q = d.next[q][s]
	}
	var out any
	if d.accept[q] {
		out = rank.String()
	}
	return al.Inputs{"accepted": d.accept[q], "rank": out, "length_count": ways[len(w)][d.start].String()}, nil
}
func p53Unrank(ctx context.Context, in al.Inputs) (any, error) {
	d, e := p53Parse(ctx, in["dfa"])
	if e != nil {
		return nil, e
	}
	n, e := p53Length(in["length"])
	if e != nil {
		return nil, e
	}
	rank, e := p53Decimal(in["rank"])
	if e != nil {
		return nil, e
	}
	ways, e := p53Ways(ctx, d, n)
	if e != nil {
		return nil, e
	}
	total := &ways[n][d.start]
	if rank.Cmp(total) >= 0 {
		return al.Inputs{"exists": false, "word": nil, "length_count": total.String()}, nil
	}
	q := d.start
	w := []int{}
	for l := n; l > 0; l-- {
		for s, to := range d.next[q] {
			v := &ways[l-1][to]
			if rank.Cmp(v) < 0 {
				q = to
				w = append(w, s)
				break
			}
			rank.Sub(rank, v)
		}
	}
	return al.Inputs{"exists": true, "word": p53Ints(w), "length_count": total.String()}, nil
}
func p53PrefixFree(ctx context.Context, in al.Inputs) (any, error) {
	d, e := p53Parse(ctx, in["dfa"])
	if e != nil {
		return nil, e
	}
	n := len(d.next)
	// A prefix violation exists exactly when an accepting state reachable from
	// the start has a positive-length path to another accepting state.
	extensions := make([][]int, n)
	has := make([]bool, n)
	for q, accept := range d.accept {
		if !accept {
			continue
		}
		for s, t := range d.next[q] {
			suffix, _, ok, e := p53ToAccept(ctx, d, t)
			if e != nil {
				return nil, e
			}
			if !ok {
				continue
			}
			w := append([]int{s}, suffix...)
			if !has[q] || len(w) < len(extensions[q]) {
				extensions[q] = w
				has[q] = true
			}
		}
	}
	p, q, ok, e := p53BFS(ctx, d.start, d.k, n, p53DNext(d), func(q int) bool { return has[q] })
	if e != nil {
		return nil, e
	}
	var a, b any
	if ok {
		a = p53Ints(p)
		b = p53Ints(append(append([]int{}, p...), extensions[q]...))
	}
	return al.Inputs{"prefix_free": !ok, "shorter": a, "longer": b}, nil
}
func p53Sync(ctx context.Context, in al.Inputs) (any, error) {
	d, e := p53Parse(ctx, in["dfa"])
	if e != nil {
		return nil, e
	}
	if len(d.next) > 16 {
		return nil, al.Reject(al.Limit)
	}
	a, ok := in["states"].([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 16 {
		return nil, al.Reject(al.Limit)
	}
	mask := 0
	for _, v := range a {
		q, ok := v.(int64)
		if !ok || q < 0 || q >= int64(len(d.next)) || mask&(1<<q) != 0 {
			return nil, al.Reject(al.Invalid)
		}
		mask |= 1 << q
	}
	w, end, found, e := p53BFS(ctx, mask, d.k, 1<<len(d.next), func(q, s int) (int, bool) {
		dest := 0
		for x := q; x != 0; x &= x - 1 {
			dest |= 1 << d.next[bits.TrailingZeros(uint(x))][s]
		}
		return dest, true
	}, func(q int) bool { return bits.OnesCount(uint(q)) == 1 })
	if e != nil {
		return nil, e
	}
	var word, state any
	if found {
		word = p53Ints(w)
		state = int64(bits.TrailingZeros(uint(end)))
	}
	return al.Inputs{"synchronizable": found, "word": word, "state": state}, nil
}
