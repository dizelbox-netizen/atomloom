package apphost

import (
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	responseObjectMaxFields = 16
	responseObjectMaxArrays = 4
	responseObjectMaxItems  = 256
)

type responseObjectField struct {
	name     string
	kind     al.Kind
	nullable bool
	records  *recordRule
}

type responseObjectRule struct {
	fields []responseObjectField
}

// parseResponseObject accepts only a bounded closed root and closed primitive
// rows. It deliberately does not accept recursive or arbitrary JSON Schema.
func parseResponseObject(raw any) (responseObjectRule, error) {
	bad := func() (responseObjectRule, error) { return responseObjectRule{}, al.Reject(al.Invalid) }
	root, ok := raw.(al.Inputs)
	if !ok || !exactFields(root, "fields") {
		return bad()
	}
	fields, ok := root["fields"].(al.Inputs)
	if !ok || len(fields) == 0 || len(fields) > responseObjectMaxFields {
		return bad()
	}
	out := responseObjectRule{fields: make([]responseObjectField, 0, len(fields))}
	arrays := 0
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		field, ok := fields[name].(al.Inputs)
		if !ok || !requestRecordName.MatchString(name) {
			return bad()
		}
		text, ok := field["kind"].(string)
		if !ok {
			return bad()
		}
		rule := responseObjectField{name: name, kind: al.Kind(text)}
		switch rule.kind {
		case al.Records:
			arrays++
			if arrays > responseObjectMaxArrays || !exactFields(field, "kind", "max_items", "fields") {
				return bad()
			}
			rows, err := parseRecordRule(al.Inputs{"max_items": field["max_items"], "fields": field["fields"]})
			if err != nil || rows.maxItems > responseObjectMaxItems {
				return bad()
			}
			rule.records = &rows
		case al.String, al.Int, al.Bool:
			nullable, ok := field["nullable"].(bool)
			if !ok || !exactFields(field, "kind", "nullable") {
				return bad()
			}
			rule.nullable = nullable
		default:
			return bad()
		}
		out.fields = append(out.fields, rule)
	}
	return out, nil
}

func (r responseObjectRule) check(value any) error {
	obj, ok := value.(al.Inputs)
	if !ok || len(obj) != len(r.fields) {
		return al.Reject(al.Invalid)
	}
	for _, field := range r.fields {
		got, exists := obj[field.name]
		if !exists {
			return al.Reject(al.Invalid)
		}
		if field.records != nil {
			if err := field.records.check(got); err != nil {
				return err
			}
		} else if !(field.nullable && got == nil) && !al.Matches(field.kind, got) {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

func (r responseObjectRule) schema() al.Inputs {
	props := al.Inputs{}
	names := make([]string, 0, len(r.fields))
	for _, f := range r.fields {
		names = append(names, f.name)
		if f.records != nil {
			props[f.name] = closedRecordSchema(*f.records)
			continue
		}
		var kind string
		out := al.Inputs{}
		switch f.kind {
		case al.String:
			kind = "string"
		case al.Bool:
			kind = "boolean"
		case al.Int:
			kind = "integer"
			out["minimum"] = int64(-1 << 63)
			out["maximum"] = int64(1<<63 - 1)
		}
		if f.nullable {
			out["type"] = []string{kind, "null"}
		} else {
			out["type"] = kind
		}
		props[f.name] = out
	}
	return al.Inputs{"type": "object", "required": names, "properties": props, "additionalProperties": false}
}
