package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
	"strings"
	"unicode/utf8"
)

type wave48Rule struct {
	field, kind, policy string
	sources             []string
	allowed             map[string]bool
}
type wave48Data struct {
	keys, allSources []string
	rules            []wave48Rule
	rows             map[string]map[string]al.Inputs
	work             int
}
type wave48Choice struct {
	state         string
	source, value any
	count         int64
}

func registerDataTransformWave48(r *al.Registry) error {
	for _, a := range []struct {
		name      string
		scenarios bool
		apply     func(context.Context, al.Inputs) (any, error)
	}{
		{"records.project_source_field_fallback_paths", false, wave48Paths},
		{"records.audit_source_failure_policy_scenarios", true, wave48Scenarios},
		{"records.audit_resolved_tuple_source_witnesses", false, wave48Witnesses},
		{"records.group_source_field_admissibility_counts_int", false, wave48Counts},
	} {
		p := al.Ports{"keys": al.Array, "rows": al.Records, "rules": al.Records}
		if a.scenarios {
			p["scenarios"] = al.Records
		}
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: p, Output: al.Records, Effect: al.Pure}, Apply: a.apply}); e != nil {
			return e
		}
	}
	return nil
}
func wave48Text(v any, limit int, empty bool) (string, error) {
	s, ok := v.(string)
	if !ok || !empty && s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > limit {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave48Read(ctx context.Context, in al.Inputs, extra bool) (wave48Data, error) {
	d := wave48Data{rows: map[string]map[string]al.Inputs{}}
	if ctx.Err() != nil {
		return d, al.Reject(al.Canceled)
	}
	n := 3
	if extra {
		n++
	}
	if len(in) != n {
		return d, al.Reject(al.Invalid)
	}
	if e := wave12Cap(in); e != nil {
		return d, e
	}
	keys, e := wave12Names(in["keys"], 128, true)
	if e != nil {
		return d, e
	}
	sort.Strings(keys)
	d.keys = keys
	keySet := map[string]bool{}
	for _, k := range keys {
		keySet[k] = true
	}
	rawRules, e := wave12Rows(in["rules"])
	if e != nil {
		return d, e
	}
	if len(rawRules) == 0 {
		return d, al.Reject(al.Invalid)
	}
	if len(rawRules) > 16 {
		return d, al.Reject(al.Limit)
	}
	byField := map[string]wave48Rule{}
	sourceSet := map[string]bool{}
	for _, raw := range rawRules {
		if ctx.Err() != nil {
			return d, al.Reject(al.Canceled)
		}
		m := raw.(al.Inputs)
		if len(m) != 4 {
			return d, al.Reject(al.Invalid)
		}
		f, e := wave48Text(m["field"], 128, false)
		if e != nil {
			return d, e
		}
		if _, ok := byField[f]; ok {
			return d, al.Reject(al.Conflict)
		}
		kind, ok := m["kind"].(string)
		if !ok || kind != "int64" && kind != "bool" && kind != "string" {
			return d, al.Reject(al.Invalid)
		}
		policy, ok := m["null_policy"].(string)
		if !ok || policy != "skip" && policy != "prefer" {
			return d, al.Reject(al.Invalid)
		}
		src, e := wave12Names(m["sources"], 16, false)
		if e != nil {
			return d, e
		}
		allowed := map[string]bool{}
		for _, s := range src {
			if len(s) > 128 {
				return d, al.Reject(al.Limit)
			}
			sourceSet[s] = true
			allowed[s] = true
		}
		r := wave48Rule{f, kind, policy, src, allowed}
		d.rules = append(d.rules, r)
		byField[f] = r
		d.work += len(src)
	}
	d.work *= len(keys)
	if d.work > 32768 {
		return d, al.Reject(al.Limit)
	}
	sort.Slice(d.rules, func(i, j int) bool { return d.rules[i].field < d.rules[j].field })
	for s := range sourceSet {
		d.allSources = append(d.allSources, s)
	}
	sort.Strings(d.allSources)
	rawRows, e := wave12Rows(in["rows"])
	if e != nil {
		return d, e
	}
	if len(rawRows) > 512 {
		return d, al.Reject(al.Limit)
	}
	for _, raw := range rawRows {
		if ctx.Err() != nil {
			return d, al.Reject(al.Canceled)
		}
		m := raw.(al.Inputs)
		if len(m) != 3 {
			return d, al.Reject(al.Invalid)
		}
		k, e := wave48Text(m["key"], 256, false)
		if e != nil {
			return d, e
		}
		s, e := wave48Text(m["source"], 128, false)
		if e != nil {
			return d, e
		}
		if !keySet[k] || !sourceSet[s] {
			return d, al.Reject(al.Invalid)
		}
		values, ok := m["values"].(al.Inputs)
		if !ok || len(values) > len(d.rules) {
			return d, al.Reject(al.Invalid)
		}
		for f, v := range values {
			r, ok := byField[f]
			if !ok || !r.allowed[s] {
				return d, al.Reject(al.Invalid)
			}
			if v == nil {
				continue
			}
			if !al.Matches(al.Kind(r.kind), v) {
				return d, al.Reject(al.Invalid)
			}
			if r.kind == "string" {
				if _, e := wave48Text(v, 4096, true); e != nil {
					return d, e
				}
			}
		}
		if d.rows[k] == nil {
			d.rows[k] = map[string]al.Inputs{}
		}
		if _, ok := d.rows[k][s]; ok {
			return d, al.Reject(al.Conflict)
		}
		d.rows[k][s] = values
	}
	return d, nil
}
func (d wave48Data) candidate(k string, r wave48Rule, s string) (string, any, bool) {
	values, supplied := d.rows[k][s]
	if !supplied {
		return "unsupplied_row", nil, false
	}
	v, present := values[r.field]
	if !present {
		return "missing_field", nil, false
	}
	if v == nil {
		if r.policy == "skip" {
			return "skipped_null", nil, false
		}
		return "eligible_null", nil, true
	}
	return "eligible_value", v, true
}
func (d wave48Data) choose(k string, r wave48Rule, excluded map[string]bool) wave48Choice {
	c := wave48Choice{state: "missing"}
	for _, s := range r.sources {
		if excluded[s] {
			continue
		}
		_, v, ok := d.candidate(k, r, s)
		if !ok {
			continue
		}
		if c.count == 0 {
			c.source = s
			c.value = v
			c.state = "value"
			if v == nil {
				c.state = "null"
			}
		}
		c.count++
	}
	return c
}
func (c wave48Choice) obj() al.Inputs {
	return al.Inputs{"state": c.state, "source": c.source, "value": c.value}
}
func wave48Paths(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave48Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for _, k := range d.keys {
		for _, r := range d.rules {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			paths := make([]any, 0, len(r.sources))
			for rank, s := range r.sources {
				reason, v, _ := d.candidate(k, r, s)
				paths = append(paths, al.Inputs{"source": s, "reason": reason, "value": v, "rank": int64(rank)})
			}
			if e = out.add(al.Inputs{"key": k, "field": r.field, "baseline": d.choose(k, r, nil).obj(), "candidates": paths}); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, out.rows)
}
func wave48Scenarios(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave48Read(ctx, in, true)
	if e != nil {
		return nil, e
	}
	raw, e := wave12Rows(in["scenarios"])
	if e != nil {
		return nil, e
	}
	if len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 16 || len(raw)*d.work > 32768 || len(raw)*len(d.keys)*len(d.rules) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	known := map[string]bool{}
	for _, s := range d.allSources {
		known[s] = true
	}
	out := wave12New()
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := v.(al.Inputs)
		if len(m) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := wave48Text(m["id"], 128, false)
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		excluded, e := wave12Names(m["excluded_sources"], 256, true)
		if e != nil {
			return nil, e
		}
		skip := map[string]bool{}
		for _, s := range excluded {
			if !known[s] {
				return nil, al.Reject(al.Invalid)
			}
			skip[s] = true
		}
		for _, k := range d.keys {
			for _, r := range d.rules {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				before, after := d.choose(k, r, nil), d.choose(k, r, skip)
				if e = out.add(al.Inputs{"scenario": id, "key": k, "field": r.field, "baseline": before.obj(), "after": after.obj(), "value_or_state_changed": before.state != after.state || before.value != after.value, "provenance_changed": before.source != after.source, "eligible_count": after.count}); e != nil {
					return nil, e
				}
			}
		}
	}
	return wave12Finish(ctx, out.rows)
}
func wave48Witnesses(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave48Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	if len(d.keys)*len(d.rules)*len(d.allSources) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	out := wave12New()
	for _, k := range d.keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		choices := make([]wave48Choice, 0, len(d.rules))
		selected := make([]any, 0, len(d.rules))
		complete := true
		for _, r := range d.rules {
			c := d.choose(k, r, nil)
			choices = append(choices, c)
			m := c.obj()
			m["field"] = r.field
			selected = append(selected, m)
			if c.state == "missing" {
				complete = false
			}
		}
		witnesses := make([]any, 0, len(d.allSources))
		matching := make([]any, 0)
		for _, s := range d.allSources {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			matches, mismatches, unavailable := []any{}, []any{}, []any{}
			for i, r := range d.rules {
				c := choices[i]
				_, v, ok := d.candidate(k, r, s)
				switch {
				case !r.allowed[s] || !ok || c.state == "missing":
					unavailable = append(unavailable, r.field)
				case v == c.value:
					matches = append(matches, r.field)
				default:
					mismatches = append(mismatches, r.field)
				}
			}
			if complete && len(matches) == len(d.rules) {
				matching = append(matching, s)
			}
			witnesses = append(witnesses, al.Inputs{"source": s, "matching_fields": matches, "mismatching_fields": mismatches, "unavailable_fields": unavailable})
		}
		if e = out.add(al.Inputs{"key": k, "selected_fields": selected, "complete": complete, "matching_sources": matching, "source_witnesses": witnesses, "jointly_witnessed": complete && len(matching) > 0}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
func wave48Counts(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave48Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for _, r := range d.rules {
		for _, s := range r.sources {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			m := al.Inputs{"field": r.field, "source": s, "unsupplied_row": int64(0), "missing_field": int64(0), "skipped_null": int64(0), "eligible_null": int64(0), "eligible_value": int64(0), "selected_count": int64(0), "same_as_selected_count": int64(0), "different_from_selected_count": int64(0)}
			for _, k := range d.keys {
				reason, v, ok := d.candidate(k, r, s)
				m[reason] = m[reason].(int64) + 1
				if !ok {
					continue
				}
				c := d.choose(k, r, nil)
				if c.source == s {
					m["selected_count"] = m["selected_count"].(int64) + 1
				}
				which := "different_from_selected_count"
				if v == c.value {
					which = "same_as_selected_count"
				}
				m[which] = m[which].(int64) + 1
			}
			if e = out.add(m); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, out.rows)
}
