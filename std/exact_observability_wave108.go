package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"
)

func registerObservabilityWave108(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.bound_saved_message_clock_offsets_int", Version: "1.0.0", Inputs: al.Ports{"clocks": al.Records, "messages": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: o108Clocks},
		{Descriptor: al.Spec{Name: "metrics.tighten_saved_event_time_lag_bounds_int", Version: "1.0.0", Inputs: al.Ports{"events": al.Records, "constraints": al.Records, "queries": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: o108Events},
		{Descriptor: al.Spec{Name: "metrics.audit_critical_path_stage_reduction_sensitivity_int", Version: "1.0.0", Inputs: al.Ports{"durations": al.Array, "arcs": al.Records, "reductions": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: o108Critical},
		{Descriptor: al.Spec{Name: "trace.audit_declared_immediate_child_span_contract", Version: "1.0.0", Inputs: al.Ports{"spans": al.Records, "rules": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: o108Children},
		{Descriptor: al.Spec{Name: "metrics.bound_uncertain_child_exclusive_wall_ticks_int", Version: "1.0.0", Inputs: al.Ports{"start": al.Int, "end": al.Int, "children": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: o108Exclusive},
		{Descriptor: al.Spec{Name: "metrics.bound_modular_multiwrap_counter_deltas_int", Version: "1.0.0", Inputs: al.Ports{"modulus": al.Int, "pairs": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: o108Wrap},
		{Descriptor: al.Spec{Name: "metrics.reconcile_explicit_counter_reset_epochs_int", Version: "1.0.0", Inputs: al.Ports{"samples": al.Records, "resets": al.Records, "max_rate": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: o108Reset},
		{Descriptor: al.Spec{Name: "metrics.bound_paired_latency_interval_changes_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records, "threshold": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: o108Latency},
		{Descriptor: al.Spec{Name: "metrics.bound_missing_binary_symptom_jaccard_int", Version: "1.0.0", Inputs: al.Ports{"windows": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: o108Jaccard},
		{Descriptor: al.Spec{Name: "metrics.bound_paired_symptom_onset_leads_int", Version: "1.0.0", Inputs: al.Ports{"incidents": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: o108Onset},
		{Descriptor: al.Spec{Name: "metrics.bound_discrete_outage_ticks_with_transition_budget_int", Version: "1.0.0", Inputs: al.Ports{"status": al.Array, "max_transitions": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: o108Outage},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func o108Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func o108Arr(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func o108Name(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\ufffd') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func o108Keys[T any](m map[string]T) []string {
	o := make([]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}
func o108Ints(r al.Inputs, ks ...string) ([]int64, error) {
	o := []int64{}
	for _, k := range ks {
		x, ok := r[k].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		o = append(o, x)
	}
	return o, nil
}
func o108Diff(a, b int64) *big.Int { return new(big.Int).Sub(big.NewInt(a), big.NewInt(b)) }
func o108Neg(a *big.Int) *big.Int  { return new(big.Int).Neg(a) }
func o108Min(a, b *big.Int) *big.Int {
	if a.Cmp(b) <= 0 {
		return new(big.Int).Set(a)
	}
	return new(big.Int).Set(b)
}

type o108Bounds struct {
	ids []string
	idx map[string]int
	d   [][]*big.Int
}

func o108Set(d [][]*big.Int, a, b int, x *big.Int) {
	if d[a][b] == nil || x.Cmp(d[a][b]) < 0 {
		d[a][b] = new(big.Int).Set(x)
	}
}
func o108Range(d [][]*big.Int, a, b int, lo, hi *big.Int) {
	o108Set(d, a, b, hi)
	o108Set(d, b, a, o108Neg(lo))
}
func o108ParseBounds(ctx context.Context, v any) (o108Bounds, error) {
	var o o108Bounds
	rows, e := o108Arr(v, 1, 32)
	if e != nil {
		return o, e
	}
	m := map[string][2]int64{}
	for _, z := range rows {
		if ctx.Err() != nil {
			return o, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return o, al.Reject(al.Invalid)
		}
		id, e := o108Name(r["id"])
		if e != nil {
			return o, e
		}
		a, e := o108Ints(r, "lower", "upper")
		if e != nil {
			return o, e
		}
		if a[0] > a[1] {
			return o, al.Reject(al.Invalid)
		}
		if _, ok := m[id]; ok {
			return o, al.Reject(al.Invalid)
		}
		m[id] = [2]int64{a[0], a[1]}
	}
	o.ids = o108Keys(m)
	o.idx = map[string]int{}
	n := len(o.ids) + 1
	o.d = make([][]*big.Int, n)
	for i := range o.d {
		o.d[i] = make([]*big.Int, n)
		o.d[i][i] = new(big.Int)
	}
	for i, id := range o.ids {
		o.idx[id] = i + 1
		v := m[id]
		o108Range(o.d, 0, i+1, big.NewInt(v[0]), big.NewInt(v[1]))
	}
	return o, nil
}
func o108Endpoints(r al.Inputs, o o108Bounds) (int, int, error) {
	f, e := o108Name(r["from"])
	if e != nil {
		return 0, 0, e
	}
	t, e := o108Name(r["to"])
	if e != nil {
		return 0, 0, e
	}
	a, p := o.idx[f]
	b, q := o.idx[t]
	if !p || !q {
		return 0, 0, al.Reject(al.Invalid)
	}
	return a, b, nil
}
func o108Close(ctx context.Context, o o108Bounds) (bool, error) {
	n := len(o.d)
	for k := 0; k < n; k++ {
		if ctx.Err() != nil {
			return false, al.Reject(al.Canceled)
		}
		for i := 0; i < n; i++ {
			if o.d[i][k] == nil {
				continue
			}
			for j := 0; j < n; j++ {
				if o.d[k][j] == nil {
					continue
				}
				v := new(big.Int).Add(o.d[i][k], o.d[k][j])
				o108Set(o.d, i, j, v)
			}
		}
		for i := 0; i < n; i++ {
			if o.d[i][i].Sign() < 0 {
				return false, nil
			}
		}
	}
	return true, nil
}
func o108BoundRows(o o108Bounds) []any {
	rows := []any{}
	for i, id := range o.ids {
		rows = append(rows, al.Inputs{"id": id, "lower": o108Neg(o.d[i+1][0]).String(), "upper": o.d[0][i+1].String()})
	}
	return rows
}
func o108Clocks(ctx context.Context, in al.Inputs) (any, error) {
	if e := o108Start(ctx, in, 2); e != nil {
		return nil, e
	}
	o, e := o108ParseBounds(ctx, in["clocks"])
	if e != nil {
		return nil, e
	}
	rows, e := o108Arr(in["messages"], 0, 128)
	if e != nil {
		return nil, e
	}
	for _, z := range rows {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 6 {
			return nil, al.Reject(al.Invalid)
		}
		a, b, e := o108Endpoints(r, o)
		if e != nil {
			return nil, e
		}
		v, e := o108Ints(r, "send", "receive", "min_delay", "max_delay")
		if e != nil {
			return nil, e
		}
		if v[2] < 0 || v[3] < v[2] {
			return nil, al.Reject(al.Invalid)
		}
		delta := o108Diff(v[1], v[0])
		lo := new(big.Int).Sub(big.NewInt(v[2]), delta)
		hi := new(big.Int).Sub(big.NewInt(v[3]), delta)
		o108Range(o.d, a, b, lo, hi)
	}
	ok, e := o108Close(ctx, o)
	if e != nil {
		return nil, e
	}
	if !ok {
		return wave12Finish(ctx, al.Inputs{"feasible": false, "bounds": nil})
	}
	return wave12Finish(ctx, al.Inputs{"feasible": true, "bounds": o108BoundRows(o)})
}
func o108Events(ctx context.Context, in al.Inputs) (any, error) {
	if e := o108Start(ctx, in, 3); e != nil {
		return nil, e
	}
	o, e := o108ParseBounds(ctx, in["events"])
	if e != nil {
		return nil, e
	}
	rows, e := o108Arr(in["constraints"], 0, 128)
	if e != nil {
		return nil, e
	}
	queries, e := o108Arr(in["queries"], 0, 128)
	if e != nil {
		return nil, e
	}
	for _, z := range rows {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		a, b, e := o108Endpoints(r, o)
		if e != nil {
			return nil, e
		}
		v, e := o108Ints(r, "min_lag", "max_lag")
		if e != nil {
			return nil, e
		}
		if v[0] > v[1] {
			return nil, al.Reject(al.Invalid)
		}
		o108Range(o.d, a, b, big.NewInt(v[0]), big.NewInt(v[1]))
	}
	qs := [][2]int{}
	for _, z := range queries {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, b, e := o108Endpoints(r, o)
		if e != nil {
			return nil, e
		}
		qs = append(qs, [2]int{a, b})
	}
	ok, e := o108Close(ctx, o)
	if e != nil {
		return nil, e
	}
	if !ok {
		return wave12Finish(ctx, al.Inputs{"feasible": false, "bounds": nil, "lags": nil})
	}
	out := []any{}
	for _, q := range qs {
		a, b := q[0], q[1]
		out = append(out, al.Inputs{"from": o.ids[a-1], "to": o.ids[b-1], "lower": o108Neg(o.d[b][a]).String(), "upper": o.d[a][b].String()})
	}
	return wave12Finish(ctx, al.Inputs{"feasible": true, "bounds": o108BoundRows(o), "lags": out})
}
func o108Lex(a, b []int) bool {
	if b == nil {
		return true
	}
	for i, x := range a {
		if i == len(b) {
			return false
		}
		if x != b[i] {
			return x < b[i]
		}
	}
	return len(a) < len(b)
}
func o108Critical(ctx context.Context, in al.Inputs) (any, error) {
	if e := o108Start(ctx, in, 3); e != nil {
		return nil, e
	}
	d, e := r80Ints(ctx, in["durations"], 1, 32)
	if e != nil {
		return nil, e
	}
	red, e := r80Ints(ctx, in["reductions"], len(d), len(d))
	if e != nil {
		return nil, e
	}
	n := len(d)
	for i, x := range d {
		if x < 0 || red[i] < 0 || red[i] > x {
			return nil, al.Reject(al.Invalid)
		}
		if x > 1000000000000 {
			return nil, al.Reject(al.Limit)
		}
	}
	rows, e := o108Arr(in["arcs"], 0, 256)
	if e != nil {
		return nil, e
	}
	edges := make([][]bool, n)
	ind := make([]int, n)
	for i := range edges {
		edges[i] = make([]bool, n)
	}
	for _, z := range rows {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		v, e := o108Ints(r, "from", "to")
		if e != nil {
			return nil, e
		}
		a, b := v[0], v[1]
		if a < 0 || b < 0 || a >= int64(n) || b >= int64(n) || a == b || edges[a][b] {
			return nil, al.Reject(al.Invalid)
		}
		edges[a][b] = true
		ind[b]++
	}
	order := []int{}
	used := make([]bool, n)
	for range n {
		a := -1
		for i, x := range ind {
			if x == 0 && !used[i] {
				a = i
				break
			}
		}
		if a < 0 {
			return nil, al.Reject(al.Invalid)
		}
		order = append(order, a)
		used[a] = true
		for j, b := range edges[a] {
			if b {
				ind[j]--
			}
		}
	}
	compute := func(change int) (int64, []int, error) {
		length := make([]int64, n)
		paths := make([][]int, n)
		best := int64(-1)
		var witness []int
		for _, u := range order {
			if ctx.Err() != nil {
				return 0, nil, al.Reject(al.Canceled)
			}
			if paths[u] == nil {
				paths[u] = []int{u}
			}
			v := d[u]
			if u == change {
				v -= red[u]
			}
			length[u] += v
			if length[u] > best || length[u] == best && o108Lex(paths[u], witness) {
				best = length[u]
				witness = paths[u]
			}
			for j, ok := range edges[u] {
				if !ok {
					continue
				}
				p := append(append([]int{}, paths[u]...), j)
				if paths[j] == nil || length[u] > length[j] || length[u] == length[j] && o108Lex(p, paths[j]) {
					length[j] = length[u]
					paths[j] = p
				}
			}
		}
		return best, witness, nil
	}
	base, path, e := compute(-1)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i := range d {
		x, p, e := compute(i)
		if e != nil {
			return nil, e
		}
		out = append(out, al.Inputs{"node": int64(i), "after": x, "improvement": base - x, "path": p})
	}
	return wave12Finish(ctx, al.Inputs{"baseline": base, "path": path, "sensitivities": out})
}

type o108Span struct {
	parent any
	op     string
}

func o108Children(ctx context.Context, in al.Inputs) (any, error) {
	if e := o108Start(ctx, in, 2); e != nil {
		return nil, e
	}
	raw, e := o108Arr(in["spans"], 0, 128)
	if e != nil {
		return nil, e
	}
	rr, e := o108Arr(in["rules"], 0, 64)
	if e != nil {
		return nil, e
	}
	spans := map[string]o108Span{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := o108Name(r["id"])
		if e != nil {
			return nil, e
		}
		op, e := o108Name(r["operation"])
		if e != nil {
			return nil, e
		}
		p, ok := r["parent"]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if p != nil {
			if _, e = o108Name(p); e != nil {
				return nil, e
			}
		}
		if _, ok := spans[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		spans[id] = o108Span{p, op}
	}
	type rule struct{ min, max int64 }
	rules := map[string]map[string]rule{}
	for _, z := range rr {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		p, e := o108Name(r["parent_operation"])
		if e != nil {
			return nil, e
		}
		c, e := o108Name(r["child_operation"])
		if e != nil {
			return nil, e
		}
		v, e := o108Ints(r, "min", "max")
		if e != nil {
			return nil, e
		}
		if v[0] < 0 || v[1] < v[0] || v[1] > 128 {
			return nil, al.Reject(al.Invalid)
		}
		if rules[p] == nil {
			rules[p] = map[string]rule{}
		}
		if _, ok = rules[p][c]; ok {
			return nil, al.Reject(al.Invalid)
		}
		rules[p][c] = rule{v[0], v[1]}
	}
	// Validate cycles of known parent references; unresolved parents remain evidence.
	for _, id := range o108Keys(spans) {
		seen := map[string]bool{}
		s := id
		for {
			if seen[s] {
				return nil, al.Reject(al.Invalid)
			}
			seen[s] = true
			x, ok := spans[s]
			if !ok || x.parent == nil {
				break
			}
			s = x.parent.(string)
		}
	}
	counts := map[string]map[string][]string{}
	orphans := []any{}
	for _, id := range o108Keys(spans) {
		s := spans[id]
		if s.parent == nil {
			continue
		}
		p := s.parent.(string)
		if _, ok := spans[p]; !ok {
			orphans = append(orphans, al.Inputs{"id": id, "missing_parent": p})
			continue
		}
		if counts[p] == nil {
			counts[p] = map[string][]string{}
		}
		counts[p][s.op] = append(counts[p][s.op], id)
	}
	out, unexpected := []any{}, []any{}
	valid := len(orphans) == 0
	for _, id := range o108Keys(spans) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s := spans[id]
		r := rules[s.op]
		for _, op := range o108Keys(r) {
			ids := counts[id][op]
			if ids == nil {
				ids = []string{}
			}
			n := int64(len(ids))
			v := r[op]
			ok := n >= v.min && n <= v.max
			if !ok {
				valid = false
			}
			out = append(out, al.Inputs{"parent": id, "child_operation": op, "count": n, "valid": ok, "children": ids})
		}
		if len(r) > 0 {
			for _, op := range o108Keys(counts[id]) {
				if _, ok := r[op]; !ok {
					valid = false
					unexpected = append(unexpected, al.Inputs{"parent": id, "child_operation": op, "children": counts[id][op]})
				}
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"valid": valid, "cardinalities": out, "orphans": orphans, "unexpected": unexpected})
}

type o108Interval struct{ a, b int64 }

func o108Union(a []o108Interval) *big.Int {
	sort.Slice(a, func(i, j int) bool { return a[i].a < a[j].a || a[i].a == a[j].a && a[i].b < a[j].b })
	sum := new(big.Int)
	if len(a) == 0 {
		return sum
	}
	s, e := a[0].a, a[0].b
	for _, x := range a[1:] {
		if x.a > e {
			sum.Add(sum, o108Diff(e, s))
			s, e = x.a, x.b
		} else if x.b > e {
			e = x.b
		}
	}
	return sum.Add(sum, o108Diff(e, s))
}
func o108Exclusive(ctx context.Context, in al.Inputs) (any, error) {
	if e := o108Start(ctx, in, 3); e != nil {
		return nil, e
	}
	v, e := o108Ints(in, "start", "end")
	if e != nil {
		return nil, e
	}
	if v[0] > v[1] {
		return nil, al.Reject(al.Invalid)
	}
	raw, e := o108Arr(in["children"], 0, 128)
	if e != nil {
		return nil, e
	}
	mandatory, possible := []o108Interval{}, []o108Interval{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := o108Ints(r, "start_lower", "start_upper", "end_lower", "end_upper")
		if e != nil {
			return nil, e
		}
		if a[0] < v[0] || a[1] > v[1] || a[2] < v[0] || a[3] > v[1] || a[0] > a[1] || a[2] > a[3] || a[0] > a[3] {
			return nil, al.Reject(al.Invalid)
		}
		if a[1] < a[2] {
			mandatory = append(mandatory, o108Interval{a[1], a[2]})
		}
		possible = append(possible, o108Interval{a[0], a[3]})
	}
	total := o108Diff(v[1], v[0])
	lo, hi := o108Union(mandatory), o108Union(possible)
	return wave12Finish(ctx, al.Inputs{"parent_ticks": total.String(), "covered_lower": lo.String(), "covered_upper": hi.String(), "exclusive_lower": new(big.Int).Sub(total, hi).String(), "exclusive_upper": new(big.Int).Sub(total, lo).String()})
}
func o108Wrap(ctx context.Context, in al.Inputs) (any, error) {
	if e := o108Start(ctx, in, 2); e != nil {
		return nil, e
	}
	mod, ok := in["modulus"].(int64)
	if !ok || mod < 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := o108Arr(in["pairs"], 0, 128)
	if e != nil {
		return nil, e
	}
	M := big.NewInt(mod)
	out := []any{}
	for i, z := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		v, e := o108Ints(r, "start", "end", "before", "after", "max_increment")
		if e != nil {
			return nil, e
		}
		if v[0] >= v[1] || v[2] < 0 || v[2] >= mod || v[3] < 0 || v[3] >= mod || v[4] < 0 {
			return nil, al.Reject(al.Invalid)
		}
		residue := new(big.Int).Mod(o108Diff(v[3], v[2]), M)
		limit := big.NewInt(v[4])
		if residue.Cmp(limit) > 0 {
			out = append(out, al.Inputs{"ordinal": int64(i), "feasible": false, "delta_lower": nil, "delta_upper": nil, "wraps_lower": nil, "wraps_upper": nil, "possibilities": nil})
			continue
		}
		steps := new(big.Int).Quo(new(big.Int).Sub(limit, residue), M)
		upper := new(big.Int).Add(residue, new(big.Int).Mul(steps, M))
		wrapLo := new(big.Int).Quo(new(big.Int).Add(big.NewInt(v[2]), residue), M)
		wrapHi := new(big.Int).Quo(new(big.Int).Add(big.NewInt(v[2]), upper), M)
		out = append(out, al.Inputs{"ordinal": int64(i), "feasible": true, "delta_lower": residue.String(), "delta_upper": upper.String(), "wraps_lower": wrapLo.String(), "wraps_upper": wrapHi.String(), "possibilities": new(big.Int).Add(steps, big.NewInt(1)).String()})
	}
	return wave12Finish(ctx, al.Inputs{"pairs": out})
}
func o108Counter(v any) (*int64, error) {
	if v == nil {
		return nil, nil
	}
	x, ok := v.(int64)
	if !ok || x < 0 {
		return nil, al.Reject(al.Invalid)
	}
	return &x, nil
}

type o108Sample struct {
	t int64
	v *int64
}
type o108ResetRow struct {
	t             int64
	before, after *int64
}

func o108Reset(ctx context.Context, in al.Inputs) (any, error) {
	if e := o108Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rate, ok := in["max_rate"].(int64)
	if !ok || rate < 0 {
		return nil, al.Reject(al.Invalid)
	}
	raw, e := o108Arr(in["samples"], 2, 128)
	if e != nil {
		return nil, e
	}
	rr, e := o108Arr(in["resets"], 0, 128)
	if e != nil {
		return nil, e
	}
	samples := []o108Sample{}
	resets := []o108ResetRow{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		t, p := r["tick"].(int64)
		v, q := r["value"]
		if !p || !q {
			return nil, al.Reject(al.Invalid)
		}
		x, e := o108Counter(v)
		if e != nil {
			return nil, e
		}
		if x == nil {
			return nil, al.Reject(al.Invalid)
		}
		samples = append(samples, o108Sample{t, x})
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].t < samples[j].t })
	seen := map[int64]bool{}
	for _, s := range samples {
		if seen[s.t] {
			return nil, al.Reject(al.Invalid)
		}
		seen[s.t] = true
	}
	for _, z := range rr {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		t, p := r["tick"].(int64)
		b, q := r["before"]
		a, w := r["after"]
		if !p || !q || !w || seen[t] || t <= samples[0].t || t >= samples[len(samples)-1].t {
			return nil, al.Reject(al.Invalid)
		}
		x, e := o108Counter(b)
		if e != nil {
			return nil, e
		}
		y, e := o108Counter(a)
		if e != nil {
			return nil, e
		}
		seen[t] = true
		resets = append(resets, o108ResetRow{t, x, y})
	}
	sort.Slice(resets, func(i, j int) bool { return resets[i].t < resets[j].t })
	out := []any{}
	totalLo, totalHi := new(big.Int), new(big.Int)
	max := big.NewInt(1<<63 - 1)
	segment := func(a, b o108Sample) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		limit := new(big.Int).Mul(o108Diff(b.t, a.t), big.NewInt(rate))
		lo := new(big.Int)
		hi := o108Min(limit, max)
		known := a.v != nil && b.v != nil
		if known {
			lo = o108Diff(*b.v, *a.v)
			if lo.Sign() < 0 || lo.Cmp(limit) > 0 {
				return al.Reject(al.Conflict)
			}
			hi = new(big.Int).Set(lo)
		} else {
			if a.v != nil {
				hi = o108Min(hi, new(big.Int).Sub(max, big.NewInt(*a.v)))
			}
			if b.v != nil {
				hi = o108Min(hi, big.NewInt(*b.v))
			}
		}
		totalLo.Add(totalLo, lo)
		totalHi.Add(totalHi, hi)
		out = append(out, al.Inputs{"start": a.t, "end": b.t, "before": a.v, "after": b.v, "known": known, "delta_lower": lo.String(), "delta_upper": hi.String()})
		return nil
	}
	j := 0
	for i := 1; i < len(samples); i++ {
		a := samples[i-1]
		b := samples[i]
		for j < len(resets) && resets[j].t < b.t {
			r := resets[j]
			if e = segment(a, o108Sample{r.t, r.before}); e != nil {
				return nil, e
			}
			a = o108Sample{r.t, r.after}
			j++
		}
		if e = segment(a, b); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, al.Inputs{"segments": out, "delta_lower": totalLo.String(), "delta_upper": totalHi.String(), "exact": totalLo.Cmp(totalHi) == 0})
}
func o108Median(a []*big.Int) string {
	sort.Slice(a, func(i, j int) bool { return a[i].Cmp(a[j]) < 0 })
	n := len(a)
	if n%2 != 0 {
		return a[n/2].String()
	}
	return new(big.Rat).SetFrac(new(big.Int).Add(a[n/2-1], a[n/2]), big.NewInt(2)).RatString()
}
func o108Latency(ctx context.Context, in al.Inputs) (any, error) {
	if e := o108Start(ctx, in, 2); e != nil {
		return nil, e
	}
	threshold, ok := in["threshold"].(int64)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	raw, e := o108Arr(in["pairs"], 1, 128)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	ls, hs := []*big.Int{}, []*big.Int{}
	seen := map[string]bool{}
	guaranteed, possible := int64(0), int64(0)
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := o108Name(r["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		v, e := o108Ints(r, "before_lower", "before_upper", "after_lower", "after_upper")
		if e != nil {
			return nil, e
		}
		if v[0] < 0 || v[2] < 0 || v[1] < v[0] || v[3] < v[2] {
			return nil, al.Reject(al.Invalid)
		}
		l, h := o108Diff(v[2], v[1]), o108Diff(v[3], v[0])
		ls = append(ls, l)
		hs = append(hs, h)
		state := "possible"
		if l.Cmp(big.NewInt(threshold)) > 0 {
			guaranteed++
			possible++
			state = "guaranteed"
		} else if h.Cmp(big.NewInt(threshold)) > 0 {
			possible++
		} else {
			state = "excluded"
		}
		rows = append(rows, al.Inputs{"id": id, "lower": l.String(), "upper": h.String(), "above_threshold": state})
	}
	return wave12Finish(ctx, al.Inputs{"pairs": rows, "median_lower": o108Median(ls), "median_upper": o108Median(hs), "guaranteed_above": guaranteed, "possible_above": possible})
}
func o108Rat(a, b int64) string { return new(big.Rat).SetFrac64(a, b).RatString() }
func o108Jaccard(ctx context.Context, in al.Inputs) (any, error) {
	if e := o108Start(ctx, in, 1); e != nil {
		return nil, e
	}
	raw, e := o108Arr(in["windows"], 0, 128)
	if e != nil {
		return nil, e
	}
	forcedI, possibleI, forcedU, possibleU, forcedNonI := int64(0), int64(0), int64(0), int64(0), int64(0)
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		v, e := o108Ints(r, "left", "right")
		if e != nil {
			return nil, e
		}
		a, b := v[0], v[1]
		if a < -1 || a > 1 || b < -1 || b > 1 {
			return nil, al.Reject(al.Invalid)
		}
		if a == 1 && b == 1 {
			forcedI++
		}
		if a != 0 && b != 0 {
			possibleI++
		}
		if a == 1 || b == 1 {
			forcedU++
			if a == 0 || b == 0 {
				forcedNonI++
			}
		}
		if a != 0 || b != 0 {
			possibleU++
		}
	}
	var lo, hi any
	if possibleU > 0 {
		lo = o108Rat(forcedI, possibleU)
		den := possibleI + forcedNonI
		if den == 0 {
			hi = "0"
		} else {
			hi = o108Rat(possibleI, den)
		}
	}
	return wave12Finish(ctx, al.Inputs{"lower": lo, "upper": hi, "zero_union_possible": forcedU == 0, "intersection_lower": forcedI, "intersection_upper": possibleI, "union_lower": forcedU, "union_upper": possibleU})
}
func o108Onset(ctx context.Context, in al.Inputs) (any, error) {
	if e := o108Start(ctx, in, 1); e != nil {
		return nil, e
	}
	raw, e := o108Arr(in["incidents"], 1, 128)
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	rows := []any{}
	sumLo, sumHi := new(big.Int), new(big.Int)
	gl, pl, gr, pr, pt := int64(0), int64(0), int64(0), int64(0), int64(0)
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := o108Name(r["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		v, e := o108Ints(r, "left_lower", "left_upper", "right_lower", "right_upper")
		if e != nil {
			return nil, e
		}
		if v[0] > v[1] || v[2] > v[3] {
			return nil, al.Reject(al.Invalid)
		}
		lo, hi := o108Diff(v[2], v[1]), o108Diff(v[3], v[0])
		sumLo.Add(sumLo, lo)
		sumHi.Add(sumHi, hi)
		if lo.Sign() > 0 {
			gl++
		}
		if hi.Sign() > 0 {
			pl++
		}
		if hi.Sign() < 0 {
			gr++
		}
		if lo.Sign() < 0 {
			pr++
		}
		if lo.Sign() <= 0 && hi.Sign() >= 0 {
			pt++
		}
		rows = append(rows, al.Inputs{"id": id, "lag_lower": lo.String(), "lag_upper": hi.String()})
	}
	den := big.NewInt(int64(len(raw)))
	return wave12Finish(ctx, al.Inputs{"incidents": rows, "guaranteed_left_precedes": gl, "possible_left_precedes": pl, "guaranteed_right_precedes": gr, "possible_right_precedes": pr, "possible_tie": pt, "mean_lag_lower": new(big.Rat).SetFrac(sumLo, den).RatString(), "mean_lag_upper": new(big.Rat).SetFrac(sumHi, den).RatString()})
}
func o108Outage(ctx context.Context, in al.Inputs) (any, error) {
	if e := o108Start(ctx, in, 2); e != nil {
		return nil, e
	}
	s, e := r80Ints(ctx, in["status"], 1, 128)
	if e != nil {
		return nil, e
	}
	for _, x := range s {
		if x < -1 || x > 1 {
			return nil, al.Reject(al.Invalid)
		}
	}
	budget, ok := in["max_transitions"].(int64)
	if !ok || budget < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if budget > int64(len(s)-1) {
		return nil, al.Reject(al.Limit)
	}
	type state struct{ last, count int }
	type result struct {
		lo, hi    int
		low, high []int
	}
	dp := map[state]result{{-1, 0}: {0, 0, []int{}, []int{}}}
	for _, v := range s {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		next := map[state]result{}
		for k, r := range dp {
			for x := 0; x <= 1; x++ {
				if v >= 0 && int64(x) != v {
					continue
				}
				c := k.count
				if k.last >= 0 && k.last != x {
					c++
				}
				if c > int(budget) {
					continue
				}
				key := state{x, c}
				a, b := append(append([]int{}, r.low...), x), append(append([]int{}, r.high...), x)
				lo, hi := r.lo+x, r.hi+x
				prior, ok := next[key]
				if !ok {
					prior = result{lo, hi, a, b}
				} else {
					if lo < prior.lo || lo == prior.lo && o108Lex(a, prior.low) {
						prior.lo, prior.low = lo, a
					}
					if hi > prior.hi || hi == prior.hi && o108Lex(b, prior.high) {
						prior.hi, prior.high = hi, b
					}
				}
				next[key] = prior
			}
		}
		dp = next
	}
	if len(dp) == 0 {
		return wave12Finish(ctx, al.Inputs{"feasible": false, "down_lower": nil, "down_upper": nil, "lower_witness": nil, "upper_witness": nil})
	}
	var best result
	found := false
	for _, r := range dp {
		if !found {
			best = r
			found = true
			continue
		}
		if r.lo < best.lo || r.lo == best.lo && o108Lex(r.low, best.low) {
			best.lo, best.low = r.lo, r.low
		}
		if r.hi > best.hi || r.hi == best.hi && o108Lex(r.high, best.high) {
			best.hi, best.high = r.hi, r.high
		}
	}
	return wave12Finish(ctx, al.Inputs{"feasible": true, "down_lower": int64(best.lo), "down_upper": int64(best.hi), "lower_witness": best.low, "upper_witness": best.high})
}
