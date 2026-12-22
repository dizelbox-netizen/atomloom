package std

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	qualityMaxRows    = 10000
	qualityMaxColumns = 32
	qualityMaxIssues  = 4096
)

func dataQuality(r *al.Registry) error {
	for _, d := range []struct {
		name   string
		ports  al.Ports
		result al.Kind
		fn     handler
	}{
		{"quality.column_profile", al.Ports{"rows": al.Records, "field": al.String}, al.Object, qualityProfile},
		{"quality.int_range_issues", al.Ports{"rows": al.Records, "field": al.String, "min": al.Int, "max": al.Int}, al.Records, qualityIntRangeIssues},
		{"quality.required_fields", al.Ports{"rows": al.Records, "fields": al.Array}, al.Records, qualityRequired},
		{"quality.column_types", al.Ports{"rows": al.Records, "schema": al.Object}, al.Records, qualityTypes},
		{"quality.unexpected_columns", al.Ports{"rows": al.Records, "fields": al.Array}, al.Records, qualityUnexpected},
		{"quality.duplicate_keys", al.Ports{"rows": al.Records, "fields": al.Array}, al.Records, qualityDuplicates},
		{"quality.referential_integrity", al.Ports{"rows": al.Records, "field": al.String, "reference": al.Records, "reference_field": al.String}, al.Records, qualityReferences},
	} {
		if err := add(r, d.name, d.ports, d.result, d.fn); err != nil {
			return err
		}
	}
	return nil
}

func qualityField(key string) bool { return strings.TrimSpace(key) != "" && len(key) <= 256 }

func qualityNames(v []any) ([]string, error) {
	if len(v) == 0 || len(v) > qualityMaxColumns {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]string, 0, len(v))
	seen := map[string]bool{}
	for _, x := range v {
		field, ok := x.(string)
		if !ok || !qualityField(field) || seen[field] {
			return nil, al.Reject(al.Invalid)
		}
		seen[field] = true
		out = append(out, field)
	}
	slices.Sort(out)
	return out, nil
}

func qualityRows(v []any) error {
	if len(v) > qualityMaxRows {
		return al.Reject(al.Limit)
	}
	return nil
}

type qualityIssueList []any

func (s *qualityIssueList) add(row int, field, reason string, details al.Inputs) error {
	if len(*s) >= qualityMaxIssues {
		return al.Reject(al.Limit)
	}
	issue := al.Inputs{"row": int64(row), "field": field, "code": reason}
	maps.Copy(issue, details)
	*s = append(*s, issue)
	return nil
}

func qualityProfile(in al.Inputs) (any, error) {
	field := in["field"].(string)
	if !qualityField(field) {
		return bad()
	}
	table := rows(in)
	if err := qualityRows(table); err != nil {
		return nil, err
	}
	kinds := al.Inputs{"int64": int64(0), "string": int64(0), "bool": int64(0), "array": int64(0), "object": int64(0)}
	var missing, nulls, blank int64
	distinct := map[any]struct{}{}
	for _, v := range table {
		cell, exists := v.(al.Inputs)[field]
		if !exists {
			missing++
			continue
		}
		if cell == nil {
			nulls++
			continue
		}
		kind := al.KindOf(cell)
		key := string(kind)
		kinds[key] = kinds[key].(int64) + 1
		switch x := cell.(type) {
		case string:
			if strings.TrimSpace(x) == "" {
				blank++
			}
			distinct[x] = struct{}{}
		case int64, bool:
			distinct[cell] = struct{}{}
		}
	}
	return al.Inputs{"rows": int64(len(table)), "missing": missing, "null": nulls, "blank": blank,
		"scalar_distinct": int64(len(distinct)), "kinds": kinds}, nil
}

func qualityRequired(in al.Inputs) (any, error) {
	names, err := qualityNames(in["fields"].([]any))
	if err != nil {
		return nil, err
	}
	table := rows(in)
	if err = qualityRows(table); err != nil {
		return nil, err
	}
	issues := qualityIssueList{}
	for i, v := range table {
		for _, k := range names {
			value, ok := v.(al.Inputs)[k]
			code := ""
			if x, isText := value.(string); isText && strings.TrimSpace(x) == "" {
				code = "blank"
			}
			if value == nil {
				code = "null"
				if !ok {
					code = "missing"
				}
			}
			if code != "" {
				if err := issues.add(i, k, code, nil); err != nil {
					return nil, err
				}
			}
		}
	}
	return []any(issues), nil
}

func qualityTypes(in al.Inputs) (any, error) {
	schema := in["schema"].(al.Inputs)
	if len(schema) == 0 || len(schema) > qualityMaxColumns {
		return bad()
	}
	fields := slices.Sorted(maps.Keys(schema))
	kinds := make(map[string]al.Kind, len(schema))
	for _, k := range fields {
		name, ok := schema[k].(string)
		if !ok || !qualityField(k) {
			return bad()
		}
		kind := al.Kind(name)
		switch kind {
		case al.Int, al.String, al.Bool, al.Object, al.Array, al.Records, al.Money, al.Null:
			kinds[k] = kind
		default:
			return bad()
		}
	}
	table := rows(in)
	if err := qualityRows(table); err != nil {
		return nil, err
	}
	issues := qualityIssueList{}
	for i, v := range table {
		for _, k := range fields {
			if x, ok := v.(al.Inputs)[k]; ok && !al.Matches(kinds[k], x) {
				if err := issues.add(i, k, "type_mismatch", al.Inputs{"expected": string(kinds[k]), "actual": string(al.KindOf(x))}); err != nil {
					return nil, err
				}
			}
		}
	}
	return []any(issues), nil
}

func qualityUnexpected(in al.Inputs) (any, error) {
	names, err := qualityNames(in["fields"].([]any))
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, k := range names {
		found[k] = true
	}
	table := rows(in)
	if err = qualityRows(table); err != nil {
		return nil, err
	}
	issues := qualityIssueList{}
	for i, v := range table {
		for _, k := range slices.Sorted(maps.Keys(v.(al.Inputs))) {
			if !found[k] {
				if err := issues.add(i, k, "unexpected", nil); err != nil {
					return nil, err
				}
			}
		}
	}
	return []any(issues), nil
}

func qualityKey(row al.Inputs, field string) (any, string) {
	cell, exists := row[field]
	if !exists {
		return nil, "missing"
	}
	switch x := cell.(type) {
	case int64:
		return x, ""
	case string:
		if strings.TrimSpace(x) == "" {
			return nil, "blank"
		}
		return x, ""
	case nil:
		return nil, "null"
	default:
		return nil, "key_type"
	}
}

func qualityDuplicates(in al.Inputs) (any, error) {
	names, err := qualityNames(in["fields"].([]any))
	if err != nil {
		return nil, err
	}
	table := rows(in)
	if err = qualityRows(table); err != nil {
		return nil, err
	}
	issue := qualityIssueList{}
	first := map[string]int{}
	for i, v := range table {
		tuple := make([]any, 0, len(names))
		for _, k := range names {
			cell, code := qualityKey(v.(al.Inputs), k)
			if code != "" {
				if err := issue.add(i, k, code, nil); err != nil {
					return nil, err
				}
			} else {
				tuple = append(tuple, cell)
			}
		}
		if len(tuple) != len(names) {
			continue
		}
		encoded, _ := json.Marshal(tuple)
		key := string(encoded)
		if j, exists := first[key]; exists {
			if err := issue.add(i, "", "duplicate_key", al.Inputs{"first_row": int64(j)}); err != nil {
				return nil, err
			}
		} else {
			first[key] = i
		}
	}
	return []any(issue), nil
}

func qualityReferences(in al.Inputs) (any, error) {
	field, refField := in["field"].(string), in["reference_field"].(string)
	if !qualityField(field) || !qualityField(refField) {
		return bad()
	}
	table, ref := rows(in), in["reference"].([]any)
	if err := qualityRows(table); err != nil {
		return nil, err
	}
	if err := qualityRows(ref); err != nil {
		return nil, err
	}
	index := map[any]bool{}
	for _, v := range ref {
		cell, code := qualityKey(v.(al.Inputs), refField)
		if code != "" {
			return bad()
		}
		if index[cell] {
			return nil, al.Reject(al.Conflict)
		}
		index[cell] = true
	}
	issue := qualityIssueList{}
	for i, v := range table {
		cell, code := qualityKey(v.(al.Inputs), field)
		if code == "" && !index[cell] {
			code = "unmatched_reference"
		}
		if code != "" {
			if err := issue.add(i, field, code, nil); err != nil {
				return nil, err
			}
		}
	}
	return []any(issue), nil
}

// qualityIntRangeIssues audits a literal field without changing any rows or
// echoing cell values. Bounds are inclusive, even at the int64 limits.
func qualityIntRangeIssues(in al.Inputs) (any, error) {
	field := in["field"].(string)
	lo, hi := in["min"].(int64), in["max"].(int64)
	if !qualityField(field) || lo > hi {
		return bad()
	}
	table := rows(in)
	if err := qualityRows(table); err != nil {
		return nil, err
	}
	out := qualityIssueList{}
	for i, raw := range table {
		cell, present := raw.(al.Inputs)[field]
		value, isInt := cell.(int64)
		reason := ""
		switch {
		case !present:
			reason = "missing"
		case cell == nil:
			reason = "null"
		case !isInt:
			reason = "type_mismatch"
		case value < lo:
			reason = "below_min"
		case value > hi:
			reason = "above_max"
		}
		if reason != "" {
			if err := out.add(i, field, reason, nil); err != nil {
				return nil, err
			}
		}
	}
	return []any(out), nil
}
