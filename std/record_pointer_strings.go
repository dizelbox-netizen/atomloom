package std

import (
	"regexp"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerRecordPointerStrings(r *al.Registry) error {
	if e := add(r, "records.where_pointer_regex", al.Ports{"rows": al.Records, "pointer": al.String, "pattern": al.String}, al.Records, recordPointerRegex); e != nil {
		return e
	}
	if e := add(r, "records.collect_pointer_strings", al.Ports{"rows": al.Records, "pointer": al.String}, al.Array, recordPointerCollect); e != nil {
		return e
	}
	if e := add(r, "records.collect_pointer_objects", al.Ports{"rows": al.Records, "pointer": al.String, "skip_null": al.Bool}, al.Records, recordPointerCollectObjects); e != nil {
		return e
	}
	return add(r, "array.last_string_or", al.Ports{"items": al.Array, "fallback": al.String}, al.String, arrayLastStringOr)
}

func valueAt(v any, parts []string) (any, bool) {
	for _, part := range parts {
		switch node := v.(type) {
		case al.Inputs:
			var ok bool
			v, ok = node[part]
			if !ok {
				return nil, false
			}
		case []any:
			idx, e := jsonPointerIndex(part, len(node))
			if e != nil || idx >= len(node) {
				return nil, false
			}
			v = node[idx]
		default:
			return nil, false
		}
	}
	return v, true
}

func stringAt(v any, parts []string) (string, bool) {
	item, ok := valueAt(v, parts)
	s, isString := item.(string)
	return s, ok && isString
}

func recordPointerRegex(in al.Inputs) (any, error) {
	parts, e := jsonPointerParts(in["pointer"].(string))
	if e != nil {
		return nil, e
	}
	pattern := in["pattern"].(string)
	if len(pattern) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	r, e := regexp.Compile(pattern)
	if e != nil {
		return bad()
	}
	rows := in["rows"].([]any)
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	for _, row := range rows {
		if s, ok := stringAt(row, parts); ok && r.MatchString(s) {
			out = append(out, row)
		}
	}
	return out, nil
}

func recordPointerCollect(in al.Inputs) (any, error) {
	parts, e := jsonPointerParts(in["pointer"].(string))
	if e != nil {
		return nil, e
	}
	rows := in["rows"].([]any)
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		v, ok := stringAt(row, parts)
		if !ok {
			return bad()
		}
		out = append(out, v)
	}
	return out, nil
}

func arrayLastStringOr(in al.Inputs) (any, error) {
	items := in["items"].([]any)
	if len(items) == 0 {
		return in["fallback"], nil
	}
	v, ok := items[len(items)-1].(string)
	if !ok {
		return bad()
	}
	return v, nil
}

func recordPointerCollectObjects(in al.Inputs) (any, error) {
	parts, e := jsonPointerParts(in["pointer"].(string))
	if e != nil {
		return nil, e
	}
	rows := in["rows"].([]any)
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		item, found := valueAt(row, parts)
		if (!found || item == nil) && in["skip_null"].(bool) {
			continue
		}
		obj, ok := item.(al.Inputs)
		if !found || !ok {
			return bad()
		}
		out = append(out, obj)
	}
	return out, nil
}
