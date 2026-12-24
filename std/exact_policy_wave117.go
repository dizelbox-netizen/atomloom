package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/bits"
	"sort"
	"strings"
	"unicode/utf8"
)

func registerPolicyWave117(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"policy.audit_decision_shadow_certificates", al.Ports{"cases": al.Records, "rules": al.Records, "default": al.String}, y117Shadow},
		{"policy.compare_declared_decision_lists", al.Ports{"cases": al.Records, "before": al.Records, "after": al.Records, "before_default": al.String, "after_default": al.String}, y117Diff},
		{"policy.audit_equal_priority_decision_ambiguity_int", al.Ports{"cases": al.Records, "rules": al.Records, "default": al.String}, y117Priority},
		{"policy.minimum_equivalent_decision_subsequence", al.Ports{"cases": al.Records, "rules": al.Records, "default": al.String}, y117Equivalent},
		{"policy.minimum_conservative_reject_overrides_int", al.Ports{"cases": al.Records, "overrides": al.Records}, y117Override},
		{"policy.audit_declared_role_capability_separation", al.Ports{"roles": al.Records, "subjects": al.Records, "conflicts": al.Records}, y117Roles},
		{"policy.maximum_independent_reviewer_slot_evidence", al.Ports{"slots": al.Records, "evidence": al.Array, "conflicts": al.Records}, y117Review},
		{"policy.audit_pinned_approval_time_revocation_int", al.Ports{"approvals": al.Records, "revocations": al.Records, "requests": al.Records}, y117Approval},
		{"policy.replay_multidimensional_reservation_evidence_int", al.Ports{"budget": al.Array, "events": al.Records, "horizon": al.Int}, y117Budget},
		{"policy.audit_declared_delegation_attenuation_int", al.Ports{"grants": al.Records}, y117Delegation},
		{"policy.audit_decision_obligation_evidence", al.Ports{"cases": al.Records, "obligations": al.Records}, y117Obligation},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func y117Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func y117Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func y117N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func y117Label(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, 0) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func y117Decision(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s != "accept" && s != "review" && s != "reject" {
		return "", al.Reject(al.Invalid)
	}
	return s, nil
}
func y117Arr(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func y117Names(v any, lo, hi int) ([]string, error) {
	a, e := y117Arr(v, lo, hi)
	if e != nil {
		return nil, e
	}
	o := []string{}
	seen := map[string]bool{}
	for _, x := range a {
		s, e := y117Label(x)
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
func y117Set(a []string) map[string]bool {
	o := map[string]bool{}
	for _, x := range a {
		o[x] = true
	}
	return o
}
func y117Keys[T any](m map[string]T) []string {
	o := make([]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}
func y117Ids(mask, n int) []int {
	o := []int{}
	for i := 0; i < n; i++ {
		if mask&(1<<i) != 0 {
			o = append(o, i)
		}
	}
	return o
}
func y117Lex(a, b []int) bool {
	for i, x := range a {
		if i >= len(b) {
			return false
		}
		if x != b[i] {
			return x < b[i]
		}
	}
	return len(a) < len(b)
}

type y117Case struct {
	id     string
	values []string
}
type y117Rule struct {
	when     [][]string
	decision string
	priority int64
}

func y117Cases(v any) ([]y117Case, error) {
	a, e := y117Arr(v, 1, 128)
	if e != nil {
		return nil, e
	}
	o := []y117Case{}
	seen := map[string]bool{}
	n := -1
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := y117Label(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		b, e := y117Arr(m["values"], 1, 8)
		if e != nil {
			return nil, e
		}
		if n < 0 {
			n = len(b)
		}
		if len(b) != n {
			return nil, al.Reject(al.Invalid)
		}
		v := []string{}
		for _, z := range b {
			s, e := y117Label(z)
			if e != nil {
				return nil, e
			}
			v = append(v, s)
		}
		o = append(o, y117Case{id, v})
	}
	return o, nil
}
func y117When(v any, n int) ([][]string, error) {
	a, e := y117Arr(v, n, n)
	if e != nil {
		return nil, e
	}
	o := [][]string{}
	for _, x := range a {
		if x == nil {
			o = append(o, nil)
			continue
		}
		s, e := y117Names(x, 1, 16)
		if e != nil {
			return nil, e
		}
		o = append(o, s)
	}
	return o, nil
}
func y117Rules(v any, n, max int, priority bool) ([]y117Rule, error) {
	a, e := y117Arr(v, 0, max)
	if e != nil {
		return nil, e
	}
	o := []y117Rule{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		sz := 2
		if priority {
			sz = 3
		}
		if !ok || len(m) != sz {
			return nil, al.Reject(al.Invalid)
		}
		w, e := y117When(m["when"], n)
		if e != nil {
			return nil, e
		}
		d, e := y117Decision(m["decision"])
		if e != nil {
			return nil, e
		}
		p := int64(0)
		if priority {
			p, e = y117N(m["priority"], -1000000, 1000000)
			if e != nil {
				return nil, e
			}
		}
		o = append(o, y117Rule{w, d, p})
	}
	return o, nil
}
func y117Match(v []string, w [][]string) bool {
	for i, a := range w {
		if a == nil {
			continue
		}
		ok := false
		for _, x := range a {
			if v[i] == x {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}
func y117Eval(c y117Case, r []y117Rule, d string, mask int) (string, any) {
	for i, x := range r {
		if mask&(1<<i) != 0 && y117Match(c.values, x.when) {
			return x.decision, i
		}
	}
	return d, nil
}
func y117Shadow(ctx context.Context, in al.Inputs) (any, error) {
	if e := y117Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, e := y117Cases(in["cases"])
	if e != nil {
		return nil, e
	}
	r, e := y117Rules(in["rules"], len(a[0].values), 16, false)
	if e != nil {
		return nil, e
	}
	def, e := y117Decision(in["default"])
	if e != nil {
		return nil, e
	}
	matched := make([][]int, len(r))
	caseMasks := make([]int, len(a))
	wins := make([]int, len(r))
	cases := []any{}
	for i, c := range a {
		if ctx.Err() != nil {
			return y117Err(al.Canceled)
		}
		d, j := y117Eval(c, r, def, (1<<len(r))-1)
		if j != nil {
			wins[j.(int)]++
		}
		for k, x := range r {
			if y117Match(c.values, x.when) {
				matched[k] = append(matched[k], i)
				caseMasks[i] |= 1 << k
			}
		}
		cases = append(cases, al.Inputs{"id": c.id, "decision": d, "rule": j})
	}
	rows := []any{}
	pairs := []any{}
	for i, x := range r {
		if ctx.Err() != nil {
			return y117Err(al.Canceled)
		}
		var cert any
		status := "reachable"
		if len(matched[i]) == 0 {
			status = "unmatched"
		} else if wins[i] == 0 {
			status = "shadowed"
			best := []int{}
			n := -1
			for m := 0; m < 1<<i; m++ {
				if ctx.Err() != nil {
					return y117Err(al.Canceled)
				}
				k := bits.OnesCount(uint(m))
				if n >= 0 && k > n {
					continue
				}
				ok := true
				for _, t := range matched[i] {
					if m&caseMasks[t] == 0 {
						ok = false
						break
					}
				}
				if ok {
					ids := y117Ids(m, i)
					if n < 0 || k < n || k == n && y117Lex(ids, best) {
						best, n = ids, k
					}
				}
			}
			cert = best
		}
		rows = append(rows, al.Inputs{"ordinal": i, "matched": len(matched[i]), "first_match": wins[i], "status": status, "cover_certificate": cert})
		for j := i + 1; j < len(r); j++ {
			if x.decision == r[j].decision {
				continue
			}
			count := 0
			var first any
			for _, t := range matched[i] {
				if caseMasks[t]&(1<<j) != 0 {
					count++
					if first == nil {
						first = a[t].id
					}
				}
			}
			if count > 0 {
				pairs = append(pairs, al.Inputs{"left": i, "right": j, "count": count, "witness": first})
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"rules": rows, "differing_overlaps": pairs, "cases": cases})
}
func y117Diff(ctx context.Context, in al.Inputs) (any, error) {
	if e := y117Start(ctx, in, 5); e != nil {
		return nil, e
	}
	c, e := y117Cases(in["cases"])
	if e != nil {
		return nil, e
	}
	a, e := y117Rules(in["before"], len(c[0].values), 16, false)
	if e != nil {
		return nil, e
	}
	b, e := y117Rules(in["after"], len(c[0].values), 16, false)
	if e != nil {
		return nil, e
	}
	x, e := y117Decision(in["before_default"])
	if e != nil {
		return nil, e
	}
	y, e := y117Decision(in["after_default"])
	if e != nil {
		return nil, e
	}
	rows := []any{}
	counts := map[string]int{}
	for _, v := range c {
		if ctx.Err() != nil {
			return y117Err(al.Canceled)
		}
		l, i := y117Eval(v, a, x, (1<<len(a))-1)
		r, j := y117Eval(v, b, y, (1<<len(b))-1)
		counts[l+"->"+r]++
		if l != r {
			rows = append(rows, al.Inputs{"id": v.id, "before": l, "after": r, "before_rule": i, "after_rule": j})
		}
	}
	return wave12Finish(ctx, al.Inputs{"changes": rows, "transition_counts": counts})
}
func y117Priority(ctx context.Context, in al.Inputs) (any, error) {
	if e := y117Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, e := y117Cases(in["cases"])
	if e != nil {
		return nil, e
	}
	r, e := y117Rules(in["rules"], len(a[0].values), 32, true)
	if e != nil {
		return nil, e
	}
	def, e := y117Decision(in["default"])
	if e != nil {
		return nil, e
	}
	rows := []any{}
	amb := 0
	for _, c := range a {
		if ctx.Err() != nil {
			return y117Err(al.Canceled)
		}
		var best *int64
		ids := []int{}
		d := map[string]bool{}
		for i, x := range r {
			if !y117Match(c.values, x.when) {
				continue
			}
			if best == nil || x.priority < *best {
				p := x.priority
				best = &p
				ids = []int{}
				d = map[string]bool{}
			}
			if x.priority == *best {
				ids = append(ids, i)
				d[x.decision] = true
			}
		}
		var p any
		if best == nil {
			d[def] = true
		} else {
			p = *best
		}
		if len(d) > 1 {
			amb++
		}
		rows = append(rows, al.Inputs{"id": c.id, "priority": p, "rules": ids, "possible_decisions": y117Keys(d)})
	}
	return wave12Finish(ctx, al.Inputs{"ambiguous_cases": amb, "cases": rows})
}
func y117Equivalent(ctx context.Context, in al.Inputs) (any, error) {
	if e := y117Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, e := y117Cases(in["cases"])
	if e != nil {
		return nil, e
	}
	r, e := y117Rules(in["rules"], len(a[0].values), 16, false)
	if e != nil {
		return nil, e
	}
	d, e := y117Decision(in["default"])
	if e != nil {
		return nil, e
	}
	want := []string{}
	caseMasks := make([]int, len(a))
	full := (1 << len(r)) - 1
	for i, c := range a {
		for j, z := range r {
			if y117Match(c.values, z.when) {
				caseMasks[i] |= 1 << j
			}
		}
		x, _ := y117Eval(c, r, d, full)
		want = append(want, x)
	}
	best := y117Ids(full, len(r))
	for m := 0; m <= full; m++ {
		if ctx.Err() != nil {
			return y117Err(al.Canceled)
		}
		n := bits.OnesCount(uint(m))
		if n > len(best) {
			continue
		}
		ok := true
		for i, cm := range caseMasks {
			x := d
			if hit := cm & m; hit != 0 {
				x = r[bits.TrailingZeros(uint(hit))].decision
			}
			if x != want[i] {
				ok = false
				break
			}
		}
		if ok {
			x := y117Ids(m, len(r))
			if n < len(best) || n == len(best) && y117Lex(x, best) {
				best = x
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"selected": best, "count": len(best), "case_count": len(a)})
}
func y117Override(ctx context.Context, in al.Inputs) (any, error) {
	if e := y117Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := y117Arr(in["cases"], 1, 128)
	if e != nil {
		return nil, e
	}
	plain := []any{}
	base := []string{}
	req := []string{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 4 {
			return y117Err(al.Invalid)
		}
		plain = append(plain, al.Inputs{"id": m["id"], "values": m["values"]})
		d, e := y117Decision(m["baseline"])
		if e != nil {
			return nil, e
		}
		k, ok := m["requirement"].(string)
		if !ok || k != "prohibited" && k != "preserve" && k != "unconstrained" {
			return y117Err(al.Invalid)
		}
		base = append(base, d)
		req = append(req, k)
	}
	c, e := y117Cases(plain)
	if e != nil {
		return nil, e
	}
	b, e := y117Arr(in["overrides"], 0, 16)
	if e != nil {
		return nil, e
	}
	type override struct {
		w    [][]string
		cost int64
	}
	rs := []override{}
	for _, x := range b {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return y117Err(al.Invalid)
		}
		w, e := y117When(m["when"], len(c[0].values))
		if e != nil {
			return nil, e
		}
		cost, e := y117N(m["cost"], 0, 1000000)
		if e != nil {
			return nil, e
		}
		rs = append(rs, override{w, cost})
	}
	caseMasks := make([]int, len(c))
	for i, x := range c {
		for j, z := range rs {
			if y117Match(x.values, z.w) {
				caseMasks[i] |= 1 << j
			}
		}
	}
	best := []int{}
	cost := int64(-1)
	for mask := 0; mask < 1<<len(rs); mask++ {
		if ctx.Err() != nil {
			return y117Err(al.Canceled)
		}
		ids := y117Ids(mask, len(rs))
		v := int64(0)
		for _, j := range ids {
			v += rs[j].cost
		}
		if cost >= 0 && v > cost {
			continue
		}
		ok := true
		for i, cm := range caseMasks {
			d := base[i]
			if cm&mask != 0 {
				d = "reject"
			}
			if req[i] == "prohibited" && d != "reject" || req[i] == "preserve" && d != base[i] {
				ok = false
				break
			}
		}
		if ok && (cost < 0 || v < cost || v == cost && (len(ids) < len(best) || len(ids) == len(best) && y117Lex(ids, best))) {
			cost, best = v, ids
		}
	}
	var out any
	if cost >= 0 {
		out = cost
	}
	return wave12Finish(ctx, al.Inputs{"feasible": cost >= 0, "selected": best, "cost": out})
}
func y117ConflictPairs(v any, max int) ([][2]string, error) {
	a, e := y117Arr(v, 0, max)
	if e != nil {
		return nil, e
	}
	o := [][2]string{}
	seen := map[[2]string]bool{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		l, e := y117Label(m["left"])
		if e != nil {
			return nil, e
		}
		r, e := y117Label(m["right"])
		if e != nil {
			return nil, e
		}
		if l == r {
			return nil, al.Reject(al.Invalid)
		}
		if l > r {
			l, r = r, l
		}
		k := [2]string{l, r}
		if seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		o = append(o, k)
	}
	return o, nil
}
func y117Roles(ctx context.Context, in al.Inputs) (any, error) {
	if e := y117Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, e := y117Arr(in["roles"], 1, 64)
	if e != nil {
		return nil, e
	}
	type role struct{ parents, caps []string }
	r := map[string]role{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return y117Err(al.Invalid)
		}
		id, e := y117Label(m["id"])
		if e != nil {
			return nil, e
		}
		if _, ok := r[id]; ok {
			return y117Err(al.Invalid)
		}
		p, e := y117Names(m["parents"], 0, 64)
		if e != nil {
			return nil, e
		}
		c, e := y117Names(m["capabilities"], 0, 32)
		if e != nil {
			return nil, e
		}
		r[id] = role{p, c}
	}
	color := map[string]int{}
	var visit func(string) bool
	visit = func(id string) bool {
		v, ok := r[id]
		if !ok || color[id] == 1 {
			return false
		}
		if color[id] == 2 {
			return true
		}
		color[id] = 1
		for _, p := range v.parents {
			if !visit(p) {
				return false
			}
		}
		color[id] = 2
		return true
	}
	for _, id := range y117Keys(r) {
		if !visit(id) {
			return y117Err(al.Invalid)
		}
	}
	pairs, e := y117ConflictPairs(in["conflicts"], 128)
	if e != nil {
		return nil, e
	}
	b, e := y117Arr(in["subjects"], 0, 64)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	seen := map[string]bool{}
	for _, x := range b {
		if ctx.Err() != nil {
			return y117Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return y117Err(al.Invalid)
		}
		id, e := y117Label(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return y117Err(al.Invalid)
		}
		seen[id] = true
		roots, e := y117Names(m["roles"], 0, 64)
		if e != nil {
			return nil, e
		}
		paths := map[string][]string{}
		q := []string{}
		for _, z := range roots {
			if _, ok := r[z]; !ok {
				return y117Err(al.Invalid)
			}
			paths[z] = []string{z}
			q = append(q, z)
		}
		caps := map[string][]string{}
		for i := 0; i < len(q); i++ {
			z := q[i]
			v := r[z]
			for _, c := range v.caps {
				if _, ok := caps[c]; !ok {
					caps[c] = paths[z]
				}
			}
			for _, p := range v.parents {
				if _, ok := paths[p]; !ok {
					paths[p] = append(append([]string{}, paths[z]...), p)
					q = append(q, p)
				}
			}
		}
		bad := []any{}
		for _, p := range pairs {
			l, lok := caps[p[0]]
			rr, rok := caps[p[1]]
			if lok && rok {
				bad = append(bad, al.Inputs{"left": p[0], "right": p[1], "left_path": l, "right_path": rr})
			}
		}
		rows = append(rows, al.Inputs{"id": id, "capabilities": y117Keys(caps), "conflicts": bad})
	}
	return wave12Finish(ctx, al.Inputs{"subjects": rows})
}
func y117Review(ctx context.Context, in al.Inputs) (any, error) {
	if e := y117Start(ctx, in, 3); e != nil {
		return nil, e
	}
	ev, e := y117Names(in["evidence"], 0, 16)
	if e != nil {
		return nil, e
	}
	seen := y117Set(ev)
	sort.Strings(ev)
	pairs, e := y117ConflictPairs(in["conflicts"], 128)
	if e != nil {
		return nil, e
	}
	conf := map[[2]string]bool{}
	for _, p := range pairs {
		if !seen[p[0]] || !seen[p[1]] {
			return y117Err(al.Invalid)
		}
		conf[p] = true
		conf[[2]string{p[1], p[0]}] = true
	}
	a, e := y117Arr(in["slots"], 0, 12)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	allowed := []map[string]bool{}
	si := map[string]bool{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return y117Err(al.Invalid)
		}
		id, e := y117Label(m["id"])
		if e != nil {
			return nil, e
		}
		if si[id] {
			return y117Err(al.Invalid)
		}
		si[id] = true
		b, e := y117Names(m["eligible"], 0, 16)
		if e != nil {
			return nil, e
		}
		ids = append(ids, id)
		allowed = append(allowed, y117Set(b))
	}
	path := make([]int, len(ids))
	best := []int{}
	count := -1
	work := 0
	var dfs func(int, int, int) error
	dfs = func(i, mask, n int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		work++
		if work > 2000000 {
			return al.Reject(al.Limit)
		}
		if n+len(ids)-i < count {
			return nil
		}
		if i == len(ids) {
			if n > count {
				count = n
				best = append([]int{}, path...)
			}
			return nil
		}
		for j, r := range ev {
			if mask&(1<<j) != 0 || !allowed[i][r] {
				continue
			}
			ok := true
			for k, s := range ev {
				if mask&(1<<k) != 0 && conf[[2]string{r, s}] {
					ok = false
					break
				}
			}
			if ok {
				path[i] = j
				if e := dfs(i+1, mask|1<<j, n+1); e != nil {
					return e
				}
			}
		}
		path[i] = -1
		return dfs(i+1, mask, n)
	}
	if e := dfs(0, 0, 0); e != nil {
		return nil, e
	}
	rows := []any{}
	for i, id := range ids {
		var v any
		if best[i] >= 0 {
			v = ev[best[i]]
		}
		rows = append(rows, al.Inputs{"slot": id, "reviewer": v})
	}
	return wave12Finish(ctx, al.Inputs{"matched": count, "complete": count == len(ids), "slots": rows})
}

type y117Pin struct{ s, a, p, r string }

func y117PinRead(m al.Inputs) (y117Pin, error) {
	var p y117Pin
	var e error
	p.s, e = y117Label(m["subject"])
	if e != nil {
		return p, e
	}
	p.a, e = y117Label(m["action"])
	if e != nil {
		return p, e
	}
	p.p, e = y117Label(m["scope"])
	if e != nil {
		return p, e
	}
	p.r, e = y117Label(m["request"])
	return p, e
}
func y117Approval(ctx context.Context, in al.Inputs) (any, error) {
	if e := y117Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, e := y117Arr(in["approvals"], 0, 128)
	if e != nil {
		return nil, e
	}
	type approval struct {
		id              string
		pin             y117Pin
		issued, expires int64
	}
	ap := []approval{}
	ids := map[string]int64{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 7 {
			return y117Err(al.Invalid)
		}
		id, e := y117Label(m["id"])
		if e != nil {
			return nil, e
		}
		if _, ok := ids[id]; ok {
			return y117Err(al.Invalid)
		}
		p, e := y117PinRead(m)
		if e != nil {
			return nil, e
		}
		i, e := y117N(m["issued"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		b, e := y117N(m["expires"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		if i >= b {
			return y117Err(al.Invalid)
		}
		ids[id] = i
		ap = append(ap, approval{id, p, i, b})
	}
	b, e := y117Arr(in["revocations"], 0, 128)
	if e != nil {
		return nil, e
	}
	rev := map[string]int64{}
	for _, x := range b {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return y117Err(al.Invalid)
		}
		id, e := y117Label(m["approval"])
		if e != nil {
			return nil, e
		}
		t, e := y117N(m["tick"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		i, ok := ids[id]
		if !ok || t < i {
			return y117Err(al.Invalid)
		}
		if old, ok := rev[id]; !ok || t < old {
			rev[id] = t
		}
	}
	c, e := y117Arr(in["requests"], 0, 128)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for i, x := range c {
		if ctx.Err() != nil {
			return y117Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 5 {
			return y117Err(al.Invalid)
		}
		p, e := y117PinRead(m)
		if e != nil {
			return nil, e
		}
		t, e := y117N(m["tick"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		evidence := []any{}
		active := []string{}
		for _, r := range ap {
			if r.pin != p {
				continue
			}
			s := "active"
			if t < r.issued {
				s = "future"
			} else if v, ok := rev[r.id]; ok && v <= t {
				s = "revoked"
			} else if t >= r.expires {
				s = "expired"
			}
			if s == "active" {
				active = append(active, r.id)
			}
			evidence = append(evidence, al.Inputs{"id": r.id, "status": s})
		}
		rows = append(rows, al.Inputs{"ordinal": i, "matching_evidence": evidence, "active": active})
	}
	return wave12Finish(ctx, al.Inputs{"requests": rows})
}
func y117Amounts(v any, n int) ([]int64, error) {
	a, e := y117Arr(v, n, n)
	if e != nil {
		return nil, e
	}
	o := []int64{}
	for _, x := range a {
		z, e := y117N(x, 0, 1000000)
		if e != nil {
			return nil, e
		}
		o = append(o, z)
	}
	return o, nil
}
func y117Budget(ctx context.Context, in al.Inputs) (any, error) {
	if e := y117Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, e := y117Arr(in["budget"], 1, 8)
	if e != nil {
		return nil, e
	}
	budget, e := y117Amounts(a, len(a))
	if e != nil {
		return nil, e
	}
	h, e := y117N(in["horizon"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	b, e := y117Arr(in["events"], 0, 256)
	if e != nil {
		return nil, e
	}
	type hold struct {
		a       []int64
		expires int64
		state   string
	}
	holds := map[string]*hold{}
	spent, held := make([]int64, len(a)), make([]int64, len(a))
	rows := []any{}
	expire := func(t int64) []string {
		o := []string{}
		for _, id := range y117Keys(holds) {
			r := holds[id]
			if r.state == "reserved" && r.expires <= t {
				r.state = "expired"
				o = append(o, id)
				for i, v := range r.a {
					held[i] -= v
				}
			}
		}
		return o
	}
	remaining := func() []int64 {
		o := make([]int64, len(a))
		for i, v := range budget {
			o[i] = v - held[i] - spent[i]
		}
		return o
	}
	last := int64(-1)
	for i, x := range b {
		if ctx.Err() != nil {
			return y117Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 5 {
			return y117Err(al.Invalid)
		}
		id, e := y117Label(m["id"])
		if e != nil {
			return nil, e
		}
		t, e := y117N(m["tick"], 0, h)
		if e != nil {
			return nil, e
		}
		if t < last {
			return y117Err(al.Invalid)
		}
		last = t
		kind, ok := m["kind"].(string)
		if !ok || kind != "reserve" && kind != "commit" && kind != "release" {
			return y117Err(al.Invalid)
		}
		expired := expire(t)
		status := "accepted"
		r := holds[id]
		if kind == "reserve" {
			v, e := y117Amounts(m["amounts"], len(a))
			if e != nil {
				return nil, e
			}
			ex, e := y117N(m["expires"], 0, 1000000)
			if e != nil {
				return nil, e
			}
			if ex <= t {
				return y117Err(al.Invalid)
			}
			positive := false
			for _, z := range v {
				if z > 0 {
					positive = true
				}
			}
			if !positive {
				return y117Err(al.Invalid)
			}
			if r != nil {
				status = "duplicate_id"
			} else {
				left := remaining()
				for j, x := range v {
					if x > left[j] {
						status = "over_budget"
					}
				}
				if status == "accepted" {
					holds[id] = &hold{v, ex, "reserved"}
					for j, x := range v {
						held[j] += x
					}
				}
			}
		} else {
			if _, ok := m["amounts"]; !ok || m["amounts"] != nil {
				return y117Err(al.Invalid)
			}
			if _, ok := m["expires"]; !ok || m["expires"] != nil {
				return y117Err(al.Invalid)
			}
			if r == nil || r.state != "reserved" {
				status = "not_reserved"
			} else {
				r.state = kind
				for j, v := range r.a {
					held[j] -= v
					if kind == "commit" {
						spent[j] += v
					}
				}
			}
		}
		rows = append(rows, al.Inputs{"ordinal": i, "status": status, "expired": expired, "remaining": remaining()})
	}
	expired := expire(h)
	return wave12Finish(ctx, al.Inputs{"events": rows, "horizon_expired": expired, "remaining": remaining(), "spent": spent, "held": held})
}
func y117Delegation(ctx context.Context, in al.Inputs) (any, error) {
	if e := y117Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := y117Arr(in["grants"], 0, 128)
	if e != nil {
		return nil, e
	}
	type grant struct {
		parent             string
		actions, resources []string
		from, to           int64
	}
	m := map[string]grant{}
	ids := []string{}
	for _, x := range a {
		v, ok := x.(al.Inputs)
		if !ok || len(v) != 6 {
			return y117Err(al.Invalid)
		}
		id, e := y117Label(v["id"])
		if e != nil {
			return nil, e
		}
		if _, ok := m[id]; ok {
			return y117Err(al.Invalid)
		}
		p := ""
		if x, ok := v["parent"]; !ok || x != nil {
			p, e = y117Label(x)
			if e != nil {
				return nil, e
			}
		}
		ac, e := y117Names(v["actions"], 0, 32)
		if e != nil {
			return nil, e
		}
		re, e := y117Names(v["resources"], 0, 32)
		if e != nil {
			return nil, e
		}
		f, e := y117N(v["from"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		t, e := y117N(v["to"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		if f >= t {
			return y117Err(al.Invalid)
		}
		m[id] = grant{p, ac, re, f, t}
		ids = append(ids, id)
	}
	for _, id := range ids {
		seen := map[string]bool{}
		for s := id; s != ""; s = m[s].parent {
			if _, ok := m[s]; !ok || seen[s] {
				return y117Err(al.Invalid)
			}
			seen[s] = true
		}
	}
	difference := func(a, b []string) []string {
		o := []string{}
		set := y117Set(b)
		for _, x := range a {
			if !set[x] {
				o = append(o, x)
			}
		}
		sort.Strings(o)
		return o
	}
	rows := []any{}
	for _, id := range ids {
		if ctx.Err() != nil {
			return y117Err(al.Canceled)
		}
		bad := []any{}
		path := []string{}
		for s := id; s != ""; s = m[s].parent {
			path = append(path, s)
			r := m[s]
			if r.parent == "" {
				continue
			}
			p := m[r.parent]
			ac, re := difference(r.actions, p.actions), difference(r.resources, p.resources)
			time := r.from < p.from || r.to > p.to
			if len(ac) > 0 || len(re) > 0 || time {
				bad = append(bad, al.Inputs{"child": s, "parent": r.parent, "extra_actions": ac, "extra_resources": re, "interval_expands": time})
			}
		}
		rows = append(rows, al.Inputs{"id": id, "path": path, "attenuated": len(bad) == 0, "violations": bad})
	}
	return wave12Finish(ctx, al.Inputs{"grants": rows})
}
func y117Obligation(ctx context.Context, in al.Inputs) (any, error) {
	if e := y117Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := y117Arr(in["obligations"], 0, 3)
	if e != nil {
		return nil, e
	}
	type obligation struct{ required, prohibited []string }
	ob := map[string]obligation{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return y117Err(al.Invalid)
		}
		d, e := y117Decision(m["decision"])
		if e != nil {
			return nil, e
		}
		if _, ok := ob[d]; ok {
			return y117Err(al.Invalid)
		}
		r, e := y117Names(m["required"], 0, 32)
		if e != nil {
			return nil, e
		}
		p, e := y117Names(m["prohibited"], 0, 32)
		if e != nil {
			return nil, e
		}
		set := y117Set(r)
		for _, k := range p {
			if set[k] {
				return y117Err(al.Conflict)
			}
		}
		ob[d] = obligation{r, p}
	}
	b, e := y117Arr(in["cases"], 0, 128)
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	rows := []any{}
	for _, x := range b {
		if ctx.Err() != nil {
			return y117Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return y117Err(al.Invalid)
		}
		id, e := y117Label(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return y117Err(al.Invalid)
		}
		seen[id] = true
		d, e := y117Decision(m["decision"])
		if e != nil {
			return nil, e
		}
		f, e := y117Arr(m["facts"], 0, 64)
		if e != nil {
			return nil, e
		}
		facts := map[string]*bool{}
		for _, v := range f {
			z, ok := v.(al.Inputs)
			if !ok || len(z) != 2 {
				return y117Err(al.Invalid)
			}
			k, e := y117Label(z["key"])
			if e != nil {
				return nil, e
			}
			if _, ok := facts[k]; ok {
				return y117Err(al.Invalid)
			}
			if x, ok := z["value"]; ok && x == nil {
				facts[k] = nil
			} else {
				b, ok := x.(bool)
				if !ok {
					return y117Err(al.Invalid)
				}
				facts[k] = &b
			}
		}
		r, known := ob[d]
		missing, bad := []string{}, []string{}
		for i, a := range [][]string{r.required, r.prohibited} {
			for _, k := range a {
				v := facts[k]
				if v == nil {
					missing = append(missing, k)
				} else if *v != (i == 0) {
					bad = append(bad, k)
				}
			}
		}
		sort.Strings(missing)
		sort.Strings(bad)
		status := "satisfied"
		if !known {
			status = "undeclared"
		} else if len(bad) > 0 {
			status = "contradicted"
		} else if len(missing) > 0 {
			status = "incomplete"
		}
		rows = append(rows, al.Inputs{"id": id, "status": status, "missing": missing, "contradicted": bad})
	}
	return wave12Finish(ctx, al.Inputs{"cases": rows})
}
