package std

import (
	"encoding/json"
	"math"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

// These operations make it possible to construct typed inputs for downstream
// services without exposing an expression interpreter or a host language.
func transforms(r *al.Registry) error {
	for _, k := range []al.Kind{al.Bool, al.String, al.Int, al.Array, al.Object, al.Records, al.Money, al.Null} {
		ports := al.Ports{"object": al.Object, "field": al.String, "value": k}
		if err := add(r, "object.set_"+string(k), ports, al.Object, func(in al.Inputs) (any, error) {
			field := in["field"].(string)
			if field == "" || len(field) > 128 {
				return bad()
			}
			obj := in["object"].(al.Inputs)
			obj[field] = in["value"]
			return obj, nil
		}); err != nil {
			return err
		}
		if err := add(r, "json.encode_"+string(k), al.Ports{"value": k}, al.String, func(in al.Inputs) (any, error) {
			data, err := json.Marshal(in["value"])
			return string(data), err
		}); err != nil {
			return err
		}
	}
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		fn   handler
	}{
		{"records.project", al.Ports{"rows": al.Records, "columns": al.Array}, al.Records, project},
		{"text.join", al.Ports{"parts": al.Array, "separator": al.String}, al.String, joinText},
		{"text.concat", al.Ports{"left": al.String, "right": al.String}, al.String, func(i al.Inputs) (any, error) { return i["left"].(string) + i["right"].(string), nil }},
		{"integer.add", al.Ports{"left": al.Int, "right": al.Int}, al.Int, addInt},
		{"integer.multiply", al.Ports{"left": al.Int, "right": al.Int}, al.Int, multiplyInt},
	} {
		if err := add(r, op.name, op.in, op.out, op.fn); err != nil {
			return err
		}
	}
	return nil
}

func project(in al.Inputs) (any, error) {
	columns := in["columns"].([]any)
	if len(columns) == 0 || len(columns) > 256 {
		return bad()
	}
	keys := make(map[string]bool, len(columns))
	for _, column := range columns {
		k, ok := column.(string)
		if !ok || k == "" || keys[k] {
			return bad()
		}
		keys[k] = true
	}
	out := make([]any, len(rows(in)))
	for j, row := range rows(in) {
		obj := al.Inputs{}
		for k := range keys {
			v, ok := row.(al.Inputs)[k]
			if !ok {
				return bad()
			}
			obj[k] = v
		}
		out[j] = obj
	}
	return out, nil
}

func joinText(in al.Inputs) (any, error) {
	sep := in["separator"].(string)
	var out strings.Builder
	for j, v := range in["parts"].([]any) {
		s, ok := v.(string)
		if !ok {
			return bad()
		}
		if j > 0 {
			if out.Len()+len(sep) > al.MaxBytes {
				return nil, al.Reject(al.Limit)
			}
			out.WriteString(sep)
		}
		if out.Len()+len(s) > al.MaxBytes {
			return nil, al.Reject(al.Limit)
		}
		out.WriteString(s)
	}
	return out.String(), nil
}

func addInt(in al.Inputs) (any, error) {
	a, b := in["left"].(int64), in["right"].(int64)
	if b > 0 && a > math.MaxInt64-b || b < 0 && a < math.MinInt64-b {
		return bad()
	}
	return a + b, nil
}

func multiplyInt(in al.Inputs) (any, error) {
	a, b := in["left"].(int64), in["right"].(int64)
	if a == math.MinInt64 && b == -1 || b != 0 && a*b/b != a {
		return bad()
	}
	return a * b, nil
}
