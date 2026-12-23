package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strconv"
)

func registerDataTransformWave24(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.partition_by_field_contract", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "rules": al.Records, "allow_extra": al.Bool}, Output: al.Object, Effect: al.Pure}, Apply: partitionByFieldContract},
		{Descriptor: al.Spec{Name: "records.parse_canonical_scalar_columns", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "rules": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: parseCanonicalScalarColumns},
		{Descriptor: al.Spec{Name: "records.convert_affine_integer_fields", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "rules": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: convertAffineIntegerFields},
		{Descriptor: al.Spec{Name: "records.materialize_sparse_indicator_features", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "features": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: materializeSparseIndicatorFeatures},
		{Descriptor: al.Spec{Name: "records.expand_sparse_indicator_features", Version: "1.0.0", Inputs: al.Ports{"data": al.Object}, Output: al.Records, Effect: al.Pure}, Apply: expandSparseIndicatorFeatures},
		{Descriptor: al.Spec{Name: "records.match_compound_reference_ordinals", Version: "1.0.0", Inputs: al.Ports{"parents": al.Records, "children": al.Records, "parent_fields": al.Array, "child_fields": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: matchCompoundReferenceOrdinals},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave24Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave24Copy(r al.Inputs) al.Inputs {
	m := al.Inputs{}
	for k, v := range r {
		m[k] = v
	}
	return m
}
func wave24Kind(v any, kind string) bool {
	switch kind {
	case "int64":
		_, ok := v.(int64)
		return ok
	case "bool":
		_, ok := v.(bool)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "object":
		_, ok := v.(al.Inputs)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "records":
		a, ok := v.([]any)
		if !ok {
			return false
		}
		for _, x := range a {
			if _, ok := x.(al.Inputs); !ok {
				return false
			}
		}
		return true
	}
	return false
}
func wave24Rules(ctx context.Context, in al.Inputs, n, cap int) ([]any, []any, error) {
	if e := wave24Start(ctx, in, n); e != nil {
		return nil, nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, nil, e
	}
	rules, e := wave12Rows(in["rules"])
	if e != nil {
		return nil, nil, e
	}
	if len(rules) > cap || len(rows)*len(rules) > 32768 {
		return nil, nil, al.Reject(al.Limit)
	}
	return rows, rules, nil
}
func partitionByFieldContract(ctx context.Context, in al.Inputs) (any, error) {
	rows, rules, e := wave24Rules(ctx, in, 3, 64)
	if e != nil {
		return nil, e
	}
	extra, ok := in["allow_extra"].(bool)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	type rule struct {
		f, k          string
		req, nullable bool
	}
	rs := make([]rule, 0, len(rules))
	seen := map[string]bool{}
	for _, raw := range rules {
		r := raw.(al.Inputs)
		if len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		f, e := wave12Text(r["field"])
		if e != nil {
			return nil, e
		}
		k, p := r["kind"].(string)
		req, q := r["required"].(bool)
		nullable, z := r["nullable"].(bool)
		if !p || !q || !z || seen[f] || !(k == "int64" || k == "bool" || k == "string" || k == "object" || k == "array" || k == "records") {
			return nil, al.Reject(al.Invalid)
		}
		seen[f] = true
		rs = append(rs, rule{f, k, req, nullable})
	}
	accepted, rejected := make([]any, 0), make([]any, 0)
	total := 0
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		issues := make([]any, 0)
		add := func(f, code string) { issues = append(issues, al.Inputs{"field": f, "code": code}) }
		for _, rule := range rs {
			v, p := r[rule.f]
			if !p {
				if rule.req {
					add(rule.f, "missing")
				}
				continue
			}
			if v == nil {
				if !rule.nullable {
					add(rule.f, "null")
				}
				continue
			}
			if !wave24Kind(v, rule.k) {
				add(rule.f, "type")
			}
		}
		if !extra {
			names := make([]string, 0)
			for f := range r {
				if !seen[f] {
					names = append(names, f)
				}
			}
			sort.Strings(names)
			for _, f := range names {
				add(f, "extra")
			}
		}
		total += len(issues)
		if total > 32768 {
			return nil, al.Reject(al.Limit)
		}
		if len(issues) == 0 {
			accepted = append(accepted, al.Inputs{"ordinal": int64(i), "row": r})
		} else {
			rejected = append(rejected, al.Inputs{"ordinal": int64(i), "row": r, "issues": issues})
		}
	}
	return wave12Finish(ctx, al.Inputs{"accepted": accepted, "rejected": rejected})
}
func parseCanonicalScalarColumns(ctx context.Context, in al.Inputs) (any, error) {
	rows, rules, e := wave24Rules(ctx, in, 2, 32)
	if e != nil {
		return nil, e
	}
	type rule struct {
		f, k     string
		nullable bool
	}
	rs := make([]rule, 0, len(rules))
	seen := map[string]bool{}
	for _, raw := range rules {
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		f, e := wave12Text(r["field"])
		if e != nil {
			return nil, e
		}
		k, p := r["kind"].(string)
		nullable, q := r["nullable"].(bool)
		if !p || !q || (k != "int64" && k != "bool") || seen[f] {
			return nil, al.Reject(al.Invalid)
		}
		seen[f] = true
		rs = append(rs, rule{f, k, nullable})
	}
	out := make([]any, 0, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := wave24Copy(raw.(al.Inputs))
		for _, rule := range rs {
			v, p := r[rule.f]
			if !p {
				return nil, al.Reject(al.Invalid)
			}
			if v == nil && rule.nullable {
				continue
			}
			s, ok := v.(string)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if rule.k == "bool" {
				if s != "true" && s != "false" {
					return nil, al.Reject(al.Invalid)
				}
				r[rule.f] = s == "true"
			} else {
				n, e := strconv.ParseInt(s, 10, 64)
				if e != nil || strconv.FormatInt(n, 10) != s {
					return nil, al.Reject(al.Invalid)
				}
				r[rule.f] = n
			}
		}
		out = append(out, r)
	}
	return wave12Finish(ctx, out)
}
func convertAffineIntegerFields(ctx context.Context, in al.Inputs) (any, error) {
	rows, rules, e := wave24Rules(ctx, in, 2, 32)
	if e != nil {
		return nil, e
	}
	type rule struct {
		f       string
		n, o, d int64
	}
	rs := make([]rule, 0, len(rules))
	seen := map[string]bool{}
	for _, raw := range rules {
		r := raw.(al.Inputs)
		if len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		f, e := wave12Text(r["field"])
		if e != nil {
			return nil, e
		}
		n, p := r["numerator"].(int64)
		o, q := r["offset"].(int64)
		d, z := r["denominator"].(int64)
		if !p || !q || !z || n == 0 || d < 1 || seen[f] {
			return nil, al.Reject(al.Invalid)
		}
		seen[f] = true
		rs = append(rs, rule{f, n, o, d})
	}
	out := make([]any, 0, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := wave24Copy(raw.(al.Inputs))
		for _, rule := range rs {
			v, ok := r[rule.f].(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			num := new(big.Int).Add(new(big.Int).Mul(big.NewInt(v), big.NewInt(rule.n)), big.NewInt(rule.o))
			quo, rem := new(big.Int), new(big.Int)
			quo.QuoRem(num, big.NewInt(rule.d), rem)
			if rem.Sign() != 0 {
				return nil, al.Reject(al.Invalid)
			}
			if !quo.IsInt64() {
				return nil, al.Reject(al.Limit)
			}
			r[rule.f] = quo.Int64()
		}
		out = append(out, r)
	}
	return wave12Finish(ctx, out)
}
func wave24Scalar(v any) (string, error) {
	switch v.(type) {
	case nil, bool, int64, string:
	default:
		return "", al.Reject(al.Invalid)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > 4096 {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}
func materializeSparseIndicatorFeatures(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave24Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	features, e := wave12Rows(in["features"])
	if e != nil {
		return nil, e
	}
	if len(features) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(features) > 64 || len(rows)*len(features) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	type feature struct{ f, wire string }
	defs := make([]feature, 0, len(features))
	names := make([]any, 0, len(features))
	seen := map[string]bool{}
	for _, raw := range features {
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		name, e := wave12Text(r["name"])
		if e != nil {
			return nil, e
		}
		f, e := wave12Text(r["field"])
		if e != nil {
			return nil, e
		}
		v, p := r["value"]
		if !p || seen[name] {
			return nil, al.Reject(al.Invalid)
		}
		wire, e := wave24Scalar(v)
		if e != nil {
			return nil, e
		}
		seen[name] = true
		names = append(names, name)
		defs = append(defs, feature{f, wire})
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		yes, missing := make([]any, 0), make([]any, 0)
		for j, d := range defs {
			v, p := r[d.f]
			if !p {
				missing = append(missing, int64(j))
				continue
			}
			wire, e := wave24Scalar(v)
			if e != nil {
				return nil, e
			}
			if wire == d.wire {
				yes = append(yes, int64(j))
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "true": yes, "missing": missing})
	}
	return wave12Finish(ctx, al.Inputs{"features": names, "rows": out})
}
func wave24Names(v any, cap int) ([]string, error) {
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	out := make([]string, 0, len(a))
	seen := map[string]bool{}
	for _, raw := range a {
		s, e := wave12Text(raw)
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}
func expandSparseIndicatorFeatures(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave24Start(ctx, in, 1); e != nil {
		return nil, e
	}
	data, ok := in["data"].(al.Inputs)
	if !ok || len(data) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	features, e := wave24Names(data["features"], 64)
	if e != nil {
		return nil, e
	}
	rows, e := wave12Rows(data["rows"])
	if e != nil {
		return nil, e
	}
	if len(rows)*len(features) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		ord, p := r["ordinal"].(int64)
		if !p || ord != int64(i) {
			return nil, al.Reject(al.Invalid)
		}
		vals := al.Inputs{}
		for _, f := range features {
			vals[f] = false
		}
		seen := map[int64]bool{}
		for _, name := range []string{"true", "missing"} {
			a, p := r[name].([]any)
			if !p {
				return nil, al.Reject(al.Invalid)
			}
			prev := int64(-1)
			for _, raw := range a {
				x, p := raw.(int64)
				if !p || x <= prev || x < 0 || x >= int64(len(features)) || seen[x] {
					return nil, al.Reject(al.Invalid)
				}
				prev = x
				seen[x] = true
				if name == "true" {
					vals[features[x]] = true
				} else {
					vals[features[x]] = nil
				}
			}
		}
		out = append(out, al.Inputs{"ordinal": ord, "values": vals})
	}
	return wave12Finish(ctx, out)
}
func matchCompoundReferenceOrdinals(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave24Start(ctx, in, 4); e != nil {
		return nil, e
	}
	parents, e := wave12Rows(in["parents"])
	if e != nil {
		return nil, e
	}
	children, e := wave12Rows(in["children"])
	if e != nil {
		return nil, e
	}
	pf, e := wave24Names(in["parent_fields"], 8)
	if e != nil {
		return nil, e
	}
	cf, e := wave24Names(in["child_fields"], 8)
	if e != nil {
		return nil, e
	}
	if len(pf) != len(cf) {
		return nil, al.Reject(al.Invalid)
	}
	key := func(r al.Inputs, fields []string) (string, error) {
		vals := make([]any, 0, len(fields))
		for _, f := range fields {
			v, p := r[f]
			if !p {
				return "", al.Reject(al.Invalid)
			}
			if _, e := wave24Scalar(v); e != nil {
				return "", e
			}
			vals = append(vals, v)
		}
		b, e := json.Marshal(vals)
		if e != nil {
			return "", al.Reject(al.Invalid)
		}
		return string(b), nil
	}
	idx := map[string]int64{}
	for i, raw := range parents {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, e := key(raw.(al.Inputs), pf)
		if e != nil {
			return nil, e
		}
		if _, p := idx[k]; p {
			return nil, al.Reject(al.Conflict)
		}
		idx[k] = int64(i)
	}
	out := make([]any, 0, len(children))
	for i, raw := range children {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		k, e := key(raw.(al.Inputs), cf)
		if e != nil {
			return nil, e
		}
		j, p := idx[k]
		var parent any
		if p {
			parent = j
		}
		out = append(out, al.Inputs{"child_ordinal": int64(i), "parent_ordinal": parent})
	}
	return wave12Finish(ctx, out)
}
