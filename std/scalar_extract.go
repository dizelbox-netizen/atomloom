package std

import (
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerScalarExtract(r *al.Registry) error {
	for _, s := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    handler
	}{
		{"text.regex_capture", al.Ports{"text": al.String, "pattern": al.String, "group": al.Int}, al.String, textRegexCapture},
		{"text.cut_before", al.Ports{"text": al.String, "separator": al.String}, al.String, textCutBefore},
		{"logic.choose_object", al.Ports{"condition": al.Bool, "yes": al.Object, "no": al.Object}, al.Object, chooseObject},
		{"records.contains_fields", al.Ports{"rows": al.Records, "fields": al.Object}, al.Bool, containsFields},
		{"logic.choose_string", al.Ports{"condition": al.Bool, "yes": al.String, "no": al.String}, al.String, chooseString},
		{"object.conditional_field", al.Ports{"condition": al.Bool, "field": al.String, "value": al.Object}, al.Object, conditionalObjectField},
		{"text.truncate_runes", al.Ports{"text": al.String, "limit": al.Int}, al.String, textTruncateRunes},
		{"integer.parse_decimal", al.Ports{"text": al.String}, al.Int, parseDecimalInt},
		{"number.round_scaled", al.Ports{"text": al.String, "scale": al.Int, "max_abs": al.Int}, al.Int, roundScaledText},
		{"array.strip_string_prefix", al.Ports{"items": al.Array, "prefix": al.String}, al.Array, arrayStripStringPrefix},
		{"array.choose", al.Ports{"condition": al.Bool, "yes": al.Array, "no": al.Array}, al.Array, chooseArray},
		{"array.string_records", al.Ports{"items": al.Array, "field": al.String}, al.Records, arrayStringRecords},
		{"array.prefix_strings", al.Ports{"items": al.Array, "prefix": al.String}, al.Array, arrayPrefixStrings},
		{"records.where_pointer_byte_limit", al.Ports{"rows": al.Records, "pointer": al.String, "max_bytes": al.Int}, al.Records, pointerByteLimit},
	} {
		if e := add(r, s.name, s.ports, s.out, s.fn); e != nil {
			return e
		}
	}
	return nil
}

func textRegexCapture(in al.Inputs) (any, error) {
	s, p, k := in["text"].(string), in["pattern"].(string), in["group"].(int64)
	if len(s) > 64<<10 || len(p) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	reng, e := regexp.Compile(p)
	if e != nil || k < 0 || k > int64(reng.NumSubexp()) {
		return nil, al.Reject(al.Invalid)
	}
	idx := reng.FindStringSubmatchIndex(s)
	if idx == nil || idx[2*k] < 0 {
		return nil, al.Reject(al.Invalid)
	}
	return s[idx[2*k]:idx[2*k+1]], nil
}

func textTruncateRunes(in al.Inputs) (any, error) {
	s, n := in["text"].(string), in["limit"].(int64)
	if n < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	for i := range s {
		if n == 0 {
			return s[:i], nil
		}
		n--
	}
	return s, nil
}

func parseDecimalInt(in al.Inputs) (any, error) {
	s := in["text"].(string)
	if len(s) == 0 || len(s) > 20 {
		return nil, al.Reject(al.Invalid)
	}
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	return n, nil
}

func roundScaledText(in al.Inputs) (any, error) {
	raw, scale, abs := in["text"].(string), in["scale"].(int64), in["max_abs"].(int64)
	if len(raw) == 0 || len(raw) > 128 || strings.ContainsAny(raw, "xXpP_") || scale < 1 || scale > 1_000_000_000 || abs < 1 || abs > 1_000_000_000 {
		return nil, al.Reject(al.Invalid)
	}
	value, e := strconv.ParseFloat(raw, 64)
	if e != nil || math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > float64(abs) {
		return nil, al.Reject(al.Invalid)
	}
	return int64(math.Round(value * float64(scale))), nil
}

func arrayPrefixStrings(in al.Inputs) (any, error) {
	items, prefix := in["items"].([]any), in["prefix"].(string)
	if len(items) > 2048 || len(prefix) > 8192 {
		return nil, al.Reject(al.Limit)
	}
	values := make([]any, 0, len(items))
	size := 0
	for _, item := range items {
		s, ok := item.(string)
		if !ok || !utf8.ValidString(s) {
			return nil, al.Reject(al.Invalid)
		}
		size += len(prefix) + len(s)
		if size > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		values = append(values, prefix+s)
	}
	return values, nil
}

func pointerByteLimit(in al.Inputs) (any, error) {
	parts, e := jsonPointerParts(in["pointer"].(string))
	if e != nil {
		return nil, e
	}
	n := in["max_bytes"].(int64)
	rows := in["rows"].([]any)
	if n < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		if s, ok := stringAt(row, parts); ok && int64(len(s)) <= n {
			out = append(out, row)
		}
	}
	return out, nil
}

func arrayStripStringPrefix(in al.Inputs) (any, error) {
	items, prefix := in["items"].([]any), in["prefix"].(string)
	if len(items) > 2048 || len(prefix) > 8192 {
		return nil, al.Reject(al.Limit)
	}
	values := make([]any, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		tail, found := strings.CutPrefix(s, prefix)
		if !found {
			return nil, al.Reject(al.Invalid)
		}
		values = append(values, tail)
	}
	return values, nil
}

func textCutBefore(in al.Inputs) (any, error) {
	text, sep := in["text"].(string), in["separator"].(string)
	if sep == "" {
		return nil, al.Reject(al.Invalid)
	}
	before, _, _ := strings.Cut(text, sep)
	return before, nil
}

func chooseString(in al.Inputs) (any, error) {
	if in["condition"].(bool) {
		return in["yes"], nil
	}
	return in["no"], nil
}

func conditionalObjectField(in al.Inputs) (any, error) {
	field := in["field"].(string)
	if field == "" || len(field) > 128 {
		return nil, al.Reject(al.Invalid)
	}
	if in["condition"].(bool) {
		return al.Inputs{field: in["value"]}, nil
	}
	return al.Inputs{field: nil}, nil
}

func arrayStringRecords(in al.Inputs) (any, error) {
	raw, field := in["items"].([]any), in["field"].(string)
	if field == "" || field == "id" || len(field) > 64 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	result := make([]any, 0, len(raw))
	seen := map[string]bool{}
	for _, v := range raw {
		value, ok := v.(string)
		if !ok || len(value) == 0 || len(value) > 256 || seen[value] {
			return nil, al.Reject(al.Invalid)
		}
		seen[value] = true
		result = append(result, al.Inputs{"id": value, field: value})
	}
	return result, nil
}

func chooseArray(in al.Inputs) (any, error) {
	if in["condition"].(bool) {
		return in["yes"], nil
	}
	return in["no"], nil
}

func chooseObject(in al.Inputs) (any, error) {
	if in["condition"].(bool) {
		return in["yes"], nil
	}
	return in["no"], nil
}

// A single row must match all fields. An absent key never matches null.
func containsFields(in al.Inputs) (any, error) {
	rows, fields := in["rows"].([]any), in["fields"].(al.Inputs)
	if len(fields) == 0 {
		return bad()
	}
	if len(rows) > collectionLimit || len(fields) > 128 {
		return nil, al.Reject(al.Limit)
	}
	for _, item := range rows {
		row := item.(al.Inputs)
		found := true
		for k, v := range fields {
			if got, ok := row[k]; !ok || !reflect.DeepEqual(got, v) {
				found = false
				break
			}
		}
		if found {
			return true, nil
		}
	}
	return false, nil
}
