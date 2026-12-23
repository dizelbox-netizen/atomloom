package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"reflect"
	"strings"
	"unicode/utf8"
)

const wave13Limit = 4096
const wave13Wire = 1 << 20
const wave13Work = 1 << 20

func registerDataTransformWave13(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.range_join_int", Version: "1.0.0", Inputs: al.Ports{"points": al.Records, "ranges": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: rangeJoin},
		{Descriptor: al.Spec{Name: "records.join_nearest_keyed_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records, "tolerance": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: joinNearestKeyed},
		{Descriptor: al.Spec{Name: "records.match_scalar_templates", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "templates": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: matchScalarTemplates},
		{Descriptor: al.Spec{Name: "records.classify_integer_rules", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "rules": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: classifyIntegerRules},
		{Descriptor: al.Spec{Name: "records.match_tag_sets", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records, "numerator": al.Int, "denominator": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: matchTagSets},
		{Descriptor: al.Spec{Name: "records.apply_checked_field_patches", Version: "1.0.0", Inputs: al.Ports{"base": al.Records, "key_field": al.String, "patches": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: applyCheckedFieldPatches},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave13Text(v any, empty bool) (string, error) {
	s, ok := v.(string)
	if !ok || !empty && s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave13Cap(v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(b) > wave13Wire {
		return al.Reject(al.Limit)
	}
	return nil
}
func wave13Finish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if e := wave13Cap(v); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func wave13Rows(v any) ([]any, error) {
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave13Limit {
		return nil, al.Reject(al.Limit)
	}
	for _, r := range rows {
		if _, ok := r.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return rows, nil
}

type wave13Point struct {
	key string
	at  int64
}

func wave13Points(ctx context.Context, v any) ([]wave13Point, error) {
	rows, e := wave13Rows(v)
	if e != nil {
		return nil, e
	}
	out := make([]wave13Point, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave13Text(r["key"], false)
		if e != nil {
			return nil, e
		}
		t, ok := r["at"].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = wave13Point{k, t}
	}
	return out, nil
}
func rangeJoin(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	points, e := wave13Points(ctx, in["points"])
	if e != nil {
		return nil, e
	}
	raw, e := wave13Rows(in["ranges"])
	if e != nil {
		return nil, e
	}
	if len(points)*len(raw) > wave13Work {
		return nil, al.Reject(al.Limit)
	}
	type interval struct {
		key        string
		start, end int64
	}
	ranges := make([]interval, len(raw))
	for i, v := range raw {
		r := v.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave13Text(r["key"], false)
		if e != nil {
			return nil, e
		}
		a, aok := r["start"].(int64)
		b, bok := r["end"].(int64)
		if !aok || !bok || a >= b {
			return nil, al.Reject(al.Invalid)
		}
		ranges[i] = interval{k, a, b}
	}
	out := make([]any, 0)
	for i, p := range points {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, r := range ranges {
			if p.key == r.key && r.start <= p.at && p.at < r.end {
				if len(out) >= wave13Limit {
					return nil, al.Reject(al.Limit)
				}
				out = append(out, al.Inputs{"point_ordinal": int64(i), "range_ordinal": int64(j)})
			}
		}
	}
	return wave13Finish(ctx, out)
}
func joinNearestKeyed(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	a, e := wave13Points(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, e := wave13Points(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	tol, ok := in["tolerance"].(int64)
	if !ok || tol < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a)*len(b) > wave13Work {
		return nil, al.Reject(al.Limit)
	}
	limit := big.NewInt(tol)
	out := make([]any, 0, len(a))
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best := -1
		var dist big.Int
		for j, y := range b {
			if x.key != y.key {
				continue
			}
			d := new(big.Int).Sub(big.NewInt(x.at), big.NewInt(y.at))
			d.Abs(d)
			if d.Cmp(limit) > 0 {
				continue
			}
			if best < 0 || d.Cmp(&dist) < 0 || d.Cmp(&dist) == 0 && y.at < b[best].at {
				best = j
				dist.Set(d)
			}
		}
		var ordinal, distance any
		if best >= 0 {
			ordinal = int64(best)
			distance = dist.Int64()
		}
		out = append(out, al.Inputs{"left_ordinal": int64(i), "right_ordinal": ordinal, "distance": distance})
	}
	return wave13Finish(ctx, out)
}
func matchScalarTemplates(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave13Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	templates, e := wave13Rows(in["templates"])
	if e != nil {
		return nil, e
	}
	work := 0
	for _, raw := range templates {
		r := raw.(al.Inputs)
		if len(r) > 16 {
			return nil, al.Reject(al.Limit)
		}
		work += max(1, len(r))
		for k, v := range r {
			if _, e := wave13Text(k, false); e != nil {
				return nil, e
			}
			switch x := v.(type) {
			case string:
				if _, e := wave13Text(x, true); e != nil {
					return nil, e
				}
			case nil, int64, bool:
			default:
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	if len(rows)*work > wave13Work {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0)
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		for j, t := range templates {
			match := true
			for k, v := range t.(al.Inputs) {
				x, ok := row[k]
				if !ok || !reflect.DeepEqual(x, v) {
					match = false
					break
				}
			}
			if match {
				if len(out) >= wave13Limit {
					return nil, al.Reject(al.Limit)
				}
				out = append(out, al.Inputs{"row_ordinal": int64(i), "template_ordinal": int64(j)})
			}
		}
	}
	return wave13Finish(ctx, out)
}
func classifyIntegerRules(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave13Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	raw, e := wave13Rows(in["rules"])
	if e != nil {
		return nil, e
	}
	if len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 128 {
		return nil, al.Reject(al.Limit)
	}
	type condition struct {
		field    string
		min, max int64
	}
	type rule struct {
		name       string
		conditions []condition
	}
	rules := make([]rule, 0, len(raw))
	names, fields := map[string]bool{}, map[string]bool{}
	work := 0
	for _, v := range raw {
		r := v.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		name, e := wave13Text(r["name"], false)
		if e != nil {
			return nil, e
		}
		if names[name] {
			return nil, al.Reject(al.Conflict)
		}
		names[name] = true
		c, ok := r["conditions"].([]any)
		if !ok || len(c) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		if len(c) > 16 {
			return nil, al.Reject(al.Limit)
		}
		rr := rule{name: name, conditions: make([]condition, 0, len(c))}
		seen := map[string]bool{}
		for _, x := range c {
			c, ok := x.(al.Inputs)
			if !ok || len(c) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			f, e := wave13Text(c["field"], false)
			if e != nil {
				return nil, e
			}
			a, aok := c["min"].(int64)
			b, bok := c["max"].(int64)
			if !aok || !bok || a > b {
				return nil, al.Reject(al.Invalid)
			}
			if seen[f] {
				return nil, al.Reject(al.Conflict)
			}
			seen[f] = true
			fields[f] = true
			rr.conditions = append(rr.conditions, condition{f, a, b})
		}
		work += len(rr.conditions)
		rules = append(rules, rr)
	}
	if len(rows)*work > wave13Work {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		for f := range fields {
			if _, ok := r[f].(int64); !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
		var name, ordinal any
		for j, rule := range rules {
			match := true
			for _, c := range rule.conditions {
				v := r[c.field].(int64)
				if v < c.min || v > c.max {
					match = false
					break
				}
			}
			if match {
				name = rule.name
				ordinal = int64(j)
				break
			}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "rule": name, "rule_ordinal": ordinal})
	}
	return wave13Finish(ctx, out)
}
func matchTagSets(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	a, e := wave13Rows(in["left"])
	if e != nil {
		return nil, e
	}
	b, e := wave13Rows(in["right"])
	if e != nil {
		return nil, e
	}
	num, nok := in["numerator"].(int64)
	den, dok := in["denominator"].(int64)
	if !nok || !dok || num < 0 || den <= 0 || num > den {
		return nil, al.Reject(al.Invalid)
	}
	maxTags := 1
	parse := func(rows []any) ([]map[string]bool, error) {
		out := make([]map[string]bool, len(rows))
		for i, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r := raw.(al.Inputs)
			if len(r) != 1 {
				return nil, al.Reject(al.Invalid)
			}
			tags, ok := r["tags"].([]any)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if len(tags) > 128 {
				return nil, al.Reject(al.Limit)
			}
			m := map[string]bool{}
			for _, v := range tags {
				s, e := wave13Text(v, false)
				if e != nil {
					return nil, e
				}
				if m[s] {
					return nil, al.Reject(al.Conflict)
				}
				m[s] = true
			}
			out[i] = m
			maxTags = max(maxTags, len(m))
		}
		return out, nil
	}
	l, e := parse(a)
	if e != nil {
		return nil, e
	}
	r, e := parse(b)
	if e != nil {
		return nil, e
	}
	if int64(len(l))*int64(len(r))*int64(maxTags) > wave13Work {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0)
	n, d := big.NewInt(num), big.NewInt(den)
	for i, x := range l {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, y := range r {
			inter := 0
			for tag := range x {
				if y[tag] {
					inter++
				}
			}
			union := len(x) + len(y) - inter
			matched := union == 0 || new(big.Int).Mul(big.NewInt(int64(inter)), d).Cmp(new(big.Int).Mul(big.NewInt(int64(union)), n)) >= 0
			if matched {
				if len(out) >= wave13Limit {
					return nil, al.Reject(al.Limit)
				}
				out = append(out, al.Inputs{"left_ordinal": int64(i), "right_ordinal": int64(j), "intersection": int64(inter), "union": int64(union)})
			}
		}
	}
	return wave13Finish(ctx, out)
}
func applyCheckedFieldPatches(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	base, e := wave13Rows(in["base"])
	if e != nil {
		return nil, e
	}
	patches, e := wave13Rows(in["patches"])
	if e != nil {
		return nil, e
	}
	if e := wave13Cap([]any{base, patches}); e != nil {
		return nil, e
	}
	keyField, e := wave13Text(in["key_field"], false)
	if e != nil {
		return nil, e
	}
	indices := map[string]int{}
	out := make([]any, len(base))
	for i, raw := range base {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave13Text(r[keyField], false)
		if e != nil {
			return nil, e
		}
		if _, dup := indices[k]; dup {
			return nil, al.Reject(al.Conflict)
		}
		indices[k] = i
		copy := al.Inputs{}
		for f, v := range r {
			copy[f] = v
		}
		out[i] = copy
	}
	type cell struct {
		present bool
		value   any
	}
	parse := func(v any) (cell, error) {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return cell{}, al.Reject(al.Invalid)
		}
		p, pok := r["present"].(bool)
		value, vok := r["value"]
		if !pok || !vok || !p && value != nil {
			return cell{}, al.Reject(al.Invalid)
		}
		return cell{p, value}, nil
	}
	for _, raw := range patches {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave13Text(r["key"], false)
		if e != nil {
			return nil, e
		}
		field, e := wave13Text(r["field"], false)
		if e != nil {
			return nil, e
		}
		if field == keyField {
			return nil, al.Reject(al.Invalid)
		}
		i, ok := indices[k]
		if !ok {
			return nil, al.Reject(al.Conflict)
		}
		before, e := parse(r["before"])
		if e != nil {
			return nil, e
		}
		after, e := parse(r["after"])
		if e != nil {
			return nil, e
		}
		row := out[i].(al.Inputs)
		current, present := row[field]
		if present != before.present || !reflect.DeepEqual(current, before.value) {
			return nil, al.Reject(al.Conflict)
		}
		if after.present {
			row[field] = after.value
		} else {
			delete(row, field)
		}
	}
	return wave13Finish(ctx, out)
}
