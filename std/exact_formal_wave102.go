package std

import (
	"context"
	"math/bits"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerFormalWave102(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "logic.audit_finite_inductive_invariant", Version: "1.0.0", Inputs: al.Ports{"model": al.Object, "invariant": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f102Invariant},
		{Descriptor: al.Spec{Name: "logic.shortest_ordered_milestone_trace", Version: "1.0.0", Inputs: al.Ports{"model": al.Object, "milestones": al.Array, "forbidden": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f102Milestones},
		{Descriptor: al.Spec{Name: "logic.shortest_nfa_inclusion_counterexample", Version: "1.0.0", Inputs: al.Ports{"left": al.Object, "right": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: f102Inclusion},
		{Descriptor: al.Spec{Name: "logic.shortest_nfa_current_state_disclosure", Version: "1.0.0", Inputs: al.Ports{"model": al.Object, "secret": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f102Opacity},
		{Descriptor: al.Spec{Name: "logic.greatest_cross_model_forward_simulation", Version: "1.0.0", Inputs: al.Ports{"left": al.Object, "right": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: f102Simulation},
		{Descriptor: al.Spec{Name: "logic.refine_tau_weak_bisimulation", Version: "1.0.0", Inputs: al.Ports{"model": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: f102Weak},
		{Descriptor: al.Spec{Name: "logic.audit_partial_action_commutation_diamonds", Version: "1.0.0", Inputs: al.Ports{"model": al.Object, "action_pairs": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: f102Diamonds},
		{Descriptor: al.Spec{Name: "logic.classify_dfa_monitor_prefix_verdict", Version: "1.0.0", Inputs: al.Ports{"model": al.Object, "prefix": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f102Monitor},
		{Descriptor: al.Spec{Name: "logic.find_bounded_fault_observation_ambiguity", Version: "1.0.0", Inputs: al.Ports{"model": al.Object, "fault_states": al.Array, "delay": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: f102Fault},
		{Descriptor: al.Spec{Name: "logic.shortest_mealy_homing_word_int", Version: "1.0.0", Inputs: al.Ports{"next": al.Array, "outputs": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: f102Homing},
		{Descriptor: al.Spec{Name: "logic.audit_reachable_nonblocking_model", Version: "1.0.0", Inputs: al.Ports{"model": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: f102Nonblocking},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

const f102Cap = 4096

type f102Model struct {
	n, k            int
	initial, accept uint16
	goTo            [][]uint16
}

func f102Num(v any, lo, hi int64) (int, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return int(x), nil
}
func f102Set(ctx context.Context, v any, n int, required bool) (uint16, error) {
	a, e := r80Ints(ctx, v, 0, n)
	if e != nil {
		return 0, e
	}
	var m uint16
	for _, x := range a {
		if x < 0 || x >= int64(n) || m&(1<<x) != 0 {
			return 0, al.Reject(al.Invalid)
		}
		m |= 1 << x
	}
	if required && m == 0 {
		return 0, al.Reject(al.Invalid)
	}
	return m, nil
}
func f102States(m uint16) []any {
	z := []any{}
	for i := 0; m != 0; i++ {
		if m&1 != 0 {
			z = append(z, int64(i))
		}
		m >>= 1
	}
	return z
}
func f102Parse(ctx context.Context, v any, tau, det, total bool) (f102Model, error) {
	var m f102Model
	if ctx.Err() != nil {
		return m, al.Reject(al.Canceled)
	}
	x, ok := v.(al.Inputs)
	if !ok || len(x) != 5 {
		return m, al.Reject(al.Invalid)
	}
	var e error
	m.n, e = f102Num(x["state_count"], 1, 12)
	if e != nil {
		return m, e
	}
	m.k, e = f102Num(x["alphabet_size"], 1, 6)
	if e != nil {
		return m, e
	}
	m.initial, e = f102Set(ctx, x["initial"], m.n, true)
	if e != nil {
		return m, e
	}
	m.accept, e = f102Set(ctx, x["accepting"], m.n, false)
	if e != nil {
		return m, e
	}
	if total && bits.OnesCount16(m.initial) != 1 {
		return m, al.Reject(al.Invalid)
	}
	m.goTo = make([][]uint16, m.n)
	for i := range m.goTo {
		m.goTo[i] = make([]uint16, m.k+1)
	}
	rows, ok := x["edges"].([]any)
	if !ok {
		return m, al.Reject(al.Invalid)
	}
	if len(rows) > 512 {
		return m, al.Reject(al.Limit)
	}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return m, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return m, al.Reject(al.Invalid)
		}
		a, p := r["from"].(int64)
		b, q := r["to"].(int64)
		s, z := r["symbol"].(int64)
		if !p || !q || !z || a < 0 || a >= int64(m.n) || b < 0 || b >= int64(m.n) || s >= int64(m.k) || s < -1 || s == -1 && !tau {
			return m, al.Reject(al.Invalid)
		}
		if s == -1 {
			s = int64(m.k)
		}
		if m.goTo[a][s]&(1<<b) != 0 || det && m.goTo[a][s] != 0 {
			return m, al.Reject(al.Invalid)
		}
		m.goTo[a][s] |= 1 << b
	}
	if total {
		for i := range m.goTo {
			for s := 0; s < m.k; s++ {
				if m.goTo[i][s] == 0 {
					return m, al.Reject(al.Invalid)
				}
			}
		}
	}
	return m, nil
}
func f102Step(m f102Model, set uint16, a int) uint16 {
	var out uint16
	for set != 0 {
		i := bits.TrailingZeros16(set)
		set &= set - 1
		out |= m.goTo[i][a]
	}
	return out
}
func f102One(in al.Inputs, fields int) error {
	if len(in) != fields {
		return al.Reject(al.Invalid)
	}
	return nil
}
func f102Invariant(ctx context.Context, in al.Inputs) (any, error) {
	if e := f102One(in, 2); e != nil {
		return nil, e
	}
	m, e := f102Parse(ctx, in["model"], false, false, false)
	if e != nil {
		return nil, e
	}
	inv, e := f102Set(ctx, in["invariant"], m.n, false)
	if e != nil {
		return nil, e
	}
	initial := f102States(m.initial &^ inv)
	violations := []any{}
	for a := 0; a < m.n; a++ {
		if inv&(1<<a) == 0 {
			continue
		}
		for s := 0; s < m.k; s++ {
			for b := 0; b < m.n; b++ {
				if m.goTo[a][s]&^inv&(1<<b) != 0 {
					violations = append(violations, al.Inputs{"from": int64(a), "symbol": int64(s), "to": int64(b)})
				}
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"inductive": len(initial) == 0 && len(violations) == 0, "initial_outside": initial, "escaping_edges": violations})
}

type f102Track struct{ parent, symbol int }

func f102Trace(tr []f102Track, i int, state func(int) int) ([]any, []any) {
	states, word := []any{}, []any{}
	for i >= 0 {
		states = append(states, int64(state(i)))
		if tr[i].parent >= 0 {
			word = append(word, int64(tr[i].symbol))
		}
		i = tr[i].parent
	}
	for j := 0; j < len(states)/2; j++ {
		states[j], states[len(states)-1-j] = states[len(states)-1-j], states[j]
	}
	for j := 0; j < len(word)/2; j++ {
		word[j], word[len(word)-1-j] = word[len(word)-1-j], word[j]
	}
	return states, word
}
func f102Milestones(ctx context.Context, in al.Inputs) (any, error) {
	if e := f102One(in, 3); e != nil {
		return nil, e
	}
	m, e := f102Parse(ctx, in["model"], false, false, false)
	if e != nil {
		return nil, e
	}
	raw, e := r80Ints(ctx, in["milestones"], 1, 8)
	if e != nil {
		return nil, e
	}
	for _, v := range raw {
		if v < 0 || v >= int64(m.n) {
			return nil, al.Reject(al.Invalid)
		}
	}
	ban, e := f102Set(ctx, in["forbidden"], m.n, false)
	if e != nil {
		return nil, e
	}
	type node struct{ s, progress int }
	advance := func(s, p int) int {
		if p < len(raw) && int64(s) == raw[p] {
			return p + 1
		}
		return p
	}
	q := []node{}
	tr := []f102Track{}
	seen := map[node]bool{}
	add := func(x node, parent, a int) {
		if !seen[x] {
			seen[x] = true
			q = append(q, x)
			tr = append(tr, f102Track{parent, a})
		}
	}
	for i := 0; i < m.n; i++ {
		if (m.initial&^ban)&(1<<i) != 0 {
			add(node{i, advance(i, 0)}, -1, -1)
		}
	}
	for i := 0; i < len(q); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := q[i]
		if x.progress == len(raw) {
			states, word := f102Trace(tr, i, func(j int) int { return q[j].s })
			return wave12Finish(ctx, al.Inputs{"found": true, "states": states, "word": word})
		}
		for a := 0; a < m.k; a++ {
			for j := 0; j < m.n; j++ {
				if m.goTo[x.s][a]&^ban&(1<<j) != 0 {
					add(node{j, advance(j, x.progress)}, i, a)
				}
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"found": false, "states": nil, "word": nil})
}

type f102Belief struct{ l, r uint16 }

func f102BeliefBFS(ctx context.Context, l, r f102Model, opacity bool, secret uint16) (any, error) {
	q := []f102Belief{{l.initial, r.initial}}
	tr := []f102Track{{-1, -1}}
	seen := map[f102Belief]bool{q[0]: true}
	for i := 0; i < len(q); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := q[i]
		bad := x.l&l.accept != 0 && x.r&r.accept == 0
		if opacity {
			bad = x.l != 0 && x.l&^secret == 0
		}
		if bad {
			_, w := f102Trace(tr, i, func(j int) int { return int(q[j].l) })
			out := al.Inputs{"found": true, "word": w, "left_states": f102States(x.l), "right_states": f102States(x.r)}
			if opacity {
				out = al.Inputs{"found": true, "word": w, "possible_states": f102States(x.l)}
			}
			return wave12Finish(ctx, out)
		}
		for a := 0; a < l.k; a++ {
			y := f102Belief{f102Step(l, x.l, a), 0}
			if !opacity {
				y.r = f102Step(r, x.r, a)
			}
			if y.l == 0 || seen[y] {
				continue
			}
			if len(q) >= f102Cap {
				return nil, al.Reject(al.Limit)
			}
			seen[y] = true
			q = append(q, y)
			tr = append(tr, f102Track{i, a})
		}
	}
	out := al.Inputs{"found": false, "word": nil, "left_states": nil, "right_states": nil}
	if opacity {
		out = al.Inputs{"found": false, "word": nil, "possible_states": nil}
	}
	return wave12Finish(ctx, out)
}
func f102Inclusion(ctx context.Context, in al.Inputs) (any, error) {
	if e := f102One(in, 2); e != nil {
		return nil, e
	}
	l, e := f102Parse(ctx, in["left"], false, false, false)
	if e != nil {
		return nil, e
	}
	r, e := f102Parse(ctx, in["right"], false, false, false)
	if e != nil {
		return nil, e
	}
	if l.k != r.k {
		return nil, al.Reject(al.Invalid)
	}
	return f102BeliefBFS(ctx, l, r, false, 0)
}
func f102Opacity(ctx context.Context, in al.Inputs) (any, error) {
	if e := f102One(in, 2); e != nil {
		return nil, e
	}
	m, e := f102Parse(ctx, in["model"], false, false, false)
	if e != nil {
		return nil, e
	}
	secret, e := f102Set(ctx, in["secret"], m.n, false)
	if e != nil {
		return nil, e
	}
	return f102BeliefBFS(ctx, m, f102Model{}, true, secret)
}

// Greatest directed simulation; if symmetric is true retain mutual matching in the same update.
func f102Relation(ctx context.Context, l, r f102Model, sy bool, actions int) ([][]bool, error) {
	rel := make([][]bool, l.n)
	for i := range rel {
		rel[i] = make([]bool, r.n)
		for j := range rel[i] {
			rel[i][j] = l.accept&(1<<i) == 0 || r.accept&(1<<j) != 0
			if sy {
				rel[i][j] = rel[i][j] && (r.accept&(1<<j) == 0 || l.accept&(1<<i) != 0)
			}
		}
	}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		for i := range rel {
			for j := range rel[i] {
				if !rel[i][j] {
					continue
				}
				ok := true
				for s := 0; s < actions && ok; s++ {
					a, b := l.goTo[i][s], r.goTo[j][s]
					for x := 0; x < l.n && ok; x++ {
						if a&(1<<x) == 0 {
							continue
						}
						found := false
						for y := 0; y < r.n; y++ {
							if b&(1<<y) != 0 && rel[x][y] {
								found = true
								break
							}
						}
						if !found {
							ok = false
						}
					}
					if sy {
						for y := 0; y < r.n && ok; y++ {
							if b&(1<<y) == 0 {
								continue
							}
							found := false
							for x := 0; x < l.n; x++ {
								if a&(1<<x) != 0 && rel[x][y] {
									found = true
									break
								}
							}
							if !found {
								ok = false
							}
						}
					}
				}
				if !ok {
					rel[i][j] = false
					changed = true
				}
			}
		}
		if !changed {
			return rel, nil
		}
	}
}
func f102Simulation(ctx context.Context, in al.Inputs) (any, error) {
	if e := f102One(in, 2); e != nil {
		return nil, e
	}
	l, e := f102Parse(ctx, in["left"], false, false, false)
	if e != nil {
		return nil, e
	}
	r, e := f102Parse(ctx, in["right"], false, false, false)
	if e != nil {
		return nil, e
	}
	if l.k != r.k {
		return nil, al.Reject(al.Invalid)
	}
	rel, e := f102Relation(ctx, l, r, false, l.k)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	unmatched := []any{}
	for i := range rel {
		found := false
		for j, ok := range rel[i] {
			if ok {
				rows = append(rows, al.Inputs{"left": int64(i), "right": int64(j)})
				if r.initial&(1<<j) != 0 {
					found = true
				}
			}
		}
		if l.initial&(1<<i) != 0 && !found {
			unmatched = append(unmatched, int64(i))
		}
	}
	return wave12Finish(ctx, al.Inputs{"simulated": len(unmatched) == 0, "unmatched_initial": unmatched, "relation": rows})
}
func f102Weak(ctx context.Context, in al.Inputs) (any, error) {
	if e := f102One(in, 1); e != nil {
		return nil, e
	}
	m, e := f102Parse(ctx, in["model"], true, false, false)
	if e != nil {
		return nil, e
	}
	close := make([]uint16, m.n)
	for i := range close {
		close[i] = 1 << i
		for {
			v := close[i] | f102Step(m, close[i], m.k)
			if v == close[i] {
				break
			}
			close[i] = v
		}
	}
	expansion := func(set uint16) uint16 {
		var o uint16
		for i := 0; i < m.n; i++ {
			if set&(1<<i) != 0 {
				o |= close[i]
			}
		}
		return o
	}
	sat := f102Model{n: m.n, k: m.k, initial: m.initial, accept: m.accept, goTo: make([][]uint16, m.n)}
	for i := range sat.goTo {
		sat.goTo[i] = make([]uint16, m.k+1)
		sat.goTo[i][m.k] = close[i]
		for a := 0; a < m.k; a++ {
			sat.goTo[i][a] = expansion(f102Step(m, close[i], a))
		}
	}
	rel, e := f102Relation(ctx, sat, sat, true, m.k+1)
	if e != nil {
		return nil, e
	}
	classes := []any{}
	var seen uint16
	for i := 0; i < m.n; i++ {
		if seen&(1<<i) != 0 {
			continue
		}
		var c uint16
		for j, v := range rel[i] {
			if v {
				c |= 1 << j
			}
		}
		seen |= c
		classes = append(classes, f102States(c))
	}
	return wave12Finish(ctx, al.Inputs{"classes": classes})
}
func f102Diamonds(ctx context.Context, in al.Inputs) (any, error) {
	if e := f102One(in, 2); e != nil {
		return nil, e
	}
	m, e := f102Parse(ctx, in["model"], false, true, false)
	if e != nil {
		return nil, e
	}
	rows, ok := in["action_pairs"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 15 {
		return nil, al.Reject(al.Limit)
	}
	pairs := [][2]int{}
	seen := map[[2]int]bool{}
	for _, raw := range rows {
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, p := r["first"].(int64)
		b, q := r["second"].(int64)
		if !p || !q || a < 0 || b <= a || b >= int64(m.k) {
			return nil, al.Reject(al.Invalid)
		}
		x := [2]int{int(a), int(b)}
		if seen[x] {
			return nil, al.Reject(al.Invalid)
		}
		seen[x] = true
		pairs = append(pairs, x)
	}
	sort.Slice(pairs, func(i, j int) bool {
		return pairs[i][0] < pairs[j][0] || pairs[i][0] == pairs[j][0] && pairs[i][1] < pairs[j][1]
	})
	violations := []any{}
	checked := int64(0)
	next := func(s, a int) int {
		if m.goTo[s][a] == 0 {
			return -1
		}
		return bits.TrailingZeros16(m.goTo[s][a])
	}
	for s := 0; s < m.n; s++ {
		for _, p := range pairs {
			a, b := next(s, p[0]), next(s, p[1])
			if a < 0 || b < 0 {
				continue
			}
			checked++
			x, y := next(a, p[1]), next(b, p[0])
			if x >= 0 && x == y {
				continue
			}
			var left, right any
			if x >= 0 {
				left = int64(x)
			}
			if y >= 0 {
				right = int64(y)
			}
			violations = append(violations, al.Inputs{"state": int64(s), "first": int64(p[0]), "second": int64(p[1]), "first_then_second": left, "second_then_first": right})
		}
	}
	return wave12Finish(ctx, al.Inputs{"commute": len(violations) == 0, "checked": checked, "violations": violations})
}
func f102Suffix(ctx context.Context, m f102Model, start int, target uint16) (any, error) {
	q := []int{start}
	seen := uint16(1 << start)
	tr := []f102Track{{-1, -1}}
	for i := 0; i < len(q); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := q[i]
		if target&(1<<s) != 0 {
			_, word := f102Trace(tr, i, func(j int) int { return q[j] })
			return word, nil
		}
		for a := 0; a < m.k; a++ {
			for j := 0; j < m.n; j++ {
				if m.goTo[s][a]&^seen&(1<<j) != 0 {
					seen |= 1 << j
					q = append(q, j)
					tr = append(tr, f102Track{i, a})
				}
			}
		}
	}
	return nil, nil
}
func f102Monitor(ctx context.Context, in al.Inputs) (any, error) {
	if e := f102One(in, 2); e != nil {
		return nil, e
	}
	m, e := f102Parse(ctx, in["model"], false, true, true)
	if e != nil {
		return nil, e
	}
	word, e := r80Ints(ctx, in["prefix"], 0, 64)
	if e != nil {
		return nil, e
	}
	s := bits.TrailingZeros16(m.initial)
	for _, a := range word {
		if a < 0 || a >= int64(m.k) {
			return nil, al.Reject(al.Invalid)
		}
		s = bits.TrailingZeros16(m.goTo[s][a])
	}
	good, e := f102Suffix(ctx, m, s, m.accept)
	if e != nil {
		return nil, e
	}
	bad, e := f102Suffix(ctx, m, s, ((1<<m.n)-1)&^m.accept)
	if e != nil {
		return nil, e
	}
	verdict := "inconclusive"
	if good == nil {
		verdict = "permanent_reject"
	} else if bad == nil {
		verdict = "permanent_accept"
	}
	return wave12Finish(ctx, al.Inputs{"state": int64(s), "verdict": verdict, "accepting_suffix": good, "rejecting_suffix": bad})
}
func f102Fault(ctx context.Context, in al.Inputs) (any, error) {
	if e := f102One(in, 3); e != nil {
		return nil, e
	}
	m, e := f102Parse(ctx, in["model"], false, false, false)
	if e != nil {
		return nil, e
	}
	fault, e := f102Set(ctx, in["fault_states"], m.n, false)
	if e != nil {
		return nil, e
	}
	delay, e := f102Num(in["delay"], 0, 8)
	if e != nil {
		return nil, e
	}
	type node struct{ a, b, age int }
	q := []node{}
	tr := []f102Track{}
	seen := map[node]bool{}
	add := func(x node, parent, a int) {
		if !seen[x] {
			seen[x] = true
			q = append(q, x)
			tr = append(tr, f102Track{parent, a})
		}
	}
	for a := 0; a < m.n; a++ {
		if m.initial&(1<<a) == 0 {
			continue
		}
		age := -1
		if fault&(1<<a) != 0 {
			age = 0
		}
		for b := 0; b < m.n; b++ {
			if m.initial&^fault&(1<<b) != 0 {
				add(node{a, b, age}, -1, -1)
			}
		}
	}
	for i := 0; i < len(q); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := q[i]
		if x.age >= delay {
			a, w := f102Trace(tr, i, func(j int) int { return q[j].a })
			b, _ := f102Trace(tr, i, func(j int) int { return q[j].b })
			return wave12Finish(ctx, al.Inputs{"found": true, "word": w, "fault_trace": a, "fault_free_trace": b})
		}
		for s := 0; s < m.k; s++ {
			for a := 0; a < m.n; a++ {
				if m.goTo[x.a][s]&(1<<a) == 0 {
					continue
				}
				age := x.age
				if age >= 0 {
					age++
				} else if fault&(1<<a) != 0 {
					age = 0
				}
				for b := 0; b < m.n; b++ {
					if m.goTo[x.b][s]&^fault&(1<<b) != 0 {
						add(node{a, b, age}, i, s)
					}
				}
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"found": false, "word": nil, "fault_trace": nil, "fault_free_trace": nil})
}
func f102Homing(ctx context.Context, in al.Inputs) (any, error) {
	if e := f102One(in, 2); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	next, ok := in["next"].([]any)
	out, p := in["outputs"].([]any)
	if !ok || !p || len(next) == 0 || len(out) != len(next) {
		return nil, al.Reject(al.Invalid)
	}
	if len(next) > 8 {
		return nil, al.Reject(al.Limit)
	}
	n := len(next)
	row, ok := next[0].([]any)
	if !ok || len(row) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(row) > 6 {
		return nil, al.Reject(al.Limit)
	}
	k := len(row)
	N, O := make([][]int64, n), make([][]int64, n)
	for i := 0; i < n; i++ {
		var e error
		N[i], e = r80Ints(ctx, next[i], k, k)
		if e != nil {
			return nil, e
		}
		O[i], e = r80Ints(ctx, out[i], k, k)
		if e != nil {
			return nil, e
		}
		for _, v := range N[i] {
			if v < 0 || v >= int64(n) {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	// bit index is a*n+b, only a<b; n<=8.
	var initial uint64
	for a := 0; a < n; a++ {
		for b := a + 1; b < n; b++ {
			initial |= 1 << uint(a*n+b)
		}
	}
	q := []uint64{initial}
	tr := []f102Track{{-1, -1}}
	seen := map[uint64]bool{initial: true}
	for i := 0; i < len(q); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if q[i] == 0 {
			_, word := f102Trace(tr, i, func(j int) int { return j })
			return wave12Finish(ctx, al.Inputs{"found": true, "word": word})
		}
		for s := 0; s < k; s++ {
			var x uint64
			for mask := q[i]; mask != 0; mask &= mask - 1 {
				j := bits.TrailingZeros64(mask)
				a, b := j/n, j%n
				if O[a][s] != O[b][s] {
					continue
				}
				u, v := N[a][s], N[b][s]
				if u == v {
					continue
				}
				if u > v {
					u, v = v, u
				}
				x |= 1 << uint(u*int64(n)+v)
			}
			if seen[x] {
				continue
			}
			if len(q) >= f102Cap {
				return nil, al.Reject(al.Limit)
			}
			seen[x] = true
			q = append(q, x)
			tr = append(tr, f102Track{i, s})
		}
	}
	return wave12Finish(ctx, al.Inputs{"found": false, "word": nil})
}
func f102Nonblocking(ctx context.Context, in al.Inputs) (any, error) {
	if e := f102One(in, 1); e != nil {
		return nil, e
	}
	m, e := f102Parse(ctx, in["model"], false, false, false)
	if e != nil {
		return nil, e
	}
	productive := m.accept
	for {
		old := productive
		for i := 0; i < m.n; i++ {
			for a := 0; a < m.k; a++ {
				if m.goTo[i][a]&productive != 0 {
					productive |= 1 << i
				}
			}
		}
		if old == productive {
			break
		}
	}
	q := []int{}
	tr := []f102Track{}
	seen := m.initial
	first := -1
	for i := 0; i < m.n; i++ {
		if m.initial&(1<<i) != 0 {
			q = append(q, i)
			tr = append(tr, f102Track{-1, -1})
		}
	}
	for i := 0; i < len(q); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := q[i]
		if first < 0 && productive&(1<<s) == 0 {
			first = i
		}
		for a := 0; a < m.k; a++ {
			for j := 0; j < m.n; j++ {
				if m.goTo[s][a]&^seen&(1<<j) != 0 {
					seen |= 1 << j
					q = append(q, j)
					tr = append(tr, f102Track{i, a})
				}
			}
		}
	}
	var states, word any
	if first >= 0 {
		states, word = f102Trace(tr, first, func(j int) int { return q[j] })
	}
	return wave12Finish(ctx, al.Inputs{"nonblocking": first < 0, "reachable": f102States(seen), "blocking": f102States(seen &^ productive), "witness_states": states, "witness_word": word})
}
