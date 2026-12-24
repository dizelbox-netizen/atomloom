package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/bits"
)

func registerDataTransformWave36(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.discover_minimal_keys", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "fields": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: discoverMinimalKeys},
		{Descriptor: al.Spec{Name: "records.discover_minimal_determinants", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "fields": al.Array, "target": al.String}, Output: al.Records, Effect: al.Pure}, Apply: discoverMinimalDeterminants},
		{Descriptor: al.Spec{Name: "records.audit_tuple_inclusion", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records, "left_fields": al.Array, "right_fields": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: auditTupleInclusion},
		{Descriptor: al.Spec{Name: "records.decompose_binary_relation", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "left_fields": al.Array, "right_fields": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: decomposeBinaryRelation},
		{Descriptor: al.Spec{Name: "records.compute_attribute_closure", Version: "1.0.0", Inputs: al.Ports{"fields": al.Array, "rules": al.Records, "seed": al.Array}, Output: al.Array, Effect: al.Pure}, Apply: computeAttributeClosure},
		{Descriptor: al.Spec{Name: "records.minimize_functional_dependency_cover", Version: "1.0.0", Inputs: al.Ports{"fields": al.Array, "rules": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: minimizeFunctionalDependencyCover},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave36Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave36FieldValues(ctx context.Context, v any, fields []string) ([][]any, error) {
	rows, e := wave12Rows(v)
	if e != nil {
		return nil, e
	}
	out := make([][]any, 0, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		xs := make([]any, 0, len(fields))
		for _, f := range fields {
			x, ok := row[f]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			switch x.(type) {
			case nil, bool, int64, string:
			default:
				return nil, al.Reject(al.Invalid)
			}
			b, e := json.Marshal(x)
			if e != nil || len(b) > 4096 {
				return nil, al.Reject(al.Limit)
			}
			xs = append(xs, x)
		}
		out = append(out, xs)
	}
	return out, nil
}
func wave36Key(xs []any) string { b, _ := json.Marshal(xs); return string(b) }
func wave36MaskValues(xs []any, m uint) []any {
	out := make([]any, 0)
	for i, x := range xs {
		if m&(1<<i) != 0 {
			out = append(out, x)
		}
	}
	return out
}
func wave36Names(fields []string, m uint) []any {
	out := make([]any, 0)
	for i, f := range fields {
		if m&(1<<i) != 0 {
			out = append(out, f)
		}
	}
	return out
}
func wave36Discover(ctx context.Context, in al.Inputs, fd bool) (any, error) {
	n := 2
	if fd {
		n = 3
	}
	if e := wave36Start(ctx, in, n); e != nil {
		return nil, e
	}
	fields, e := wave12Names(in["fields"], 8, false)
	if e != nil {
		return nil, e
	}
	all := append([]string{}, fields...)
	if fd {
		target, e := wave12Text(in["target"])
		if e != nil {
			return nil, e
		}
		for _, f := range fields {
			if f == target {
				return nil, al.Reject(al.Invalid)
			}
		}
		all = append(all, target)
	}
	rows, e := wave36FieldValues(ctx, in["rows"], all)
	if e != nil {
		return nil, e
	}
	if len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	limit := uint(1 << len(fields))
	if len(rows)*int(limit) > 65536 {
		return nil, al.Reject(al.Limit)
	}
	minimal := make([]uint, 0)
	out := make([]any, 0)
	start := uint(1)
	if fd {
		start = 0
	}
	for size := 0; size <= len(fields); size++ {
		for m := start; m < limit; m++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if bits.OnesCount(m) != size {
				continue
			}
			skip := false
			for _, p := range minimal {
				if m&p == p {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
			seen := map[string]string{}
			valid := true
			for _, xs := range rows {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				k := wave36Key(wave36MaskValues(xs[:len(fields)], m))
				val := ""
				if fd {
					val = wave36Key(xs[len(fields):])
				}
				if old, ok := seen[k]; ok && (!fd || old != val) {
					valid = false
					break
				}
				seen[k] = val
			}
			if valid {
				minimal = append(minimal, m)
				out = append(out, al.Inputs{"fields": wave36Names(fields, m)})
			}
		}
	}
	return wave12Finish(ctx, out)
}
func discoverMinimalKeys(ctx context.Context, in al.Inputs) (any, error) {
	return wave36Discover(ctx, in, false)
}
func discoverMinimalDeterminants(ctx context.Context, in al.Inputs) (any, error) {
	return wave36Discover(ctx, in, true)
}
func auditTupleInclusion(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave36Start(ctx, in, 4); e != nil {
		return nil, e
	}
	lf, e := wave12Names(in["left_fields"], 8, false)
	if e != nil {
		return nil, e
	}
	rf, e := wave12Names(in["right_fields"], 8, false)
	if e != nil {
		return nil, e
	}
	if len(lf) != len(rf) {
		return nil, al.Reject(al.Invalid)
	}
	left, e := wave36FieldValues(ctx, in["left"], lf)
	if e != nil {
		return nil, e
	}
	right, e := wave36FieldValues(ctx, in["right"], rf)
	if e != nil {
		return nil, e
	}
	lc, rc := map[string]int64{}, map[string]int64{}
	for _, xs := range right {
		rc[wave36Key(xs)]++
	}
	for _, xs := range left {
		lc[wave36Key(xs)]++
	}
	seen := map[string]bool{}
	out := make([]any, 0, len(lc))
	for _, xs := range left {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k := wave36Key(xs)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, al.Inputs{"tuple": xs, "left_count": lc[k], "right_count": rc[k], "included": rc[k] > 0})
	}
	return wave12Finish(ctx, out)
}
func decomposeBinaryRelation(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave36Start(ctx, in, 3); e != nil {
		return nil, e
	}
	lf, e := wave12Names(in["left_fields"], 8, false)
	if e != nil {
		return nil, e
	}
	rf, e := wave12Names(in["right_fields"], 8, false)
	if e != nil {
		return nil, e
	}
	fields := append([]string{}, lf...)
	index := map[string]int{}
	for i, f := range fields {
		index[f] = i
	}
	var common []string
	for _, f := range rf {
		if _, ok := index[f]; ok {
			common = append(common, f)
		} else {
			index[f] = len(fields)
			fields = append(fields, f)
		}
	}
	if len(fields) > 16 {
		return nil, al.Reject(al.Limit)
	}
	vals, e := wave36FieldValues(ctx, in["rows"], fields)
	if e != nil {
		return nil, e
	}
	left, right := make([]any, 0), make([]any, 0)
	lc, rc := map[string]int64{}, map[string]int64{}
	ls, rs, base := map[string]bool{}, map[string]bool{}, map[string]bool{}
	project := func(xs []any, fs []string) ([]any, al.Inputs) {
		vs := make([]any, 0, len(fs))
		r := al.Inputs{}
		for _, f := range fs {
			v := xs[index[f]]
			vs = append(vs, v)
			r[f] = v
		}
		return vs, r
	}
	for _, xs := range vals {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		base[wave36Key(xs)] = true
		shared, _ := project(xs, common)
		sk := wave36Key(shared)
		lv, lr := project(xs, lf)
		lk := wave36Key(lv)
		if !ls[lk] {
			ls[lk] = true
			left = append(left, lr)
			lc[sk]++
		}
		rv, rr := project(xs, rf)
		rk := wave36Key(rv)
		if !rs[rk] {
			rs[rk] = true
			right = append(right, rr)
			rc[sk]++
		}
	}
	var joined int64
	for k, n := range lc {
		joined += n * rc[k]
	}
	count := int64(len(base))
	return wave12Finish(ctx, al.Inputs{"left": left, "right": right, "source_distinct_count": count, "join_distinct_count": joined, "spurious_count": joined - count, "lossless": joined == count})
}

type wave36Rule struct{ lhs, rhs uint }

func wave36FDs(ctx context.Context, in al.Inputs) ([]string, []wave36Rule, map[string]uint, error) {
	fields, e := wave12Names(in["fields"], 8, false)
	if e != nil {
		return nil, nil, nil, e
	}
	idx := map[string]uint{}
	for i, f := range fields {
		idx[f] = 1 << i
	}
	rows, e := wave12Rows(in["rules"])
	if e != nil {
		return nil, nil, nil, e
	}
	if len(rows) > 64 {
		return nil, nil, nil, al.Reject(al.Limit)
	}
	out := make([]wave36Rule, 0, len(rows))
	seen := map[wave36Rule]bool{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, nil, nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, nil, nil, al.Reject(al.Invalid)
		}
		lhs, e := wave12Names(r["lhs"], 8, true)
		if e != nil {
			return nil, nil, nil, e
		}
		right, e := wave12Text(r["rhs"])
		if e != nil {
			return nil, nil, nil, e
		}
		rhs := idx[right]
		if rhs == 0 {
			return nil, nil, nil, al.Reject(al.Invalid)
		}
		var m uint
		for _, f := range lhs {
			v := idx[f]
			if v == 0 {
				return nil, nil, nil, al.Reject(al.Invalid)
			}
			m |= v
		}
		rule := wave36Rule{m, rhs}
		if seen[rule] {
			return nil, nil, nil, al.Reject(al.Conflict)
		}
		seen[rule] = true
		out = append(out, rule)
	}
	return fields, out, idx, nil
}
func wave36Closure(seed uint, rules []wave36Rule, skip int) uint {
	for {
		old := seed
		for i, r := range rules {
			if i != skip && seed&r.lhs == r.lhs {
				seed |= r.rhs
			}
		}
		if old == seed {
			return seed
		}
	}
}
func computeAttributeClosure(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave36Start(ctx, in, 3); e != nil {
		return nil, e
	}
	fields, rules, idx, e := wave36FDs(ctx, in)
	if e != nil {
		return nil, e
	}
	seed, e := wave12Names(in["seed"], 8, true)
	if e != nil {
		return nil, e
	}
	var m uint
	for _, f := range seed {
		v := idx[f]
		if v == 0 {
			return nil, al.Reject(al.Invalid)
		}
		m |= v
	}
	return wave12Finish(ctx, wave36Names(fields, wave36Closure(m, rules, -1)))
}
func minimizeFunctionalDependencyCover(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave36Start(ctx, in, 2); e != nil {
		return nil, e
	}
	fields, rules, _, e := wave36FDs(ctx, in)
	if e != nil {
		return nil, e
	}
	for i := range rules {
		for b := range fields {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			bit := uint(1 << b)
			r := rules[i]
			if r.lhs&bit != 0 && wave36Closure(r.lhs&^bit, rules, -1)&r.rhs != 0 {
				rules[i].lhs &^= bit
			}
		}
	}
	for i := 0; i < len(rules); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := rules[i]
		if wave36Closure(r.lhs, rules, i)&r.rhs != 0 {
			rules = append(rules[:i], rules[i+1:]...)
		} else {
			i++
		}
	}
	out := make([]any, 0, len(rules))
	for _, r := range rules {
		out = append(out, al.Inputs{"lhs": wave36Names(fields, r.lhs), "rhs": fields[bits.TrailingZeros(r.rhs)]})
	}
	return wave12Finish(ctx, out)
}
