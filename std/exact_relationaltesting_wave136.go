package std

import (
	"context"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

func registerRelationalTestingWave136(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"logic.minimum_homomorphic_conjunctive_query_core_int", al.Ports{"model": al.Object, "query": al.Object}, q136Core},
		{"sql.minimum_bounded_bag_conjunctive_counterexample_int", al.Ports{"model": al.Object, "left": al.Object, "right": al.Object, "multiplicity_cap": al.Int, "constraints": al.Records}, q136Counter},
		{"sql.finite_view_determinacy_counterexample_int", al.Ports{"model": al.Object, "views": al.Array, "target": al.Object, "constraints": al.Records}, q136Determinacy},
		{"records.minimum_cost_fd_inclusion_tuple_repair_int", al.Ports{"model": al.Object, "present": al.Array, "costs": al.Array, "constraints": al.Records}, q136Repair},
		{"schema.minimum_finite_dependency_implication_counterexample_int", al.Ports{"model": al.Object, "premises": al.Records, "conclusion": al.Object}, q136Implication},
		{"schema.bounded_restricted_inclusion_fd_chase_int", al.Ports{"arities": al.Array, "facts": al.Records, "constraints": al.Records, "max_steps": al.Int}, q136Chase},
		{"sql.minimum_finite_conjunctive_view_update_int", al.Ports{"model": al.Object, "present": al.Array, "costs": al.Array, "query": al.Object, "desired": al.Array, "constraints": al.Records}, q136ViewUpdate},
		{"records.finite_positive_query_tuple_contingency_int", al.Ports{"model": al.Object, "present": al.Array, "query": al.Object, "answer": al.Array, "target_tuple": al.Int}, q136Responsibility},
		{"records.minimal_missing_conjunctive_answer_tuple_supports_int", al.Ports{"model": al.Object, "present": al.Array, "query": al.Object, "answer": al.Array}, q136WhyNot},
		{"design.minimum_finite_conjunctive_mutation_database_suite_int", al.Ports{"model": al.Object, "reference": al.Object, "mutants": al.Array, "constraints": al.Records}, q136Mutation},
		{"records.certain_possible_conjunctive_answers_maximal_fd_repairs_int", al.Ports{"model": al.Object, "present": al.Array, "query": al.Object, "constraints": al.Records}, q136Certain},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func q136Start(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func q136N(v any, lo, hi int64) (int, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return int(x), nil
}
func q136A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func q136Ints(v any, lo, hi int, min, max int64) ([]int, error) {
	a, e := q136A(v, lo, hi)
	if e != nil {
		return nil, e
	}
	o := make([]int, len(a))
	for i, x := range a {
		o[i], e = q136N(x, min, max)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func q136Row(v any, keys ...string) (al.Inputs, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return m, nil
}
func q136Wire(a []int) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = int64(x)
	}
	return o
}
func q136Mask(mask, n int) []any {
	o := []any{}
	for i := 0; i < n; i++ {
		if mask&(1<<uint(i)) != 0 {
			o = append(o, int64(i))
		}
	}
	return o
}
func q136Bits(n int) int {
	k := 0
	for n != 0 {
		n &= n - 1
		k++
	}
	return k
}

type q136Fact struct {
	rel int
	v   []int
}
type q136Model struct {
	domain  int
	arities []int
	facts   []q136Fact
	index   map[string]int
}

func q136FactKey(r int, v []int) string { return fmt.Sprint(r, ":", v) }
func q136ModelParse(v any) (q136Model, error) {
	var m q136Model
	r, e := q136Row(v, "domain", "arities", "tuples")
	if e != nil {
		return m, e
	}
	m.domain, e = q136N(r["domain"], 1, 4)
	if e != nil {
		return m, e
	}
	m.arities, e = q136Ints(r["arities"], 1, 4, 1, 4)
	if e != nil {
		return m, e
	}
	a, e := q136A(r["tuples"], 0, 12)
	if e != nil {
		return m, e
	}
	m.index = map[string]int{}
	for _, x := range a {
		q, e := q136Row(x, "relation", "values")
		if e != nil {
			return m, e
		}
		rel, e := q136N(q["relation"], 0, int64(len(m.arities)-1))
		if e != nil {
			return m, e
		}
		v, e := q136Ints(q["values"], m.arities[rel], m.arities[rel], 0, int64(m.domain-1))
		if e != nil {
			return m, e
		}
		k := q136FactKey(rel, v)
		if _, ok := m.index[k]; ok {
			return m, al.Reject(al.Invalid)
		}
		m.index[k] = len(m.facts)
		m.facts = append(m.facts, q136Fact{rel, v})
	}
	return m, nil
}

type q136Query struct {
	n     int
	atoms []q136Fact
	head  []int
}

func q136QueryParse(m q136Model, v any) (q136Query, error) {
	var q q136Query
	r, e := q136Row(v, "variables", "atoms", "head")
	if e != nil {
		return q, e
	}
	q.n, e = q136N(r["variables"], 0, 6)
	if e != nil {
		return q, e
	}
	a, e := q136A(r["atoms"], 1, 8)
	if e != nil {
		return q, e
	}
	used := make([]bool, q.n)
	for _, x := range a {
		r, e := q136Row(x, "relation", "args")
		if e != nil {
			return q, e
		}
		rel, e := q136N(r["relation"], 0, int64(len(m.arities)-1))
		if e != nil {
			return q, e
		}
		args, e := q136Ints(r["args"], m.arities[rel], m.arities[rel], -int64(m.domain), int64(q.n-1))
		if e != nil {
			return q, e
		}
		for _, x := range args {
			if x >= 0 {
				used[x] = true
			}
		}
		q.atoms = append(q.atoms, q136Fact{rel, args})
	}
	for _, ok := range used {
		if !ok {
			return q, al.Reject(al.Invalid)
		}
	}
	q.head, e = q136Ints(r["head"], 0, 4, -int64(m.domain), int64(q.n-1))
	return q, e
}

type q136Derivation struct {
	key    string
	facts  []int
	answer []int
}

func q136Derive(c context.Context, m q136Model, q q136Query, work *int) ([]q136Derivation, error) {
	out := []q136Derivation{}
	val := func(t int, v []int) int {
		if t < 0 {
			return -t - 1
		}
		return v[t]
	}
	var walk func([]int) error
	walk = func(v []int) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		*work++
		if *work > 200000 {
			return al.Reject(al.Limit)
		}
		if len(v) == q.n {
			ids := []int{}
			for _, a := range q.atoms {
				xs := []int{}
				for _, t := range a.v {
					xs = append(xs, val(t, v))
				}
				i, ok := m.index[q136FactKey(a.rel, xs)]
				if !ok {
					return nil
				}
				ids = append(ids, i)
			}
			h := []int{}
			for _, t := range q.head {
				h = append(h, val(t, v))
			}
			out = append(out, q136Derivation{fmt.Sprint(h), ids, h})
			return nil
		}
		for i := 0; i < m.domain; i++ {
			if e := walk(append(v, i)); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(nil); e != nil {
		return nil, e
	}
	return out, nil
}

type q136Result struct {
	answer []int
	count  int64
}

func q136Eval(ds []q136Derivation, counts []int, bag bool, work *int) (map[string]q136Result, error) {
	out := map[string]q136Result{}
	for _, d := range ds {
		*work++
		if *work > 2000000 {
			return nil, al.Reject(al.Limit)
		}
		n := int64(1)
		for _, i := range d.facts {
			n *= int64(counts[i])
			if n == 0 {
				break
			}
		}
		if n == 0 {
			continue
		}
		if bag {
			n += out[d.key].count
		} else {
			n = 1
		}
		out[d.key] = q136Result{d.answer, n}
	}
	return out, nil
}
func q136Rows(a map[string]q136Result) []any {
	keys := []string{}
	for k := range a {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	o := []any{}
	for _, k := range keys {
		v := a[k]
		o = append(o, map[string]any{"values": q136Wire(v.answer), "count": v.count})
	}
	return o
}
func q136Signature(a map[string]q136Result) string {
	ks := []string{}
	for k := range a {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	var b strings.Builder
	for _, k := range ks {
		b.WriteString(k)
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(a[k].count, 10))
		b.WriteByte(';')
	}
	return b.String()
}
func q136Counts(mask, n int) []int {
	o := make([]int, n)
	for i := range o {
		if mask&(1<<uint(i)) != 0 {
			o[i] = 1
		}
	}
	return o
}
func q136Present(v any, n int) (int, error) {
	a, e := q136Ints(v, 0, n, 0, int64(n-1))
	if e != nil {
		return 0, e
	}
	mask := 0
	for _, i := range a {
		if mask&(1<<uint(i)) != 0 {
			return 0, al.Reject(al.Invalid)
		}
		mask |= 1 << uint(i)
	}
	return mask, nil
}

type q136Constraint struct {
	kind     string
	from, to int
	lhs, rhs []int
}

func q136ConstraintParse(ar []int, v any) (q136Constraint, error) {
	var q q136Constraint
	r, ok := v.(al.Inputs)
	if !ok {
		return q, al.Reject(al.Invalid)
	}
	q.kind, ok = r["kind"].(string)
	if !ok {
		return q, al.Reject(al.Invalid)
	}
	var e error
	switch q.kind {
	case "fd":
		if _, e = q136Row(v, "kind", "relation", "lhs", "rhs"); e != nil {
			return q, e
		}
		q.from, e = q136N(r["relation"], 0, int64(len(ar)-1))
		if e != nil {
			return q, e
		}
		q.to = q.from
	case "ind":
		if _, e = q136Row(v, "kind", "from", "to", "lhs", "rhs"); e != nil {
			return q, e
		}
		q.from, e = q136N(r["from"], 0, int64(len(ar)-1))
		if e != nil {
			return q, e
		}
		q.to, e = q136N(r["to"], 0, int64(len(ar)-1))
		if e != nil {
			return q, e
		}
	default:
		return q, al.Reject(al.Invalid)
	}
	lo := 0
	if q.kind == "ind" {
		lo = 1
	}
	q.lhs, e = q136Ints(r["lhs"], lo, ar[q.from], 0, int64(ar[q.from]-1))
	if e != nil {
		return q, e
	}
	l, h := 1, ar[q.to]
	if q.kind == "ind" {
		l, h = len(q.lhs), len(q.lhs)
	}
	q.rhs, e = q136Ints(r["rhs"], l, h, 0, int64(ar[q.to]-1))
	if e != nil {
		return q, e
	}
	for _, xs := range [][]int{q.lhs, q.rhs} {
		seen := map[int]bool{}
		for _, x := range xs {
			if seen[x] {
				return q, al.Reject(al.Invalid)
			}
			seen[x] = true
		}
	}
	return q, nil
}
func q136Constraints(ar []int, v any) ([]q136Constraint, error) {
	a, e := q136A(v, 0, 16)
	if e != nil {
		return nil, e
	}
	o := []q136Constraint{}
	for _, x := range a {
		q, e := q136ConstraintParse(ar, x)
		if e != nil {
			return nil, e
		}
		o = append(o, q)
	}
	return o, nil
}
func q136Eq(a, b []int, ia, ib []int) bool {
	for j, i := range ia {
		if a[i] != b[ib[j]] {
			return false
		}
	}
	return true
}
func q136OK(facts []q136Fact, mask int, cs []q136Constraint) bool {
	for _, q := range cs {
		for i, a := range facts {
			if mask&(1<<uint(i)) == 0 || a.rel != q.from {
				continue
			}
			if q.kind == "fd" {
				for j, b := range facts {
					if j > i && mask&(1<<uint(j)) != 0 && b.rel == q.from && q136Eq(a.v, b.v, q.lhs, q.lhs) && !q136Eq(a.v, b.v, q.rhs, q.rhs) {
						return false
					}
				}
			} else {
				ok := false
				for j, b := range facts {
					if mask&(1<<uint(j)) != 0 && b.rel == q.to && q136Eq(a.v, b.v, q.lhs, q.rhs) {
						ok = true
						break
					}
				}
				if !ok {
					return false
				}
			}
		}
	}
	return true
}
func q136Core(c context.Context, in al.Inputs) (any, error) {
	if e := q136Start(c, in, 2); e != nil {
		return nil, e
	}
	m, e := q136ModelParse(in["model"])
	if e != nil {
		return nil, e
	}
	q, e := q136QueryParse(m, in["query"])
	if e != nil {
		return nil, e
	}
	n := len(q.atoms)
	best := n + 1
	bm := 0
	var witness []int
	work := 0
	fixed := make([]bool, q.n)
	for _, x := range q.head {
		if x >= 0 {
			fixed[x] = true
		}
	}
	for mask := 1; mask < 1<<uint(n); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		size := q136Bits(mask)
		if size >= best {
			continue
		}
		target := []q136Fact{}
		for i, a := range q.atoms {
			if mask&(1<<uint(i)) != 0 {
				target = append(target, a)
			}
		}
		mapping := make([]int, q.n)
		for i := range mapping {
			mapping[i] = -100
			if fixed[i] {
				mapping[i] = i
			}
		}
		var search func(int, []int) ([]int, error)
		search = func(i int, mp []int) ([]int, error) {
			if c.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			work++
			if work > 200000 {
				return nil, al.Reject(al.Limit)
			}
			if i == n {
				return append([]int{}, mp...), nil
			}
			a := q.atoms[i]
			for _, b := range target {
				if a.rel != b.rel {
					continue
				}
				v := append([]int{}, mp...)
				ok := true
				for j, x := range a.v {
					y := b.v[j]
					if x < 0 {
						if x != y {
							ok = false
							break
						}
					} else if v[x] == -100 {
						v[x] = y
					} else if v[x] != y {
						ok = false
						break
					}
				}
				if ok {
					z, e := search(i+1, v)
					if e != nil {
						return nil, e
					}
					if z != nil {
						return z, nil
					}
				}
			}
			return nil, nil
		}
		z, e := search(0, mapping)
		if e != nil {
			return nil, e
		}
		if z != nil {
			best, bm, witness = size, mask, z
		}
	}
	return map[string]any{"retained_atoms": q136Mask(bm, n), "mapping": q136Wire(witness)}, nil
}
func q136Counter(c context.Context, in al.Inputs) (any, error) {
	if e := q136Start(c, in, 5); e != nil {
		return nil, e
	}
	m, e := q136ModelParse(in["model"])
	if e != nil {
		return nil, e
	}
	l, e := q136QueryParse(m, in["left"])
	if e != nil {
		return nil, e
	}
	r, e := q136QueryParse(m, in["right"])
	if e != nil {
		return nil, e
	}
	if len(l.head) != len(r.head) {
		return nil, al.Reject(al.Invalid)
	}
	cap, e := q136N(in["multiplicity_cap"], 1, 2)
	if e != nil {
		return nil, e
	}
	prod := 1
	for range m.facts {
		prod *= cap + 1
		if prod > 65536 {
			return nil, al.Reject(al.Limit)
		}
	}
	cs, e := q136Constraints(m.arities, in["constraints"])
	if e != nil {
		return nil, e
	}
	work := 0
	ld, e := q136Derive(c, m, l, &work)
	if e != nil {
		return nil, e
	}
	rd, e := q136Derive(c, m, r, &work)
	if e != nil {
		return nil, e
	}
	best := -1
	var witness []int
	var a, b map[string]q136Result
	work = 0
	var walk func([]int, int, int) error
	walk = func(v []int, total, mask int) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if best >= 0 && total >= best {
			return nil
		}
		if len(v) == len(m.facts) {
			if !q136OK(m.facts, mask, cs) {
				return nil
			}
			x, e := q136Eval(ld, v, true, &work)
			if e != nil {
				return e
			}
			y, e := q136Eval(rd, v, true, &work)
			if e != nil {
				return e
			}
			if q136Signature(x) != q136Signature(y) {
				best = total
				witness = append([]int{}, v...)
				a, b = x, y
			}
			return nil
		}
		for i := 0; i <= cap; i++ {
			k := mask
			if i > 0 {
				k |= 1 << uint(len(v))
			}
			if e := walk(append(v, i), total+i, k); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(nil, 0, 0); e != nil {
		return nil, e
	}
	if best < 0 {
		return map[string]any{"found": false, "multiplicities": nil, "total": nil, "left": nil, "right": nil}, nil
	}
	return map[string]any{"found": true, "multiplicities": q136Wire(witness), "total": int64(best), "left": q136Rows(a), "right": q136Rows(b)}, nil
}
func q136Determinacy(c context.Context, in al.Inputs) (any, error) {
	if e := q136Start(c, in, 4); e != nil {
		return nil, e
	}
	m, e := q136ModelParse(in["model"])
	if e != nil {
		return nil, e
	}
	a, e := q136A(in["views"], 1, 4)
	if e != nil {
		return nil, e
	}
	work := 0
	views := [][]q136Derivation{}
	for _, v := range a {
		q, e := q136QueryParse(m, v)
		if e != nil {
			return nil, e
		}
		d, e := q136Derive(c, m, q, &work)
		if e != nil {
			return nil, e
		}
		views = append(views, d)
	}
	q, e := q136QueryParse(m, in["target"])
	if e != nil {
		return nil, e
	}
	td, e := q136Derive(c, m, q, &work)
	if e != nil {
		return nil, e
	}
	cs, e := q136Constraints(m.arities, in["constraints"])
	if e != nil {
		return nil, e
	}
	type saved struct {
		mask   int
		target string
		rows   map[string]q136Result
	}
	seen := map[string]saved{}
	work = 0
	for mask := 0; mask < 1<<uint(len(m.facts)); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !q136OK(m.facts, mask, cs) {
			continue
		}
		counts := q136Counts(mask, len(m.facts))
		sig := []string{}
		vr := []any{}
		for _, d := range views {
			x, e := q136Eval(d, counts, false, &work)
			if e != nil {
				return nil, e
			}
			sig = append(sig, q136Signature(x))
			vr = append(vr, q136Rows(x))
		}
		v, e := q136Eval(td, counts, false, &work)
		if e != nil {
			return nil, e
		}
		key := strings.Join(sig, "|")
		s := q136Signature(v)
		if old, ok := seen[key]; ok {
			if old.target != s {
				return map[string]any{"found": true, "left": q136Mask(old.mask, len(m.facts)), "right": q136Mask(mask, len(m.facts)), "views": vr, "left_target": q136Rows(old.rows), "right_target": q136Rows(v)}, nil
			}
		} else {
			seen[key] = saved{mask, s, v}
		}
	}
	return map[string]any{"found": false, "left": nil, "right": nil, "views": nil, "left_target": nil, "right_target": nil}, nil
}
func q136Best(c context.Context, m q136Model, present int, costs []int, cs []q136Constraint, check func(int) (bool, error)) (int, int, bool, error) {
	best, bm, bc := -1, 0, 0
	n := len(m.facts)
	for mask := 0; mask < 1<<uint(n); mask++ {
		if c.Err() != nil {
			return 0, 0, false, al.Reject(al.Canceled)
		}
		delta := mask ^ present
		co := 0
		for i, x := range costs {
			if delta&(1<<uint(i)) != 0 {
				co += x
			}
		}
		size := q136Bits(delta)
		if best >= 0 && (co > best || co == best && size >= bc) {
			continue
		}
		if !q136OK(m.facts, mask, cs) {
			continue
		}
		if check != nil {
			ok, e := check(mask)
			if e != nil {
				return 0, 0, false, e
			}
			if !ok {
				continue
			}
		}
		best, bm, bc = co, mask, size
	}
	return bm, best, best >= 0, nil
}
func q136Repair(c context.Context, in al.Inputs) (any, error) {
	if e := q136Start(c, in, 4); e != nil {
		return nil, e
	}
	m, e := q136ModelParse(in["model"])
	if e != nil {
		return nil, e
	}
	p, e := q136Present(in["present"], len(m.facts))
	if e != nil {
		return nil, e
	}
	cost, e := q136Ints(in["costs"], len(m.facts), len(m.facts), 0, 1000000)
	if e != nil {
		return nil, e
	}
	cs, e := q136Constraints(m.arities, in["constraints"])
	if e != nil {
		return nil, e
	}
	v, co, ok, e := q136Best(c, m, p, cost, cs, nil)
	if e != nil {
		return nil, e
	}
	if !ok {
		return map[string]any{"found": false, "cost": nil, "selected": nil, "inserted": nil, "deleted": nil}, nil
	}
	n := len(m.facts)
	return map[string]any{"found": true, "cost": int64(co), "selected": q136Mask(v, n), "inserted": q136Mask(v&^p, n), "deleted": q136Mask(p&^v, n)}, nil
}
func q136Implication(c context.Context, in al.Inputs) (any, error) {
	if e := q136Start(c, in, 3); e != nil {
		return nil, e
	}
	m, e := q136ModelParse(in["model"])
	if e != nil {
		return nil, e
	}
	cs, e := q136Constraints(m.arities, in["premises"])
	if e != nil {
		return nil, e
	}
	q, e := q136ConstraintParse(m.arities, in["conclusion"])
	if e != nil {
		return nil, e
	}
	best := len(m.facts) + 1
	bm := 0
	for mask := 0; mask < 1<<uint(len(m.facts)); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := q136Bits(mask)
		if s >= best {
			continue
		}
		if q136OK(m.facts, mask, cs) && !q136OK(m.facts, mask, []q136Constraint{q}) {
			best, bm = s, mask
		}
	}
	if best > len(m.facts) {
		return map[string]any{"found": false, "tuples": nil, "count": nil}, nil
	}
	return map[string]any{"found": true, "tuples": q136Mask(bm, len(m.facts)), "count": int64(best)}, nil
}
func q136Chase(c context.Context, in al.Inputs) (any, error) {
	if e := q136Start(c, in, 4); e != nil {
		return nil, e
	}
	ar, e := q136Ints(in["arities"], 1, 4, 1, 4)
	if e != nil {
		return nil, e
	}
	a, e := q136A(in["facts"], 0, 128)
	if e != nil {
		return nil, e
	}
	fs := []q136Fact{}
	seen := map[string]bool{}
	for _, x := range a {
		r, e := q136Row(x, "relation", "values")
		if e != nil {
			return nil, e
		}
		rel, e := q136N(r["relation"], 0, int64(len(ar)-1))
		if e != nil {
			return nil, e
		}
		v, e := q136Ints(r["values"], ar[rel], ar[rel], 0, 1000000)
		if e != nil {
			return nil, e
		}
		k := q136FactKey(rel, v)
		if seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		fs = append(fs, q136Fact{rel, v})
	}
	cs, e := q136Constraints(ar, in["constraints"])
	if e != nil {
		return nil, e
	}
	limit, e := q136N(in["max_steps"], 0, 128)
	if e != nil {
		return nil, e
	}
	steps, fresh := 0, -1
	status := "fixed_point"
	var conflict any
	for {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		changed := false
		stop := false
	outer:
		for k, q := range cs {
			for i, a := range fs {
				if a.rel != q.from {
					continue
				}
				if q.kind == "fd" {
					for j, b := range fs {
						if j <= i || b.rel != q.from || !q136Eq(a.v, b.v, q.lhs, q.lhs) {
							continue
						}
						for _, field := range q.rhs {
							x, y := a.v[field], b.v[field]
							if x == y {
								continue
							}
							if x >= 0 && y >= 0 {
								status = "constant_conflict"
								conflict = map[string]any{"constraint": int64(k), "left": int64(i), "right": int64(j), "field": int64(field), "left_value": int64(x), "right_value": int64(y)}
								stop = true
								break outer
							}
							if steps == limit {
								status = "unknown_limit"
								stop = true
								break outer
							}
							if x < 0 && (y >= 0 || y > x) {
								x, y = y, x
							}
							dedup := map[string]bool{}
							next := []q136Fact{}
							for _, f := range fs {
								v := append([]int{}, f.v...)
								for j, z := range v {
									if z == y {
										v[j] = x
									}
								}
								key := q136FactKey(f.rel, v)
								if !dedup[key] {
									dedup[key] = true
									next = append(next, q136Fact{f.rel, v})
								}
							}
							fs = next
							steps++
							changed = true
							break outer
						}
					}
				} else {
					ok := false
					for _, b := range fs {
						if b.rel == q.to && q136Eq(a.v, b.v, q.lhs, q.rhs) {
							ok = true
							break
						}
					}
					if ok {
						continue
					}
					if steps == limit || len(fs) >= 128 {
						status = "unknown_limit"
						stop = true
						break outer
					}
					v := make([]int, ar[q.to])
					set := make([]bool, len(v))
					for j, k := range q.rhs {
						v[k] = a.v[q.lhs[j]]
						set[k] = true
					}
					for j := range v {
						if !set[j] {
							v[j] = fresh
							fresh--
						}
					}
					fs = append(fs, q136Fact{q.to, v})
					steps++
					changed = true
					break outer
				}
			}
		}
		if stop || !changed {
			break
		}
	}
	out := []any{}
	for _, f := range fs {
		out = append(out, map[string]any{"relation": int64(f.rel), "values": q136Wire(f.v)})
	}
	return map[string]any{"status": status, "steps": int64(steps), "facts": out, "conflict": conflict}, nil
}
func q136ViewUpdate(c context.Context, in al.Inputs) (any, error) {
	if e := q136Start(c, in, 6); e != nil {
		return nil, e
	}
	m, e := q136ModelParse(in["model"])
	if e != nil {
		return nil, e
	}
	p, e := q136Present(in["present"], len(m.facts))
	if e != nil {
		return nil, e
	}
	cost, e := q136Ints(in["costs"], len(m.facts), len(m.facts), 0, 1000000)
	if e != nil {
		return nil, e
	}
	cs, e := q136Constraints(m.arities, in["constraints"])
	if e != nil {
		return nil, e
	}
	q, e := q136QueryParse(m, in["query"])
	if e != nil {
		return nil, e
	}
	a, e := q136A(in["desired"], 0, 256)
	if e != nil {
		return nil, e
	}
	want := map[string]q136Result{}
	for _, x := range a {
		v, e := q136Ints(x, len(q.head), len(q.head), 0, int64(m.domain-1))
		if e != nil {
			return nil, e
		}
		k := fmt.Sprint(v)
		if _, ok := want[k]; ok {
			return nil, al.Reject(al.Invalid)
		}
		want[k] = q136Result{v, 1}
	}
	work := 0
	ds, e := q136Derive(c, m, q, &work)
	if e != nil {
		return nil, e
	}
	sig := q136Signature(want)
	work = 0
	check := func(mask int) (bool, error) {
		z, e := q136Eval(ds, q136Counts(mask, len(m.facts)), false, &work)
		if e != nil {
			return false, e
		}
		return q136Signature(z) == sig, nil
	}
	v, co, ok, e := q136Best(c, m, p, cost, cs, check)
	if e != nil {
		return nil, e
	}
	if !ok {
		return map[string]any{"found": false, "cost": nil, "selected": nil, "inserted": nil, "deleted": nil}, nil
	}
	n := len(m.facts)
	return map[string]any{"found": true, "cost": int64(co), "selected": q136Mask(v, n), "inserted": q136Mask(v&^p, n), "deleted": q136Mask(p&^v, n)}, nil
}
func q136Answer(m q136Model, q q136Query, v any) (string, error) {
	a, e := q136Ints(v, len(q.head), len(q.head), 0, int64(m.domain-1))
	if e != nil {
		return "", e
	}
	return fmt.Sprint(a), nil
}
func q136Supports(c context.Context, m q136Model, q q136Query, answer string) ([]int, error) {
	work := 0
	ds, e := q136Derive(c, m, q, &work)
	if e != nil {
		return nil, e
	}
	seen := map[int]bool{}
	for _, d := range ds {
		if d.key != answer {
			continue
		}
		p := 0
		for _, i := range d.facts {
			p |= 1 << uint(i)
		}
		seen[p] = true
	}
	out := []int{}
	for i := 0; i < 1<<uint(len(m.facts)); i++ {
		if seen[i] {
			out = append(out, i)
		}
	}
	return out, nil
}
func q136Responsibility(c context.Context, in al.Inputs) (any, error) {
	if e := q136Start(c, in, 5); e != nil {
		return nil, e
	}
	m, e := q136ModelParse(in["model"])
	if e != nil {
		return nil, e
	}
	p, e := q136Present(in["present"], len(m.facts))
	if e != nil {
		return nil, e
	}
	t, e := q136N(in["target_tuple"], 0, int64(len(m.facts)-1))
	if e != nil {
		return nil, e
	}
	bit := 1 << uint(t)
	if p&bit == 0 {
		return nil, al.Reject(al.Invalid)
	}
	q, e := q136QueryParse(m, in["query"])
	if e != nil {
		return nil, e
	}
	a, e := q136Answer(m, q, in["answer"])
	if e != nil {
		return nil, e
	}
	ds, e := q136Supports(c, m, q, a)
	if e != nil {
		return nil, e
	}
	has := func(mask int) bool {
		for _, x := range ds {
			if x&mask == x {
				return true
			}
		}
		return false
	}
	best := len(m.facts) + 1
	bm := 0
	for z := 0; z < 1<<uint(len(m.facts)); z++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if z&^p != 0 || z&bit != 0 || q136Bits(z) >= best {
			continue
		}
		v := p &^ z
		if has(v) && !has(v&^bit) {
			best, bm = q136Bits(z), z
		}
	}
	if best > len(m.facts) {
		return map[string]any{"found": false, "contingency": nil, "responsibility": "0"}, nil
	}
	return map[string]any{"found": true, "contingency": q136Mask(bm, len(m.facts)), "responsibility": new(big.Rat).SetFrac64(1, int64(best+1)).RatString()}, nil
}
func q136WhyNot(c context.Context, in al.Inputs) (any, error) {
	if e := q136Start(c, in, 4); e != nil {
		return nil, e
	}
	m, e := q136ModelParse(in["model"])
	if e != nil {
		return nil, e
	}
	p, e := q136Present(in["present"], len(m.facts))
	if e != nil {
		return nil, e
	}
	q, e := q136QueryParse(m, in["query"])
	if e != nil {
		return nil, e
	}
	a, e := q136Answer(m, q, in["answer"])
	if e != nil {
		return nil, e
	}
	ds, e := q136Supports(c, m, q, a)
	if e != nil {
		return nil, e
	}
	sets := map[int]bool{}
	for _, x := range ds {
		sets[x&^p] = true
	}
	minimal := []int{}
	out := []any{}
	for i := 0; i < 1<<uint(len(m.facts)); i++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !sets[i] {
			continue
		}
		ok := true
		for _, x := range minimal {
			if x&i == x {
				ok = false
				break
			}
		}
		if ok {
			minimal = append(minimal, i)
			out = append(out, q136Mask(i, len(m.facts)))
		}
	}
	return map[string]any{"minimal_missing_sets": out, "answer_present": sets[0]}, nil
}
func q136Mutation(c context.Context, in al.Inputs) (any, error) {
	if e := q136Start(c, in, 4); e != nil {
		return nil, e
	}
	m, e := q136ModelParse(in["model"])
	if e != nil {
		return nil, e
	}
	q, e := q136QueryParse(m, in["reference"])
	if e != nil {
		return nil, e
	}
	work := 0
	ref, e := q136Derive(c, m, q, &work)
	if e != nil {
		return nil, e
	}
	a, e := q136A(in["mutants"], 1, 8)
	if e != nil {
		return nil, e
	}
	mutants := [][]q136Derivation{}
	for _, x := range a {
		z, e := q136QueryParse(m, x)
		if e != nil {
			return nil, e
		}
		if len(z.head) != len(q.head) {
			return nil, al.Reject(al.Invalid)
		}
		d, e := q136Derive(c, m, z, &work)
		if e != nil {
			return nil, e
		}
		mutants = append(mutants, d)
	}
	cs, e := q136Constraints(m.arities, in["constraints"])
	if e != nil {
		return nil, e
	}
	type test struct{ mask, coverage int }
	tests := []test{}
	target := 0
	seen := map[int]bool{}
	work = 0
	for mask := 0; mask < 1<<uint(len(m.facts)); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if !q136OK(m.facts, mask, cs) {
			continue
		}
		co := q136Counts(mask, len(m.facts))
		v, e := q136Eval(ref, co, false, &work)
		if e != nil {
			return nil, e
		}
		sig := q136Signature(v)
		cov := 0
		for i, d := range mutants {
			z, e := q136Eval(d, co, false, &work)
			if e != nil {
				return nil, e
			}
			if q136Signature(z) != sig {
				cov |= 1 << uint(i)
			}
		}
		target |= cov
		if cov != 0 && !seen[cov] {
			seen[cov] = true
			tests = append(tests, test{mask, cov})
		}
	}
	n := 1 << uint(len(mutants))
	dp := make([][]int, n)
	dp[0] = []int{}
	lex := func(a, b []int) bool {
		for i, x := range a {
			if x != b[i] {
				return x < b[i]
			}
		}
		return false
	}
	for _, t := range tests {
		next := append([][]int{}, dp...)
		for k, p := range dp {
			if p == nil {
				continue
			}
			j := k | t.coverage
			v := append(append([]int{}, p...), t.mask)
			if next[j] == nil || len(v) < len(next[j]) || len(v) == len(next[j]) && lex(v, next[j]) {
				next[j] = v
			}
		}
		dp = next
	}
	out := []any{}
	for _, mask := range dp[target] {
		cov := 0
		for _, t := range tests {
			if t.mask == mask {
				cov = t.coverage
				break
			}
		}
		out = append(out, map[string]any{"tuples": q136Mask(mask, len(m.facts)), "kills": q136Mask(cov, len(mutants))})
	}
	return map[string]any{"tests": out, "distinguishable": q136Mask(target, len(mutants)), "indistinguishable_in_domain": q136Mask((n-1)&^target, len(mutants))}, nil
}
func q136Certain(c context.Context, in al.Inputs) (any, error) {
	if e := q136Start(c, in, 4); e != nil {
		return nil, e
	}
	m, e := q136ModelParse(in["model"])
	if e != nil {
		return nil, e
	}
	p, e := q136Present(in["present"], len(m.facts))
	if e != nil {
		return nil, e
	}
	q, e := q136QueryParse(m, in["query"])
	if e != nil {
		return nil, e
	}
	cs, e := q136Constraints(m.arities, in["constraints"])
	if e != nil {
		return nil, e
	}
	for _, z := range cs {
		if z.kind != "fd" {
			return nil, al.Reject(al.Invalid)
		}
	}
	work := 0
	ds, e := q136Derive(c, m, q, &work)
	if e != nil {
		return nil, e
	}
	var certain map[string]q136Result
	possible := map[string]q136Result{}
	repairs := []any{}
	work = 0
	for mask := 0; mask < 1<<uint(len(m.facts)); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if mask&^p != 0 || !q136OK(m.facts, mask, cs) {
			continue
		}
		maximal := true
		for i := range m.facts {
			b := 1 << uint(i)
			if p&b != 0 && mask&b == 0 && q136OK(m.facts, mask|b, cs) {
				maximal = false
				break
			}
		}
		if !maximal {
			continue
		}
		v, e := q136Eval(ds, q136Counts(mask, len(m.facts)), false, &work)
		if e != nil {
			return nil, e
		}
		repairs = append(repairs, q136Mask(mask, len(m.facts)))
		if certain == nil {
			certain = map[string]q136Result{}
			for k, x := range v {
				certain[k] = x
			}
		} else {
			for k := range certain {
				if _, ok := v[k]; !ok {
					delete(certain, k)
				}
			}
		}
		for k, x := range v {
			possible[k] = x
		}
	}
	return map[string]any{"repairs": repairs, "certain": q136Rows(certain), "possible": q136Rows(possible)}, nil
}
