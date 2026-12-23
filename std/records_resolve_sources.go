package std

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const resolveSourceRows = 4096
const resolveSourceRules = 64
const resolveSourceLabels = 16
const resolveSourceWork = 32768
const resolveSourceOutput = 1 << 20
const resolveSourceNameBytes = 128
const resolveSourceKeyBytes = 256
const resolveSourceValueBytes = 4096

func registerResolveFieldsBySource(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "records.resolve_fields_by_source", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "rules": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: resolveFieldsBySource})
}

type resolveSourceRule struct {
	kind       al.Kind
	sources    []string
	allowed    map[string]bool
	preferNull bool
}

func resolveSourceText(v any, nonempty bool, cap int) (string, error) {
	s, ok := v.(string)
	if !ok || nonempty && s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > cap {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func resolveFieldsBySource(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rawRules, rok := in["rules"].([]any)
	rows, ok := in["rows"].([]any)
	if !rok || !ok || len(rawRules) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rawRules) > resolveSourceRules || len(rows) > resolveSourceRows {
		return nil, al.Reject(al.Limit)
	}
	rules := make(map[string]resolveSourceRule, len(rawRules))
	fields := make([]string, 0, len(rawRules))
	allSources := map[string]bool{}
	cellsPerKey := 0
	for _, raw := range rawRules {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		rule, ok := raw.(al.Inputs)
		if !ok || len(rule) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		field, e := resolveSourceText(rule["field"], true, resolveSourceNameBytes)
		if e != nil {
			return nil, e
		}
		if _, exists := rules[field]; exists {
			return nil, al.Reject(al.Conflict)
		}
		kind, kok := rule["kind"].(string)
		p, pok := rule["null_policy"].(string)
		if !kok || !pok || (al.Kind(kind) != al.String && al.Kind(kind) != al.Int && al.Kind(kind) != al.Bool) || (p != "skip" && p != "prefer") {
			return nil, al.Reject(al.Invalid)
		}
		rawSources, sok := rule["sources"].([]any)
		if !sok || len(rawSources) == 0 {
			return nil, al.Reject(al.Invalid)
		}
		if len(rawSources) > resolveSourceLabels {
			return nil, al.Reject(al.Limit)
		}
		r := resolveSourceRule{kind: al.Kind(kind), sources: make([]string, 0, len(rawSources)), allowed: map[string]bool{}, preferNull: p == "prefer"}
		for _, v := range rawSources {
			label, e := resolveSourceText(v, true, resolveSourceNameBytes)
			if e != nil {
				return nil, e
			}
			if r.allowed[label] {
				return nil, al.Reject(al.Conflict)
			}
			r.allowed[label] = true
			r.sources = append(r.sources, label)
			allSources[label] = true
		}
		rules[field] = r
		fields = append(fields, field)
		cellsPerKey += len(r.sources)
	}
	// All input rows and scalar values are validated before any resolution.
	groups := map[string]map[string]al.Inputs{}
	keys := make([]string, 0)
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		key, e := resolveSourceText(row["key"], true, resolveSourceKeyBytes)
		if e != nil {
			return nil, e
		}
		source, e := resolveSourceText(row["source"], true, resolveSourceNameBytes)
		if e != nil {
			return nil, e
		}
		if !allSources[source] {
			return nil, al.Reject(al.Invalid)
		}
		values, vok := row["values"].(al.Inputs)
		if !vok || len(values) > len(rules) {
			return nil, al.Reject(al.Invalid)
		}
		for field, v := range values {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r, known := rules[field]
			if !known || !r.allowed[source] {
				return nil, al.Reject(al.Invalid)
			}
			if v == nil {
				continue
			}
			if !al.Matches(r.kind, v) {
				return nil, al.Reject(al.Invalid)
			}
			if r.kind == al.String {
				if _, e := resolveSourceText(v, false, resolveSourceValueBytes); e != nil {
					return nil, e
				}
			}
		}
		g, exists := groups[key]
		if !exists {
			if len(keys) >= resolveSourceWork/cellsPerKey {
				return nil, al.Reject(al.Limit)
			}
			keys = append(keys, key)
			g = map[string]al.Inputs{}
			groups[key] = g
		}
		if _, dup := g[source]; dup {
			return nil, al.Reject(al.Conflict)
		}
		g[source] = values
	}
	slices.Sort(keys)
	slices.Sort(fields)
	out := make([]any, 0, len(keys))
	size := 2
	for _, key := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		cells := make([]any, 0, len(fields))
		g := groups[key]
		for _, field := range fields {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			rule := rules[field]
			var winner, value any
			count := int64(0)
			disagrees := false
			state := "missing"
			for _, source := range rule.sources {
				v, present := g[source][field]
				if !present || (v == nil && !rule.preferNull) {
					continue
				}
				if count == 0 {
					winner, value = source, v
					if v == nil {
						state = "null"
					} else {
						state = "value"
					}
				} else if v != value {
					disagrees = true
				} // exact comparable scalar or nil, established above.
				count++
			}
			cells = append(cells, al.Inputs{"field": field, "state": state, "source": winner, "value": value, "eligible_count": count, "disagrees": disagrees})
		}
		row := al.Inputs{"key": key, "fields": cells}
		wire, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Failed)
		}
		size += len(wire)
		if len(out) > 0 {
			size++
		}
		if size > resolveSourceOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
