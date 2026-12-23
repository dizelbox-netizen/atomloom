package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"strings"
	"unicode/utf8"
)

func registerJSONLAudit(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "jsonl.audit_record_structure", Version: "1.0.0", Inputs: al.Ports{"text": al.String, "schema": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: auditJSONLStructure})
}

// Reject ambiguous decoder repair and bound traversal before marshaling a schema.
func jsonlAuditUnambiguous(ctx context.Context, v any, depth int, remaining *int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if depth > 48 || *remaining <= 0 {
		return al.Reject(al.Limit)
	}
	*remaining--
	check := func(s string) error {
		if len(s) > *remaining {
			return al.Reject(al.Limit)
		}
		*remaining -= len(s)
		if !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
			return al.Reject(al.Invalid)
		}
		return nil
	}
	switch x := v.(type) {
	case string:
		return check(x)
	case al.Inputs:
		for k, v := range x {
			if e := check(k); e != nil {
				return e
			}
			if e := jsonlAuditUnambiguous(ctx, v, depth+1, remaining); e != nil {
				return e
			}
		}
	case []any:
		for _, v := range x {
			if e := jsonlAuditUnambiguous(ctx, v, depth+1, remaining); e != nil {
				return e
			}
		}
	default:
		if v != nil && al.KindOf(v) != al.Bool {
			// A schema only admits object, array, string and Boolean values.
			// Record lines may also contain exact signed integers.
			if _, ok := v.(int64); !ok {
				return al.Reject(al.Invalid)
			}
		}
	}
	return nil
}

// Reuse compiled native rules, but never construct diagnostics containing source keys.
func jsonlAuditConforms(rule *jsonStructureRule, v any) bool {
	actual := al.KindOf(v)
	if actual == al.Null && rule.nullable {
		return true
	}
	if actual != rule.kind {
		return false
	}
	switch x := v.(type) {
	case al.Inputs:
		for k := range rule.required {
			if _, ok := x[k]; !ok {
				return false
			}
		}
		for k, child := range x {
			next, known := rule.fields[k]
			if !known {
				if !rule.allowExtra {
					return false
				}
				continue
			}
			if !jsonlAuditConforms(next, child) {
				return false
			}
		}
	case []any:
		for _, child := range x {
			if !jsonlAuditConforms(rule.items, child) {
				return false
			}
		}
	}
	return true
}
func auditJSONLStructure(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	text, ok := in["text"].(string)
	schema, sok := in["schema"].(al.Inputs)
	if len(in) != 2 || !ok || !sok || text == "" {
		return nil, al.Reject(al.Invalid)
	}
	if len(text) > 256<<10 {
		return nil, al.Reject(al.Limit)
	}
	schemaBudget := jsonStructureSchemaBytes
	if e := jsonlAuditUnambiguous(ctx, schema, 0, &schemaBudget); e != nil {
		return nil, e
	}
	raw, e := json.Marshal(schema)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > jsonStructureSchemaBytes {
		return nil, al.Reject(al.Limit)
	}
	n := 0
	rule, e := compileJSONStructure(schema, 1, &n)
	if e != nil {
		return nil, e
	}
	if rule.kind != al.Object {
		return nil, al.Reject(al.Invalid)
	}
	counts := al.Inputs{"conforming": int64(0), "nonconforming": int64(0), "malformed": int64(0), "wrong_root": int64(0), "blank": int64(0)}
	rows := []any{}
	for text != "" {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(rows) == 256 {
			return nil, al.Reject(al.Limit)
		}
		line, rest, ended := strings.Cut(text, "\n")
		text = rest
		if ended {
			line = strings.TrimSuffix(line, "\r")
		}
		if len(line) > 16<<10 {
			return nil, al.Reject(al.Limit)
		}
		state := "malformed"
		if strings.Trim(line, " \t") == "" {
			state = "blank"
		} else if !strings.ContainsRune(line, '\r') {
			v, e := al.Decode([]byte(line))
			lineBudget := len(line) + 1
			if e == nil && jsonlAuditUnambiguous(ctx, v, 0, &lineBudget) == nil {
				if _, ok := v.(al.Inputs); !ok {
					state = "wrong_root"
				} else if jsonlAuditConforms(rule, v) {
					state = "conforming"
				} else {
					state = "nonconforming"
				}
			}
		}
		counts[state] = counts[state].(int64) + 1
		rows = append(rows, al.Inputs{"line": int64(len(rows) + 1), "state": state})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"line_count": int64(len(rows)), "counts": counts, "rows": rows}, nil
}
