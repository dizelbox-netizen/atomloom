package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/bits"
	"sort"
	"strings"
	"unicode/utf8"
)

func registerKnowledgeWave110(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.audit_declared_relation_type_cardinality", Version: "1.0.0", Inputs: al.Ports{"entities": al.Records, "triples": al.Records, "schema": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: k110Schema},
		{Descriptor: al.Spec{Name: "records.join_ordered_labeled_relation_paths", Version: "1.0.0", Inputs: al.Ports{"triples": al.Records, "starts": al.Array, "path": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: k110Path},
		{Descriptor: al.Spec{Name: "records.derive_declared_binary_relation_closure", Version: "1.0.0", Inputs: al.Ports{"triples": al.Records, "rules": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: k110Closure},
		{Descriptor: al.Spec{Name: "records.rewrite_declared_entity_equivalence_triples", Version: "1.0.0", Inputs: al.Ports{"triples": al.Records, "equal": al.Records, "different": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: k110Equal},
		{Descriptor: al.Spec{Name: "records.audit_declared_subclass_disjoint_type_closure", Version: "1.0.0", Inputs: al.Ports{"types": al.Records, "subclasses": al.Records, "disjoint": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: k110Types},
		{Descriptor: al.Spec{Name: "records.audit_temporal_exclusive_relation_fact_conflicts_int", Version: "1.0.0", Inputs: al.Ports{"facts": al.Records, "exclusive_predicates": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: k110Temporal},
		{Descriptor: al.Spec{Name: "records.enumerate_minimal_relation_fact_supports", Version: "1.0.0", Inputs: al.Ports{"triples": al.Records, "rules": al.Records, "target": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: k110Supports},
		{Descriptor: al.Spec{Name: "records.find_deletion_minimal_relation_inconsistency_core", Version: "1.0.0", Inputs: al.Ports{"triples": al.Records, "rules": al.Records, "forbidden": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: k110Core},
		{Descriptor: al.Spec{Name: "records.minimum_relation_fact_deletion_repair", Version: "1.0.0", Inputs: al.Ports{"triples": al.Records, "rules": al.Records, "forbidden": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: k110Repair},
		{Descriptor: al.Spec{Name: "records.join_conjunctive_relation_patterns", Version: "1.0.0", Inputs: al.Ports{"triples": al.Records, "patterns": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: k110Join},
		{Descriptor: al.Spec{Name: "records.find_conjunctive_pattern_homomorphism", Version: "1.0.0", Inputs: al.Ports{"source": al.Records, "target": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: k110Homomorphism},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func k110Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func k110Label(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\ufffd') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func k110Arr(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func k110Keys[T any](m map[string]T) []string {
	o := make([]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}
func k110Labels(v any, lo, hi int) ([]string, error) {
	a, e := k110Arr(v, lo, hi)
	if e != nil {
		return nil, e
	}
	o := []string{}
	seen := map[string]bool{}
	for _, z := range a {
		s, e := k110Label(z)
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Invalid)
		}
		seen[s] = true
		o = append(o, s)
	}
	return o, nil
}

type k110Triple struct{ s, p, o string }

func k110T(v any) (k110Triple, error) {
	var t k110Triple
	r, ok := v.(al.Inputs)
	if !ok || len(r) != 3 {
		return t, al.Reject(al.Invalid)
	}
	var e error
	t.s, e = k110Label(r["subject"])
	if e != nil {
		return t, e
	}
	t.p, e = k110Label(r["predicate"])
	if e != nil {
		return t, e
	}
	t.o, e = k110Label(r["object"])
	return t, e
}
func k110Wire(t k110Triple) al.Inputs {
	return al.Inputs{"subject": t.s, "predicate": t.p, "object": t.o}
}
func k110Less(a, b k110Triple) bool {
	return a.s < b.s || a.s == b.s && (a.p < b.p || a.p == b.p && a.o < b.o)
}
func k110Sorted[T any](m map[k110Triple]T) []k110Triple {
	o := make([]k110Triple, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Slice(o, func(i, j int) bool { return k110Less(o[i], o[j]) })
	return o
}
func k110Triples(ctx context.Context, v any, max int) ([]k110Triple, error) {
	raw, e := k110Arr(v, 0, max)
	if e != nil {
		return nil, e
	}
	o := []k110Triple{}
	seen := map[k110Triple]bool{}
	for _, z := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		t, e := k110T(z)
		if e != nil {
			return nil, e
		}
		if seen[t] {
			return nil, al.Reject(al.Invalid)
		}
		seen[t] = true
		o = append(o, t)
	}
	return o, nil
}
func k110Schema(ctx context.Context, in al.Inputs) (any, error) {
	if e := k110Start(ctx, in, 3); e != nil {
		return nil, e
	}
	ts, e := k110Triples(ctx, in["triples"], 128)
	if e != nil {
		return nil, e
	}
	raw, e := k110Arr(in["entities"], 1, 64)
	if e != nil {
		return nil, e
	}
	rs, e := k110Arr(in["schema"], 1, 32)
	if e != nil {
		return nil, e
	}
	types := map[string]map[string]bool{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := k110Label(r["id"])
		if e != nil {
			return nil, e
		}
		if _, ok = types[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		a, e := k110Labels(r["types"], 0, 16)
		if e != nil {
			return nil, e
		}
		m := map[string]bool{}
		for _, t := range a {
			m[t] = true
		}
		types[id] = m
	}
	type rule struct {
		domain, rangeType string
		min, max          int64
	}
	rules := map[string]rule{}
	for _, z := range rs {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		p, e := k110Label(r["predicate"])
		if e != nil {
			return nil, e
		}
		d, e := k110Label(r["domain"])
		if e != nil {
			return nil, e
		}
		a, e := k110Label(r["range"])
		if e != nil {
			return nil, e
		}
		lo, x := r["min_out"].(int64)
		hi, y := r["max_out"].(int64)
		if !x || !y || lo < 0 || hi < lo || hi > 128 {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok = rules[p]; ok {
			return nil, al.Reject(al.Invalid)
		}
		rules[p] = rule{d, a, lo, hi}
	}
	violations := []any{}
	counts := map[[2]string]int64{}
	for i, t := range ts {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := rules[t.p]
		if !ok {
			violations = append(violations, al.Inputs{"ordinal": int64(i), "reason": "undeclared_predicate"})
			continue
		}
		counts[[2]string{t.s, t.p}]++
		if _, ok := types[t.s]; !ok {
			violations = append(violations, al.Inputs{"ordinal": int64(i), "reason": "missing_subject"})
		} else if !types[t.s][r.domain] {
			violations = append(violations, al.Inputs{"ordinal": int64(i), "reason": "domain"})
		}
		if _, ok := types[t.o]; !ok {
			violations = append(violations, al.Inputs{"ordinal": int64(i), "reason": "missing_object"})
		} else if !types[t.o][r.rangeType] {
			violations = append(violations, al.Inputs{"ordinal": int64(i), "reason": "range"})
		}
	}
	rows := []any{}
	valid := len(violations) == 0
	for _, id := range k110Keys(types) {
		for _, p := range k110Keys(rules) {
			r := rules[p]
			if !types[id][r.domain] {
				continue
			}
			n := counts[[2]string{id, p}]
			ok := n >= r.min && n <= r.max
			if !ok {
				valid = false
			}
			rows = append(rows, al.Inputs{"entity": id, "predicate": p, "count": n, "valid": ok})
		}
	}
	return wave12Finish(ctx, al.Inputs{"valid": valid, "triple_violations": violations, "cardinalities": rows})
}
func k110Path(ctx context.Context, in al.Inputs) (any, error) {
	if e := k110Start(ctx, in, 3); e != nil {
		return nil, e
	}
	ts, e := k110Triples(ctx, in["triples"], 128)
	if e != nil {
		return nil, e
	}
	starts, e := k110Labels(in["starts"], 0, 64)
	if e != nil {
		return nil, e
	}
	sort.Strings(starts)
	raw, e := k110Arr(in["path"], 1, 8)
	if e != nil {
		return nil, e
	}
	type step struct {
		p   string
		rev bool
	}
	ps := []step{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		p, e := k110Label(r["predicate"])
		if e != nil {
			return nil, e
		}
		v, ok := r["reverse"].(bool)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		ps = append(ps, step{p, v})
	}
	out := []any{}
	budget := 0
	var dfs func(string, int, []string, []int) error
	dfs = func(node string, i int, path []string, w []int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		budget++
		if budget > 250000 {
			return al.Reject(al.Limit)
		}
		if i == len(ps) {
			if len(out) >= 4096 {
				return al.Reject(al.Limit)
			}
			out = append(out, al.Inputs{"nodes": append([]string{}, path...), "triples": append([]int{}, w...)})
			return nil
		}
		s := ps[i]
		for j, t := range ts {
			if t.p != s.p {
				continue
			}
			a, b := t.s, t.o
			if s.rev {
				a, b = b, a
			}
			if a != node {
				continue
			}
			if e := dfs(b, i+1, append(path, b), append(w, j)); e != nil {
				return e
			}
		}
		return nil
	}
	for _, s := range starts {
		if e = dfs(s, 0, []string{s}, []int{}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, al.Inputs{"paths": out})
}

type k110Rule struct{ id, kind, left, right, out string }

func k110Rules(v any) ([]k110Rule, error) {
	raw, e := k110Arr(v, 0, 16)
	if e != nil {
		return nil, e
	}
	o := []k110Rule{}
	seen := map[string]bool{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := k110Label(r["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		kind, ok := r["kind"].(string)
		if !ok || kind != "copy" && kind != "inverse" && kind != "compose" {
			return nil, al.Reject(al.Invalid)
		}
		l, e := k110Label(r["left"])
		if e != nil {
			return nil, e
		}
		out, e := k110Label(r["output"])
		if e != nil {
			return nil, e
		}
		right, ok := r["right"].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if kind == "compose" {
			if _, e = k110Label(right); e != nil {
				return nil, e
			}
		} else if right != "" {
			return nil, al.Reject(al.Invalid)
		}
		o = append(o, k110Rule{id, kind, l, right, out})
	}
	sort.Slice(o, func(i, j int) bool { return o[i].id < o[j].id })
	return o, nil
}

type k110Proof struct {
	round    int
	rule     string
	premises []k110Triple
}

func k110Derive(ctx context.Context, base []k110Triple, rules []k110Rule, budget *int) (map[k110Triple]k110Proof, error) {
	known := map[k110Triple]k110Proof{}
	for _, t := range base {
		known[t] = k110Proof{}
	}
	tick := func() error {
		*budget++
		if *budget > 2000000 {
			return al.Reject(al.Limit)
		}
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		return nil
	}
	for round := 1; ; round++ {
		if e := tick(); e != nil {
			return nil, e
		}
		sorted := k110Sorted(known)
		by := map[string][]k110Triple{}
		for _, t := range sorted {
			by[t.p] = append(by[t.p], t)
		}
		next := map[k110Triple]k110Proof{}
		add := func(t k110Triple, r k110Rule, p []k110Triple) {
			if _, ok := known[t]; ok {
				return
			}
			if _, ok := next[t]; !ok {
				next[t] = k110Proof{round, r.id, p}
			}
		}
		for _, r := range rules {
			for _, a := range by[r.left] {
				if e := tick(); e != nil {
					return nil, e
				}
				switch r.kind {
				case "copy":
					add(k110Triple{a.s, r.out, a.o}, r, []k110Triple{a})
				case "inverse":
					add(k110Triple{a.o, r.out, a.s}, r, []k110Triple{a})
				case "compose":
					for _, b := range by[r.right] {
						if e := tick(); e != nil {
							return nil, e
						}
						if a.o == b.s {
							add(k110Triple{a.s, r.out, b.o}, r, []k110Triple{a, b})
						}
					}
				}
				if len(next)+len(known) > 256 {
					return nil, al.Reject(al.Limit)
				}
			}
		}
		if len(next) == 0 {
			return known, nil
		}
		if round > 64 {
			return nil, al.Reject(al.Limit)
		}
		for t, p := range next {
			known[t] = p
		}
	}
}
func k110Closure(ctx context.Context, in al.Inputs) (any, error) {
	if e := k110Start(ctx, in, 2); e != nil {
		return nil, e
	}
	ts, e := k110Triples(ctx, in["triples"], 128)
	if e != nil {
		return nil, e
	}
	r, e := k110Rules(in["rules"])
	if e != nil {
		return nil, e
	}
	budget := 0
	m, e := k110Derive(ctx, ts, r, &budget)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, t := range k110Sorted(m) {
		p := m[t]
		var rule any
		if p.round > 0 {
			rule = p.rule
		}
		premises := []any{}
		for _, x := range p.premises {
			premises = append(premises, k110Wire(x))
		}
		out = append(out, al.Inputs{"triple": k110Wire(t), "round": int64(p.round), "rule": rule, "premises": premises})
	}
	return wave12Finish(ctx, al.Inputs{"facts": out})
}
func k110Pairs(v any, max int) ([][2]string, error) {
	raw, e := k110Arr(v, 0, max)
	if e != nil {
		return nil, e
	}
	o := [][2]string{}
	seen := map[[2]string]bool{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := k110Label(r["left"])
		if e != nil {
			return nil, e
		}
		b, e := k110Label(r["right"])
		if e != nil {
			return nil, e
		}
		if a > b {
			a, b = b, a
		}
		k := [2]string{a, b}
		if seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		o = append(o, k)
	}
	return o, nil
}
func k110Equal(ctx context.Context, in al.Inputs) (any, error) {
	if e := k110Start(ctx, in, 3); e != nil {
		return nil, e
	}
	ts, e := k110Triples(ctx, in["triples"], 128)
	if e != nil {
		return nil, e
	}
	equal, e := k110Pairs(in["equal"], 128)
	if e != nil {
		return nil, e
	}
	different, e := k110Pairs(in["different"], 128)
	if e != nil {
		return nil, e
	}
	parent := map[string]string{}
	for _, t := range ts {
		parent[t.s] = t.s
		parent[t.o] = t.o
	}
	for _, ps := range [][][2]string{equal, different} {
		for _, p := range ps {
			parent[p[0]] = p[0]
			parent[p[1]] = p[1]
		}
	}
	find := func(s string) string {
		for parent[s] != s {
			s = parent[s]
		}
		return s
	}
	for _, p := range equal {
		a, b := find(p[0]), find(p[1])
		if a > b {
			a, b = b, a
		}
		parent[b] = a
	}
	groups := map[string][]string{}
	for _, s := range k110Keys(parent) {
		r := find(s)
		groups[r] = append(groups[r], s)
	}
	classes := []any{}
	for _, r := range k110Keys(groups) {
		classes = append(classes, al.Inputs{"representative": r, "members": groups[r]})
	}
	conflicts := []any{}
	for _, p := range different {
		if find(p[0]) == find(p[1]) {
			conflicts = append(conflicts, al.Inputs{"left": p[0], "right": p[1]})
		}
	}
	m := map[k110Triple][]int{}
	for i, t := range ts {
		k := k110Triple{find(t.s), t.p, find(t.o)}
		m[k] = append(m[k], i)
	}
	out := []any{}
	for _, t := range k110Sorted(m) {
		out = append(out, al.Inputs{"triple": k110Wire(t), "base_ordinals": m[t]})
	}
	return wave12Finish(ctx, al.Inputs{"consistent": len(conflicts) == 0, "classes": classes, "conflicts": conflicts, "triples": out})
}
func k110Types(ctx context.Context, in al.Inputs) (any, error) {
	if e := k110Start(ctx, in, 3); e != nil {
		return nil, e
	}
	raw, e := k110Arr(in["types"], 0, 128)
	if e != nil {
		return nil, e
	}
	ss, e := k110Arr(in["subclasses"], 0, 128)
	if e != nil {
		return nil, e
	}
	dis, e := k110Pairs(in["disjoint"], 128)
	if e != nil {
		return nil, e
	}
	types := map[string]map[string]bool{}
	parents := map[string]map[string]bool{}
	all := map[string]bool{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := k110Label(r["entity"])
		if e != nil {
			return nil, e
		}
		t, e := k110Label(r["type"])
		if e != nil {
			return nil, e
		}
		if types[id] == nil {
			types[id] = map[string]bool{}
		}
		if types[id][t] {
			return nil, al.Reject(al.Invalid)
		}
		types[id][t] = true
		all[t] = true
	}
	for _, z := range ss {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		c, e := k110Label(r["child"])
		if e != nil {
			return nil, e
		}
		p, e := k110Label(r["parent"])
		if e != nil {
			return nil, e
		}
		if parents[c] == nil {
			parents[c] = map[string]bool{}
		}
		if parents[c][p] {
			return nil, al.Reject(al.Invalid)
		}
		parents[c][p] = true
		all[c] = true
		all[p] = true
	}
	for _, p := range dis {
		if p[0] == p[1] {
			return nil, al.Reject(al.Invalid)
		}
		all[p[0]] = true
		all[p[1]] = true
	}
	if len(all) > 64 {
		return nil, al.Reject(al.Limit)
	}
	out, violations := []any{}, []any{}
	for _, id := range k110Keys(types) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		paths := map[string][]string{}
		q := k110Keys(types[id])
		for _, t := range q {
			paths[t] = []string{t}
		}
		for i := 0; i < len(q); i++ {
			t := q[i]
			for _, p := range k110Keys(parents[t]) {
				if _, ok := paths[p]; ok {
					continue
				}
				paths[p] = append(append([]string{}, paths[t]...), p)
				q = append(q, p)
			}
		}
		rows := []any{}
		for _, t := range k110Keys(paths) {
			rows = append(rows, al.Inputs{"type": t, "path": paths[t]})
		}
		out = append(out, al.Inputs{"entity": id, "types": rows})
		for _, p := range dis {
			a, x := paths[p[0]]
			b, y := paths[p[1]]
			if x && y {
				violations = append(violations, al.Inputs{"entity": id, "left": p[0], "right": p[1], "left_path": a, "right_path": b})
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"consistent": len(violations) == 0, "entities": out, "violations": violations})
}
func k110Temporal(ctx context.Context, in al.Inputs) (any, error) {
	if e := k110Start(ctx, in, 2); e != nil {
		return nil, e
	}
	raw, e := k110Arr(in["facts"], 0, 128)
	if e != nil {
		return nil, e
	}
	ps, e := k110Labels(in["exclusive_predicates"], 0, 32)
	if e != nil {
		return nil, e
	}
	exclusive := map[string]bool{}
	for _, p := range ps {
		exclusive[p] = true
	}
	type fact struct {
		t          k110Triple
		start, end int64
		source     string
	}
	facts := []fact{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 6 {
			return nil, al.Reject(al.Invalid)
		}
		t, e := k110T(al.Inputs{"subject": r["subject"], "predicate": r["predicate"], "object": r["object"]})
		if e != nil {
			return nil, e
		}
		a, p := r["start"].(int64)
		b, q := r["end"].(int64)
		source, e := k110Label(r["source"])
		if e != nil {
			return nil, e
		}
		if !p || !q || a >= b {
			return nil, al.Reject(al.Invalid)
		}
		facts = append(facts, fact{t, a, b, source})
	}
	out := []any{}
	for i, a := range facts {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !exclusive[a.t.p] {
			continue
		}
		for j := i + 1; j < len(facts); j++ {
			b := facts[j]
			if a.t.s != b.t.s || a.t.p != b.t.p || a.t.o == b.t.o {
				continue
			}
			lo, hi := a.start, a.end
			if b.start > lo {
				lo = b.start
			}
			if b.end < hi {
				hi = b.end
			}
			if lo < hi {
				out = append(out, al.Inputs{"left": int64(i), "right": int64(j), "start": lo, "end": hi, "left_source": a.source, "right_source": b.source})
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"consistent": len(out) == 0, "conflicts": out})
}
func k110Subset(ts []k110Triple, mask int) []k110Triple {
	o := []k110Triple{}
	for i, t := range ts {
		if mask&(1<<i) != 0 {
			o = append(o, t)
		}
	}
	return o
}
func k110Ordinals(n, mask int) []int {
	o := []int{}
	for i := 0; i < n; i++ {
		if mask&(1<<i) != 0 {
			o = append(o, i)
		}
	}
	return o
}
func k110Supports(ctx context.Context, in al.Inputs) (any, error) {
	if e := k110Start(ctx, in, 3); e != nil {
		return nil, e
	}
	ts, e := k110Triples(ctx, in["triples"], 12)
	if e != nil {
		return nil, e
	}
	rules, e := k110Rules(in["rules"])
	if e != nil {
		return nil, e
	}
	target, e := k110T(in["target"])
	if e != nil {
		return nil, e
	}
	supports := []int{}
	rows := []any{}
	budget := 0
	for k := 0; k <= len(ts); k++ {
		for mask := 0; mask < 1<<len(ts); mask++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if bits.OnesCount(uint(mask)) != k {
				continue
			}
			skip := false
			for _, s := range supports {
				if mask&s == s {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
			m, e := k110Derive(ctx, k110Subset(ts, mask), rules, &budget)
			if e != nil {
				return nil, e
			}
			if _, ok := m[target]; ok {
				supports = append(supports, mask)
				rows = append(rows, k110Ordinals(len(ts), mask))
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"found": len(rows) > 0, "supports": rows})
}
func k110Violates(ctx context.Context, ts []k110Triple, rules []k110Rule, forbidden []k110Triple, budget *int) ([]any, error) {
	m, e := k110Derive(ctx, ts, rules, budget)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, t := range forbidden {
		if _, ok := m[t]; ok {
			out = append(out, k110Wire(t))
		}
	}
	return out, nil
}
func k110RepairInput(ctx context.Context, in al.Inputs) ([]k110Triple, []k110Rule, []k110Triple, error) {
	if e := k110Start(ctx, in, 3); e != nil {
		return nil, nil, nil, e
	}
	ts, e := k110Triples(ctx, in["triples"], 12)
	if e != nil {
		return nil, nil, nil, e
	}
	r, e := k110Rules(in["rules"])
	if e != nil {
		return nil, nil, nil, e
	}
	f, e := k110Triples(ctx, in["forbidden"], 32)
	if e != nil {
		return nil, nil, nil, e
	}
	if len(f) == 0 {
		return nil, nil, nil, al.Reject(al.Invalid)
	}
	sort.Slice(f, func(i, j int) bool { return k110Less(f[i], f[j]) })
	return ts, r, f, nil
}
func k110Core(ctx context.Context, in al.Inputs) (any, error) {
	ts, r, f, e := k110RepairInput(ctx, in)
	if e != nil {
		return nil, e
	}
	all := (1 << len(ts)) - 1
	mask := all
	budget := 0
	v, e := k110Violates(ctx, ts, r, f, &budget)
	if e != nil {
		return nil, e
	}
	if len(v) == 0 {
		return wave12Finish(ctx, al.Inputs{"consistent": true, "core": []int{}, "violated": []any{}})
	}
	for i := range ts {
		q := mask &^ (1 << i)
		v, e = k110Violates(ctx, k110Subset(ts, q), r, f, &budget)
		if e != nil {
			return nil, e
		}
		if len(v) > 0 {
			mask = q
		}
	}
	v, e = k110Violates(ctx, k110Subset(ts, mask), r, f, &budget)
	if e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"consistent": false, "core": k110Ordinals(len(ts), mask), "violated": v})
}
func k110Repair(ctx context.Context, in al.Inputs) (any, error) {
	ts, r, f, e := k110RepairInput(ctx, in)
	if e != nil {
		return nil, e
	}
	all := (1 << len(ts)) - 1
	budget := 0
	for k := 0; k <= len(ts); k++ {
		for mask := 0; mask <= all; mask++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if bits.OnesCount(uint(mask)) != k {
				continue
			}
			v, e := k110Violates(ctx, k110Subset(ts, all&^mask), r, f, &budget)
			if e != nil {
				return nil, e
			}
			if len(v) == 0 {
				return wave12Finish(ctx, al.Inputs{"removed": k110Ordinals(len(ts), mask), "retained": k110Ordinals(len(ts), all&^mask), "deletion_count": int64(k)})
			}
		}
	}
	return nil, al.Reject(al.Conflict)
}

type k110Term struct {
	variable bool
	name     string
}
type k110Pattern struct {
	s, o k110Term
	p    string
}

func k110TermParse(v any) (k110Term, error) {
	r, ok := v.(al.Inputs)
	if !ok || len(r) != 1 {
		return k110Term{}, al.Reject(al.Invalid)
	}
	if x, ok := r["var"]; ok {
		s, e := k110Label(x)
		return k110Term{true, s}, e
	}
	s, e := k110Label(r["const"])
	return k110Term{false, s}, e
}
func k110Patterns(v any) ([]k110Pattern, error) {
	raw, e := k110Arr(v, 1, 8)
	if e != nil {
		return nil, e
	}
	o := []k110Pattern{}
	vars := map[string]bool{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := k110TermParse(r["subject"])
		if e != nil {
			return nil, e
		}
		b, e := k110TermParse(r["object"])
		if e != nil {
			return nil, e
		}
		p, e := k110Label(r["predicate"])
		if e != nil {
			return nil, e
		}
		if a.variable {
			vars[a.name] = true
		}
		if b.variable {
			vars[b.name] = true
		}
		o = append(o, k110Pattern{a, b, p})
	}
	if len(vars) > 8 {
		return nil, al.Reject(al.Limit)
	}
	return o, nil
}
func k110Unify(term, value k110Term, bindings map[string]k110Term) bool {
	if !term.variable {
		return term == value
	}
	v, ok := bindings[term.name]
	if ok {
		return v == value
	}
	bindings[term.name] = value
	return true
}
func k110Copy(m map[string]k110Term) map[string]k110Term {
	o := map[string]k110Term{}
	for k, v := range m {
		o[k] = v
	}
	return o
}
func k110Join(ctx context.Context, in al.Inputs) (any, error) {
	if e := k110Start(ctx, in, 2); e != nil {
		return nil, e
	}
	ts, e := k110Triples(ctx, in["triples"], 128)
	if e != nil {
		return nil, e
	}
	ps, e := k110Patterns(in["patterns"])
	if e != nil {
		return nil, e
	}
	out := []any{}
	budget := 0
	var dfs func(int, map[string]k110Term, []int) error
	dfs = func(i int, m map[string]k110Term, w []int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		budget++
		if budget > 250000 {
			return al.Reject(al.Limit)
		}
		if i == len(ps) {
			if len(out) >= 4096 {
				return al.Reject(al.Limit)
			}
			bindings := al.Inputs{}
			for k, v := range m {
				bindings[k] = v.name
			}
			out = append(out, al.Inputs{"bindings": bindings, "triple_ordinals": append([]int{}, w...)})
			return nil
		}
		p := ps[i]
		for j, t := range ts {
			if t.p != p.p {
				continue
			}
			x := k110Copy(m)
			if !k110Unify(p.s, k110Term{false, t.s}, x) || !k110Unify(p.o, k110Term{false, t.o}, x) {
				continue
			}
			if e := dfs(i+1, x, append(w, j)); e != nil {
				return e
			}
		}
		return nil
	}
	if e = dfs(0, map[string]k110Term{}, nil); e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"matches": out})
}
func k110Homomorphism(ctx context.Context, in al.Inputs) (any, error) {
	if e := k110Start(ctx, in, 2); e != nil {
		return nil, e
	}
	src, e := k110Patterns(in["source"])
	if e != nil {
		return nil, e
	}
	target, e := k110Patterns(in["target"])
	if e != nil {
		return nil, e
	}
	var witness []int
	var bindings al.Inputs
	budget := 0
	var dfs func(int, map[string]k110Term, []int) (bool, error)
	dfs = func(i int, m map[string]k110Term, w []int) (bool, error) {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		budget++
		if budget > 250000 {
			return false, al.Reject(al.Limit)
		}
		if i == len(src) {
			witness = append([]int{}, w...)
			bindings = al.Inputs{}
			for k, v := range m {
				f := "const"
				if v.variable {
					f = "var"
				}
				bindings[k] = al.Inputs{f: v.name}
			}
			return true, nil
		}
		p := src[i]
		for j, t := range target {
			if p.p != t.p {
				continue
			}
			x := k110Copy(m)
			if !k110Unify(p.s, t.s, x) || !k110Unify(p.o, t.o, x) {
				continue
			}
			ok, e := dfs(i+1, x, append(w, j))
			if ok || e != nil {
				return ok, e
			}
		}
		return false, nil
	}
	ok, e := dfs(0, map[string]k110Term{}, nil)
	if e != nil {
		return nil, e
	}
	var b any
	if ok {
		b = bindings
	}
	return wave12Finish(ctx, al.Inputs{"found": ok, "mapping": b, "target_patterns": witness})
}
