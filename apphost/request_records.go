package apphost

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

var requestRecordName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

type recordField struct {
	name string
	kind al.Kind
}
type requestRecordsRule struct {
	port string
	recordRule
}
type recordRule struct {
	maxItems int64
	fields   []recordField
}

func parseRequestRecords(raw json.RawMessage, inputs al.Ports) ([]requestRecordsRule, error) {
	v, e := al.Decode(raw)
	if e != nil {
		return nil, e
	}
	doc, ok := v.(al.Inputs)
	if !ok || len(doc) < 1 || len(doc) > 8 {
		return nil, al.Reject(al.Invalid)
	}
	rules := make([]requestRecordsRule, 0, len(doc))
	for _, port := range slices.Sorted(maps.Keys(doc)) {
		if !requestRecordName.MatchString(port) || inputs[port] != al.Records {
			return nil, al.Reject(al.Invalid)
		}
		rule, err := parseRecordRule(doc[port])
		if err != nil {
			return nil, err
		}
		rules = append(rules, requestRecordsRule{port, rule})
	}
	return rules, nil
}

func parseRecordRule(v any) (recordRule, error) {
	d, ok := v.(al.Inputs)
	if !ok || !exactFields(d, "max_items", "fields") {
		return recordRule{}, al.Reject(al.Invalid)
	}
	maxItems, ok := d["max_items"].(int64)
	fields, fieldOK := d["fields"].(al.Inputs)
	if !ok || maxItems < 1 || maxItems > 1024 || !fieldOK || len(fields) < 1 || len(fields) > 16 {
		return recordRule{}, al.Reject(al.Invalid)
	}
	rule := recordRule{maxItems: maxItems, fields: make([]recordField, 0, len(fields))}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		k, ok := fields[name].(string)
		kind := al.Kind(k)
		if !ok || !requestRecordName.MatchString(name) || (kind != al.String && kind != al.Int && kind != al.Bool) {
			return recordRule{}, al.Reject(al.Invalid)
		}
		rule.fields = append(rule.fields, recordField{name, kind})
	}
	return rule, nil
}

// Runtime checks the same representation as Plan's JSON normalization. The
// detached snapshot checked here is what the route passes to the pure engine.
func applyRequestRecords(input al.Inputs, rules []requestRecordsRule) (al.Inputs, error) {
	raw, e := json.Marshal(input)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	normalized, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	for _, rule := range rules {
		if err := rule.check(normalized[rule.port]); err != nil {
			return nil, err
		}
	}
	return normalized, nil
}

func (r recordRule) check(value any) error {
	rows, ok := value.([]any)
	if !ok {
		return al.Reject(al.Invalid)
	}
	if int64(len(rows)) > r.maxItems {
		return al.Reject(al.Limit)
	}
	for _, row := range rows {
		fields, ok := row.(al.Inputs)
		if !ok || len(fields) != len(r.fields) {
			return al.Reject(al.Invalid)
		}
		for _, field := range r.fields {
			val, ok := fields[field.name]
			if !ok || !al.Matches(field.kind, val) {
				return al.Reject(al.Invalid)
			}
		}
	}
	return nil
}

func closedRecordSchema(r recordRule) al.Inputs {
	props := al.Inputs{}
	names := make([]string, 0, len(r.fields))
	for _, f := range r.fields {
		names = append(names, f.name)
		switch f.kind {
		case al.String:
			props[f.name] = al.Inputs{"type": "string"}
		case al.Bool:
			props[f.name] = al.Inputs{"type": "boolean"}
		case al.Int:
			props[f.name] = al.Inputs{"type": "integer", "minimum": int64(-1 << 63), "maximum": int64(1<<63 - 1)}
		}
	}
	return al.Inputs{"type": "array", "maxItems": r.maxItems, "items": al.Inputs{"type": "object", "required": names, "properties": props, "additionalProperties": false}}
}
