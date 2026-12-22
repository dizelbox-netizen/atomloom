package std

import (
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	jsonStructureSchemaBytes         = 256 << 10
	jsonStructureSchemaDepth         = 16
	jsonStructureSchemaNodes         = 1024
	jsonStructureNameBytes           = 256
	jsonStructureMaxDiagnostics      = 128
	jsonStructureDiagnosticPathBytes = 32 << 10
)

type jsonStructureRule struct {
	kind       al.Kind
	nullable   bool
	fields     map[string]*jsonStructureRule
	required   map[string]bool
	allowExtra bool
	items      *jsonStructureRule
}

func registerJSONStructureValidation(r *al.Registry) error {
	return add(r, "json.validate_structure", al.Ports{"text": al.String, "schema": al.Object}, al.Records, jsonValidateStructure)
}

func compileJSONStructure(raw any, depth int, nodes *int) (*jsonStructureRule, error) {
	if depth > jsonStructureSchemaDepth || *nodes == jsonStructureSchemaNodes {
		return nil, al.Reject(al.Limit)
	}
	*nodes = *nodes + 1
	obj, ok := raw.(al.Inputs)
	t, tOK := obj["type"].(string)
	if !ok || !tOK {
		return nil, al.Reject(al.Invalid)
	}
	rule := &jsonStructureRule{kind: al.Kind(t)}
	base := 1
	if rawNullable, exists := obj["nullable"]; exists {
		base++
		v, ok := rawNullable.(bool)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		rule.nullable = v
	}
	switch rule.kind {
	case al.Null, al.Bool, al.String, al.Int:
		if len(obj) != base {
			return nil, al.Reject(al.Invalid)
		}
	case al.Array:
		child, exists := obj["items"]
		if len(obj) != base+1 || !exists {
			return nil, al.Reject(al.Invalid)
		}
		nested, e := compileJSONStructure(child, depth+1, nodes)
		if e != nil {
			return nil, e
		}
		rule.items = nested
	case al.Object:
		fields, fOK := obj["fields"].(al.Inputs)
		required, rOK := obj["required"].([]any)
		extra, eOK := obj["allow_extra"].(bool)
		if len(obj) != base+3 || !fOK || !rOK || !eOK {
			return nil, al.Reject(al.Invalid)
		}
		if len(fields) > jsonStructureSchemaNodes-*nodes {
			return nil, al.Reject(al.Limit)
		}
		if len(required) > len(fields) {
			return nil, al.Reject(al.Invalid)
		}
		rule.required = make(map[string]bool, len(required))
		rule.fields = make(map[string]*jsonStructureRule, len(fields))
		rule.allowExtra = extra
		for _, rawName := range required {
			name, ok := rawName.(string)
			if _, exists := fields[name]; !ok || !exists || rule.required[name] {
				return nil, al.Reject(al.Invalid)
			}
			rule.required[name] = true
		}
		for _, name := range slices.Sorted(maps.Keys(fields)) {
			if len(name) > jsonStructureNameBytes {
				return nil, al.Reject(al.Limit)
			}
			next, e := compileJSONStructure(fields[name], depth+1, nodes)
			if e != nil {
				return nil, e
			}
			rule.fields[name] = next
		}
	default:
		return nil, al.Reject(al.Invalid)
	}
	return rule, nil
}

type jsonStructureDiagnostics struct {
	rows      []any
	pathBytes int
}

func (d *jsonStructureDiagnostics) emit(path []any, code, expected, actual string) error {
	if len(d.rows) == jsonStructureMaxDiagnostics {
		return al.Reject(al.Limit)
	}
	p := slices.Clone(path)
	if p == nil {
		p = []any{}
	}
	b, e := json.Marshal(p)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	d.pathBytes += len(b)
	if d.pathBytes > jsonStructureDiagnosticPathBytes {
		return al.Reject(al.Limit)
	}
	d.rows = append(d.rows, al.Inputs{"path": p, "code": code, "expected": expected, "actual": actual})
	return nil
}

func (d *jsonStructureDiagnostics) check(rule *jsonStructureRule, value any, path []any) error {
	actual := al.KindOf(value)
	if actual == al.Null && rule.nullable {
		return nil
	}
	if actual != rule.kind {
		return d.emit(path, "type_mismatch", string(rule.kind), string(actual))
	}
	switch v := value.(type) {
	case []any:
		for i, child := range v {
			if e := d.check(rule.items, child, append(path, int64(i))); e != nil {
				return e
			}
		}
	case al.Inputs:
		names := make(map[string]bool, len(rule.fields))
		for name := range rule.fields {
			names[name] = true
		}
		if !rule.allowExtra {
			for name := range v {
				names[name] = true
			}
		}
		for _, name := range slices.Sorted(maps.Keys(names)) {
			child, exists := v[name]
			next, declared := rule.fields[name]
			at := append(path, name)
			switch {
			case !declared:
				if e := d.emit(at, "unexpected_field", "absent", string(al.KindOf(child))); e != nil {
					return e
				}
			case !exists && rule.required[name]:
				if e := d.emit(at, "missing_field", string(next.kind), "missing"); e != nil {
					return e
				}
			case exists:
				if e := d.check(next, child, at); e != nil {
					return e
				}
			}
		}
	}
	return nil
}

func jsonValidateStructure(in al.Inputs) (any, error) {
	schema := in["schema"].(al.Inputs)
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
	document, _, e := jsonIntakeRead(in)
	if e != nil {
		return nil, e
	}
	d := jsonStructureDiagnostics{rows: make([]any, 0)}
	if e = d.check(rule, document, nil); e != nil {
		return nil, e
	}
	return d.rows, nil
}
